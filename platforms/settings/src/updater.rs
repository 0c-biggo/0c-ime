//! 呼叫 0c-update 的 JSON 契約（docs/settings-contract.md）。
//!
//! 設定邏輯與更新驗證全在 Go；這裡只負責用絕對路徑啟動它、處理逾時，並把 stdout 的 JSON 原樣交給前端。
//! 前端可以送來的只有固定的幾個動作與經過檢查的鍵值，Go 端另外再驗證一次。

use crate::product::{self, Product};
use serde_json::Value;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::thread;
use std::time::{Duration, Instant};

/// 可以指定開啟的頁面；與 internal/settingsapp 的白名單一致（vocab 是 0.2.0 的「我的詞彙」，
/// features.vocab 不為 true（舊版 0c-update）時畫面改開總覽；models 是 #180 的「模型」）。
/// mode、candidates、keyboard 是 0.2.5 拆開的「中英切換」「選字」「鍵盤與符號」（#207）；舊的 input 照樣收下，畫面導到「中英切換」。
pub const PAGES: [&str; 12] = [
    "overview", "input", "update", "troubleshoot", "about", "vocab", "output", "models", "mode", "candidates", "keyboard", "styles",
];

/// 取出命令列的 `--page X`；不認得的頁面開總覽。
pub fn page_from_args(args: &[String]) -> &'static str {
    let wanted = args.windows(2).find(|w| w[0] == "--page").map(|w| w[1].as_str()).unwrap_or("");
    PAGES.iter().copied().find(|p| *p == wanted).unwrap_or(PAGES[0])
}

/// macOS：已經開著時 `open --args` 不會把頁面交給它，0c-update 改送這個 Darwin 通知（notify(3)）請它切頁（#125）。
/// `user.uid.<uid>.` 是系統保留給該使用者的名稱空間；通知不帶資料，頁面寫在名稱裡。與 internal/settingsapp 的
/// NavigateNotification 一致。
#[cfg_attr(not(target_os = "macos"), allow(dead_code))]
pub fn navigate_notification(uid: u32, page: &str) -> String {
    format!("user.uid.{uid}.{}.page.{page}", product::get().settings_id)
}

/// notify_register_file_descriptor 每收到一則通知就在檔案描述子寫入 4 位元組的登記代號（網路位元組順序）。
/// 依代號找回頁面；不是自己登記的代號回傳 None。
#[cfg_attr(not(target_os = "macos"), allow(dead_code))]
pub fn page_for_token(tokens: &[(i32, &'static str)], bytes: [u8; 4]) -> Option<&'static str> {
    let wanted = i32::from_be_bytes(bytes);
    tokens.iter().find(|(token, _)| *token == wanted).map(|(_, page)| *page)
}

fn updater_name(product: &Product) -> String {
    format!("{}{}", product.program("update"), std::env::consts::EXE_SUFFIX)
}

fn usable(path: &Path) -> bool {
    path.is_absolute() && path.is_file()
}

/// 找出 product 這一套要呼叫的 0c-update。優先用啟動這個程式的那一個（環境變數 ZC_UPDATER）：設定程式與它讀同一份契約，
/// 版本必定一致；其次是同一個資料夾裡的（Windows 核心版本目錄與完整安裝的版本目錄都把 0c-update.exe 放在設定程式旁邊）；macOS 上設定程式是 0c.app 內的巢狀 App，往上找外層 App 的
/// Contents/MacOS/0c-update（LaunchServices 的 open 不帶環境變數）；再來是穩定的安裝位置。Linux 的系統套件（#181）
/// 把 0c-update 放在 libexec/0c，排在官網安裝（家目錄）之後，與外殼找工具的規則相同（internal/installs）。
pub fn find_updater(
    product: &Product,
    env_updater: Option<&str>,
    current_exe: Option<&Path>,
    home: Option<&Path>,
    local_app_data: Option<&Path>,
    system_libexec: Option<&Path>,
) -> Result<PathBuf, String> {
    let mut candidates: Vec<PathBuf> = Vec::new();
    if let Some(p) = env_updater.filter(|p| !p.is_empty()) {
        candidates.push(PathBuf::from(p));
    }
    if let Some(dir) = current_exe.and_then(|exe| exe.parent()) {
        candidates.push(dir.join(updater_name(product)));
    }
    if let Some(exe) = current_exe {
        for contents in exe.ancestors().filter(|a| a.file_name().is_some_and(|n| n == "Contents")) {
            candidates.push(contents.join("MacOS").join(updater_name(product)));
        }
    }
    if let Some(base) = local_app_data {
        candidates.push(base.join(product.windows_data).join("bin").join(updater_name(product))); // Windows 的穩定副本
    }
    if let Some(home) = home {
        candidates.push(home.join(product.linux_data).join("bin").join(updater_name(product)));
        candidates.push(home.join(".local/bin").join(updater_name(product)));
    }
    if let Some(dir) = system_libexec {
        candidates.push(dir.join(updater_name(product)));
    }
    candidates.into_iter().find(|p| usable(p)).ok_or_else(|| format!("找不到 {}；請重新安裝{}", product.program("update"), product.name))
}

fn valid_key(key: &str) -> bool {
    let mut chars = key.chars();
    key.len() <= 40
        && chars.next().is_some_and(|c| c.is_ascii_lowercase())
        && chars.all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-')
}

// 值不能以 - 開頭：0c-update 會把它當成旗標（例如 -apply），而不是設定的值。
// 含標點的值只放行明列的幾個：選字鍵 asdfghjkl;（#112，值就是那一排鍵）。
const PUNCTUATED_VALUES: &[&str] = &["asdfghjkl;"];

fn valid_value(value: &str) -> bool {
    PUNCTUATED_VALUES.contains(&value)
        || value.len() <= 40
            && value.chars().next().is_some_and(|c| c.is_ascii_lowercase() || c.is_ascii_digit())
            && value.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-')
}

/// 前端送來的設定修改：數量與字元都限制住，不讓任意字串變成 0c-update 的參數。
/// 這只是第一道檢查；鍵是否存在、值是否合法由 0c-update 判斷。
pub fn validate_pairs(pairs: &[(String, String)]) -> Result<(), String> {
    if pairs.is_empty() || pairs.len() > 16 {
        return Err("設定修改的數量不正確".to_string());
    }
    for (key, value) in pairs {
        if !valid_key(key) || !valid_value(value) {
            return Err(format!("設定 {key:?} 的格式不正確"));
        }
    }
    Ok(())
}

/// Only the displayed release and checksum can be passed to fixed update actions.
pub fn update_action_args(action: &str, version: &str, checksum: &str) -> Result<Vec<String>, String> {
    let command = match action {
        "download" => "download-now",
        "install" => "finish",
        _ => return Err("未知的更新動作".to_string()),
    };
    let version_ok = version.len() <= 80
        && version.chars().next().is_some_and(|c| c.is_ascii_digit())
        && version.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '.');
    if !version_ok || checksum.len() != 64 || !checksum.chars().all(|c| c.is_ascii_digit() || ('a'..='f').contains(&c)) {
        return Err("更新目標格式不正確，請重新檢查更新".to_string());
    }
    Ok([command, "-json", "-target", version, "-target-sha256", checksum].iter().map(|s| s.to_string()).collect())
}

/// 前端可以送的詞彙指令（core/engine 的 VocabRequest.op）。
pub const VOCAB_OPS: &[&str] = &[
    "status", "list", "add", "remove", "readings", "undo", "batches", "rank", "annotate", "learned", "keep", "forget",
    "unlearn", "forgotten", "relearn", "learned-undo", "phrases", "phrase-add", "phrase-remove", "phrase-move",
];

/// 一個詞彙指令最多這麼大（500 個詞或片語的上限遠低於此）。
const VOCAB_REQUEST_MAX: usize = 1 << 20;

/// 檢查前端送來的詞彙指令並序列化成 0c-update vocab request 的標準輸入。
/// 只接受已知的指令；來源（source）一律拿掉，由 Go 端當成「手動」：畫面不能冒充 AI 助手或組字中加入。
pub fn vocab_request_body(request: &Value) -> Result<Vec<u8>, String> {
    let mut object = request.as_object().cloned().ok_or("詞彙指令格式不正確")?;
    let op = object.get("op").and_then(Value::as_str).unwrap_or("");
    if !VOCAB_OPS.contains(&op) {
        return Err(format!("未知的詞彙指令 {op:?}"));
    }
    object.remove("source");
    let body = serde_json::to_vec(&Value::Object(object)).map_err(|e| e.to_string())?;
    if body.len() > VOCAB_REQUEST_MAX {
        return Err("一次送出的內容太多，請分批加入".to_string());
    }
    Ok(body)
}

/// 輸入習慣僅允許固定動作，名稱作為一個獨立參數交給 Go 驗證與儲存。
/// 不用 shell，也不把使用者名稱拆成旗標；選取／複製一律一次套用整份風格。
pub fn profile_args(action: &str, id: &str, name: Option<&str>) -> Result<Vec<String>, String> {
    if !matches!(action, "select" | "copy" | "rename" | "delete") {
        return Err("未知的輸入習慣動作".to_string());
    }
    if !id.chars().next().is_some_and(|c| c.is_ascii_alphanumeric()) || id.len() > 128 || !id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_') {
        return Err("輸入習慣識別碼不正確".to_string());
    }
    let mut out = vec!["profile".to_string(), action.to_string(), id.to_string()];
    if matches!(action, "copy" | "rename") {
        let name = name.ok_or("請輸入自訂習慣名稱")?.trim();
        if name.is_empty() || name.chars().count() > 80 || name.chars().any(char::is_control) {
            return Err("自訂習慣名稱請使用 1～80 個字，不含控制字元".to_string());
        }
        out.extend(["--name".to_string(), name.to_string()]);
    } else if name.is_some() {
        return Err("這個動作不接受名稱".to_string());
    }
    if matches!(action, "select" | "copy") {
        out.push("-apply".to_string());
    }
    out.push("-json".to_string());
    Ok(out)
}

/// 「讓 AI 幫你加詞」的固定動作對應到 0c-update api 的參數。埠號只在 enable 時有意義。
pub fn api_args(action: &str, port: Option<u16>) -> Result<Vec<String>, String> {
    let mut out: Vec<String> = match action {
        "status" => vec!["api", "status"],
        "enable" => vec!["api", "enable"],
        "disable" => vec!["api", "disable"],
        "regen" => vec!["api", "token", "-regen"],
        "test" => vec!["api", "test"],
        _ => return Err("未知的 AI 助手動作".to_string()),
    }
    .into_iter()
    .map(String::from)
    .collect();
    out.push("-json".to_string());
    if let Some(port) = port {
        if action != "enable" || port < 1024 {
            return Err("埠號要在 1024～65535 之間".to_string());
        }
        out.push("-port".to_string());
        out.push(port.to_string());
    }
    Ok(out)
}

/// 「模型」頁（#180）的固定動作對應到 0c-update models 的參數與逾時（秒）。download 在背景開始下載、立刻回傳，
/// 進度由 status 的 operation 輪詢；網路與檔案動作都在 Go 端。
pub fn models_args(action: &str) -> Result<(Vec<String>, u64), String> {
    let timeout = match action {
        "status" => 20,
        "download" | "cancel" | "remove" => 60,
        _ => return Err("未知的模型動作".to_string()),
    };
    Ok((vec!["models".to_string(), action.to_string(), "-json".to_string()], timeout))
}

/// 「清除學習紀錄」（#301）：只有 reset。0c-update personal reset -json 在引擎執行中時請它清空並存檔，
/// 遇到不支援的舊引擎會先等它交接（最多 40 秒），所以逾時放寬到 120 秒。
pub fn personal_args(action: &str) -> Result<(Vec<String>, u64), String> {
    match action {
        "reset" => Ok((vec!["personal".to_string(), "reset".to_string(), "-json".to_string()], 120)),
        _ => Err("未知的學習紀錄動作".to_string()),
    }
}

/// 總覽的「輸入法」（#433、#463）：不帶 action 時查詢，否則加入或移除其中一種。macOS 加入時可能等使用者回答系統的詢問，逾時放寬到 120 秒。
pub fn input_methods_args(action: Option<&str>, kind: Option<&str>) -> Result<(Vec<String>, u64), String> {
    let mut out = vec!["input-methods".to_string()];
    match (action, kind) {
        (None, None) => Ok((out, 20)),
        (Some(action @ ("add" | "remove")), Some(kind @ ("cangjie" | "quick" | "array" | "dayi" | "lingmi" | "table"))) => {
            out.extend([action.to_string(), kind.to_string()]);
            Ok((out, 120))
        }
        _ => Err("未知的輸入法".to_string()),
    }
}

/// 靈米與自訂碼表（#463，docs/zigen-tables.md）。
fn table_kind(kind: &str) -> Result<String, String> {
    match kind {
        "lingmi" | "table" => Ok(kind.to_string()),
        _ => Err("未知的碼表".to_string()),
    }
}

/// 查詢匯入的碼表，或刪除其中一份。刪除會先移出系統的輸入法清單、再請引擎交接（最多 40 秒），逾時放寬。
pub fn tables_args(delete: Option<&str>) -> Result<(Vec<String>, u64), String> {
    let mut out = vec!["tables".to_string()];
    match delete {
        None => Ok((out, 20)),
        Some(kind) => {
            let name = if kind == "dayi" { kind.to_string() } else { table_kind(kind)? };
            out.extend(["delete".to_string(), name]);
            Ok((out, 120))
        }
    }
}

/// 匯入碼表。source 是 file（value 為系統檔案對話框選的路徑）、url（value 為使用者貼的網址）或 installed（只有靈米，不帶 value）。
/// 逾時要蓋過 0c-update 自己的上限：下載 2 分鐘、交接 40 秒，macOS 加入時再等兩次詢問。
pub fn table_import_args(kind: &str, source: &str, value: Option<&str>) -> Result<(Vec<String>, u64), String> {
    // 大易只接受固定來源。兩份檔案各最多兩分鐘，另留時間給交接與 macOS 的兩次詢問。
    if (kind, source, value) == ("dayi", "download", None) {
        return Ok((vec!["tables".to_string(), "download".to_string(), "dayi".to_string()], 420));
    }
    let mut out = vec!["tables".to_string(), "import".to_string(), table_kind(kind)?];
    match (source, value) {
        ("installed", None) if kind == "lingmi" => out.push("--installed".to_string()),
        ("file", Some(path)) => out.extend(["--file".to_string(), table_file(kind, path)?]),
        ("url", Some(url)) => out.extend(["--url".to_string(), table_url(url)?]),
        _ => return Err("未知的匯入方式".to_string()),
    }
    Ok((out, if source == "url" { 300 } else { 180 }))
}

/// 碼表檔可以用的副檔名：靈米另外收行易的 .tab。檔案對話框也用這一份。
pub fn table_extensions(kind: &str) -> Result<&'static [&'static str], String> {
    Ok(if table_kind(kind)? == "lingmi" { &["cin", "tab"] } else { &["cin"] })
}

fn table_file(kind: &str, path: &str) -> Result<String, String> {
    let allowed = table_extensions(kind)?;
    let ext = Path::new(path).extension().and_then(|e| e.to_str()).unwrap_or("").to_ascii_lowercase();
    if path.len() > 4096 || path.chars().any(char::is_control) || !Path::new(path).is_absolute() {
        return Err("檔案的路徑不正確".to_string());
    }
    if !allowed.contains(&ext.as_str()) {
        return Err(format!("請選 {} 檔。", allowed.iter().map(|e| format!(".{e}")).collect::<Vec<_>>().join(" 或 ")));
    }
    Ok(path.to_string())
}

fn table_url(url: &str) -> Result<String, String> {
    let url = url.trim();
    let Some(rest) = url.get(..8).filter(|p| p.eq_ignore_ascii_case("https://")).map(|_| &url[8..]) else {
        return Err("網址要以 https:// 開頭。".to_string());
    };
    if url.len() > 2048 || rest.is_empty() || rest.starts_with('/') || url.chars().any(|c| c.is_control() || c.is_whitespace()) {
        return Err("網址格式不正確。".to_string());
    }
    Ok(url.to_string())
}

/// 更新頁的「更新方式」下拉選單（#340）：只接受 0c-update mode 的三個值 auto（自動更新）／ask（下載後詢問）／manual（手動更新）。
pub fn update_mode_args(mode: &str) -> Result<Vec<String>, String> {
    match mode {
        "auto" | "ask" | "manual" => Ok(vec!["mode".to_string(), mode.to_string(), "-json".to_string()]),
        _ => Err("未知的更新方式".to_string()),
    }
}

/// 更新頁的「新版內容」（#410）：0c-update notes -json。0c-update 在快取沒有要列的版本時連線取一次官網清單
/// （自己有 8 秒的上限），所以逾時比只讀本機狀態的指令寬一點。沒有參數。
pub fn update_notes_args() -> (Vec<String>, u64) {
    (vec!["notes".to_string(), "-json".to_string()], 30)
}

/// 設定視窗本身不離開本機頁面（local_origin），外部網址交給系統瀏覽器；只放行三種：Hugging Face 的模型頁
/// （0c-update models status 的 url）、官網的說明文件（#362，0c-update settings 每一項的 help_url，
/// `https://0c.biggo.com/guide/settings/#<設定鍵名>`），以及官網的完整更新紀錄（#410，更新頁的連結，
/// 就是 `https://0c.biggo.com/updates/` 這一個網址，不帶路徑、參數或錨點）。字元限制在網址路徑用得到的範圍，
/// 不會被當成參數或指令；說明文件可以帶一個錨點，只能是小寫英數與 `-`（設定的鍵名）。
pub fn browser_url(url: &str) -> Result<&str, String> {
    const HUGGING_FACE: &str = "https://huggingface.co/";
    const GUIDE: &str = "https://0c.biggo.com/guide/";
    const UPDATES: &str = "https://0c.biggo.com/updates/";
    if url == UPDATES {
        return Ok(url);
    }
    let path_ok = |path: &str| {
        !path.contains("..") && !path.starts_with('/') && !path.contains("//") && path.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '/' | '.' | '_' | '-'))
    };
    let ok = url.len() <= 300
        && if let Some(rest) = url.strip_prefix(HUGGING_FACE) {
            !rest.is_empty() && !rest.contains("..") && !rest.starts_with('/') && rest.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '/' | '.' | '_' | '-'))
        } else if let Some(rest) = url.strip_prefix(GUIDE) {
            match rest.split_once('#') {
                Some((path, anchor)) => path_ok(path) && !anchor.is_empty() && anchor.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-'),
                None => path_ok(rest),
            }
        } else {
            return Err(format!("只能開啟 Hugging Face、{}說明文件或更新紀錄的網址", product::get().name));
        };
    if ok {
        Ok(url)
    } else {
        Err("網址格式不正確".to_string())
    }
}

/// 只支援 stdio 的 AI 工具要填的 0c-mcp 路徑：不隨版本改變的位置（範例 5）。
/// Linux 由安裝器放在 ~/.local/bin（沒有官網安裝、只有系統套件時是系統的 bin，#181）；Windows 放在穩定副本的
/// %LOCALAPPDATA%\Zuin\bin；macOS 在輸入法 App 內（App 原地更新，路徑不變），設定程式是巢狀 App，取最外層的 Contents。
pub fn planned_mcp_path(
    os: &str,
    current_exe: Option<&Path>,
    home: Option<&Path>,
    local_app_data: Option<&Path>,
    system_bin: Option<&Path>,
) -> Option<PathBuf> {
    match os {
        "windows" => local_app_data.map(|base| base.join(product::get().windows_data).join("bin").join("0c-mcp.exe")),
        "macos" => current_exe
            .and_then(|exe| exe.ancestors().filter(|a| a.file_name().is_some_and(|n| n == "Contents")).last())
            .map(|contents| contents.join("MacOS").join("0c-mcp"))
            .or_else(|| home.map(|h| h.join("Library/Input Methods").join(product::get().mac_app).join("Contents/MacOS/0c-mcp"))),
        _ => {
            let personal = home.map(|h| h.join(".local/bin/0c-mcp"));
            let system = system_bin.map(|b| b.join("0c-mcp")).filter(|s| s.is_file());
            match personal {
                Some(p) if p.is_file() => Some(p),
                p => system.or(p),
            }
        }
    }
}

fn tail(bytes: &[u8], max: usize) -> String {
    let text = String::from_utf8_lossy(bytes);
    let text = text.trim();
    let start = text.char_indices().rev().nth(max).map(|(i, _)| i).unwrap_or(0);
    text[start..].to_string()
}

/// 訊息裡的程式名：0c-update、0c-zigen-update。
fn program_name(updater: &Path) -> String {
    updater.file_stem().unwrap_or_default().to_string_lossy().into_owned()
}

/// 0c-update 的契約輸出是一份 JSON 物件（成功或 ok:false 的錯誤文件）；不論結束碼都原樣交給前端。
/// 不是 JSON 時才算失敗，並附上 stderr 的尾端說明原因。
pub fn parse_output(updater: &Path, stdout: &[u8], stderr: &[u8], code: Option<i32>) -> Result<Value, String> {
    match serde_json::from_slice::<Value>(stdout) {
        Ok(value) if value.is_object() => Ok(value),
        _ => Err(format!(
            "{} 沒有回傳可解析的結果（結束碼 {}）：{}",
            program_name(updater),
            code.map(|c| c.to_string()).unwrap_or_else(|| "無".to_string()),
            tail(stderr, 300)
        )),
    }
}

/// 執行 0c-update 並等它結束；超過 timeout 就強制結束它。stdout 與 stderr 各用一條執行緒讀，避免管線塞滿卡死。
pub fn run_blocking(updater: &Path, args: &[String], timeout: Duration) -> Result<Value, String> {
    run(updater, args, None, timeout, None)
}

/// 同 run_blocking，另外把 input 寫進標準輸入（vocab request 的 JSON 指令），寫完就關閉。
pub fn run_with_input(updater: &Path, args: &[String], input: Option<Vec<u8>>, timeout: Duration) -> Result<Value, String> {
    run(updater, args, input, timeout, None)
}

/// 同 run_blocking；cancel 變成真時強制結束它，結果是 CANCELLED。
pub fn run_cancellable(updater: &Path, args: &[String], timeout: Duration, cancel: &AtomicBool) -> Result<Value, String> {
    run(updater, args, None, timeout, Some(cancel))
}

/// 使用者取消時的錯誤；畫面用它分辨取消與失敗。
pub const CANCELLED: &str = "cancelled";

fn run(updater: &Path, args: &[String], input: Option<Vec<u8>>, timeout: Duration, cancel: Option<&AtomicBool>) -> Result<Value, String> {
    let mut command = Command::new(updater);
    let stdin = if input.is_some() { Stdio::piped() } else { Stdio::null() };
    command.args(args).stdin(stdin).stdout(Stdio::piped()).stderr(Stdio::piped());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        command.creation_flags(0x0800_0000); // CREATE_NO_WINDOW：不閃出主控台視窗
    }
    let mut child = command.spawn().map_err(|e| format!("無法啟動 {}：{e}", program_name(updater)))?;
    let writer = match (input, child.stdin.take()) {
        (Some(bytes), Some(mut pipe)) => Some(thread::spawn(move || {
            use std::io::Write;
            let _ = pipe.write_all(&bytes); // 對方提早結束時寫入失敗：結果看它的輸出
        })),
        _ => None,
    };
    let mut out = child.stdout.take().ok_or_else(|| format!("無法讀取 {} 的輸出", program_name(updater)))?;
    let mut err = child.stderr.take().ok_or_else(|| format!("無法讀取 {} 的錯誤輸出", program_name(updater)))?;
    let read_out = thread::spawn(move || {
        let mut buf = Vec::new();
        let _ = out.read_to_end(&mut buf);
        buf
    });
    let read_err = thread::spawn(move || {
        let mut buf = Vec::new();
        let _ = err.read_to_end(&mut buf);
        buf
    });
    let deadline = Instant::now() + timeout;
    let cancelled = || cancel.is_some_and(|c| c.load(Ordering::SeqCst));
    let status = loop {
        match child.try_wait() {
            Ok(Some(status)) => break Some(status),
            Ok(None) if cancelled() || Instant::now() >= deadline => {
                let _ = child.kill();
                let _ = child.wait();
                break None;
            }
            Ok(None) => thread::sleep(Duration::from_millis(20)),
            Err(e) => return Err(format!("等待 {} 失敗：{e}", program_name(updater))),
        }
    };
    let stdout = read_out.join().unwrap_or_default();
    let stderr = read_err.join().unwrap_or_default();
    if let Some(writer) = writer {
        let _ = writer.join();
    }
    match status {
        None if cancelled() => Err(CANCELLED.to_string()),
        None => Err(format!("{} 執行逾時（超過 {} 秒）", program_name(updater), timeout.as_secs())),
        Some(status) => parse_output(updater, &stdout, &stderr, status.code()),
    }
}

/// 把輸出裡的家目錄路徑換成 ~，匯出的摘要才不帶使用者名稱。
///
/// Windows 的家目錄含反斜線，輸出是 JSON 時每個反斜線會變成兩個，所以連同跳脫後與正斜線的寫法一起換；
/// 只換原樣的寫法會把使用者名稱留在摘要裡。
pub fn scrub_home(text: &str, home: &str) -> String {
    if home.len() < 2 {
        return text.to_string();
    }
    let mut out = text.replace(&home.replace('\\', "\\\\"), "~");
    if home.contains('\\') {
        out = out.replace(&home.replace('\\', "/"), "~");
    }
    out.replace(home, "~")
}

/// 西曆日期與時間（UTC）。Howard Hinnant 的 civil_from_days，免得為了一個時間戳多一個相依套件。
pub fn civil(secs: u64) -> (i64, u32, u32, u32, u32, u32) {
    let days = (secs / 86_400) as i64;
    let rem = (secs % 86_400) as u32;
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097);
    let yoe = (doe - doe / 1_460 + doe / 36_524 - doe / 146_096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let day = (doy - (153 * mp + 2) / 5 + 1) as u32;
    let month = if mp < 10 { mp + 3 } else { mp - 9 } as u32;
    let year = yoe + era * 400 + i64::from(month <= 2);
    (year, month, day, rem / 3600, rem % 3600 / 60, rem % 60)
}

pub fn file_stamp(secs: u64) -> String {
    let (y, mo, d, h, mi, s) = civil(secs);
    format!("{y:04}{mo:02}{d:02}-{h:02}{mi:02}{s:02}")
}

pub fn iso_time(secs: u64) -> String {
    let (y, mo, d, h, mi, s) = civil(secs);
    format!("{y:04}-{mo:02}-{d:02}T{h:02}:{mi:02}:{s:02}Z")
}

/// 匯出的狀態摘要：版本、平台、引擎與設定的狀態、更新狀態。不含輸入內容、個人詞庫或使用者名稱。
pub fn build_summary(status: &Value, settings: &Value, app_version: &str, secs: u64, home: &str) -> String {
    let doc = serde_json::json!({
        "generated_utc": iso_time(secs),
        "settings_program": app_version,
        "platform": format!("{}/{}", std::env::consts::OS, std::env::consts::ARCH),
        "status": status,
        "settings": settings,
    });
    scrub_home(&serde_json::to_string_pretty(&doc).unwrap_or_default(), home)
}

/// 「我的詞彙」匯出（#255）的文字檔上限：一萬個詞、各 4 個讀音加 200 則千字片語也遠小於這個大小。
pub const VOCAB_EXPORT_MAX: usize = 16 << 20;

/// 匯出檔放的位置：下載資料夾，沒有就家目錄（與狀態摘要相同）。Linux 的下載資料夾可能是中文名稱（~/下載），
/// 依 user-dirs.dirs 的 XDG_DOWNLOAD_DIR；那個資料夾不存在時才用 ~/Downloads。
pub fn download_dir(home: &Path, user_dirs: Option<&str>) -> PathBuf {
    let xdg = user_dirs.and_then(|text| xdg_download_dir(text, home)).filter(|dir| dir.is_dir() && dir != home);
    if let Some(dir) = xdg {
        return dir;
    }
    let downloads = home.join("Downloads");
    if downloads.is_dir() { downloads } else { home.to_path_buf() }
}

/// 解析 user-dirs.dirs 的 XDG_DOWNLOAD_DIR="$HOME/下載"（只接受 $HOME 開頭或絕對路徑，與 xdg-user-dirs 相同）。
pub fn xdg_download_dir(text: &str, home: &Path) -> Option<PathBuf> {
    let value = text.lines().map(str::trim).filter(|line| !line.starts_with('#')).find_map(|line| line.strip_prefix("XDG_DOWNLOAD_DIR="))?;
    let value = value.trim().strip_prefix('"')?.strip_suffix('"')?;
    if let Some(rest) = value.strip_prefix("$HOME") {
        let rest = rest.trim_start_matches('/');
        return Some(if rest.is_empty() { home.to_path_buf() } else { home.join(rest) });
    }
    value.starts_with('/').then(|| PathBuf::from(value))
}

/// 寫一個新檔案：不覆寫既有的檔案，只有自己能讀寫（Unix 0600；Windows 的使用者資料夾本來就只有自己能讀）。
pub fn write_private(path: &Path, bytes: &[u8]) -> std::io::Result<()> {
    use std::io::Write;
    let mut options = std::fs::OpenOptions::new();
    options.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    options.open(path)?.write_all(bytes)
}

/// 在 dir 寫 stem.ext；已經有同名的檔案（同一秒匯出兩次）就改名 stem-2.ext、stem-3.ext…，回傳寫好的路徑。
pub fn write_new_file(dir: &Path, stem: &str, ext: &str, bytes: &[u8]) -> std::io::Result<PathBuf> {
    for n in 1..=100 {
        let name = if n == 1 { format!("{stem}.{ext}") } else { format!("{stem}-{n}.{ext}") };
        let path = dir.join(name);
        match write_private(&path, bytes) {
            Ok(()) => return Ok(path),
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => continue,
            Err(e) => return Err(e),
        }
    }
    Err(std::io::Error::new(std::io::ErrorKind::AlreadyExists, "同名的檔案太多"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;
    use std::fs;
    #[cfg(unix)]
    use std::os::unix::fs::PermissionsExt;

    fn temp(name: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("zc-settings-test-{}-{}", std::process::id(), name));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    fn script(dir: &Path, name: &str, body: &str) -> PathBuf {
        let path = dir.join(name);
        fs::write(&path, format!("#!/bin/sh\n{body}\n")).unwrap();
        #[cfg(unix)]
        fs::set_permissions(&path, fs::Permissions::from_mode(0o755)).unwrap();
        path
    }

    /// 測試平行執行時，別的執行緒 fork 的瞬間會短暫握著剛寫好的腳本的寫入端，exec 會得到 ETXTBSY；
    /// 這是測試自己造成的競態，重試即可。
    #[cfg(unix)]
    fn retry(updater: &Path, args: &[String], timeout: Duration) -> Result<Value, String> {
        for _ in 0..40 {
            match run_blocking(updater, args, timeout) {
                Err(e) if e.contains("Text file busy") => std::thread::sleep(Duration::from_millis(25)),
                other => return other,
            }
        }
        run_blocking(updater, args, timeout)
    }

    fn strings(items: &[&str]) -> Vec<String> {
        items.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn navigate_notification_matches_the_go_side() {
        // 與 internal/settingsapp 的 TestNavigateNotificationNamesAreScopedToTheUser 是同一個字串。
        assert_eq!(navigate_notification(501, "vocab"), format!("user.uid.501.{}.page.vocab", product::get().settings_id));
        let tokens = [(3, "overview"), (4, "vocab")];
        assert_eq!(page_for_token(&tokens, 4i32.to_be_bytes()), Some("vocab"));
        assert_eq!(page_for_token(&tokens, 3i32.to_be_bytes()), Some("overview"));
        assert_eq!(page_for_token(&tokens, 9i32.to_be_bytes()), None);
        assert_eq!(page_for_token(&tokens, 4i32.to_le_bytes()), None);
    }

    #[test]
    fn page_comes_from_the_whitelist_only() {
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "update"])), "update");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "vocab"])), "vocab");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "models"])), "models");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "input"])), "input");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "mode"])), "mode");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "candidates"])), "candidates");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "keyboard"])), "keyboard");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "account"])), "overview");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page", "../etc"])), "overview");
        assert_eq!(page_from_args(&strings(&["0c-settings", "--page"])), "overview");
        assert_eq!(page_from_args(&strings(&["0c-settings"])), "overview");
    }

    #[test]
    fn updater_prefers_the_one_that_launched_us() {
        let dir = temp("find");
        let launcher = script(&dir, "launcher-update", "exit 0");
        let sibling_dir = dir.join("app");
        fs::create_dir_all(&sibling_dir).unwrap();
        let sibling = script(&sibling_dir, &updater_name(product::get()), "exit 0");
        let exe = sibling_dir.join("0c-settings");
        let home = dir.join("home");
        let stable = home.join(product::get().linux_data).join("bin");
        fs::create_dir_all(&stable).unwrap();
        let stable_updater = script(&stable, &updater_name(product::get()), "exit 0");

        let found = |env: Option<&str>, exe: Option<&Path>, home: Option<&Path>| find_updater(product::get(), env, exe, home, None, None);
        assert_eq!(found(launcher.to_str(), Some(&exe), Some(&home)).unwrap(), launcher);
        assert_eq!(found(None, Some(&exe), Some(&home)).unwrap(), sibling);
        assert_eq!(found(Some(""), Some(&exe), Some(&home)).unwrap(), sibling);
        assert_eq!(found(Some("relative/path"), None, Some(&home)).unwrap(), stable_updater);
        assert_eq!(found(Some("/does/not/exist"), None, Some(&home)).unwrap(), stable_updater);
        assert!(found(None, None, Some(&dir.join("empty"))).is_err());
    }

    #[test]
    fn linux_system_package_comes_after_the_personal_install() {
        let dir = temp("system");
        let libexec = dir.join("usr/libexec/0c");
        fs::create_dir_all(&libexec).unwrap();
        let system = script(&libexec, &updater_name(product::get()), "exit 0");
        let exe = dir.join("usr/bin/0c-settings"); // 旁邊沒有 0c-update
        let home = dir.join("home");
        assert_eq!(find_updater(product::get(), None, Some(&exe), Some(&home), None, Some(&libexec)).unwrap(), system);
        let bin = home.join(".local/bin");
        fs::create_dir_all(&bin).unwrap();
        let personal = script(&bin, &updater_name(product::get()), "exit 0");
        assert_eq!(find_updater(product::get(), None, Some(&exe), Some(&home), None, Some(&libexec)).unwrap(), personal);
        // 0c-mcp：官網安裝有就用它，沒有時是系統的；兩邊都沒有時照舊顯示官網安裝的位置（畫面註明沒有附）。
        let sys_bin = dir.join("usr/bin");
        fs::create_dir_all(&sys_bin).unwrap();
        assert_eq!(planned_mcp_path("linux", None, Some(&home), None, Some(&sys_bin)).unwrap(), bin.join("0c-mcp"));
        let sys_mcp = script(&sys_bin, "0c-mcp", "exit 0");
        assert_eq!(planned_mcp_path("linux", None, Some(&home), None, Some(&sys_bin)).unwrap(), sys_mcp);
        script(&bin, "0c-mcp", "exit 0");
        assert_eq!(planned_mcp_path("linux", None, Some(&home), None, Some(&sys_bin)).unwrap(), bin.join("0c-mcp"));
    }

    #[test]
    fn windows_falls_back_to_the_stable_copy_in_local_app_data() {
        let dir = temp("winstable");
        let stable_dir = dir.join("Local").join(product::get().windows_data).join("bin");
        fs::create_dir_all(&stable_dir).unwrap();
        let stable = script(&stable_dir, &updater_name(product::get()), "exit 0");
        let lonely = dir.join("versions/x/0c-settings.exe"); // 旁邊沒有 0c-update
        assert_eq!(find_updater(product::get(), None, Some(&lonely), None, Some(&dir.join("Local")), None).unwrap(), stable);
        assert!(find_updater(product::get(), None, Some(&lonely), None, Some(&dir.join("elsewhere")), None).is_err());
    }

    #[test]
    fn nested_mac_app_finds_the_updater_of_the_outer_app() {
        let dir = temp("nested");
        let outer = dir.join("0c.app/Contents");
        let outer_macos = outer.join("MacOS");
        fs::create_dir_all(&outer_macos).unwrap();
        let updater = script(&outer_macos, &updater_name(product::get()), "exit 0");
        let inner_macos = outer.join("Helpers/0c-settings.app/Contents/MacOS");
        fs::create_dir_all(&inner_macos).unwrap();
        let exe = inner_macos.join("0c-settings");
        assert_eq!(find_updater(product::get(), None, Some(&exe), None, None, None).unwrap(), updater);
        // 內層 App 自己的 MacOS 資料夾若有同名檔案，優先用它旁邊的（與 Linux 同一個規則）。
        let own = script(&inner_macos, &updater_name(product::get()), "exit 0");
        assert_eq!(find_updater(product::get(), None, Some(&exe), None, None, None).unwrap(), own);
        // 不在 Contents 底下的路徑不會被往上猜。
        let elsewhere = dir.join("tools/0c-settings");
        assert!(find_updater(product::get(), None, Some(&elsewhere), Some(&dir.join("empty")), None, None).is_err());
    }

    #[test]
    fn only_plain_keys_and_values_reach_the_updater() {
        let ok = |k: &str, v: &str| (k.to_string(), v.to_string());
        assert!(validate_pairs(&[ok("selection", "statistical"), ok("fuzzy-z-zh", "select"), ok("document-context", "off")]).is_ok());
        // 選字鍵（#112、#452）的值；asdfghjkl; 是明列放行的含標點值。
        for keys in [
            "1234567890",
            "1234qweras",
            "asdfghjkl;",
            "qwerasdfzx",
            "asdfzxcvbn",
        ] {
            assert!(validate_pairs(&[ok("selection-keys", keys)]).is_ok(), "{keys}");
        }
        assert!(validate_pairs(&[ok("selection-keys", "asdfghjk;l")]).is_err());
        // 旗標（以 - 開頭的鍵或值）、空值、大寫、空白、標點與非英數字元都擋掉。
        for bad in [ok("-apply", "on"), ok("Selection", "neural"), ok("selection", ""), ok("selection", "a b"), ok("selection", "x;y"),
                    ok("", "on"), ok("1abc", "on"), ok("selection", "--json"), ok("selection", "-apply"), ok("a/b", "on"),
                    ok("selection", "神經"), ok("selection", &"x".repeat(41))] {
            assert!(validate_pairs(&[bad.clone()]).is_err(), "應拒絕 {bad:?}");
        }
        assert!(validate_pairs(&[]).is_err());
        assert!(validate_pairs(&vec![ok("selection", "neural"); 17]).is_err());
    }

    #[test]
    fn contract_documents_pass_through_whatever_the_exit_code() {
        let error_doc = br#"{"schema":1,"ok":false,"error":{"code":"unknown_key","message":"x"}}"#;
        let value = parse_output(Path::new("/x/0c-update"), error_doc, b"", Some(1)).unwrap();
        assert_eq!(value["error"]["code"], "unknown_key");
        assert_eq!(parse_output(Path::new("/x/0c-update"), br#"{"ok":true}"#, b"", Some(0)).unwrap()["ok"], true);
        let failed = parse_output(Path::new("/x/0c-update"), b"not json", "error while loading shared libraries".as_bytes(), Some(127)).unwrap_err();
        assert!(failed.contains("127") && failed.contains("shared libraries"), "{failed}");
        assert!(parse_output(Path::new("/x/0c-update"), b"[1,2]", b"", Some(0)).is_err(), "契約輸出一定是物件");
        assert!(parse_output(Path::new("/x/0c-update"), b"", b"", None).unwrap_err().contains("無"));
    }

    #[cfg(unix)]
    #[test]
    fn runs_the_updater_with_exact_arguments_and_parses_its_json() {
        let dir = temp("run");
        let updater = script(&dir, "0c-update", r#"printf '{"ok":true,"args":"%s|%s|%s"}\n' "$1" "$2" "$3""#);
        let value = retry(&updater, &strings(&["set", "-json", "-apply"]), Duration::from_secs(5)).unwrap();
        assert_eq!(value["args"], "set|-json|-apply");
        // 結束碼 1 但輸出契約錯誤文件：照樣交給前端。
        let failing = script(&dir, "fails", r#"echo '{"schema":1,"ok":false,"error":{"code":"busy"}}'; exit 1"#);
        assert_eq!(retry(&failing, &[], Duration::from_secs(5)).unwrap()["error"]["code"], "busy");
    }

    #[cfg(unix)]
    #[test]
    fn a_hung_updater_is_killed_at_the_timeout() {
        let dir = temp("timeout");
        let hung = script(&dir, "0c-update", "exec sleep 30");
        let start = Instant::now();
        let error = retry(&hung, &[], Duration::from_millis(300)).unwrap_err();
        assert!(error.contains("逾時"), "{error}");
        assert!(start.elapsed() < Duration::from_secs(5), "逾時後要立刻結束它，不能等到它自己結束");
    }

    /// 取消匯入：馬上結束子行程，而且分得出是取消、不是失敗。
    #[cfg(unix)]
    #[test]
    fn a_cancelled_run_kills_the_updater() {
        let dir = temp("cancel");
        let pid = dir.join("pid");
        let slow = script(&dir, "0c-update", &format!("echo $$ > '{}'; exec sleep 30", pid.display()));
        let cancel = std::sync::Arc::new(AtomicBool::new(false));
        let (flag, wait) = (cancel.clone(), pid.clone());
        let stopper = thread::spawn(move || {
            while fs::read_to_string(&wait).map_or(true, |t| t.trim().is_empty()) {
                thread::sleep(Duration::from_millis(10));
            }
            flag.store(true, Ordering::SeqCst);
        });
        let start = Instant::now();
        let error = loop {
            match run_cancellable(&slow, &[], Duration::from_secs(20), &cancel).unwrap_err() {
                e if e.contains("Text file busy") => thread::sleep(Duration::from_millis(25)),
                e => break e,
            }
        };
        stopper.join().unwrap();
        assert_eq!(error, CANCELLED);
        assert!(start.elapsed() < Duration::from_secs(10));
        let alive = Command::new("kill").args(["-0", fs::read_to_string(&pid).unwrap().trim()]).stderr(Stdio::null()).status().unwrap();
        assert!(!alive.success(), "取消後子行程還在執行");
    }

    #[cfg(unix)]
    #[test]
    fn large_output_does_not_deadlock_the_pipe() {
        let dir = temp("large");
        let big = script(&dir, "0c-update", r#"i=0; printf '{"pad":"'; while [ $i -lt 2000 ]; do printf 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx'; i=$((i+1)); done; printf '"}\n'"#);
        let value = retry(&big, &[], Duration::from_secs(10)).unwrap();
        assert_eq!(value["pad"].as_str().unwrap().len(), 2000 * 64);
    }

    #[test]
    fn missing_executable_is_reported_not_panicked() {
        let error = run_blocking(Path::new("/nonexistent/0c-update"), &[], Duration::from_secs(1)).unwrap_err();
        assert!(error.contains("無法啟動"), "{error}");
    }

    #[test]
    fn update_actions_bind_the_displayed_target_and_reject_flags() {
        let checksum = "a".repeat(64);
        let args = update_action_args("download", "0.1.0-dev.49", &checksum).unwrap();
        assert_eq!(args, vec!["download-now", "-json", "-target", "0.1.0-dev.49", "-target-sha256", &checksum]);
        assert_eq!(update_action_args("install", "0.1.0-dev.49", &checksum).unwrap()[0], "finish");
        for (action, version, hash) in [("shell", "0.1.0-dev.49", checksum.as_str()), ("download", "-feed", checksum.as_str()), ("install", "0.1.0-dev.49", "--json")] {
            assert!(update_action_args(action, version, hash).is_err());
        }
    }

    #[test]
    fn timestamps_are_correct_utc() {
        assert_eq!(file_stamp(0), "19700101-000000");
        assert_eq!(file_stamp(951_782_400), "20000229-000000"); // 閏日
        assert_eq!(file_stamp(1_700_000_000), "20231114-221320");
        assert_eq!(iso_time(1_791_248_523), "2026-10-06T01:02:03Z");
        assert_eq!(file_stamp(4_102_444_799), "20991231-235959");
    }

    #[test]
    fn vocab_export_goes_to_the_download_folder_without_overwriting() {
        let home = temp("vocab-export");
        assert_eq!(download_dir(&home, None), home, "沒有下載資料夾時放家目錄");
        fs::create_dir(home.join("Downloads")).unwrap();
        assert_eq!(download_dir(&home, None), home.join("Downloads"));
        // 中文桌面的下載資料夾是 ~/下載（user-dirs.dirs）。
        let dirs = "# 註解\nXDG_DESKTOP_DIR=\"$HOME/桌面\"\nXDG_DOWNLOAD_DIR=\"$HOME/下載\"\n";
        assert_eq!(xdg_download_dir(dirs, &home), Some(home.join("下載")));
        assert_eq!(download_dir(&home, Some(dirs)), home.join("Downloads"), "user-dirs 的資料夾不存在時用 ~/Downloads");
        fs::create_dir(home.join("下載")).unwrap();
        assert_eq!(download_dir(&home, Some(dirs)), home.join("下載"));
        assert_eq!(xdg_download_dir("XDG_DOWNLOAD_DIR=\"/data/dl\"", &home), Some(PathBuf::from("/data/dl")));
        assert_eq!(xdg_download_dir("XDG_DOWNLOAD_DIR=\"$HOME/\"", &home), Some(home.clone()));
        assert_eq!(xdg_download_dir("XDG_DOWNLOAD_DIR=relative", &home), None);
        assert_eq!(download_dir(&home, Some("XDG_DOWNLOAD_DIR=\"$HOME\"")), home.join("Downloads"), "XDG 指向家目錄時仍優先用 Downloads");

        let dir = home.join("下載");
        let first = write_new_file(&dir, "0c-vocab-20261104-010203", "txt", "陳怡君\tㄔㄣˊ ㄧˊ ㄐㄩㄣ\n".as_bytes()).unwrap();
        let second = write_new_file(&dir, "0c-vocab-20261104-010203", "txt", b"second").unwrap();
        assert_eq!(first, dir.join("0c-vocab-20261104-010203.txt"));
        assert_eq!(second, dir.join("0c-vocab-20261104-010203-2.txt"), "同一秒再匯出不覆寫，改名");
        assert_eq!(fs::read_to_string(&first).unwrap(), "陳怡君\tㄔㄣˊ ㄧˊ ㄐㄩㄣ\n");
        #[cfg(unix)]
        assert_eq!(fs::metadata(&first).unwrap().permissions().mode() & 0o777, 0o600, "只有自己能讀");
        let _ = fs::remove_dir_all(&home);
    }

    #[test]
    fn summary_keeps_state_and_drops_the_home_directory() {
        let status = json!({"installed": "0.1.0-dev.43", "runtime": {"state": "running"}});
        let settings = json!({"file": {"path": "/home/alice/.local/share/zuin/settings.json"}, "items": []});
        let text = build_summary(&status, &settings, "0.1.0-dev.43", 1_791_248_523, "/home/alice");
        assert!(!text.contains("alice"), "{text}");
        assert!(text.contains("~/.local/share/zuin/settings.json") && text.contains("0.1.0-dev.43") && text.contains("2026-10-06T01:02:03Z"));
        assert_eq!(scrub_home("/x", "/"), "/x", "家目錄太短時不替換");
        // Windows：JSON 文字裡的反斜線是跳脫過的，正斜線寫法也要換。
        let windows = json!({"file": {"path": r"C:\Users\alice\AppData\Local\Zuin\settings.json", "alt": "C:/Users/alice/x"}});
        let text = build_summary(&json!({}), &windows, "0.1.0-dev.43", 0, r"C:\Users\alice");
        assert!(!text.contains("alice"), "{text}");
        assert!(text.contains(r"~\\AppData\\Local\\Zuin\\settings.json") && text.contains("~/x"), "{text}");
    }

    #[test]
    fn profile_actions_are_fixed_and_names_stay_single_arguments() {
        assert_eq!(profile_args("select", "microsoft", None).unwrap(), vec!["profile", "select", "microsoft", "-apply", "-json"]);
        assert_eq!(profile_args("copy", "custom-123", Some("  我的習慣 $(x)  ")).unwrap(),
            vec!["profile", "copy", "custom-123", "--name", "我的習慣 $(x)", "-apply", "-json"]);
        assert_eq!(profile_args("rename", "custom-123", Some("新名稱")).unwrap(),
            vec!["profile", "rename", "custom-123", "--name", "新名稱", "-json"]);
        assert_eq!(profile_args("delete", "custom-123", None).unwrap(), vec!["profile", "delete", "custom-123", "-json"]);
        for (action, id, name) in [
            ("exec", "zc", None), ("select", "-apply", None), ("select", "a/b", None),
            ("select", "zc", Some("不接受")), ("copy", "zc", None), ("copy", "zc", Some(" ")),
            ("rename", "custom-123", Some("名稱\n下一行")),
        ] {
            assert!(profile_args(action, id, name).is_err());
        }
        assert!(profile_args("copy", "zc", Some(&"字".repeat(81))).is_err());
        assert_eq!(page_from_args(&["--page".into(), "styles".into()]), "styles");
    }

    #[test]
    fn vocab_requests_are_whitelisted_and_cannot_claim_another_source() {
        let body = vocab_request_body(&json!({"op": "add", "source": "assistant", "words": [{"word": "陳怡君", "readings": ["ㄔㄣˊ ㄧˊ ㄐㄩㄣ"]}]})).unwrap();
        let sent: Value = serde_json::from_slice(&body).unwrap();
        assert_eq!(sent["op"], "add");
        assert!(sent.get("source").is_none(), "來源由 Go 端決定（手動）");
        assert_eq!(sent["words"][0]["word"], "陳怡君");
        for bad in [json!({"op": "shell"}), json!({"op": ""}), json!({}), json!(["list"]), json!("list"), json!({"op": 3})] {
            assert!(vocab_request_body(&bad).is_err(), "應拒絕 {bad}");
        }
        let huge = json!({"op": "phrase-add", "texts": ["字".repeat(400_000)]});
        assert!(vocab_request_body(&huge).is_err());
        for op in VOCAB_OPS {
            assert!(vocab_request_body(&json!({"op": op})).is_ok());
        }
    }

    #[test]
    fn api_actions_map_to_fixed_arguments() {
        assert_eq!(api_args("status", None).unwrap(), strings(&["api", "status", "-json"]));
        assert_eq!(api_args("regen", None).unwrap(), strings(&["api", "token", "-regen", "-json"]));
        assert_eq!(api_args("enable", Some(47200)).unwrap(), strings(&["api", "enable", "-json", "-port", "47200"]));
        assert_eq!(api_args("test", None).unwrap(), strings(&["api", "test", "-json"]));
        assert!(api_args("token", None).is_err());
        assert!(api_args("enable", Some(80)).is_err());
        assert!(api_args("status", Some(47200)).is_err());
    }

    #[test]
    fn mcp_path_is_the_version_independent_location() {
        let home = Path::new("/home/alice");
        assert_eq!(planned_mcp_path("linux", None, Some(home), None, None).unwrap(), PathBuf::from("/home/alice/.local/bin/0c-mcp"));
        let local = Path::new("/c/Users/alice/AppData/Local");
        assert_eq!(planned_mcp_path("windows", None, None, Some(local), None).unwrap(), local.join(product::get().windows_data).join("bin").join("0c-mcp.exe"));
        let exe = Path::new("/Users/alice/Library/Input Methods/0c.app/Contents/Helpers/0c-settings.app/Contents/MacOS/0c-settings");
        assert_eq!(planned_mcp_path("macos", Some(exe), Some(home), None, None).unwrap(),
                   PathBuf::from("/Users/alice/Library/Input Methods/0c.app/Contents/MacOS/0c-mcp"));
        assert_eq!(planned_mcp_path("macos", Some(Path::new("/tmp/0c-settings")), Some(home), None, None).unwrap(),
                   home.join("Library/Input Methods").join(product::get().mac_app).join("Contents/MacOS/0c-mcp"));
    }

    #[cfg(unix)]
    #[test]
    fn requests_reach_the_updater_on_standard_input() {
        let dir = temp("stdin");
        let updater = script(&dir, "0c-update", r#"read -r line; printf '{"ok":true,"got":%s}\n' "$line""#);
        let mut value = Err(String::new());
        for _ in 0..40 {
            value = run_with_input(&updater, &strings(&["vocab", "request"]), Some(br#"{"op":"list"}"#.to_vec()), Duration::from_secs(5));
            if !matches!(&value, Err(e) if e.contains("Text file busy")) {
                break;
            }
            std::thread::sleep(Duration::from_millis(25));
        }
        assert_eq!(value.unwrap()["got"]["op"], "list");
    }

    #[test]
    fn update_mode_args_only_known_modes() {
        for mode in ["auto", "ask", "manual"] {
            assert_eq!(update_mode_args(mode).unwrap(), strings(&["mode", mode, "-json"]));
        }
        for bad in ["", "off", "on", "auto -json", "-json", "AUTO", "pause"] {
            assert!(update_mode_args(bad).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn personal_args_only_reset() {
        assert_eq!(personal_args("reset").unwrap(), (strings(&["personal", "reset", "-json"]), 120));
        for bad in ["", "status", "reset -json", "-json", "remove"] {
            assert!(personal_args(bad).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn input_methods_args_query_add_or_remove_known_kinds() {
        assert_eq!(input_methods_args(None, None).unwrap(), (strings(&["input-methods"]), 20));
        for action in ["add", "remove"] {
            for kind in ["cangjie", "quick", "array", "dayi", "lingmi", "table"] {
                assert_eq!(input_methods_args(Some(action), Some(kind)).unwrap(), (strings(&["input-methods", action, kind]), 120));
            }
            for bad in ["", "zhuyin", "boshiamy", "-json", "quick cangjie", "Quick", "array30"] {
                assert!(input_methods_args(Some(action), Some(bad)).is_err(), "{action} {bad:?}");
            }
            assert!(input_methods_args(Some(action), None).is_err());
        }
        assert!(input_methods_args(None, Some("quick")).is_err());
        assert!(input_methods_args(Some("delete"), Some("quick")).is_err());
    }

    #[test]
    fn tables_args_query_or_delete_known_kinds() {
        assert_eq!(tables_args(None).unwrap(), (strings(&["tables"]), 20));
        assert_eq!(tables_args(Some("lingmi")).unwrap(), (strings(&["tables", "delete", "lingmi"]), 120));
        assert_eq!(tables_args(Some("table")).unwrap().0, strings(&["tables", "delete", "table"]));
        assert_eq!(tables_args(Some("dayi")).unwrap().0, strings(&["tables", "delete", "dayi"]));
        assert!(table_import_args("dayi", "file", Some("dayi.cin")).is_err());
        assert!(table_import_args("dayi", "url", Some("https://example.com/a.cin")).is_err());
        for bad in ["", "cangjie", "array", "../lingmi", "-h", "lingmi table"] {
            assert!(tables_args(Some(bad)).is_err(), "{bad:?}");
            assert!(table_import_args(bad, "url", Some("https://example.com/a.cin")).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn table_import_takes_one_checked_source() {
        assert_eq!(table_import_args("dayi", "download", None).unwrap().0, strings(&["tables", "download", "dayi"]));
        assert!(table_import_args("dayi", "download", Some("https://example.com/")).is_err());
        assert!(table_import_args("lingmi", "download", None).is_err());
        assert_eq!(table_import_args("lingmi", "installed", None).unwrap().0, strings(&["tables", "import", "lingmi", "--installed"]));
        assert!(table_import_args("table", "installed", None).is_err());
        for (source, value) in [("installed", Some("x")), ("file", None), ("url", None), ("", None), ("--url", Some("https://a/b"))] {
            assert!(table_import_args("lingmi", source, value).is_err(), "{source:?} {value:?}");
        }

        let root = if cfg!(windows) { "C:\\碼 表\\" } else { "/home/u/碼 表/" };
        for name in ["liu.cin", "LIU-UNI.TAB", "a;b $(x).cin", "-x.cin"] {
            let path = format!("{root}{name}");
            assert_eq!(table_import_args("lingmi", "file", Some(&path)).unwrap().0, strings(&["tables", "import", "lingmi", "--file", &path]));
        }
        assert_eq!(table_import_args("table", "file", Some(&format!("{root}liu-uni.tab"))).unwrap_err(), "請選 .cin 檔。");
        assert_eq!(table_import_args("lingmi", "file", Some(&format!("{root}liu.zip"))).unwrap_err(), "請選 .cin 或 .tab 檔。");
        for bad in ["".to_string(), "liu.cin".to_string(), "--url".to_string(), format!("{root}a\nb.cin"), format!("{root}{}.cin", "x".repeat(4096))] {
            assert!(table_import_args("lingmi", "file", Some(&bad)).is_err(), "{bad:?}");
        }

        let url = "https://example.com/%E7%A2%BC/liu.cin?raw=1#x";
        assert_eq!(table_import_args("table", "url", Some(&format!("  {url}\n"))).unwrap(), (strings(&["tables", "import", "table", "--url", url]), 300));
        assert!(table_import_args("table", "url", Some("HTTPS://example.com/表.cin")).is_ok());
        for bad in ["", "http://example.com/a.cin", "example.com/a.cin", "file:///etc/passwd", "碼表網址在這裡面"] {
            assert_eq!(table_import_args("table", "url", Some(bad)).unwrap_err(), "網址要以 https:// 開頭。", "{bad:?}");
        }
        for bad in ["https://".to_string(), "https:///a".to_string(), "https://a.b/c d.cin".to_string(), "https://a.b/c\u{7}".to_string(), format!("https://a.b/{}", "x".repeat(2048))] {
            assert_eq!(table_import_args("table", "url", Some(&bad)).unwrap_err(), "網址格式不正確。", "{bad:?}");
        }
    }

    #[test]
    fn models_args_only_fixed_actions() {
        assert_eq!(models_args("status").unwrap(), (strings(&["models", "status", "-json"]), 20));
        assert_eq!(models_args("download").unwrap().0, strings(&["models", "download", "-json"]));
        assert_eq!(models_args("cancel").unwrap().0, strings(&["models", "cancel", "-json"]));
        assert_eq!(models_args("remove").unwrap().0, strings(&["models", "remove", "-json"]));
        for bad in ["remind", "", "-json", "status -json", "download;rm"] {
            assert!(models_args(bad).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn browser_url_only_hugging_face_paths() {
        let ok = "https://huggingface.co/Funmula/0c-sequence-d512/tree/df4b9f04aa11";
        assert_eq!(browser_url(ok), Ok(ok));
        for bad in [
            "http://huggingface.co/Funmula/x",
            "https://huggingface.co.evil.example/x",
            "https://huggingface.co/",
            "https://huggingface.co//evil.example",
            "https://huggingface.co/Funmula/x?a=1&b=2",
            "https://huggingface.co/Funmula/x\"&calc",
            "https://huggingface.co/Funmula/../x",
            "https://huggingface.co/Funmula/x y",
            "file:///etc/passwd",
            "javascript:alert(1)",
        ] {
            assert!(browser_url(bad).is_err(), "{bad:?}");
        }
    }

    // #410：更新頁的「完整更新紀錄」只開官網更新紀錄那一頁；同網域的其他路徑、帶參數或錨點的都不開。
    #[test]
    fn browser_url_allows_only_the_updates_page_itself() {
        let ok = "https://0c.biggo.com/updates/";
        assert_eq!(browser_url(ok), Ok(ok));
        for bad in [
            "http://0c.biggo.com/updates/",
            "https://0c.biggo.com/updates",
            "https://0c.biggo.com/updates/0.2.19",
            "https://0c.biggo.com/updates/#v0.2.19",
            "https://0c.biggo.com/updates/?next=https://evil.example",
            "https://0c.biggo.com/updates/../download/x.exe",
            "https://0c.biggo.com.evil.example/updates/",
            "https://0c.biggo.com/",
            "https://0c.biggo.com/download/",
            "https://evil.example/updates/",
            "https://0c.biggo.com/updates/ --flag",
        ] {
            assert!(browser_url(bad).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn update_notes_args_are_fixed() {
        assert_eq!(update_notes_args(), (strings(&["notes", "-json"]), 30));
    }

    // #362：設定項目的「說明」連結開官網的設定說明頁，錨點是設定的鍵名；其他網域、其他路徑、奇怪的錨點都不開。
    #[test]
    fn browser_url_allows_the_settings_guide_with_a_key_anchor() {
        for ok in [
            "https://0c.biggo.com/guide/settings/#keyboard-layout",
            "https://0c.biggo.com/guide/settings/#shift-tap-ms",
            "https://0c.biggo.com/guide/settings/#fuzzy-z-zh",
            "https://0c.biggo.com/guide/settings/",
            // 頁首的連結：輸入習慣、更新、我的詞彙（ui/item-help.js 的 PAGE_ANCHORS）。
            "https://0c.biggo.com/guide/settings/#input-styles",
            "https://0c.biggo.com/guide/settings/#update-mode",
            "https://0c.biggo.com/guide/settings/#vocab",
        ] {
            assert_eq!(browser_url(ok), Ok(ok));
        }
        for bad in [
            "http://0c.biggo.com/guide/settings/#keyboard-layout",
            "https://0c.biggo.com.evil.example/guide/settings/#keyboard-layout",
            "https://0c.biggo.com/download/x.exe",
            "https://0c.biggo.com/guide/../download/x.exe",
            "https://0c.biggo.com/guide//evil.example",
            "https://0c.biggo.com/guide/settings/?next=https://evil.example",
            "https://0c.biggo.com/guide/settings/#",
            "https://0c.biggo.com/guide/settings/#a#b",
            "https://0c.biggo.com/guide/settings/#Keyboard",
            "https://0c.biggo.com/guide/settings/#a b",
            "https://0c.biggo.com/guide/settings/#a\"&calc",
            "https://0c.biggo.com/guide/settings/#a%0d",
            "https://evil.example/#keyboard-layout",
        ] {
            assert!(browser_url(bad).is_err(), "{bad:?}");
        }
    }
}
