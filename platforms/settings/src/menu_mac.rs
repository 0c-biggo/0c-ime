//! macOS 選單列的項目。Tauri 內建的那一份只有英文，這裡照系統的中文用語列一次；「編輯」不能省，⌘C、⌘V 等靠它才有作用。
use tauri::menu::{AboutMetadata, Menu, PredefinedMenuItem as Item, Submenu, WINDOW_SUBMENU_ID};
use tauri::{AppHandle, Runtime};

use crate::{product, VERSION};

pub fn menu<R: Runtime>(app: &AppHandle<R>) -> tauri::Result<Menu<R>> {
    let settings = product::get().settings;
    // short_version 是版本後面括號裡的編號；留空就不顯示，不給的話系統會放 CFBundleVersion 那串內部編號。
    let about = AboutMetadata {
        name: Some(settings.into()),
        version: Some(VERSION.into()),
        short_version: Some(String::new()),
        ..Default::default()
    };
    Menu::with_items(
        app,
        &[
            &Submenu::with_items(
                app,
                settings,
                true,
                &[
                    &Item::about(app, Some(&format!("關於{settings}")), Some(about))?,
                    &Item::separator(app)?,
                    &Item::services(app, Some("服務"))?,
                    &Item::separator(app)?,
                    &Item::hide(app, Some(&format!("隱藏{settings}")))?,
                    &Item::hide_others(app, Some("隱藏其他"))?,
                    &Item::show_all(app, Some("顯示全部"))?,
                    &Item::separator(app)?,
                    &Item::quit(app, Some(&format!("結束{settings}")))?,
                ],
            )?,
            &Submenu::with_items(
                app,
                "編輯",
                true,
                &[
                    &Item::undo(app, Some("還原"))?,
                    &Item::redo(app, Some("重做"))?,
                    &Item::separator(app)?,
                    &Item::cut(app, Some("剪下"))?,
                    &Item::copy(app, Some("拷貝"))?,
                    &Item::paste(app, Some("貼上"))?,
                    &Item::select_all(app, Some("全選"))?,
                ],
            )?,
            &Submenu::with_id_and_items(
                app,
                WINDOW_SUBMENU_ID,
                "視窗",
                true,
                &[
                    &Item::minimize(app, Some("縮到最小"))?,
                    &Item::maximize(app, Some("縮放"))?,
                    &Item::fullscreen(app, Some("切換全螢幕"))?, // 進入後系統不會改成「離開」，用兩種狀態都對的說法
                    &Item::separator(app)?,
                    &Item::close_window(app, Some("關閉視窗"))?,
                ],
            )?,
        ],
    )
}
