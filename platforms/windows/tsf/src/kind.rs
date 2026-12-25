//! 輸入法的種類。靈犀注音只有注音；靈犀字根的倉頡、速成是同一個 CLSID 的兩個語言 profile，啟用的是哪一個決定請引擎開
//! 哪一種 session。
use windows::Win32::UI::TextServices::{GUID_TFCAT_TIP_KEYBOARD, TF_INPUTPROCESSORPROFILE};
use windows_core::GUID;

use crate::guids::CLSID_TIP;
use crate::register::PROFILES;

#[allow(dead_code)] // 每一套只用到自己的那幾種
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    Zhuyin,
    Cangjie,
    Quick,
}

/// 還不知道啟用的是哪一個 profile 時。
impl Default for Kind {
    fn default() -> Kind {
        PROFILES[0].2
    }
}

impl Kind {
    /// 不是這一套的 profile 時為 None。
    pub fn of_profile(clsid: &GUID, profile: &GUID) -> Option<Kind> {
        if *clsid != CLSID_TIP {
            return None;
        }
        PROFILES.into_iter().find_map(|(guid, _, kind)| (guid == *profile).then_some(kind))
    }

    /// 這個執行緒目前啟用的 profile；問不到或不是這一套時為 None。
    pub fn active() -> Option<Kind> {
        let mgr = crate::msctf::create_profile_mgr().ok()?;
        let mut profile = TF_INPUTPROCESSORPROFILE::default();
        unsafe { mgr.GetActiveProfile(&GUID_TFCAT_TIP_KEYBOARD, &mut profile) }.ok()?;
        Kind::of_profile(&profile.clsid, &profile.guidProfile)
    }

    /// open 請求的 kind。注音不帶，和舊外殼相同。
    pub fn wire(self) -> Option<&'static str> {
        match self {
            Kind::Zhuyin => None,
            Kind::Cangjie => Some("cangjie"),
            Kind::Quick => Some("quick"),
        }
    }

    pub fn name(self) -> &'static str {
        match self {
            Kind::Zhuyin => "靈犀注音",
            Kind::Cangjie => "靈犀倉頡",
            Kind::Quick => "靈犀速成",
        }
    }

    /// 輸入指示器在中文模式的字。倉頡與速成的圖示相同，靠這個字分辨。
    pub fn indicator(self) -> &'static str {
        match self {
            Kind::Zhuyin => "中",
            Kind::Cangjie => "倉",
            Kind::Quick => "速",
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn profiles_choose_the_kind() {
        for (guid, name, kind) in PROFILES {
            assert_eq!(Kind::of_profile(&CLSID_TIP, &guid), Some(kind));
            assert_eq!(kind.name(), name);
            assert_eq!(Kind::of_profile(&guid, &guid), None, "別的輸入法");
        }
        assert_eq!(Kind::of_profile(&CLSID_TIP, &CLSID_TIP), None);
        assert_eq!([Kind::Zhuyin, Kind::Cangjie, Kind::Quick].map(Kind::wire), [None, Some("cangjie"), Some("quick")]);
        assert_eq!(Kind::default(), if zuin_win_common::product::ZIGEN { Kind::Cangjie } else { Kind::Zhuyin });
    }

    #[test]
    fn active_profile_can_be_read_without_com() {
        crate::msctf::create_profile_mgr().expect("TF_CreateInputProcessorProfiles");
        let _ = Kind::active();
    }
}
