//! #477：只有主動切回注音時才試著解除 Caps Lock。TSF 的 OnActivated 不含選取原因，
//! 切視窗、啟動和使用者改選輸入法無從區分，不能在那裡送鍵。
use windows::Win32::Foundation::HWND;
use windows::Win32::System::Threading::GetCurrentThreadId;
use windows::Win32::UI::Input::KeyboardAndMouse::{
    GetAsyncKeyState, GetKeyState, SendInput, INPUT, INPUT_0, INPUT_KEYBOARD, KEYBDINPUT, KEYEVENTF_KEYUP,
    VIRTUAL_KEY, VK_CAPITAL, VK_CONTROL, VK_LCONTROL, VK_LWIN, VK_MENU, VK_RCONTROL, VK_RWIN, VK_SHIFT, VK_SPACE,
};
use windows::Win32::UI::WindowsAndMessaging::{GetForegroundWindow, GetWindowThreadProcessId};

/// 保留切換時的前景視窗。Ctrl＋Space 熱鍵觸發時通常還按著 Ctrl，等原來的按鍵放開；
/// 若換欄位、失焦或已有別的按鍵，外殼直接忘掉這次要求，絕不攔下按鍵或等候送鍵結果。
#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub struct Unlock(HWND);

impl Unlock {
    pub fn foreground() -> Option<Self> {
        unsafe {
            let hwnd = GetForegroundWindow();
            (!hwnd.0.is_null() && GetWindowThreadProcessId(hwnd, None) == GetCurrentThreadId()).then_some(Self(hwnd))
        }
    }

    pub fn release(self, vk: u32) -> Option<Self> {
        if [VK_CONTROL, VK_LCONTROL, VK_RCONTROL, VK_SPACE].iter().any(|key| key.0 as u32 == vk) {
            return self.attempt(true);
        }
        None
    }

    pub fn attempt(self, hotkey: bool) -> Option<Self> {
        self.check(
            Self::foreground(),
            hotkey,
            crate::keys::caps_lock_on(),
            |key| unsafe { GetKeyState(key.0 as i32) < 0 || GetAsyncKeyState(key.0 as i32) < 0 },
            |events| unsafe { SendInput(events, std::mem::size_of::<INPUT>() as i32) },
        )
    }

    fn check(
        self,
        foreground: Option<Self>,
        hotkey: bool,
        locked: bool,
        down: impl Fn(VIRTUAL_KEY) -> bool,
        send: impl FnMut(&[INPUT]) -> u32,
    ) -> Option<Self> {
        if foreground != Some(self) || !locked || [VK_CAPITAL, VK_SHIFT, VK_MENU, VK_LWIN, VK_RWIN].into_iter().any(&down) {
            return None;
        }
        if down(VK_CONTROL) || down(VK_SPACE) {
            return hotkey.then_some(self);
        }
        send_pair(send);
        None
    }
}

// SetKeyboardState 只改當前執行緒。成對交給 SendInput，失敗不重試按下（避免反向鎖上）；
// 只送進按下時補一次放開。沿用 #173 的實際鎖定狀態同步，不預判成功，也不再切換模式。
fn send_pair(mut send: impl FnMut(&[INPUT]) -> u32) {
    let key = |flags| INPUT {
        r#type: INPUT_KEYBOARD,
        Anonymous: INPUT_0 {
            ki: KEYBDINPUT {
                wVk: VK_CAPITAL,
                dwFlags: flags,
                ..Default::default()
            },
        },
    };
    let events = [key(Default::default()), key(KEYEVENTF_KEYUP)];
    if send(&events) == 1 {
        send(&events[1..]);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn caps_off_requires_same_foreground_lock_and_unmodified_key() {
        let request = Unlock(HWND(1 as _));
        let skip = |_: &[INPUT]| panic!("不應送鍵");
        assert_eq!(request.check(None, false, true, |_| false, skip), None);
        assert_eq!(request.check(Some(Unlock(HWND(2 as _))), false, true, |_| false, skip), None);
        assert_eq!(request.check(Some(request), false, false, |_| false, skip), None);
        for vk in [VK_CAPITAL, VK_MENU, VK_LWIN, VK_RWIN, VK_SHIFT, VK_CONTROL, VK_SPACE] {
            assert_eq!(request.check(Some(request), false, true, |k| k == vk, skip), None);
        }
        for vk in [VK_CONTROL, VK_SPACE] {
            let waiting = request.check(Some(request), true, true, |k| k == vk, skip);
            assert_eq!(waiting, Some(request));
            let mut calls = 0;
            let sent = waiting.unwrap().check(Some(request), true, true, |_| false, |_| { calls += 1; 2 });
            assert_eq!(sent, None);
            assert_eq!(calls, 1);
        }
    }

    #[test]
    fn caps_off_never_retries_a_press_on_failure() {
        for count in [0, 1, 2] {
            let mut calls = Vec::new();
            send_pair(|events| {
                let mut keys = Vec::new();
                for event in events {
                    assert_eq!(event.r#type, INPUT_KEYBOARD);
                    let key = unsafe { event.Anonymous.ki };
                    assert_eq!(key.wVk, VK_CAPITAL);
                    keys.push(key.dwFlags == KEYEVENTF_KEYUP);
                }
                calls.push(keys);
                count
            });
            let mut expected = vec![vec![false, true]];
            if count == 1 {
                expected.push(vec![true]);
            }
            assert_eq!(calls, expected);
        }
    }
}
