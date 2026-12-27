// 只有下列指令能從前端呼叫；其他（含 shell、檔案系統）一律不存在。
const COMMANDS: &[&str] = &["app_info", "get_status", "get_settings", "set_settings", "check_update", "download_update", "install_update", "export_summary",
    "profile_command", "vocab_request", "export_vocab", "api_command", "vocab_watch", "vocab_unwatch", "models_command", "open_url", "personal_command",
    "set_update_mode", "update_notes", "input_methods", "tables_command", "import_table", "cancel_import", "pick_table_file", "select_product"];

/// 靈犀字根（feature `zigen`，#433）的名稱、識別碼與圖示：疊在 tauri.conf.json（與 Linux 的 tauri.linux.conf.json）上面。
/// tauri-build 在這裡讀 TAURI_CONFIG，generate_context! 在編譯主程式時讀，兩邊都要給；cargo 的指令要一行。
fn apply_product() {
    println!("cargo:rerun-if-changed=tauri.zigen.conf.json");
    if std::env::var_os("CARGO_FEATURE_ZIGEN").is_none() {
        return;
    }
    let text = std::fs::read_to_string("tauri.zigen.conf.json").expect("讀不到 tauri.zigen.conf.json");
    let config: serde_json::Value = serde_json::from_str(&text).expect("tauri.zigen.conf.json 格式不正確");
    std::env::set_var("TAURI_CONFIG", config.to_string());
    println!("cargo:rustc-env=TAURI_CONFIG={config}");
}

fn main() {
    apply_product();
    tauri_build::try_build(
        tauri_build::Attributes::new().app_manifest(tauri_build::AppManifest::new().commands(COMMANDS)),
    )
    .expect("failed to run tauri-build");
}
