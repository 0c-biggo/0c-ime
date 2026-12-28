// 設定程式（#47；靈犀注音與靈犀字根共用，見 product.rs）。畫面是純 HTML／CSS／JS（ui/），這裡的 Rust 只做兩件事：把前端的幾個固定動作轉成
// 0c-update 的 JSON 契約呼叫，以及管視窗。設定與更新驗證全在 Go；網路、登入與機密都不在這個程式裡。
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

#[cfg(target_os = "macos")]
mod menu_mac;
#[cfg(target_os = "macos")]
mod navigate_mac;
mod product;
mod tables;
mod updater;
mod watch;

use product::Product;
use serde_json::{json, Value};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::{Duration, SystemTime, UNIX_EPOCH};
use tauri::ipc::{CommandArg, CommandItem, InvokeBody, InvokeError};
use tauri::{AppHandle, Emitter, Manager, RunEvent, Runtime, State, WebviewUrl, WebviewWindow, WebviewWindowBuilder};

/// 建置腳本放進來的完整版本；直接 cargo 建的是 Cargo.toml 的版本。
const VERSION: &str = match option_env!("ZC_BUILD_VERSION") {
    Some(version) => version,
    None => env!("CARGO_PKG_VERSION"),
};

static WINDOWS: AtomicU32 = AtomicU32::new(0);

/// 開一個設定視窗，開在指定的頁面（網址參數 ?page=，已過白名單）。標籤 main-N 符合 capability 的 `main-*`。
fn open_window(app: &AppHandle, page: &'static str) -> tauri::Result<()> {
    let label = format!("main-{}", WINDOWS.fetch_add(1, Ordering::Relaxed));
    let builder = WebviewWindowBuilder::new(app, label, WebviewUrl::App(format!("index.html?{}", product::query(page, both_installed())).into()))
        .title(product::get().settings)
        .initialization_script(product::script())
        .inner_size(960.0, 680.0)
        .min_inner_size(640.0, 480.0)
        .center()
        .on_navigation(local_origin);
    // WebView2 的使用者資料夾放在個人資料目錄內，不另外在 LOCALAPPDATA 留一個以 identifier 命名的目錄。
    #[cfg(windows)]
    let builder = match std::env::var_os("LOCALAPPDATA") {
        Some(base) => builder.data_directory(PathBuf::from(base).join(product::get().windows_data).join("settings-webview")),
        None => builder,
    };
    let window = builder.build()?;
    dress(&window);
    Ok(())
}

/// 視窗的名稱與圖示照現在這一套。
fn dress(window: &WebviewWindow) {
    let _ = window.set_title(product::get().settings);
    #[cfg(feature = "shared")]
    let _ = window.set_icon(product::icon());
}

/// 換成另一套（只有 feature `shared`）。匯入碼表時不換：換了就看不到它的進度與結果。
fn select_other(app: &AppHandle, target: &'static Product) -> Result<(), String> {
    updater_of(target)?;
    if !app.state::<tables::Import>().when_idle(|| product::select(target)) {
        return Err(format!("碼表還在匯入，完成後才能切換到{}。", target.name));
    }
    app.state::<watch::Watcher>().stop();
    Ok(())
}

/// 在既有的視窗重新載入頁面，換成現在這一套。
fn reload(app: &AppHandle, page: &str, focus: bool) -> Result<(), String> {
    for window in app.webview_windows().into_values() {
        dress(&window);
        let mut url = window.url().map_err(|e| e.to_string())?;
        url.set_query(Some(&(product::query(page, both_installed()) + if focus { "&focus=1" } else { "" })));
        window.navigate(url).map_err(|e| e.to_string())?;
    }
    Ok(())
}

/// Wayland 的合成器不准程式自己把視窗拉到最前面（沒有 xdg-activation token），所以第二次啟動時
/// 既有視窗被別的視窗蓋住就不會浮上來；但新建立的視窗會正常出現在最前面。這時改成開新視窗、關掉舊的。
fn wayland_session() -> bool {
    std::env::var("XDG_SESSION_TYPE").is_ok_and(|t| t == "wayland") || std::env::var_os("WAYLAND_DISPLAY").is_some()
}

fn raise(app: &AppHandle) {
    for window in app.webview_windows().into_values() {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

/// 把既有視窗帶到前面並切到要求的頁面（前端的 `navigate` 事件）。
fn focus_and_navigate(app: &AppHandle, page: &'static str) {
    raise(app);
    let _ = app.emit("navigate", page);
}

/// 已經開著時又啟動了一次：聚焦既有視窗並切到要求的頁面，不開第二個。以另一套的名字啟動時也換成那一套。
fn opened_again(app: &AppHandle, target: &'static Product, page: &'static str) {
    let other = target.id != product::get().id;
    if other {
        if let Err(message) = select_other(app, target) {
            raise(app);
            let _ = app.emit("notice", message);
            return;
        }
    }
    let existing: Vec<_> = app.webview_windows().into_values().collect();
    // 匯入碼表的進度與「取消」只在原來的頁面上，這時不換視窗。
    if wayland_session() && !app.state::<tables::Import>().running() && open_window(app, page).is_ok() {
        for window in existing {
            let _ = window.destroy(); // 新視窗已經開好，這時關掉舊的不會讓程式結束
        }
    } else if other {
        let _ = reload(app, page, false);
        raise(app);
    } else {
        focus_and_navigate(app, page);
    }
}

/// macOS 加入輸入法時系統會跳出詢問，關掉後焦點有時回到別的程式，設定程式被蓋住而看不到結果。
/// 移除時不呼叫：那是打開「系統設定」讓使用者自己按「−」。
fn show_result(app: &AppHandle) {
    if cfg!(target_os = "macos") {
        for window in app.webview_windows().into_values().filter(|w| !w.is_focused().unwrap_or(true)) {
            let _ = window.set_focus();
        }
    }
}

fn home() -> Option<PathBuf> {
    std::env::var_os("HOME").or_else(|| std::env::var_os("USERPROFILE")).map(PathBuf::from)
}

/// Linux 系統套件的位置（#181）：make install 依 PREFIX 在建置時設定，預設是 PREFIX=/usr 的位置。
fn system_dir(dir: &'static str) -> Option<&'static Path> {
    cfg!(target_os = "linux").then(|| Path::new(dir))
}

fn system_libexec(product: &Product) -> Option<PathBuf> {
    let dir = system_dir(option_env!("ZC_SYSTEM_LIBEXECDIR").unwrap_or(if cfg!(feature = "zigen") { "/usr/libexec/0c-zigen" } else { "/usr/libexec/0c" }))?;
    // 兩套共用時建置只給一個位置，另一套在它旁邊。
    Some(if cfg!(feature = "shared") { dir.with_file_name(product.id) } else { dir.to_path_buf() })
}

fn system_bin() -> Option<&'static Path> {
    system_dir(option_env!("ZC_SYSTEM_BINDIR").unwrap_or("/usr/bin"))
}

fn updater_of(product: &Product) -> Result<PathBuf, String> {
    let local_app_data = std::env::var_os("LOCALAPPDATA").map(PathBuf::from);
    // ZC_UPDATER 是啟動這個程式的那一個 0c-update，只屬於啟動時的那一套。
    let started = product::by_program(std::env::args().next().as_ref());
    updater::find_updater(
        product,
        std::env::var("ZC_UPDATER").ok().filter(|_| product.id == started.id).as_deref(),
        std::env::current_exe().ok().as_deref(),
        home().as_deref(),
        local_app_data.as_deref(),
        system_libexec(product).as_deref(),
    )
}

/// 送出指令的畫面是哪一套。共用的設定程式（feature `shared`）由前端在每個指令帶上 product，值在頁面載入時就固定；
/// 指令一律照它選 0c-update，不看現在顯示的是哪一套，所以排隊或執行期間切換了，也不會寫到另一套。
struct Source(&'static Product);

fn source_of(body: &InvokeBody) -> Result<&'static Product, String> {
    if !cfg!(feature = "shared") {
        return Ok(product::get());
    }
    let id = match body {
        InvokeBody::Json(value) => value.get("product").and_then(Value::as_str),
        InvokeBody::Raw(_) => None,
    };
    product::all().into_iter().find(|p| Some(p.id) == id).ok_or_else(|| "指令沒有說明是哪一套輸入法".to_string())
}

impl<'de, R: Runtime> CommandArg<'de, R> for Source {
    fn from_command(command: CommandItem<'de, R>) -> Result<Self, InvokeError> {
        source_of(command.message.payload()).map(Source).map_err(InvokeError::from)
    }
}

impl Source {
    fn updater(&self) -> Result<PathBuf, String> {
        updater_of(self.0)
    }

    /// 畫面上還是這一套。
    fn shown(&self) -> bool {
        self.0.id == product::get().id
    }
}

/// 這個執行檔的兩套都裝了，可以在視窗裡切換。
fn both_installed() -> bool {
    let products = product::all();
    products.len() > 1 && products.into_iter().all(|p| updater_of(p).is_ok())
}

/// 在背景執行緒呼叫 source 那一套的 0c-update，避免卡住視窗。
async fn call(source: &Source, args: Vec<String>, timeout_secs: u64) -> Result<Value, String> {
    call_with(source, args, timeout_secs, updater_of).await
}

async fn call_with(source: &Source, args: Vec<String>, timeout_secs: u64, find: impl Fn(&Product) -> Result<PathBuf, String>) -> Result<Value, String> {
    let path = find(source.0)?;
    tauri::async_runtime::spawn_blocking(move || updater::run_blocking(&path, &args, Duration::from_secs(timeout_secs)))
        .await
        .map_err(|e| e.to_string())?
}

fn args(items: &[&str]) -> Vec<String> {
    items.iter().map(|s| s.to_string()).collect()
}

#[tauri::command]
fn app_info(source: Source) -> Value {
    let local_app_data = std::env::var_os("LOCALAPPDATA").map(PathBuf::from);
    let mcp = updater::planned_mcp_path(std::env::consts::OS, std::env::current_exe().ok().as_deref(), home().as_deref(), local_app_data.as_deref(), system_bin());
    json!({
        "version": VERSION,
        "platform": format!("{}/{}", std::env::consts::OS, std::env::consts::ARCH),
        "updater": source.updater().ok().map(|p| p.display().to_string()),
        // 「讓 AI 幫你加詞」範例 5：只支援 stdio 的 AI 工具要填的 0c-mcp 路徑（不隨版本改變），與這個安裝有沒有附它。
        "mcp_path": mcp.as_ref().map(|p| p.display().to_string()),
        "mcp_present": mcp.as_ref().is_some_and(|p| p.is_file()),
    })
}

#[tauri::command]
async fn get_status(source: Source) -> Result<Value, String> {
    call(&source, args(&["status", "-json"]), 20).await
}

#[tauri::command]
async fn get_settings(source: Source) -> Result<Value, String> {
    call(&source, args(&["settings", "-json"]), 20).await
}

/// 修改一到多項設定。apply 為真時請引擎在沒有組字時交接（Go 端最多等 40 秒），所以逾時放寬。
#[tauri::command]
async fn set_settings(source: Source, pairs: Vec<(String, String)>, apply: bool, repair: bool) -> Result<Value, String> {
    updater::validate_pairs(&pairs)?;
    let mut command = args(&["set", "-json"]);
    if apply {
        command.push("-apply".to_string());
    }
    if repair {
        command.push("-repair".to_string());
    }
    for (key, value) in pairs {
        command.push(key);
        command.push(value);
    }
    call(&source, command, 120).await
}

#[tauri::command]
async fn check_update(source: Source) -> Result<Value, String> {
    call(&source, args(&["check", "-json"]), 60).await
}

#[tauri::command]
async fn download_update(source: Source, version: String, sha256: String) -> Result<Value, String> {
    call(&source, updater::update_action_args("download", &version, &sha256)?, 2400).await
}

#[tauri::command]
async fn install_update(source: Source, version: String, sha256: String) -> Result<Value, String> {
    call(&source, updater::update_action_args("install", &version, &sha256)?, 2400).await
}

/// 風格管理與整份套用交給 0c-update，Rust 只限制可呼叫的動作與參數形式。
#[tauri::command]
async fn profile_command(source: Source, action: String, id: String, name: Option<String>) -> Result<Value, String> {
    call(&source, updater::profile_args(&action, &id, name.as_deref())?, 120).await
}

/// 「我的詞彙」的一個指令（core/engine 的 VocabRequest），經 0c-update vocab request 交給引擎。
/// 結果原樣交給前端；錯誤在回應的 error（code、message…），引擎沒執行時寫入類指令回 error.code=engine。
#[tauri::command]
async fn vocab_request(source: Source, request: Value) -> Result<Value, String> {
    let body = updater::vocab_request_body(&request)?;
    let path = source.updater()?;
    tauri::async_runtime::spawn_blocking(move || {
        updater::run_with_input(&path, &args(&["vocab", "request"]), Some(body), Duration::from_secs(45))
    })
    .await
    .map_err(|e| e.to_string())?
}

/// 「讓 AI 幫你加詞」：status、enable（可帶埠號）、disable、regen、test。enable／disable 會請引擎在沒有組字時交接，
/// 所以逾時與 set -apply 一樣放寬。
#[tauri::command]
async fn api_command(source: Source, action: String, port: Option<u16>) -> Result<Value, String> {
    let command = updater::api_args(&action, port)?;
    let timeout = if matches!(action.as_str(), "enable" | "disable") { 120 } else { 30 };
    call(&source, command, timeout).await
}

/// 「我的詞彙」頁開著且視窗看得到時，常駐 0c-update vocab watch，版本改變時發出 `vocab-changed` 事件
/// （{"version":N,"count":M}）。since 是頁面目前顯示的版本；再呼叫一次會換掉舊的那支。
#[tauri::command]
fn vocab_watch(source: Source, app: AppHandle, watcher: State<'_, watch::Watcher>, since: Option<u64>) -> Result<(), String> {
    let path = source.updater()?;
    let id = source.0.id;
    let shown = move || id == product::get().id;
    if !shown() {
        return Ok(()); // 已經切換，舊的畫面不用再等修改
    }
    watcher.start(path, since, move |value| {
        if shown() {
            let _ = app.emit("vocab-changed", value);
        }
    });
    if !shown() {
        watcher.stop();
    }
    Ok(())
}

/// 離開頁面或視窗隱藏時結束 watch。
#[tauri::command]
fn vocab_unwatch(source: Source, watcher: State<'_, watch::Watcher>) {
    if source.shown() {
        watcher.stop(); // 切換時已經結束舊的，之後才到的指令不能停掉新畫面的
    }
}

/// 「模型」頁（#180）：0c-update models status|download|cancel|remove -json。結果（status 或契約錯誤）原樣交給前端。
#[tauri::command]
async fn models_command(source: Source, action: String) -> Result<Value, String> {
    let (command, timeout) = updater::models_args(&action)?;
    call(&source, command, timeout).await
}

/// 「我的詞彙」頁「靈犀學到的」底下的「清除學習紀錄」（#301）：0c-update personal reset -json。結果（成功或契約錯誤）原樣交給前端。
#[tauri::command]
async fn personal_command(source: Source, action: String) -> Result<Value, String> {
    let (command, timeout) = updater::personal_args(&action)?;
    call(&source, command, timeout).await
}

/// 更新頁的「更新方式」下拉選單（#340）：0c-update mode <auto|ask|manual> -json，只改狀態檔的 mode，不連網。
#[tauri::command]
async fn set_update_mode(source: Source, mode: String) -> Result<Value, String> {
    call(&source, updater::update_mode_args(&mode)?, 20).await
}

/// 更新頁的「新版內容」（#410）：0c-update notes -json，結果原樣回傳。網路動作在 0c-update；這裡沒有參數。
#[tauri::command]
async fn update_notes(source: Source) -> Result<Value, String> {
    let (command, timeout) = updater::update_notes_args();
    call(&source, command, timeout).await
}

/// 靈犀字根總覽的「輸入法」（#433、#463）：不帶 action 時查詢，否則加入（add）或移除（remove）kind 這一種。結果或契約錯誤
/// 原樣交給前端；靈犀注音的 0c-update 沒有這個命令，前端也不呼叫。下面三個碼表的指令也是。
#[tauri::command]
async fn input_methods(source: Source, app: AppHandle, action: Option<String>, kind: Option<String>) -> Result<Value, String> {
    let (command, timeout) = updater::input_methods_args(action.as_deref(), kind.as_deref())?;
    let result = call(&source, command, timeout).await;
    if action.as_deref() == Some("add") {
        show_result(&app);
    }
    result
}

/// 匯入的碼表（#463）：查詢，或刪除其中一份。
#[tauri::command]
async fn tables_command(source: Source, delete: Option<String>) -> Result<Value, String> {
    let (command, timeout) = updater::tables_args(delete.as_deref())?;
    call(&source, command, timeout).await
}

/// 匯入一份碼表；進行中可以用 cancel_import 取消，這時的錯誤是 updater::CANCELLED。
#[tauri::command]
async fn import_table(page: Source, app: AppHandle, kind: String, source: String, value: Option<String>) -> Result<Value, String> {
    let (command, timeout) = updater::table_import_args(&kind, &source, value.as_deref())?;
    let worker = app.clone();
    let path = page.updater()?;
    let result = tauri::async_runtime::spawn_blocking(move || worker.state::<tables::Import>().run(page.0, &path, &command, Duration::from_secs(timeout)))
        .await
        .map_err(|e| e.to_string())?;
    // 有 input_methods 代表這次也加入了輸入法、系統問過；只換碼表時不搶焦點，下載期間使用者可能在別處打字。
    if result.as_ref().is_ok_and(|doc| doc.get("input_methods").is_some()) {
        show_result(&app);
    }
    result
}

#[tauri::command]
fn cancel_import(import: State<'_, tables::Import>) {
    import.cancel();
}

/// 開系統的檔案對話框選碼表檔，回傳路徑；使用者按取消時是 null。
#[tauri::command]
async fn pick_table_file(window: WebviewWindow, kind: String) -> Result<Option<String>, String> {
    tables::pick_file(window, &kind).await
}

/// 切換成另一套輸入法的設定（feature `shared`，兩套都裝了才有）。page 是現在的頁面，那一套沒有的話畫面開總覽；
/// focus：用鍵盤按的，重新載入後焦點留在切換上。
#[tauri::command]
fn select_product(app: AppHandle, id: String, page: String, focus: bool) -> Result<(), String> {
    let target = product::all().into_iter().find(|p| p.id == id).ok_or("沒有這一套輸入法")?;
    if target.id == product::get().id {
        return Ok(()); // 連按兩下：已經在換了
    }
    let page = updater::page_from_args(&["--page".to_string(), page]);
    select_other(&app, target)?;
    reload(&app, page, focus)
}

/// 用系統瀏覽器開外部網址：「模型」頁的 Hugging Face 連結、設定項目的「說明」連結（官網的設定說明頁，#362）、
/// 更新頁的「完整更新紀錄」（官網的更新紀錄，#410）。
/// 設定視窗本身不離開本機頁面；放行的網址見 updater::browser_url。
#[tauri::command]
fn open_url(url: String) -> Result<(), String> {
    let url = updater::browser_url(&url)?;
    let mut command = browser_command(url);
    command.stdin(std::process::Stdio::null()).stdout(std::process::Stdio::null()).stderr(std::process::Stdio::null());
    let mut child = command.spawn().map_err(|e| e.to_string())?;
    std::thread::spawn(move || {
        let _ = child.wait(); // 回收子行程；xdg-open 等交出網址就結束
    });
    Ok(())
}

#[cfg(target_os = "macos")]
fn browser_command(url: &str) -> std::process::Command {
    let mut command = std::process::Command::new("/usr/bin/open");
    command.arg(url);
    command
}

#[cfg(windows)]
fn browser_command(url: &str) -> std::process::Command {
    use std::os::windows::process::CommandExt;
    let mut command = std::process::Command::new("rundll32.exe");
    command.arg("url.dll,FileProtocolHandler").arg(url).creation_flags(0x0800_0000);
    command
}

#[cfg(not(any(target_os = "macos", windows)))]
fn browser_command(url: &str) -> std::process::Command {
    let mut command = std::process::Command::new("xdg-open");
    command.arg(url);
    command
}

/// 把狀態摘要寫成檔案（下載資料夾，沒有就家目錄），回傳路徑。內容不含輸入內容、個人詞庫或使用者名稱。
#[tauri::command]
async fn export_summary(source: Source) -> Result<Value, String> {
    // -diagnostics：macOS 版本與正在執行的輸入法 App（#77）；只在匯出時收集，平常的狀態查詢不帶。
    // 較舊的更新器不認得這個旗標時退回一般的狀態。
    let status = match call(&source, args(&["status", "-json", "-diagnostics"]), 20).await {
        Ok(status) => status,
        Err(_) => call(&source, args(&["status", "-json"]), 20).await?,
    };
    let settings = call(&source, args(&["settings", "-json"]), 20).await?;
    let home = home().ok_or("找不到家目錄")?;
    let secs = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
    let text = updater::build_summary(&status, &settings, VERSION, secs, &home.to_string_lossy());
    let dir = download_dir(&home);
    let path = dir.join(format!("{}-{}.json", source.0.program("status"), updater::file_stamp(secs)));
    updater::write_private(&path, text.as_bytes()).map_err(|e| format!("無法寫入 {}：{e}", path.display()))?;
    Ok(json!({ "path": path.display().to_string() }))
}

/// 下載資料夾，沒有就家目錄；Linux 依 user-dirs.dirs（中文桌面是 ~/下載）。
fn download_dir(home: &Path) -> PathBuf {
    let user_dirs = if cfg!(target_os = "linux") {
        let config = std::env::var_os("XDG_CONFIG_HOME").map(PathBuf::from).filter(|p| p.is_absolute()).unwrap_or_else(|| home.join(".config"));
        std::fs::read_to_string(config.join("user-dirs.dirs")).ok()
    } else {
        None
    };
    updater::download_dir(home, user_dirs.as_deref())
}

/// 「我的詞彙」匯出（#255）：前端組好的文字檔（ui/vocab-text.js）寫到下載資料夾，沒有就家目錄；
/// 不覆寫既有的檔案、只有自己能讀。回傳路徑。內容就是使用者自己的詞，只寫到使用者自己的資料夾。
#[tauri::command]
async fn export_vocab(source: Source, text: String) -> Result<Value, String> {
    if text.len() > updater::VOCAB_EXPORT_MAX {
        return Err("詞彙太多，無法匯出".to_string());
    }
    tauri::async_runtime::spawn_blocking(move || {
        let home = home().ok_or("找不到家目錄")?;
        let dir = download_dir(&home);
        let secs = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
        let path = updater::write_new_file(&dir, &format!("{}-{}", source.0.program("vocab"), updater::file_stamp(secs)), "txt", text.as_bytes())
            .map_err(|e| format!("無法寫入 {}：{e}", dir.display()))?;
        Ok(json!({ "path": path.display().to_string() }))
    })
    .await
    .map_err(|e| e.to_string())?
}

/// 視窗只准留在自己的本機頁面：任何導向外部網址（連結、重新導向）一律擋下。
fn local_origin(url: &tauri::Url) -> bool {
    match url.scheme() {
        "tauri" => true,
        "http" | "https" => url.host_str() == Some("tauri.localhost"),
        _ => false,
    }
}

/// NVIDIA 私有驅動下，WebKitGTK 的 DMABUF 繪圖在 Wayland 上常白畫面或出現 Error 71（Tauri 文件列為已知問題）。
/// 只在偵測到該驅動時關閉；Tauri 建議不要無條件關閉。使用者自己設了就尊重。
#[cfg(target_os = "linux")]
fn linux_graphics_workaround() {
    if std::path::Path::new("/proc/driver/nvidia").exists() && std::env::var_os("WEBKIT_DISABLE_DMABUF_RENDERER").is_none() {
        std::env::set_var("WEBKIT_DISABLE_DMABUF_RENDERER", "1");
    }
}

#[cfg(not(target_os = "linux"))]
fn linux_graphics_workaround() {}

fn main() {
    linux_graphics_workaround();
    let argv: Vec<String> = std::env::args().collect();
    let page = updater::page_from_args(&argv);
    // 照啟動時的檔名；那一套沒裝就看另一套。都沒裝時維持原樣，畫面會說找不到更新器。
    let started = product::by_program(argv.first());
    let installed = |p: &&'static Product| updater_of(p).is_ok();
    product::select(std::iter::once(started).chain(product::all()).find(installed).unwrap_or(started));
    let handler: fn(tauri::ipc::Invoke) -> bool = tauri::generate_handler![
        app_info, get_status, get_settings, set_settings, check_update, download_update, install_update, export_summary,
        profile_command, vocab_request, export_vocab, api_command, vocab_watch, vocab_unwatch, models_command, open_url,
        personal_command, set_update_mode, update_notes, input_methods,
        tables_command, import_table, cancel_import, pick_table_file, select_product
    ];
    let builder = tauri::Builder::default();
    #[cfg(target_os = "macos")]
    let builder = builder.menu(menu_mac::menu);
    builder
        .plugin(tauri_plugin_single_instance::init(|app, args, _cwd| {
            opened_again(app, product::by_program(args.first()), updater::page_from_args(&args));
        }))
        .manage(watch::Watcher::default())
        .manage(tables::Import::default())
        .invoke_handler(move |invoke| {
            if let Err(message) = source_of(invoke.message.payload()) {
                invoke.resolver.reject(message);
                return true;
            }
            handler(invoke)
        })
        .setup(move |app| {
            open_window(app.handle(), page)?;
            // macOS：已開著時 0c-update 以 Darwin 通知要求切頁（open 的參數到不了既有的行程）。
            #[cfg(target_os = "macos")]
            {
                let handle = app.handle().clone();
                navigate_mac::listen(move |page| focus_and_navigate(&handle, page));
            }
            Ok(())
        })
        .build(tauri::generate_context!())
        .unwrap_or_else(|error| panic!("{}無法啟動: {error:?}", product::get().settings))
        .run(|app, event| {
            // 程式結束時一併結束 watch 與還沒完成的匯入，不留下執行中的 0c-update。
            if let RunEvent::Exit = event {
                app.state::<watch::Watcher>().stop();
                app.state::<tables::Import>().stop();
            }
        });
}

#[cfg(all(test, feature = "shared"))]
mod tests {
    use super::*;

    fn body(value: Value) -> InvokeBody {
        InvokeBody::Json(value)
    }

    /// 指令屬於送出它的畫面，與現在顯示哪一套無關；沒有說明的不執行。
    #[test]
    fn commands_belong_to_the_page_that_sent_them() {
        for shown in product::all() {
            product::select(shown);
            for id in ["0c", "0c-zigen"] {
                assert_eq!(source_of(&body(json!({ "product": id, "mode": "ask" }))).unwrap().id, id);
            }
        }
        for bad in [json!({}), json!({ "product": "" }), json!({ "product": "0c-other" }), json!({ "product": 1 }), json!(null)] {
            assert!(source_of(&body(bad.clone())).is_err(), "{bad}");
        }
        assert!(source_of(&InvokeBody::Raw(b"{}".to_vec())).is_err());
        product::select(product::by_program(None));
    }

    /// 已經收下的指令還沒執行就切換：仍由送出它的那一套執行。
    #[test]
    #[cfg(unix)]
    fn a_switch_does_not_move_an_accepted_command() {
        use std::os::unix::fs::PermissionsExt;
        let dir = std::env::temp_dir().join(format!("zc-switch-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let [zhuyin, zigen] = product::all()[..] else { panic!() };
        for p in [zhuyin, zigen] {
            let path = dir.join(p.program("update"));
            std::fs::write(&path, format!("#!/bin/sh\necho '{{\"by\":\"{}\"}}'\n", p.id)).unwrap();
            std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755)).unwrap();
        }
        for (from, to) in [(zhuyin, zigen), (zigen, zhuyin)] {
            let result = loop {
                product::select(from);
                let source = Source(source_of(&body(json!({ "product": from.id }))).unwrap());
                let pending = call_with(&source, args(&["set", "-json"]), 5, |p| Ok(dir.join(p.program("update"))));
                product::select(to);
                match tauri::async_runtime::block_on(pending) {
                    Err(e) if e.contains("Text file busy") => std::thread::sleep(Duration::from_millis(25)), // 同 tables.rs 的測試
                    other => break other.unwrap(),
                }
            };
            assert_eq!(result["by"], from.id);
        }
        let _ = std::fs::remove_dir_all(dir);
    }

    #[test]
    fn an_import_does_not_start_behind_the_other_product() {
        let [zhuyin, zigen] = product::all()[..] else { panic!() };
        let import = tables::Import::default();
        product::select(zigen);
        assert!(import.when_idle(|| product::select(zhuyin)));
        let refused = import.run(zigen, Path::new("/nonexistent"), &[], Duration::from_secs(1)).unwrap_err();
        assert!(refused.contains("已經切換到靈犀注音"), "{refused}");
        assert!(!import.running());
    }
}
