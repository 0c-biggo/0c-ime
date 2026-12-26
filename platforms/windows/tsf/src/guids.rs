//! COM 與 TSF 的識別碼。改了 CLSID 等於換一個輸入法，安裝程式與註冊都要一起改。
//! 靈犀注音與靈犀字根是兩個 text service（common 的 product.rs），可以載入同一個應用程式，沒有一個 GUID 相同。
use windows_core::GUID;

/// text service 的 CLSID（InprocServer32）。發布後不能改；與 internal/product 的 WindowsCLSID 相同。
#[cfg(not(feature = "zigen"))]
pub const CLSID_TIP: GUID = GUID::from_u128(0x138c35d0_7f08_4cef_ba90_c34c16301528);
#[cfg(feature = "zigen")]
pub const CLSID_TIP: GUID = GUID::from_u128(0x21d8866a_6beb_4ea0_a9cc_0e87bf3808d3);
/// 語言 profile：zh-TW 底下的「靈犀注音」。
#[cfg(not(feature = "zigen"))]
pub const GUID_PROFILE: GUID = GUID::from_u128(0xef62f743_9855_4c94_a658_1f0f98b7b840);
/// 靈犀字根的各種輸入法。發布後不能改。
#[cfg(feature = "zigen")]
pub const GUID_PROFILE_CANGJIE: GUID = GUID::from_u128(0x41e9d178_6c91_4544_be81_5aaf7329cd78);
#[cfg(feature = "zigen")]
pub const GUID_PROFILE_QUICK: GUID = GUID::from_u128(0x6cd813aa_2767_4b7b_9fa9_8aad75f7fffc);
#[cfg(feature = "zigen")]
pub const GUID_PROFILE_ARRAY: GUID = GUID::from_u128(0x38eaefb1_89f4_4c9b_b582_54fab2dfb306);
#[cfg(feature = "zigen")]
pub const GUID_PROFILE_DAYI: GUID = GUID::from_u128(0x2f728152_db2c_43c5_adbd_2f8d91637e9d);
#[cfg(feature = "zigen")]
pub const GUID_PROFILE_LINGMI: GUID = GUID::from_u128(0x82f80712_cbe4_4461_a8f2_4452ef32cf6d);
#[cfg(feature = "zigen")]
pub const GUID_PROFILE_TABLE: GUID = GUID::from_u128(0x345d4044_d810_46e4_9eb4_9c25d908cb8c);

/// 兩套各自提供、但意思相同的識別碼：靈犀字根的換掉第一段。顯示屬性是宿主拿 GUID 回頭問 text service 的，
/// 同一個 GUID 會問到另一套的 DLL。
pub const fn own(id: u128) -> GUID {
    GUID::from_u128(if zuin_win_common::product::ZIGEN { id ^ 0x7cbdbba4 << 96 } else { id })
}

/// 組字區的顯示屬性（底線）。
pub const GUID_DISPLAY_ATTR_INPUT: GUID = own(0xa6ca2572_a961_4492_975f_29a4ebb7c312);

pub const GUID_DISPLAY_ATTR_LOCKED: GUID = own(0x7a4b5f38_7c42_4315_95b8_6b29f72c5b3b);
pub const GUID_DISPLAY_ATTR_CORRECTED: GUID =
    own(0x923cdd42_5c7e_4781_8fbe_12232f607742);
/// 加詞標示（#123）。
pub const GUID_DISPLAY_ATTR_MARKED: GUID = own(0x7f850af6_4e7a_4b41_a24f_baeca02ce683);
/// 中英混打時按空白會組成中文的數字（#162）。
pub const GUID_DISPLAY_ATTR_READING: GUID = own(0xcbedd798_5d14_4f4d_9917_26b934dfa003);
/// 游標所在的字（#394）：同上四種的外觀，屬性改成 TF_ATTR_TARGET_CONVERTED（比照微軟注音）。
pub const GUID_DISPLAY_ATTR_INPUT_TARGET: GUID =
    own(0xac9148f5_fc4a_44fa_82a0_d55480b1555d);
pub const GUID_DISPLAY_ATTR_LOCKED_TARGET: GUID =
    own(0x1ff0693e_26ab_4326_b0aa_e9729078e57f);
pub const GUID_DISPLAY_ATTR_CORRECTED_TARGET: GUID =
    own(0x3a6cb9b5_ec18_4bb2_b782_226ba45a988d);
pub const GUID_DISPLAY_ATTR_READING_TARGET: GUID =
    own(0x0ed0f49b_bd35_4ce4_b1fb_549e401e91b5);

/// zh-TW。
pub const LANGID: u16 = 0x0404;
