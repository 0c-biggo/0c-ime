//! Zuin 的 COM 識別碼。改了 CLSID 等於換一個輸入法，安裝程式與註冊都要一起改。
use windows_core::GUID;

/// text service 的 CLSID（InprocServer32）。
pub const CLSID_ZUIN: GUID = GUID::from_u128(0x138c35d0_7f08_4cef_ba90_c34c16301528);
/// 語言 profile：zh-TW 底下的「靈犀注音」。
pub const GUID_PROFILE: GUID = GUID::from_u128(0xef62f743_9855_4c94_a658_1f0f98b7b840);
/// 組字區的顯示屬性（底線）。
pub const GUID_DISPLAY_ATTR_INPUT: GUID = GUID::from_u128(0xa6ca2572_a961_4492_975f_29a4ebb7c312);

pub const GUID_DISPLAY_ATTR_LOCKED: GUID = GUID::from_u128(0x7a4b5f38_7c42_4315_95b8_6b29f72c5b3b);
pub const GUID_DISPLAY_ATTR_CORRECTED: GUID =
    GUID::from_u128(0x923cdd42_5c7e_4781_8fbe_12232f607742);
/// 加詞標示（#123）。
pub const GUID_DISPLAY_ATTR_MARKED: GUID = GUID::from_u128(0x7f850af6_4e7a_4b41_a24f_baeca02ce683);
/// 中英混打時按空白會組成中文的數字（#162）。
pub const GUID_DISPLAY_ATTR_READING: GUID = GUID::from_u128(0xcbedd798_5d14_4f4d_9917_26b934dfa003);
/// 游標所在的字（#394）：同上四種的外觀，屬性改成 TF_ATTR_TARGET_CONVERTED（比照微軟注音）。
pub const GUID_DISPLAY_ATTR_INPUT_TARGET: GUID =
    GUID::from_u128(0xac9148f5_fc4a_44fa_82a0_d55480b1555d);
pub const GUID_DISPLAY_ATTR_LOCKED_TARGET: GUID =
    GUID::from_u128(0x1ff0693e_26ab_4326_b0aa_e9729078e57f);
pub const GUID_DISPLAY_ATTR_CORRECTED_TARGET: GUID =
    GUID::from_u128(0x3a6cb9b5_ec18_4bb2_b782_226ba45a988d);
pub const GUID_DISPLAY_ATTR_READING_TARGET: GUID =
    GUID::from_u128(0x0ed0f49b_bd35_4ce4_b1fb_549e401e91b5);

/// zh-TW。
pub const LANGID: u16 = 0x0404;
pub const DESCRIPTION: &str = "靈犀注音";
