//! 更新前留下的舊 DLL（#392）：更新器換固定路徑的 DLL 時，把仍被應用程式載入的那份改名成
//! `0c_tsf.dll.old-<被換下的版本>`（x86 那份在 `tsf\x86\`，internal/update 的 deployOne／oldName），再放上新版。
//! 已經開著的程式繼續用舊 DLL，要重開才會載入新版；狀態摘要（0c-update 的 tsf_log.apps）靠這裡記的一行標出它們。
//!
//! 判斷方式：loader 記的模組檔名（GetModuleFileNameW）停在載入時的路徑，改名後不變；映射的檔案名稱
//! （GetMappedFileNameW）是檔案現在的名字，改名後就變。.14 實測 x64 與 32 位元都是這樣（#392）。
//! 兩者的檔名不同，就是載入後被改名換下了。
//!
//! 載入時檢查沒有用（更新發生在之後），所以在 Activate 與跟引擎開新 session 時檢查：兩者都不是每鍵發生，
//! 更新交接換引擎後舊 DLL 一定會重開 session。一次查詢約數十微秒。
use windows::Win32::System::LibraryLoader::GetModuleFileNameW;
use windows::Win32::System::ProcessStatus::K32GetMappedFileNameW;
use windows::Win32::System::Threading::GetCurrentProcess;

use crate::log::zlog;

/// tsf.log 的開頭（0c-update 的 tsf_apps.go 以此辨認，改動時要一起改）。
pub const LOG_PREFIX: &str = "舊版 DLL：";

/// 路徑的最後一段；Windows 路徑與 NT 裝置路徑（`\Device\HarddiskVolume3\…`）都用反斜線。
fn file_name(path: &str) -> &str {
    path.rsplit(['\\', '/']).next().unwrap_or(path)
}

/// 載入時的模組路徑與現在映射的檔案路徑檔名不同時，回傳現在的檔名。任一邊讀不到（空字串）時不下結論。
pub fn renamed(loaded: &str, mapped: &str) -> Option<String> {
    let (was, now) = (file_name(loaded), file_name(mapped));
    if was.is_empty() || now.is_empty() || was.eq_ignore_ascii_case(now) {
        None
    } else {
        Some(now.to_owned())
    }
}

/// tsf.log 的那一行：只有檔名（不含路徑與使用者名稱）與程式檔名。
pub fn log_line(name: &str, exe: &str) -> String {
    format!("{}{}，重開這個程式才會改用新版 exe={}", LOG_PREFIX, name, exe)
}

/// 本 DLL 載入後被改名時回傳現在的檔名。
fn current_replaced() -> Option<String> {
    let module = crate::dll_instance();
    let mut buf = vec![0u16; 32768]; // 放 heap：宿主執行緒的堆疊可能很小（#89）
    let n = unsafe { GetModuleFileNameW(Some(module), &mut buf) } as usize;
    if n == 0 || n >= buf.len() {
        return None;
    }
    let loaded = String::from_utf16_lossy(&buf[..n]);
    let n = unsafe { K32GetMappedFileNameW(GetCurrentProcess(), module.0 as *const _, &mut buf) } as usize;
    if n == 0 || n >= buf.len() {
        return None;
    }
    renamed(&loaded, &String::from_utf16_lossy(&buf[..n]))
}

/// 本 DLL 已被更新換下時記一行。每次 Activate 與開 session 都記：狀態摘要以同一個行程最後一次 Activate 之後
/// 有沒有這一行判斷（同一個行程卸載舊 DLL、改載新版後就不再標）。
pub fn note() {
    if let Some(name) = current_replaced() {
        zlog!("{}", log_line(&name, crate::log::exe_name()));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const LOADED: &str = r"C:\Users\u\AppData\Local\Zuin\tsf\0c_tsf.dll";
    const DEVICE: &str = r"\Device\HarddiskVolume5\Users\u\AppData\Local\Zuin\tsf\";

    #[test]
    fn not_renamed() {
        assert_eq!(renamed(LOADED, &format!("{DEVICE}0c_tsf.dll")), None);
        // 大小寫不同不算改名（loader 保留呼叫端寫的大小寫）。
        assert_eq!(renamed(LOADED, &format!("{DEVICE}0C_TSF.DLL")), None);
        assert_eq!(renamed(&LOADED.replace(r"\tsf\", r"\tsf\x86\"), &format!(r"{DEVICE}x86\0c_tsf.dll")), None);
    }

    #[test]
    fn renamed_by_the_updater() {
        for name in ["0c_tsf.dll.old-0.2.16-ab12cd", "0c_tsf.dll.old-0.2.16-ab12cd-2", "0c_tsf.dll.old-removed"] {
            assert_eq!(renamed(LOADED, &format!("{DEVICE}{name}")).as_deref(), Some(name));
            assert_eq!(renamed(LOADED, &format!(r"{DEVICE}x86\{name}")).as_deref(), Some(name));
        }
    }

    #[test]
    fn unknown_is_not_renamed() {
        assert_eq!(renamed("", &format!("{DEVICE}0c_tsf.dll.old-x")), None);
        assert_eq!(renamed(LOADED, ""), None);
        assert_eq!(renamed(LOADED, DEVICE), None); // 結尾是分隔符號：沒有檔名
    }

    #[test]
    fn log_line_has_no_path() {
        let line = log_line("0c_tsf.dll.old-0.2.16-ab12cd", "msedge.exe");
        assert!(line.starts_with(LOG_PREFIX));
        assert!(line.ends_with(" exe=msedge.exe"));
        assert!(!line.contains('\\'));
    }
}
