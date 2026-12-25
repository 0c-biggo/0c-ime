//! 這份外殼是哪一套輸入法：預設是靈犀注音，cargo feature `zigen` 是靈犀字根（docs/zigen-product.md）。
//! 與 internal/product 的 zhuyin.go、zigen.go 同一張表，由那裡的 windows_test.go 逐項核對。
//!
//! 兩套會裝在同一個帳號、載入同一個應用程式。管道、mutex、視窗類別、目錄只要有一個同名，
//! 字根版就會接到注音版的引擎或候選窗，所以名稱一律由這裡取得，不在別處寫死。
use windows_core::{w, PCWSTR};

#[cfg(not(feature = "zigen"))]
mod values {
    use super::*;
    pub const ID: &str = "0c";
    pub const NAME: &str = "靈犀注音";
    pub const DATA_DIR: &str = "Zuin";
    pub const WINDOW: PCWSTR = w!("ZuinCandidateWindow");
    pub const WINDOW_TITLE: PCWSTR = w!("Zuin");
    pub const LOCAL_WINDOW: PCWSTR = w!("0cCandidateInProcess");
    pub const CALLBACK_WINDOW: PCWSTR = w!("0cCandidateCallback");
    pub const UI_MUTEX: PCWSTR = w!("Local\\0c-ui");
}

#[cfg(feature = "zigen")]
mod values {
    use super::*;
    pub const ID: &str = "0c-zigen";
    pub const NAME: &str = "靈犀字根";
    pub const DATA_DIR: &str = "0c-Zigen";
    pub const WINDOW: PCWSTR = w!("ZigenCandidateWindow");
    pub const WINDOW_TITLE: PCWSTR = w!("Zigen");
    pub const LOCAL_WINDOW: PCWSTR = w!("ZigenCandidateInProcess");
    pub const CALLBACK_WINDOW: PCWSTR = w!("ZigenCandidateCallback");
    pub const UI_MUTEX: PCWSTR = w!("Local\\0c-zigen-ui");
}

pub use values::*;

pub const ZIGEN: bool = cfg!(feature = "zigen");

/// 套件裡的程式：`program("ui")` 是 `0c-ui.exe` 或 `0c-zigen-ui.exe`。
pub fn program(part: &str) -> String {
    format!("{ID}-{part}.exe")
}

/// TSF DLL 的檔名。cargo 編出來固定是 `0c_tsf.dll`，打包時改名。
pub fn tsf_dll() -> String {
    format!("{ID}_tsf.dll")
}

/// %LOCALAPPDATA% 底下的資料目錄。
pub fn data_dir() -> Option<std::path::PathBuf> {
    Some(std::path::PathBuf::from(std::env::var_os("LOCALAPPDATA")?).join(DATA_DIR))
}
