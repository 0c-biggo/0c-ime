//! 匯入碼表（#463，只有靈犀字根）：系統的檔案對話框，以及可以取消的匯入。碼表的下載、檢查與儲存都在 0c-update。

use crate::product::{self, Product};
use crate::updater;
use serde_json::Value;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard};
use std::thread;
use std::time::Duration;
use tauri::async_runtime::Sender;
use tauri::WebviewWindow;

/// 進行中的匯入。同一時間只有一個，取消時結束它的子行程。
#[derive(Default)]
pub struct Import {
    cancel: Mutex<Option<Arc<AtomicBool>>>,
}

impl Import {
    fn slot(&self) -> MutexGuard<'_, Option<Arc<AtomicBool>>> {
        self.cancel.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// source 是送出匯入的畫面。切換與開始匯入用同一把鎖：已經切換就不開始，不會在另一套的畫面背後匯入。
    pub fn run(&self, source: &Product, updater: &Path, args: &[String], timeout: Duration) -> Result<Value, String> {
        let cancel = Arc::new(AtomicBool::new(false));
        {
            let mut slot = self.slot();
            if slot.is_some() {
                return Err("還在匯入另一份碼表。".to_string());
            }
            if source.id != product::get().id {
                return Err(format!("已經切換到{}，沒有匯入。", product::get().name));
            }
            *slot = Some(cancel.clone());
        }
        let result = updater::run_cancellable(updater, args, timeout, &cancel);
        *self.slot() = None;
        result
    }

    pub fn running(&self) -> bool {
        self.slot().is_some()
    }

    /// 沒有匯入時執行 action；匯入中不執行，回傳 false。
    pub fn when_idle(&self, action: impl FnOnce()) -> bool {
        let slot = self.slot();
        if slot.is_none() {
            action();
        }
        slot.is_none()
    }

    pub fn cancel(&self) {
        if let Some(cancel) = self.slot().as_ref() {
            cancel.store(true, Ordering::SeqCst);
        }
    }

    /// 程式結束時：取消，並等子行程真的結束，不留下還在下載的 0c-update。
    pub fn stop(&self) {
        self.cancel();
        for _ in 0..100 {
            if self.slot().is_none() {
                return;
            }
            thread::sleep(Duration::from_millis(20));
        }
    }
}

/// 開系統的檔案對話框選一個碼表檔；使用者按取消時是 None。
pub async fn pick_file(window: WebviewWindow, kind: &str) -> Result<Option<String>, String> {
    let extensions = updater::table_extensions(kind)?;
    let (send, mut receive) = tauri::async_runtime::channel(1);
    let parent = window.clone();
    // 對話框要在主執行緒建立；等使用者選的時候不占用它。
    window.run_on_main_thread(move || show_dialog(&parent, extensions, send)).map_err(|e| e.to_string())?;
    let Some(path) = receive.recv().await.ok_or("無法開啟選擇檔案的視窗")? else { return Ok(None) };
    path.to_str().map(|p| Some(p.to_string())).ok_or_else(|| "檔案的路徑不正確".to_string())
}

const TITLE: &str = "選擇碼表檔";
const FILTER: &str = "碼表";

#[cfg(target_os = "linux")]
fn show_dialog(parent: &WebviewWindow, extensions: &[&str], send: Sender<Option<PathBuf>>) {
    use gtk::prelude::*;
    let dialog = gtk::FileChooserNative::new(Some(TITLE), parent.gtk_window().ok().as_ref(), gtk::FileChooserAction::Open, None, None);
    let filter = gtk::FileFilter::new();
    filter.set_name(Some(FILTER));
    for ext in extensions {
        // 樣式分大小寫：*.[cC][iI][nN]
        filter.add_pattern(&format!("*.{}", ext.chars().map(|c| format!("[{c}{}]", c.to_ascii_uppercase())).collect::<String>()));
    }
    dialog.add_filter(filter);
    dialog.set_modal(true);
    // 留一份參考到使用者回答為止，不然函式結束對話框就消失。
    let keep = std::cell::RefCell::new(Some(dialog.clone()));
    dialog.connect_response(move |dialog, answer| {
        let _ = send.try_send(if answer == gtk::ResponseType::Accept { dialog.filename() } else { None });
        keep.borrow_mut().take();
    });
    dialog.show();
}

#[cfg(not(target_os = "linux"))]
fn show_dialog(parent: &WebviewWindow, extensions: &[&str], send: Sender<Option<PathBuf>>) {
    let picked = rfd::AsyncFileDialog::new().set_title(TITLE).add_filter(FILTER, extensions).set_parent(parent).pick_file();
    tauri::async_runtime::spawn(async move {
        let _ = send.send(picked.await.map(|file| file.path().to_path_buf())).await;
    });
}

#[cfg(all(test, unix))]
mod tests {
    use super::*;
    use std::fs;
    use std::os::unix::fs::PermissionsExt;

    fn updater_script(name: &str, body: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("zc-tables-test-{}-{}", std::process::id(), name));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let path = dir.join("0c-update");
        fs::write(&path, format!("#!/bin/sh\n{body}\n")).unwrap();
        fs::set_permissions(&path, fs::Permissions::from_mode(0o755)).unwrap();
        path
    }

    // 剛寫好的腳本偶爾因別的測試正在 fork 而回 ETXTBSY，重試即可（同 updater.rs 的測試）。
    fn run(import: &Import, updater: &Path) -> Result<Value, String> {
        loop {
            match import.run(product::get(), updater, &[], Duration::from_secs(20)) {
                Err(e) if e.contains("Text file busy") => thread::sleep(Duration::from_millis(25)),
                other => return other,
            }
        }
    }

    /// 一次只有一個匯入；取消後馬上能再匯入，之前的取消不影響下一次。
    #[test]
    fn one_import_at_a_time_and_cancel_frees_the_slot() {
        let slow = updater_script("slow", "exec sleep 30");
        let quick = updater_script("quick", r#"echo '{"ok":true}'"#);
        let import = Arc::new(Import::default());
        import.cancel(); // 沒有進行中的匯入時不做事
        let (first, path) = (import.clone(), slow.clone());
        let running = thread::spawn(move || run(&first, &path));
        while import.slot().is_none() {
            thread::sleep(Duration::from_millis(5));
        }
        assert_eq!(import.run(product::get(), &quick, &[], Duration::from_secs(5)).unwrap_err(), "還在匯入另一份碼表。");
        import.stop();
        assert!(import.slot().is_none(), "stop 要等到子行程結束");
        assert_eq!(running.join().unwrap().unwrap_err(), updater::CANCELLED);
        assert_eq!(run(&import, &quick).unwrap()["ok"], true);
    }
}
