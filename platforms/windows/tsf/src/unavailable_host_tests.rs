//! #463：引擎開不了這種輸入法（靈米、自訂碼表還沒匯入碼表）時，按鍵照樣交給程式，提示每次切過來只出現一次。
//! 以 edit.rs 的假文件當宿主、session.rs 的假引擎一律回答開不了。
use super::*;
use crate::edit::tests::{host, Sync};
use crate::session::tests::HandoffServer;
use windows::Win32::UI::Input::KeyboardAndMouse::{
    GetKeyboardState, MapVirtualKeyW, SetKeyboardState, MAPVK_VK_TO_VSC, VK_CAPITAL, VK_CONTROL, VK_MENU, VK_RETURN,
    VK_SHIFT,
};
use windows::Win32::UI::TextServices::ITfKeyEventSink;

#[test]
fn missing_table_is_told_once_and_keys_go_to_the_host() {
    let mut state = [0u8; 256];
    unsafe {
        GetKeyboardState(&mut state).unwrap();
        for vk in [VK_CAPITAL, VK_SHIFT, VK_CONTROL, VK_MENU] {
            state[vk.0 as usize] = 0;
        }
        SetKeyboardState(&state).unwrap();
    }
    let server = HandoffServer::new("資料包沒有 lingmi 詞庫", None);
    let (doc, ctx) = host(Sync::Run);
    let service = ComObject::new(TextService::new());
    service.state.borrow_mut().session = Session::with_client(crate::ipc::Client::with_pipe(&server.name));
    let sink: ITfKeyEventSink = service.to_interface();
    // 按一個鍵，回傳這時顯示的提示。tested：宿主先問 OnTestKeyDown；新版記事本不問，直接呼叫 OnKeyDown。
    let key = |vk: u32, tested: bool| {
        service.state.borrow_mut().shown = None;
        let scan = unsafe { MapVirtualKeyW(vk, MAPVK_VK_TO_VSC) } as isize;
        let (w, l) = (WPARAM(vk as usize), LPARAM(1 | scan << 16));
        let eaten = if tested { unsafe { sink.OnTestKeyDown(&ctx, w, l) } } else { unsafe { sink.OnKeyDown(&ctx, w, l) } };
        assert!(!eaten.unwrap().as_bool(), "vk={vk:#x} 要交給程式");
        service.state.borrow().shown.as_ref().map(|s| s.message.notice.clone())
    };
    let press = |vk: u32| key(vk, true);
    let notice = |kind: Kind| Some(kind.unavailable_notice());

    service.state.borrow_mut().session.set_kind(Kind::Lingmi);
    assert_eq!(press(VK_RETURN.0 as u32), None, "打不出字的鍵不提示");
    assert_eq!(press('A' as u32), notice(Kind::Lingmi));
    assert_eq!(press('B' as u32), None, "同一次切過來只提示一次");
    service.state.borrow_mut().session.set_kind(Kind::Table);
    assert_eq!(press('A' as u32), notice(Kind::Table), "換成另一種");
    service.state.borrow_mut().session.set_kind(Kind::Table);
    assert_eq!(press('A' as u32), notice(Kind::Table), "切走再切回來");
    assert_eq!(press('1' as u32), None);
    service.state.borrow_mut().session.set_kind(Kind::Lingmi);
    assert_eq!(key('A' as u32, false), notice(Kind::Lingmi), "宿主沒有先問 OnTestKeyDown");
    assert_eq!(press('B' as u32), None, "兩邊合起來也只提示一次");
    assert_eq!((doc.all_text().as_str(), doc.composing(), doc.text_writes()), ("前", false, 0), "提示不動文件");

    service.state.borrow_mut().session = Session::with_client(crate::ipc::Client::with_pipe("")); // 放掉連線，假引擎才收得完
    assert_eq!(server.finish(), 0, "引擎不能收到按鍵");
}
