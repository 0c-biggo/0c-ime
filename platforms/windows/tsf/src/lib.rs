//! Zuin 注音的 Windows TSF text service（docs/19）。
//!
//! 這個 DLL 會被載入每一個有文字輸入的應用程式，是全專案出錯代價最高的程式。它只做三件事：
//! 實作 TSF 要求的 COM 介面、把按鍵送進 named pipe、依快照更新組字區與提交文字。
//! 不含繪圖、不含非同步執行環境。每個 COM 入口都以 catch_unwind 攔 panic：攔到就回傳錯誤碼
//! 並退回放行按鍵，未攔截的 panic 會終止宿主應用程式。
#![allow(non_snake_case)]

use std::ffi::c_void;
use std::sync::atomic::{AtomicIsize, AtomicUsize, Ordering};

use windows::Win32::Foundation::{CLASS_E_CLASSNOTAVAILABLE, E_FAIL, E_POINTER, HMODULE, S_FALSE, S_OK};
use windows::Win32::System::LibraryLoader::DisableThreadLibraryCalls;
use windows::Win32::System::SystemServices::DLL_PROCESS_ATTACH;
use windows_core::{ComObject, Interface, BOOL, GUID, HRESULT};

mod candidate;
mod caps;
mod caret;
mod click;
mod context;
mod cuas;
mod displayattr;
mod edit;
mod factory;
mod guids;
mod ipc;
mod keys;
mod kind;
mod langbar;
mod layout;
mod log;
mod msctf;
mod privacy;
mod register;
mod replaced;
mod service;
mod session;
mod ui;
mod uielement;

/// 共用 ZUIN_TEST_HOTKEY_PIPE 引擎的測試要互斥（#66）：它們會改引擎全域的「輸出簡體字」設定，平行執行會互相看到對方的切換。
/// 整個測試期間持有；前一個測試 panic 留下的毒化不影響後面的測試。
#[cfg(test)]
pub(crate) fn hotkey_engine_lock() -> std::sync::MutexGuard<'static, ()> {
    static LOCK: std::sync::Mutex<()> = std::sync::Mutex::new(());
    LOCK.lock().unwrap_or_else(|e| e.into_inner())
}

static DLL_INSTANCE: AtomicIsize = AtomicIsize::new(0);
/// 活著的 COM 物件（TextService、ClassFactory、edit session、顯示屬性物件）與 LockServer 的數量；
/// 都是零時 DLL 才可卸載。每個 `#[implement]` 的型別都要在建構時加、Drop 時減。
static LIVE_OBJECTS: AtomicUsize = AtomicUsize::new(0);

pub(crate) fn dll_instance() -> HMODULE {
    HMODULE(DLL_INSTANCE.load(Ordering::Relaxed) as *mut c_void)
}

pub(crate) fn object_created() {
    LIVE_OBJECTS.fetch_add(1, Ordering::Relaxed);
}

pub(crate) fn object_destroyed() {
    LIVE_OBJECTS.fetch_sub(1, Ordering::Relaxed);
}

/// 攔截 panic：COM 邊界不得 unwind。給 `#[implement]` 的介面方法用（回傳 Result）。
pub(crate) fn guarded<T, F: FnOnce() -> windows_core::Result<T>>(what: &str, f: F) -> windows_core::Result<T> {
    match std::panic::catch_unwind(std::panic::AssertUnwindSafe(f)) {
        Ok(r) => r,
        Err(_) => {
            log::log(&format!("panic 已攔截：{}", what));
            Err(E_FAIL.into())
        }
    }
}

/// 攔截 panic：DLL 匯出用（回傳 HRESULT）。
pub(crate) fn guard<F: FnOnce() -> HRESULT>(what: &str, f: F) -> HRESULT {
    match std::panic::catch_unwind(std::panic::AssertUnwindSafe(f)) {
        Ok(hr) => hr,
        Err(_) => {
            log::log(&format!("panic 已攔截：{}", what));
            E_FAIL
        }
    }
}

#[no_mangle]
pub extern "system" fn DllMain(instance: HMODULE, reason: u32, _reserved: *mut c_void) -> BOOL {
    if reason == DLL_PROCESS_ATTACH {
        DLL_INSTANCE.store(instance.0 as isize, Ordering::Relaxed);
        unsafe {
            let _ = DisableThreadLibraryCalls(instance);
        }
    }
    BOOL(1)
}

#[no_mangle]
pub extern "system" fn DllGetClassObject(rclsid: *const GUID, riid: *const GUID, ppv: *mut *mut c_void) -> HRESULT {
    log::install_panic_hook();
    guard("DllGetClassObject", || unsafe {
        if ppv.is_null() || rclsid.is_null() || riid.is_null() {
            return E_POINTER;
        }
        *ppv = std::ptr::null_mut();
        if *rclsid != guids::CLSID_TIP {
            return CLASS_E_CLASSNOTAVAILABLE;
        }
        let factory: windows_core::IUnknown = ComObject::new(factory::ClassFactory::new()).into_interface();
        factory.query(riid, ppv)
    })
}

#[no_mangle]
pub extern "system" fn DllCanUnloadNow() -> HRESULT {
    if LIVE_OBJECTS.load(Ordering::Relaxed) == 0 {
        S_OK
    } else {
        S_FALSE
    }
}

#[no_mangle]
pub extern "system" fn DllRegisterServer() -> HRESULT {
    log::install_panic_hook();
    guard("DllRegisterServer", || match register::register() {
        Ok(()) => S_OK,
        Err(e) => {
            log::log(&format!("註冊失敗：{}", e));
            e.code()
        }
    })
}

/// 註冊內容（register.rs 的 registration_spec，UTF-8、以 NUL 結尾）。打包程式（scripts/package_windows.py）載入 DLL 讀它，
/// 算出 release.json 的 `tsf_registration` 指紋（#294）。不碰 COM 與登錄。
#[no_mangle]
pub extern "system" fn ZcRegistrationSpec() -> *const u8 {
    static SPEC: std::sync::OnceLock<Vec<u8>> = std::sync::OnceLock::new();
    SPEC.get_or_init(|| {
        let mut v = register::registration_spec().into_bytes();
        v.push(0);
        v
    })
    .as_ptr()
}

#[no_mangle]
pub extern "system" fn DllUnregisterServer() -> HRESULT {
    guard("DllUnregisterServer", || match register::unregister() {
        Ok(()) => S_OK,
        Err(e) => {
            log::log(&format!("取消註冊失敗：{}", e));
            e.code()
        }
    })
}
