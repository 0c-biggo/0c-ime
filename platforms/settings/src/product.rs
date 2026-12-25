//! 這份設定程式是哪一套輸入法（#433）：預設是靈犀注音，cargo feature `zigen` 是靈犀字根。
//! 值與 internal/product 的同名常數相同（internal/settingsapp 的測試核對），要改先改那邊；
//! tauri.conf.json 的名稱與識別碼由 build.rs 依同一個 feature 換成 tauri.zigen.conf.json 的。

#[cfg(not(feature = "zigen"))]
mod values {
    pub const ID: &str = "0c";
    pub const NAME: &str = "靈犀注音";
    pub const SETTINGS: &str = "靈犀注音設定";
    pub const SETTINGS_ID: &str = "com.biggo.0c.settings";
    pub const LINUX_DATA: &str = ".local/share/zuin";
    pub const MAC_APP: &str = "0c.app";
    pub const WINDOWS_DATA: &str = "Zuin";
}

#[cfg(feature = "zigen")]
mod values {
    pub const ID: &str = "0c-zigen";
    pub const NAME: &str = "靈犀字根";
    pub const SETTINGS: &str = "靈犀字根設定";
    pub const SETTINGS_ID: &str = "com.biggo.zigen.settings";
    pub const LINUX_DATA: &str = ".local/share/0c-zigen";
    pub const MAC_APP: &str = "0c-zigen.app";
    pub const WINDOWS_DATA: &str = "0c-Zigen";
}

pub use values::*;

/// 套件裡的程式名：0c-update、0c-zigen-update…
pub fn program(name: &str) -> String {
    format!("{ID}-{name}")
}

/// 開視窗時放進頁面的 `window.ZC_PRODUCT`：與 0c-update 契約的 `product` 同一個樣子，資料還沒讀到、
/// 或找不到 0c-update 時，畫面的名稱與頁面也要是對的（ui/product.js）。
pub fn script() -> String {
    format!("window.ZC_PRODUCT = {};", serde_json::json!({ "id": ID, "name": NAME, "settings": SETTINGS }))
}
