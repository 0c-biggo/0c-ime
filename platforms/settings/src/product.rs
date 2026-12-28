//! 這份設定程式是哪一套輸入法（#433）：預設是靈犀注音，cargo feature `zigen` 是靈犀字根。
//! feature `shared`（Linux）兩套都是：一個執行檔、一個視窗，兩套都裝了就能在視窗裡切換。一開始看啟動時的檔名：
//! `0c-zigen-settings` 是靈犀字根，其他是靈犀注音。給兩套一起建置、版本相同的系統套件用；第二個檔名要用硬連結，
//! 不能是符號連結（0c-update 不啟動符號連結，見 internal/settingsapp 的 LocateSystem）。
//! 值與 internal/product 的同名常數相同（internal/settingsapp 的測試核對），要改先改那邊；
//! tauri.conf.json 的名稱與識別碼由 build.rs 依 feature `zigen` 換成 tauri.zigen.conf.json 的。

use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};

pub struct Product {
    pub id: &'static str,
    pub name: &'static str,
    pub settings: &'static str,
    pub settings_id: &'static str,
    pub linux_data: &'static str,
    pub mac_app: &'static str,
    pub windows_data: &'static str,
}

static ZHUYIN: Product = Product {
    id: "0c",
    name: "靈犀注音",
    settings: "靈犀注音設定",
    settings_id: "com.biggo.0c.settings",
    linux_data: ".local/share/zuin",
    mac_app: "0c.app",
    windows_data: "Zuin",
};

static ZIGEN: Product = Product {
    id: "0c-zigen",
    name: "靈犀字根",
    settings: "靈犀字根設定",
    settings_id: "com.biggo.zigen.settings",
    linux_data: ".local/share/0c-zigen",
    mac_app: "0c-zigen.app",
    windows_data: "0c-Zigen",
};

/// `shared`：現在顯示的是不是靈犀字根。
#[cfg(not(test))]
static ZIGEN_SELECTED: AtomicBool = AtomicBool::new(false);

// 測試平行執行，各自切換。
#[cfg(test)]
thread_local!(static ZIGEN_SELECTED: AtomicBool = const { AtomicBool::new(false) });

#[cfg(not(test))]
fn selected<T>(f: impl FnOnce(&AtomicBool) -> T) -> T {
    f(&ZIGEN_SELECTED)
}

#[cfg(test)]
fn selected<T>(f: impl FnOnce(&AtomicBool) -> T) -> T {
    ZIGEN_SELECTED.with(f)
}

/// 現在是哪一套。
pub fn get() -> &'static Product {
    if cfg!(feature = "zigen") || (cfg!(feature = "shared") && selected(|s| s.load(Ordering::SeqCst))) {
        &ZIGEN
    } else {
        &ZHUYIN
    }
}

/// `shared`：換成另一套。
pub fn select(product: &'static Product) {
    selected(|s| s.store(product.id == ZIGEN.id, Ordering::SeqCst));
}

/// 這個執行檔可以是哪幾套。
pub fn all() -> Vec<&'static Product> {
    if cfg!(feature = "shared") { vec![&ZHUYIN, &ZIGEN] } else { vec![get()] }
}

/// 啟動時的程式名（argv[0]）說的是哪一套；不是 `shared` 時只有一套。
pub fn by_program(program: Option<&String>) -> &'static Product {
    if !cfg!(feature = "shared") {
        return get();
    }
    let name = program.and_then(|p| Path::new(p).file_name()).and_then(|n| n.to_str()).unwrap_or_default();
    if name.strip_prefix(ZIGEN.id).is_some_and(|rest| rest.starts_with('-')) {
        &ZIGEN
    } else {
        &ZHUYIN
    }
}

impl Product {
    /// 套件裡的程式名：0c-update、0c-zigen-update…
    pub fn program(&self, name: &str) -> String {
        format!("{}-{name}", self.id)
    }
}

/// 開視窗時放進頁面的 `window.ZC_PRODUCT`：與 0c-update 契約的 `product` 同一個樣子，資料還沒讀到、
/// 或找不到 0c-update 時，畫面的名稱與頁面也要是對的（ui/product.js）。
/// 這段程式在開視窗時就固定了，`shared` 切換時只重新載入頁面，所以由網址的 product 選。
pub fn script() -> String {
    let products: serde_json::Map<String, serde_json::Value> =
        all().into_iter().map(|p| (p.id.to_string(), serde_json::json!({ "id": p.id, "name": p.name, "settings": p.settings }))).collect();
    let products = serde_json::Value::Object(products);
    format!("window.ZC_PRODUCT = (({products})[new URLSearchParams(window.location.search).get('product')]) || ({products})['{}'];", get().id)
}

/// 頁面的網址參數。`shared` 另外帶現在是哪一套，以及兩套是不是都裝了（switch=1：畫面顯示切換）。
pub fn query(page: &str, both: bool) -> String {
    if cfg!(feature = "shared") {
        format!("page={page}&product={}{}", get().id, if both { "&switch=1" } else { "" })
    } else {
        format!("page={page}")
    }
}

/// 視窗圖示；編進去的預設圖示只有一套的。
#[cfg(feature = "shared")]
pub fn icon() -> tauri::image::Image<'static> {
    if get().id == ZIGEN.id {
        tauri::include_image!("icons/zigen/32x32.png")
    } else {
        tauri::include_image!("icons/32x32.png")
    }
}

#[cfg(all(test, feature = "shared"))]
mod tests {
    use super::*;

    #[test]
    fn product_follows_the_program_name() {
        let id = |name: &str| by_program(Some(&name.to_string())).id;
        for name in ["0c-zigen-settings", "/usr/bin/0c-zigen-settings", "./0c-zigen-settings"] {
            assert_eq!(id(name), "0c-zigen", "{name}");
        }
        for name in ["0c-settings", "/usr/bin/0c-settings", "/opt/0c-zigen-x/0c-settings", "0c-zigen", "", "/"] {
            assert_eq!(id(name), "0c", "{name}");
        }
        assert_eq!(by_program(None).id, "0c");
    }
}
