//! #322：Chromium（Edge、Chrome、Electron 與 WebView2 的程式）在網頁裡按下滑鼠時，瀏覽器自己先把組字原樣定案
//! （RenderWidgetHostViewEventHandler::FinishImeCompositionSession → ImeFinishComposingText，連打到一半的注音一起），
//! 之後才請 TSF 終止組字；而 TSFTextStore::CancelComposition 期間輸入法在終止通知裡做的改寫會被丟掉
//! （is_cancel_composition_in_progress_），網頁裡就留下 ㄕ。
//!
//! 所以在 Chromium 的視窗組字時，在宿主 UI 執行緒掛只看本執行緒的滑鼠 hook（WH_MOUSE）：滑鼠鍵按下的訊息由
//! GetMessage／PeekMessage 取出、交給程式之前，先照失焦的規則送出組字（組好的字送出、未打完的注音丟掉）。瀏覽器接著處理
//! 這次點擊時已經沒有組字可定案。送出走的是平常的 edit session，文字送到的仍是組字所在的欄位（點擊還沒交給網頁）。
//! 只在組字期間掛著，組字結束、換到不是 Chromium 的視窗或停用就拿掉；不攔下點擊。
//!
//! #401：同一段期間也看按鍵訊息（WH_GETMESSAGE），找出沒有經過輸入法就要交給程式的鍵，見 key_proc。
use crate::log::{zdebug, zlog};
use crate::service::{TextService, TextService_Impl};
use std::cell::Cell;
use windows::Win32::Foundation::{HWND, LPARAM, LRESULT, WPARAM};
use windows::Win32::System::Threading::GetCurrentThreadId;
use windows::Win32::UI::Input::KeyboardAndMouse::VK_PROCESSKEY;
use windows::Win32::UI::WindowsAndMessaging::{
    CallNextHookEx, GetAncestor, GetClassNameW, SetWindowsHookExW, UnhookWindowsHookEx, GA_ROOT, HC_ACTION, HHOOK,
    MOUSEHOOKSTRUCT, MSG, PM_REMOVE, WH_GETMESSAGE, WH_MOUSE, WM_KEYDOWN, WM_LBUTTONDBLCLK, WM_LBUTTONDOWN,
    WM_MBUTTONDBLCLK, WM_MBUTTONDOWN, WM_RBUTTONDBLCLK, WM_RBUTTONDOWN, WM_XBUTTONDBLCLK, WM_XBUTTONDOWN,
};

#[derive(Clone, Copy)]
struct Watch {
    hook: HHOOK,
    /// 看按鍵訊息的 hook（WH_GETMESSAGE，#401）；掛不上就沒有。
    keys: Option<HHOOK>,
    /// 掛 hook 的服務。Deactivate 與 Drop 都會先拿掉 hook，指標不會比服務活得久。
    service: *const TextService_Impl,
    /// 同一個服務的內層物件（Drop 時只拿得到它）。
    inner: *const TextService,
    /// 組字所在的 view 視窗（已確認是 Chromium 的視窗），同一個視窗不必每一鍵重查類別。
    owner: HWND,
}

thread_local! {
    static WATCH: Cell<Option<Watch>> = const { Cell::new(None) };
    /// hook 程序執行中：這時要拿掉 hook 就等程序結束再拿。
    static IN_PROC: Cell<bool> = const { Cell::new(false) };
    static STOP_AFTER_PROC: Cell<bool> = const { Cell::new(false) };
    /// 這次組字以原本鍵碼取出的上一個 WM_KEYDOWN（鍵碼、lParam）。
    static RAW_KEY: Cell<Option<(usize, isize)>> = const { Cell::new(None) };
    /// 剛掛上 hook：讓組字開始的那一鍵還沒被看著，不拿來確認先後。
    static FRESH: Cell<bool> = const { Cell::new(false) };
    /// 輸入法吃下的鍵會不會先以原本的鍵碼出現在 hook 裡：Some(false) 確認過不會，key_proc 才會動手；
    /// Some(true) 出現過，這個執行緒就不用這個判斷（否則每一鍵都會把組字結束掉）；None 還沒確認。
    static RAW_BEFORE_IME: Cell<Option<bool>> = const { Cell::new(None) };
}

/// Chromium 的頂層視窗類別（Chrome、Edge、Electron、CEF、WebView2 都是 Chrome_WidgetWin_0／_1…）。
pub(crate) fn chromium_class(class: &str) -> bool {
    class
        .strip_prefix("Chrome_WidgetWin_")
        .is_some_and(|n| !n.is_empty() && n.bytes().all(|b| b.is_ascii_digit()))
}

fn chromium_window(hwnd: HWND) -> bool {
    if hwnd.is_invalid() {
        return false;
    }
    let mut name = [0u16; 64];
    let len = unsafe { GetClassNameW(hwnd, &mut name) };
    len > 0 && chromium_class(&String::from_utf16_lossy(&name[..len as usize]))
}

/// 每次套用快照後呼叫：`owner` 是組字中（自己接 TSF 的 context）那個 context 的 view 視窗，不在組字就是 None。
/// 是 Chromium 的視窗就掛上 hook，否則拿掉。
pub(crate) fn follow(service: &TextService_Impl, owner: Option<HWND>) {
    let current = WATCH.get();
    let wanted = owner.filter(|&h| current.is_some_and(|w| w.owner == h) || chromium_window(h));
    let inner = &**service as *const TextService;
    let service = service as *const TextService_Impl;
    match (wanted, current) {
        (Some(owner), Some(w)) => {
            STOP_AFTER_PROC.set(false);
            WATCH.set(Some(Watch { owner, service, inner, ..w }));
        }
        (Some(owner), None) => {
            match unsafe { SetWindowsHookExW(WH_MOUSE, Some(proc), None, GetCurrentThreadId()) } {
                Ok(hook) => {
                    let keys = unsafe { SetWindowsHookExW(WH_GETMESSAGE, Some(key_proc), None, GetCurrentThreadId()) }
                        .inspect_err(|e| zlog!("無法掛按鍵訊息 hook：{}", e.code()))
                        .ok();
                    zdebug!("Chromium 視窗組字：開始看滑鼠與按鍵");
                    RAW_KEY.set(None);
                    FRESH.set(true);
                    WATCH.set(Some(Watch { hook, keys, service, inner, owner }));
                }
                Err(e) => zlog!("無法掛滑鼠 hook：{}", e.code()),
            }
        }
        (None, Some(w)) if w.service == service => stop(),
        _ => {}
    }
}

/// 這個服務現在有沒有掛著 hook（拿掉的要求延到 hook 程序結束時也算沒有）。
pub(crate) fn watching_for(service: &TextService_Impl) -> bool {
    !STOP_AFTER_PROC.get() && WATCH.get().is_some_and(|w| w.service == service as *const TextService_Impl)
}

/// 拿掉這個服務掛的 hook（停用）。
pub(crate) fn forget(service: &TextService_Impl) {
    if WATCH.get().is_some_and(|w| w.service == service as *const TextService_Impl) {
        stop();
    }
}

/// 服務物件釋放時（Drop 只拿得到內層的 TextService）：hook 還指著它就拿掉。
pub(crate) fn forget_dropped(inner: &TextService) {
    if WATCH.get().is_some_and(|w| w.inner == inner as *const TextService) {
        stop();
    }
}

fn stop() {
    if IN_PROC.get() {
        STOP_AFTER_PROC.set(true);
        return;
    }
    if let Some(w) = WATCH.take() {
        for hook in [Some(w.hook), w.keys].into_iter().flatten() {
            let _ = unsafe { UnhookWindowsHookEx(hook) };
        }
        zdebug!("停止看滑鼠與按鍵");
    }
}

fn button_down(message: u32) -> bool {
    matches!(
        message,
        WM_LBUTTONDOWN
            | WM_RBUTTONDOWN
            | WM_MBUTTONDOWN
            | WM_XBUTTONDOWN
            | WM_LBUTTONDBLCLK
            | WM_RBUTTONDBLCLK
            | WM_MBUTTONDBLCLK
            | WM_XBUTTONDBLCLK
    )
}

unsafe extern "system" fn proc(code: i32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
    // HC_ACTION：訊息已從佇列取出、即將交給程式（PM_NOREMOVE 的查看是 HC_NOREMOVE，不處理）。
    if code == HC_ACTION as i32 && button_down(wparam.0 as u32) && !IN_PROC.get() {
        let target = (lparam.0 as *const MOUSEHOOKSTRUCT).as_ref().map(|m| m.hwnd).unwrap_or_default();
        if let Some(w) = WATCH.get().filter(|_| chromium_window(GetAncestor(target, GA_ROOT))) {
            IN_PROC.set(true);
            let _ = crate::guarded("mouse_pressed", || {
                (*w.service).mouse_pressed();
                Ok(())
            });
            IN_PROC.set(false);
            if STOP_AFTER_PROC.take() {
                stop();
            }
        }
    }
    CallNextHookEx(None, code, wparam, lparam)
}

/// 輸入法剛在 OnKeyDown 吃下這一鍵：確認它沒有先以原本的鍵碼經過 hook（見 RAW_BEFORE_IME）。
pub(crate) fn key_eaten(vk: u32, lparam: isize) {
    if !WATCH.get().is_some_and(|w| w.keys.is_some()) || FRESH.take() {
        return;
    }
    let raw_first = RAW_KEY.take() == Some((vk as usize, lparam));
    if raw_first && RAW_BEFORE_IME.get() != Some(true) {
        zlog!("輸入法吃下的鍵先出現在訊息 hook：不偵測沒有經過輸入法的按鍵 exe={}", crate::log::exe_name());
    }
    if raw_first || RAW_BEFORE_IME.get().is_none() {
        RAW_BEFORE_IME.set(Some(raw_first));
    }
}

/// #401：Chromium 組字中也照樣處理沒被輸入法吃下的鍵，Backspace 直接刪掉組字裡的字，而且不把這段變化告訴 TSF
/// （TSFTextStore::CalculateTextandSelectionDiffAndNotifyIfNeeded 組字中直接返回），從文件讀不出來，下一鍵就把刪掉的
/// 字整段寫回去。Windows 沒有把按鍵交給輸入法時我們的 key sink 不會被呼叫，只有這裡看得到。
/// Windows 11 的 Chrome、Edge、VS Code 實測：輸入法吃下的鍵不會以原本的鍵碼出現在這個 hook；沒吃下的鍵先呼叫
/// OnKeyDown，之後才以原本的鍵碼出現。所以組字中看到原本鍵碼、我們又一定會吃的 WM_KEYDOWN，就是沒有經過輸入法，
/// 在程式處理它之前先結束組字（key_bypassed）。先後不是這樣的環境由 RAW_BEFORE_IME 停用這個判斷。
unsafe extern "system" fn key_proc(code: i32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
    if code == HC_ACTION as i32 && wparam.0 as u32 & PM_REMOVE.0 != 0 && !IN_PROC.get() {
        let msg = (lparam.0 as *const MSG).as_ref().filter(|m| m.message == WM_KEYDOWN);
        let raw = msg.filter(|m| m.wParam.0 as u32 != VK_PROCESSKEY.0 as u32 && chromium_window(GetAncestor(m.hwnd, GA_ROOT)));
        if let (Some(msg), Some(w)) = (raw, WATCH.get()) {
            RAW_KEY.set(Some((msg.wParam.0, msg.lParam.0)));
            if RAW_BEFORE_IME.get() == Some(false) {
                IN_PROC.set(true);
                let _ = crate::guarded("key_bypassed", || {
                    (*w.service).key_bypassed(msg.wParam.0 as u32, msg.lParam.0);
                    Ok(())
                });
                IN_PROC.set(false);
                if STOP_AFTER_PROC.take() {
                    stop();
                }
            }
        }
    }
    CallNextHookEx(None, code, wparam, lparam)
}

/// 測試：本執行緒現在有沒有掛著 hook。
#[cfg(test)]
pub(crate) fn watching() -> bool {
    WATCH.get().is_some()
}

/// 測試：照系統的呼叫方式把一則滑鼠訊息交給 hook 程序（不必產生真的滑鼠輸入）。
#[cfg(test)]
pub(crate) fn deliver(message: u32, hwnd: HWND) {
    let info = MOUSEHOOKSTRUCT { hwnd, ..Default::default() };
    unsafe {
        proc(HC_ACTION as i32, WPARAM(message as usize), LPARAM(&info as *const MOUSEHOOKSTRUCT as isize));
    }
}

/// 測試：照系統的呼叫方式把一則按鍵訊息交給 hook 程序；`remove` 是 PM_REMOVE（真的取出）或 PM_NOREMOVE（只看）。
#[cfg(test)]
pub(crate) fn deliver_key(message: u32, vk: u32, remove: bool, hwnd: HWND) {
    use windows::Win32::UI::Input::KeyboardAndMouse::{MapVirtualKeyW, MAPVK_VK_TO_VSC};
    let scan = unsafe { MapVirtualKeyW(vk, MAPVK_VK_TO_VSC) } as isize;
    let msg = MSG { hwnd, message, wParam: WPARAM(vk as usize), lParam: LPARAM(1 | scan << 16), ..Default::default() };
    unsafe {
        key_proc(HC_ACTION as i32, WPARAM(remove as usize), LPARAM(&msg as *const MSG as isize));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn chromium_windows_are_recognised_by_class() {
        for class in ["Chrome_WidgetWin_0", "Chrome_WidgetWin_1", "Chrome_WidgetWin_12"] {
            assert!(chromium_class(class), "{class}");
        }
        for class in [
            "Chrome_WidgetWin_",
            "Chrome_RenderWidgetHostHWND",
            "Notepad",
            "RichEditD2DPT",
            "MozillaWindowClass",
            "chrome_widgetwin_1",
            "Chrome_WidgetWin_1x",
        ] {
            assert!(!chromium_class(class), "{class}");
        }
    }

    #[test]
    fn button_presses_only() {
        assert!(button_down(WM_LBUTTONDOWN) && button_down(WM_RBUTTONDOWN) && button_down(WM_XBUTTONDBLCLK));
        use windows::Win32::UI::WindowsAndMessaging::{WM_LBUTTONUP, WM_MOUSEMOVE, WM_MOUSEWHEEL, WM_NCLBUTTONDOWN};
        for m in [WM_MOUSEMOVE, WM_LBUTTONUP, WM_MOUSEWHEEL, WM_NCLBUTTONDOWN] {
            assert!(!button_down(m), "{m:#x}");
        }
    }
}
