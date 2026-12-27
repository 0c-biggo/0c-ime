//! 0c-ui：候選窗與 Tab 補全提示。跑在 Zuin 自己的行程，接收 TSF DLL 經 named pipe 送來的
//! UiMessage（候選、反白、頁碼、建議、游標矩形），在游標旁畫一個不搶焦點的視窗。
//! 每個使用者工作階段一個實例；由 DLL 在需要時啟動。
#![windows_subsystem = "windows"]

mod menu;
use zuin_ui::{candidate, retire};

use std::cell::Cell;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Instant;

use std::ffi::c_void;

use windows::Win32::Foundation::{
    CloseHandle, GetLastError, LocalFree, ERROR_ALREADY_EXISTS, HANDLE, HLOCAL, HWND, LPARAM,
    LRESULT, WPARAM,
};
use windows::Win32::Security::Authorization::{
    ConvertStringSecurityDescriptorToSecurityDescriptorW, SDDL_REVISION_1,
};
use windows::Win32::Security::{PSECURITY_DESCRIPTOR, SECURITY_ATTRIBUTES};
use windows::Win32::Storage::FileSystem::{ReadFile, PIPE_ACCESS_INBOUND};
use windows::Win32::System::LibraryLoader::GetModuleHandleW;
use windows::Win32::System::Pipes::{
    ConnectNamedPipe, CreateNamedPipeW, DisconnectNamedPipe, PIPE_READMODE_BYTE, PIPE_TYPE_BYTE,
    PIPE_UNLIMITED_INSTANCES, PIPE_WAIT,
};
use windows::Win32::System::Threading::CreateMutexW;
use windows::Win32::UI::HiDpi::{
    SetProcessDpiAwarenessContext, DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2,
};
use windows::Win32::UI::WindowsAndMessaging::{
    DefWindowProcW, DestroyWindow, DispatchMessageW, GetMessageW, IsWindowVisible, KillTimer,
    PostMessageW, PostQuitMessage, SetTimer, TranslateMessage, MSG, WM_APP, WM_CLOSE, WM_DESTROY,
    WM_ENDSESSION, WM_TIMER,
};
use windows_core::PCWSTR;
use zuin_win_common::{legacy_ui_pipe, pipe_sddl, product, ui_pipe, UiMessage, MAX_FRAME};

/// 呈現一則訊息：wparam 是連線的編號，lparam 是 UiMessage。
const WM_ZUIN_PRESENT: u32 = WM_APP + 1;
/// 連線斷了，wparam 是它的編號（WM_APP + 2 是 candidate 的 WM_ZUIN_REFLOW）。
const WM_ZUIN_GONE: u32 = WM_APP + 3;
/// 延後結束的計時器（candidate 的提示計時器是 0x0c01）。
const RETIRE_TIMER: usize = 0x0c02;

thread_local! {
    /// 最後一則呈現訊息的時間（視窗執行緒）。
    static LAST_PRESENT: Cell<Option<Instant>> = const { Cell::new(None) };
    /// 畫面上的候選窗是哪個連線、哪個宿主要的（視窗執行緒）。
    static SHOWN: Cell<Option<(usize, u32)>> = const { Cell::new(None) };
}

static NEXT_CONNECTION: AtomicUsize = AtomicUsize::new(1);

/// 結束要求（WM_CLOSE，升級交接見 zuin_ui::retire）：閒下來就關視窗結束，否則稍後再看。
unsafe fn retire(hwnd: HWND) {
    let since = LAST_PRESENT.with(|t| t.get()).map(|t| t.elapsed());
    if retire::ready_to_exit(IsWindowVisible(hwnd).as_bool(), since) {
        let _ = KillTimer(Some(hwnd), RETIRE_TIMER);
        let _ = DestroyWindow(hwnd);
    } else {
        SetTimer(Some(hwnd), RETIRE_TIMER, retire::RETIRE_POLL_MS, None);
    }
}

fn main() {
    unsafe {
        // 單一實例：第二個直接退出（DLL 在多個宿主同時啟動時會發生）。
        let mutex = CreateMutexW(None, false, product::UI_MUTEX);
        if mutex.is_err() || GetLastError() == ERROR_ALREADY_EXISTS {
            return;
        }
        let _ = SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
        let instance = GetModuleHandleW(None).unwrap_or_default();
        let class = product::WINDOW;
        candidate::register_class(instance.into(), class, Some(wndproc));
        let hwnd = candidate::create(instance.into(), class, None)
        .expect("建立候選窗");
        let hwnd_value = hwnd.0 as isize;
        std::thread::spawn(move || pipe_server(&ui_pipe(), HWND(hwnd_value as *mut c_void)));
        // 升級過渡期：仍載入中的舊版 DLL 連 zuin-ui 管道；呈現訊息格式相同，一併服務。
        if let Some(pipe) = legacy_ui_pipe() {
            std::thread::spawn(move || pipe_server(&pipe, HWND(hwnd_value as *mut c_void)));
        }
        // 輸入法選單：狀態查詢與白名單內的 0c-update 命令（#13）。
        std::thread::spawn(menu::server);
        // 自動更新元件被防毒軟體移除時重建或通知（#22）。
        std::thread::spawn(menu::watch_updater);
        let mut msg = MSG::default();
        while GetMessageW(&mut msg, None, 0, 0).as_bool() {
            let _ = TranslateMessage(&msg);
            DispatchMessageW(&msg);
        }
        // 正常結束（更新換版的 WM_CLOSE）在 DestroyWindow 的 WM_NCDESTROY 已經釋放過；登出（WM_ENDSESSION）不銷毀視窗
        // 就離開迴圈，這裡補上。D2D／DXGI 物件不能等 main 回傳後 ExitProcess 裡的 thread_local 解構（#371）。
        // 0c-ui 不使用 COM 套間（D2D、DirectWrite 不需要 CoInitialize），沒有 CoUninitialize 要排。
        candidate::release_theme();
    }
}

/// 管道伺服器：每個連線一條執行緒；每個訊框解成 UiMessage 後 PostMessage 給視窗執行緒。
fn pipe_server(pipe: &str, hwnd: HWND) {
    let name = zuin_win_common::wide(pipe);
    let sddl = zuin_win_common::wide(&pipe_sddl());
    loop {
        unsafe {
            let mut sd = PSECURITY_DESCRIPTOR::default();
            if ConvertStringSecurityDescriptorToSecurityDescriptorW(
                PCWSTR::from_raw(sddl.as_ptr()),
                SDDL_REVISION_1,
                &mut sd,
                None,
            )
            .is_err()
            {
                return;
            }
            let sa = SECURITY_ATTRIBUTES {
                nLength: std::mem::size_of::<SECURITY_ATTRIBUTES>() as u32,
                lpSecurityDescriptor: sd.0,
                bInheritHandle: false.into(),
            };
            let pipe = CreateNamedPipeW(
                PCWSTR::from_raw(name.as_ptr()),
                PIPE_ACCESS_INBOUND,
                PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT,
                PIPE_UNLIMITED_INSTANCES,
                1 << 16,
                1 << 16,
                0,
                Some(&sa),
            );
            let _ = LocalFree(Some(HLOCAL(sd.0)));
            if pipe.is_invalid() {
                std::thread::sleep(std::time::Duration::from_millis(500));
                continue;
            }
            if ConnectNamedPipe(pipe, None).is_err() {
                let _ = CloseHandle(pipe);
                continue;
            }
            let h = pipe.0 as isize;
            let hw = hwnd.0 as isize;
            std::thread::spawn(move || serve(HANDLE(h as *mut c_void), HWND(hw as *mut c_void)));
        }
    }
}

fn read_exact(h: HANDLE, buf: &mut [u8]) -> bool {
    let mut off = 0usize;
    while off < buf.len() {
        let mut n = 0u32;
        let r = unsafe { ReadFile(h, Some(&mut buf[off..]), Some(&mut n), None) };
        if r.is_err() || n == 0 {
            return false;
        }
        off += n as usize;
    }
    true
}

fn serve(h: HANDLE, hwnd: HWND) {
    let connection = NEXT_CONNECTION.fetch_add(1, Ordering::Relaxed);
    loop {
        let mut hdr = [0u8; 4];
        if !read_exact(h, &mut hdr) {
            break;
        }
        let n = u32::from_le_bytes(hdr);
        if n > MAX_FRAME {
            break;
        }
        let mut body = vec![0u8; n as usize];
        if !read_exact(h, &mut body) {
            break;
        }
        if let Ok(m) = serde_json::from_slice::<UiMessage>(&body) {
            let boxed = Box::into_raw(Box::new(m));
            unsafe {
                if PostMessageW(
                    Some(hwnd),
                    WM_ZUIN_PRESENT,
                    WPARAM(connection),
                    LPARAM(boxed as isize),
                )
                .is_err()
                {
                    drop(Box::from_raw(boxed));
                }
            }
        }
    }
    unsafe {
        let _ = PostMessageW(Some(hwnd), WM_ZUIN_GONE, WPARAM(connection), LPARAM(0));
        let _ = DisconnectNamedPipe(h);
        let _ = CloseHandle(h);
    }
}


unsafe extern "system" fn wndproc(hwnd: HWND, msg: u32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
    match msg {
        WM_ZUIN_PRESENT => {
            let m = Box::from_raw(lparam.0 as *mut UiMessage);
            LAST_PRESENT.with(|t| t.set(Some(Instant::now())));
            if m.show {
                SHOWN.set(Some((wparam.0, m.owner)));
            }
            candidate::present(hwnd, *m);
            LRESULT(0)
        }
        // 程式在選字途中被強制結束或當掉，沒有機會叫我們收起候選窗。
        WM_ZUIN_GONE => {
            if let Some((_, owner)) = SHOWN.get().filter(|(connection, _)| *connection == wparam.0) {
                SHOWN.set(None);
                candidate::present(hwnd, UiMessage { owner, ..Default::default() });
            }
            LRESULT(0)
        }
        WM_CLOSE => {
            retire(hwnd);
            LRESULT(0)
        }
        WM_TIMER if wparam.0 == RETIRE_TIMER => {
            retire(hwnd);
            LRESULT(0)
        }
        WM_ENDSESSION | WM_DESTROY => {
            PostQuitMessage(0);
            LRESULT(0)
        }
        _ => candidate::handle(hwnd, msg, wparam, lparam)
            .unwrap_or_else(|| DefWindowProcW(hwnd, msg, wparam, lparam)),
    }
}
