//! 輸入法的種類。靈犀注音只有注音；靈犀字根的倉頡、速成、行列、大易、靈米與自訂碼表是同一個 CLSID 的六個語言 profile，
//! 啟用的是哪一個決定請引擎開哪一種 session。
use windows::Win32::UI::TextServices::{GUID_TFCAT_TIP_KEYBOARD, TF_INPUTPROCESSORPROFILE};
use windows_core::GUID;
use zuin_win_common::product::NAME;

use crate::guids::CLSID_TIP;
use crate::register::PROFILES;

#[allow(dead_code)] // 每一套只用到自己的那幾種
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    Zhuyin,
    Cangjie,
    Quick,
    Array,
    Dayi,
    Lingmi,
    Table,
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
            Kind::Array => Some("array"),
            Kind::Dayi => Some("dayi"),
            Kind::Lingmi => Some("lingmi"),
            Kind::Table => Some("table"),
        }
    }

    pub fn name(self) -> &'static str {
        match self {
            Kind::Zhuyin => "靈犀注音",
            Kind::Cangjie => "靈犀倉頡",
            Kind::Quick => "靈犀速成",
            Kind::Array => "靈犀行列",
            Kind::Dayi => "靈犀大易",
            Kind::Lingmi => "靈米",
            Kind::Table => "靈犀自訂碼表",
        }
    }

    /// 碼表由使用者下載或匯入：沒有碼表時打不出字。
    pub fn needs_table(self) -> bool {
        matches!(self, Kind::Dayi | Kind::Lingmi | Kind::Table)
    }

    /// 0.9.8 之後才有的種類：註冊成預設不啟用，更新時才不會自己出現在使用者的清單（register.rs）。
    pub fn disabled_by_default(self) -> bool {
        matches!(self, Kind::Array | Kind::Dayi | Kind::Lingmi | Kind::Table)
    }

    /// 引擎開不了時的提示。要匯入碼表的種類和 internal/product 的 NoTable 是同一句。
    pub fn unavailable_notice(self) -> String {
        if self == Kind::Dayi {
            format!("{}沒有可用的碼表，請到「{NAME}設定」下載", self.name())
        } else if self.needs_table() {
            format!("{}沒有可用的碼表，請到「{NAME}設定」匯入", self.name())
        } else {
            format!("{}無法使用", self.name())
        }
    }

    /// 清單上的圖示是 DLL 的第幾個（build.rs 的順序）。0 是品牌圖示：檔案總管顯示的也是它，靈犀注音直接用。
    /// 新的種類接在最後：更新後還沒重新註冊時，已經寫進登錄的索引要照樣對得上。
    pub fn icon(self) -> u32 {
        match self {
            Kind::Zhuyin => 0,
            Kind::Cangjie => 1,
            Kind::Quick => 2,
            Kind::Lingmi => 3,
            Kind::Table => 4,
            Kind::Array => 5,
            Kind::Dayi => 6,
        }
    }

    /// 輸入指示器在中文模式的字。
    pub fn indicator(self) -> &'static str {
        match self {
            Kind::Zhuyin => "中",
            Kind::Cangjie => "倉",
            Kind::Quick => "速",
            Kind::Array => "列",
            Kind::Dayi => "易",
            Kind::Lingmi => "米",
            Kind::Table => "自",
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
        assert_eq!(
            [Kind::Zhuyin, Kind::Cangjie, Kind::Quick, Kind::Array, Kind::Dayi, Kind::Lingmi, Kind::Table].map(Kind::wire),
            [None, Some("cangjie"), Some("quick"), Some("array"), Some("dayi"), Some("lingmi"), Some("table")]
        );
        assert_eq!(Kind::default(), if zuin_win_common::product::ZIGEN { Kind::Cangjie } else { Kind::Zhuyin });
    }

    // 兩句的全文由 internal/product 的 windows_test.go 與 NoTable 核對。
    #[test]
    #[cfg(feature = "zigen")]
    fn missing_table_says_where_to_import() {
        assert_eq!(Kind::Lingmi.unavailable_notice(), "靈米沒有可用的碼表，請到「靈犀字根設定」匯入");
        assert_eq!(Kind::Table.unavailable_notice(), "靈犀自訂碼表沒有可用的碼表，請到「靈犀字根設定」匯入");
        assert_eq!(Kind::Quick.unavailable_notice(), "靈犀速成無法使用");
        // 碼表內建，不能叫使用者去匯入。
        assert_eq!(Kind::Array.unavailable_notice(), "靈犀行列無法使用");
        assert_eq!(Kind::Dayi.unavailable_notice(), "靈犀大易沒有可用的碼表，請到「靈犀字根設定」下載");
    }

    /// 倉頡、速成在 0.9.8 註冊時沒有設預設不啟用，更新時補設會關掉已經在用的人（新安裝才設，見 register.rs）；其他的都要設。
    #[test]
    #[cfg(feature = "zigen")]
    fn only_the_first_release_kinds_are_enabled_by_default() {
        let enabled: Vec<Kind> = PROFILES.iter().map(|p| p.2).filter(|k| !k.disabled_by_default()).collect();
        assert_eq!(enabled, [Kind::Cangjie, Kind::Quick]);
    }

    #[test]
    fn active_profile_can_be_read_without_com() {
        crate::msctf::create_profile_mgr().expect("TF_CreateInputProcessorProfiles");
        let _ = Kind::active();
    }
}
