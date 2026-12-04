//! #400：組字中按鍵交給了程式（引擎沒有回應），程式自己改了組字範圍裡的字（Chromium 在組字中照樣刪字），引擎卻還留著
//! 原本的組字；下一個交給引擎的鍵把引擎的組字整段寫回文件，使用者刪掉的字又出現（「測試test」刪光後按 1 變成「測試test1」）。
//! 以 edit.rs 的假文件當宿主、宿主自己處理沒被吃下的退格，中途把連線換成不存在的管道再換回來。
//! 需要 ZUIN_TEST_PIPE 的測試引擎；沒設就略過。
use super::*;
use crate::edit::tests::{host, Sync};
use windows::Win32::UI::Input::KeyboardAndMouse::{
    GetKeyboardState, MapVirtualKeyW, SetKeyboardState, MAPVK_VK_TO_VSC, VK_BACK, VK_CAPITAL, VK_CONTROL, VK_MENU,
    VK_SHIFT,
};
use windows::Win32::UI::TextServices::ITfKeyEventSink;

/// 不存在的管道：連不上，等同引擎沒有回應。
const MISSING: &str = r"\\.\pipe\0c-test-400-missing";

fn plain_keyboard() {
    let mut state = [0u8; 256];
    unsafe {
        GetKeyboardState(&mut state).unwrap();
        for vk in [VK_CAPITAL, VK_SHIFT, VK_CONTROL, VK_MENU] {
            state[vk.0 as usize] = 0;
        }
        SetKeyboardState(&state).unwrap();
    }
}

/// 按一個鍵：TestKeyDown 吃下才有 OnKeyDown。回傳輸入法最後有沒有吃下（沒吃下就是交給程式）。
fn press(sink: &ITfKeyEventSink, ctx: &ITfContext, vk: u32) -> bool {
    let scan = unsafe { MapVirtualKeyW(vk, MAPVK_VK_TO_VSC) } as isize;
    let (w, l) = (WPARAM(vk as usize), LPARAM(1 | scan << 16));
    unsafe { sink.OnTestKeyDown(ctx, w, l) }.unwrap().as_bool() && unsafe { sink.OnKeyDown(ctx, w, l) }.unwrap().as_bool()
}

fn keys(sink: &ITfKeyEventSink, ctx: &ITfContext, s: &str) {
    for c in s.chars() {
        assert!(press(sink, ctx, c.to_ascii_uppercase() as u32), "鍵 {c} 要吃下");
    }
}

#[test]
fn deleted_composition_does_not_come_back_after_keys_went_to_the_host() {
    let Ok(pipe) = std::env::var("ZUIN_TEST_PIPE") else { return };
    plain_keyboard();
    let (doc, ctx) = host(Sync::Run);
    let service = ComObject::new(TextService::new());
    service.state.borrow_mut().session = Session::with_client(crate::ipc::Client::with_pipe(&pipe));
    let sink: ITfKeyEventSink = service.to_interface();

    // 打「測試」，單按 Shift 切英文（組字留著，#369），再打 test：組字是「測試test」。
    keys(&sink, &ctx, "hk4g4");
    let toggled = service.state.borrow_mut().session.toggle();
    assert!(toggled.english && toggled.composing(), "切英文後組字留著");
    service.present(Some(&ctx), &toggled);
    keys(&sink, &ctx, "test");
    let shown = doc.composing_text();
    assert!(shown.ends_with("test") && shown.chars().count() > 4, "{shown}");

    // 引擎沒有回應：退格交給程式，程式自己一個一個刪，刪到欄位全空。
    let live = service.state.borrow_mut().session.swap_client(crate::ipc::Client::with_pipe(MISSING));
    for _ in 0..shown.encode_utf16().count() {
        assert!(!press(&sink, &ctx, VK_BACK.0 as u32), "引擎沒有回應時退格交給程式");
        doc.host_backspace();
    }
    assert_eq!(doc.all_text(), "前", "程式刪掉了畫面上的組字");
    assert!(!doc.composing(), "交給程式之前就照畫面結束組字，程式刪的是一般文字");
    assert!(!service.state.borrow().composing);

    // 引擎回來：下一個鍵（英文模式的 1 交給程式）不能把刪掉的「測試test」寫回文件。
    service.state.borrow_mut().session.swap_client(live);
    press(&sink, &ctx, '1' as u32);
    assert!(!doc.all_text().contains("test"), "刪掉的字又回來：{}", doc.all_text());
    assert!(!doc.composing(), "{}", doc.all_text());
}
