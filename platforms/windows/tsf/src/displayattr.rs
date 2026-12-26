//! 組字區五種顯示屬性：一般細實線、使用者選字粗實線、自動修正點線、加詞標示（#123）的反白粗線，
//! 以及中英混打時按空白會組成中文的數字（#162）的灰字灰點線。
//! 前三種沿用宿主文字與背景色；標示用系統的選取色（COLOR_HIGHLIGHT／COLOR_HIGHLIGHTTEXT），
//! 讀音數字用系統的灰字色（COLOR_GRAYTEXT），適應深色與高對比主題。
//!
//! 游標所在的字（#394）：除了加詞標示，另有一份外觀相同、屬性（bAttr）改成 TF_ATTR_TARGET_CONVERTED 的版本。
//! 比照微軟注音經系統相容層（CUAS）給 IMM32 程式（Excel）的組字屬性與分段（見 `style_ranges`）：以前整段都是
//! ATTR_INPUT、注音整串一段，跟微軟注音不同。游標字的屬性只在 Excel 標（`current_look`，#416：Qt 程式把它畫成黑框）。
use std::cell::Cell;

use windows::Win32::Foundation::COLORREF;
use windows::Win32::Graphics::Gdi::{GetSysColor, COLOR_GRAYTEXT, COLOR_HIGHLIGHT, COLOR_HIGHLIGHTTEXT};
use windows::Win32::UI::TextServices::{
    IEnumTfDisplayAttributeInfo, IEnumTfDisplayAttributeInfo_Impl, ITfDisplayAttributeInfo,
    ITfDisplayAttributeInfo_Impl, TF_ATTR_CONVERTED, TF_ATTR_INPUT, TF_ATTR_TARGET_CONVERTED,
    TF_CT_COLORREF, TF_DA_COLOR, TF_DA_COLOR_0, TF_DISPLAYATTRIBUTE, TF_LS_DOT, TF_LS_SOLID,
};
use windows_core::{implement, ComObject, BSTR, GUID};

use crate::guids::{
    GUID_DISPLAY_ATTR_CORRECTED, GUID_DISPLAY_ATTR_CORRECTED_TARGET, GUID_DISPLAY_ATTR_INPUT,
    GUID_DISPLAY_ATTR_INPUT_TARGET, GUID_DISPLAY_ATTR_LOCKED, GUID_DISPLAY_ATTR_LOCKED_TARGET,
    GUID_DISPLAY_ATTR_MARKED, GUID_DISPLAY_ATTR_READING, GUID_DISPLAY_ATTR_READING_TARGET,
};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    Input,
    Locked,
    Corrected,
    /// 組字中用 Shift＋←／→ 標示、要加入詞庫的範圍（核心樣式 marked，#123）。
    Marked,
    /// 中英混打時照字面顯示、按空白會組成中文的數字（核心樣式 reading，#162）。
    Reading,
    /// 以下四種是上面同名種類在游標所在那個字的版本（#394）：外觀相同，bAttr 是 TF_ATTR_TARGET_CONVERTED。
    InputTarget,
    LockedTarget,
    CorrectedTarget,
    ReadingTarget,
}
/// 順序就是 atom 陣列與屬性列舉的順序；新種類加在最後，舊的位置不變。
pub const KINDS: [Kind; 9] = [
    Kind::Input,
    Kind::Locked,
    Kind::Corrected,
    Kind::Marked,
    Kind::Reading,
    Kind::InputTarget,
    Kind::LockedTarget,
    Kind::CorrectedTarget,
    Kind::ReadingTarget,
];
impl Kind {
    pub fn guid(self) -> GUID {
        match self {
            Self::Input => GUID_DISPLAY_ATTR_INPUT,
            Self::Locked => GUID_DISPLAY_ATTR_LOCKED,
            Self::Corrected => GUID_DISPLAY_ATTR_CORRECTED,
            Self::Marked => GUID_DISPLAY_ATTR_MARKED,
            Self::Reading => GUID_DISPLAY_ATTR_READING,
            Self::InputTarget => GUID_DISPLAY_ATTR_INPUT_TARGET,
            Self::LockedTarget => GUID_DISPLAY_ATTR_LOCKED_TARGET,
            Self::CorrectedTarget => GUID_DISPLAY_ATTR_CORRECTED_TARGET,
            Self::ReadingTarget => GUID_DISPLAY_ATTR_READING_TARGET,
        }
    }
    /// 游標所在那個字用的種類。加詞標示本身就是 TF_ATTR_TARGET_CONVERTED，不變。
    pub fn target(self) -> Kind {
        match self {
            Self::Input => Self::InputTarget,
            Self::Locked => Self::LockedTarget,
            Self::Corrected => Self::CorrectedTarget,
            Self::Reading => Self::ReadingTarget,
            other => other,
        }
    }
    /// 外觀依據的種類（游標字的版本對應回原本的種類）。
    fn base(self) -> Kind {
        match self {
            Self::InputTarget => Self::Input,
            Self::LockedTarget => Self::Locked,
            Self::CorrectedTarget => Self::Corrected,
            Self::ReadingTarget => Self::Reading,
            other => other,
        }
    }
    pub fn index(self) -> usize {
        self as usize
    }
    fn description(self) -> String {
        let what = match self {
            Self::Input => "組字",
            Self::Locked => "已選字",
            Self::Corrected => "自動修正",
            Self::Marked => "加入詞庫的範圍",
            Self::Reading => "按空白會變成中文的數字",
            Self::InputTarget => "組字（游標所在的字）",
            Self::LockedTarget => "已選字（游標所在的字）",
            Self::CorrectedTarget => "自動修正（游標所在的字）",
            Self::ReadingTarget => "按空白會變成中文的數字（游標所在的字）",
        };
        format!("{}：{what}", zuin_win_common::product::NAME)
    }
    fn attributes(self) -> TF_DISPLAYATTRIBUTE {
        let base = self.base();
        let mut da = base.base_attributes();
        if base != self {
            da.bAttr = TF_ATTR_TARGET_CONVERTED;
        }
        da
    }
    fn base_attributes(self) -> TF_DISPLAYATTRIBUTE {
        let color = |index| TF_DA_COLOR {
            r#type: TF_CT_COLORREF,
            Anonymous: TF_DA_COLOR_0 { cr: COLORREF(unsafe { GetSysColor(index) }) },
        };
        if self == Self::Reading {
            // 比照常見注音輸入法：數字畫成灰字、灰色點線底線，看得出還沒定案（讀音 ㄉㄢ 由候選窗顯示）。
            // 會畫文字色的宿主（記事本）是灰字；只畫底線的宿主（WPF、Chromium）至少是灰色點線，
            // 和自動修正的黑色點線分得開。
            return TF_DISPLAYATTRIBUTE {
                crText: color(COLOR_GRAYTEXT),
                crLine: color(COLOR_GRAYTEXT),
                lsStyle: TF_LS_DOT,
                bAttr: TF_ATTR_INPUT,
                ..Default::default()
            };
        }
        if self == Self::Marked {
            // 反白（系統選取色）加上選取色的粗底線：會畫背景的宿主（記事本、Word）反白，只畫底線的宿主
            // （WPF、Chromium）也看得出和已選字（黑色粗線）不同。顏色在查詢時才讀系統設定，跟著主題與高對比；
            // 用 COLORREF 而不是 TF_CT_SYSCOLOR：實測 Edge 與 WPF 對 TF_CT_SYSCOLOR 什麼都不畫，
            // 換成 COLORREF 後底線才變成選取色（兩者都不畫背景色）。底線用點線：WPF、Chromium 只看底線，
            // 實心粗線跟平常組字的底線只差粗細，點線一眼分得出來（2026-10-18 使用者在 A/B 截圖中選定；
            // 記事本、Word 的反白蓋過底線，看起來不變）。自動修正也是點線，但那是黑色細線。
            return TF_DISPLAYATTRIBUTE {
                crText: color(COLOR_HIGHLIGHTTEXT),
                crBk: color(COLOR_HIGHLIGHT),
                crLine: color(COLOR_HIGHLIGHT),
                lsStyle: TF_LS_DOT,
                fBoldLine: true.into(),
                bAttr: TF_ATTR_TARGET_CONVERTED,
                ..Default::default()
            };
        }
        TF_DISPLAYATTRIBUTE {
            lsStyle: if self == Self::Corrected {
                TF_LS_DOT
            } else {
                TF_LS_SOLID
            },
            fBoldLine: (self == Self::Locked).into(),
            bAttr: if self == Self::Locked {
                TF_ATTR_CONVERTED
            } else {
                TF_ATTR_INPUT
            },
            ..Default::default()
        }
    }
}

#[derive(Debug, PartialEq, Eq)]
pub struct StyledRange {
    pub start: i32,
    pub end: i32,
    pub kind: Kind,
}
/// TSF 位移是 UTF-16 單位，不是 Unicode scalar 或 UTF-8 bytes。
///
/// 比照微軟注音經系統相容層（CUAS）給 IMM32 程式的樣子（#394，.14 實測）：相容層把顯示屬性的每個範圍當成一段
/// （GCS_COMPCLAUSE），範圍的 bAttr 就是那一段的 GCS_COMPATTR。
/// - 分段：組好的詞一段（核心的一個段落）；還沒打完的注音（pending）一個符號一段；加詞標示整段一段。
/// - 目標（TF_ATTR_TARGET_CONVERTED）：游標在最後時是游標前那個字；游標移進組字裡時是游標後那個字，
///   游標正好在詞的開頭時是整個詞。目標從所在的詞裡切出來自成一段。
/// - 有加詞標示時，標示本身就是目標（TF_ATTR_TARGET_CONVERTED），不另外標。
/// 微軟注音：台北 → [INPUT, TARGET]、分段 [0,1,2]；← 一次同樣是 北；再 ← 到最前面 → 台北整個詞 [TARGET, TARGET]、
/// 分段 [0,2]；台北ㄊㄞ → [INPUT, INPUT, INPUT, TARGET]、分段 [0,2,3,4]。
///
/// `look` 決定標不標目標、還沒打完的符號（pending）分不分段，見 `Look`。
pub fn style_ranges(
    segments: &[crate::session::Segment],
    cursor: usize,
    look: Look,
) -> Option<Vec<StyledRange>> {
    struct Unit {
        start: i32,
        end: i32,
        kind: Kind,
        segment: usize,
        /// 自成一段：還沒打完的注音，一個符號一段。
        alone: bool,
        target: bool,
    }
    let mut units = Vec::new();
    let mut start = 0i32;
    for (i, segment) in segments.iter().enumerate() {
        let kind = match segment.style.as_str() {
            "locked" => Kind::Locked,
            "corrected" => Kind::Corrected,
            "marked" => Kind::Marked,
            "reading" => Kind::Reading,
            _ => Kind::Input,
        };
        let alone = segment.style == "pending" && !look.pending_together;
        for c in segment.text.chars() {
            let end = start.checked_add(c.len_utf16() as i32)?;
            units.push(Unit { start, end, kind, segment: i, alone, target: false });
            start = end;
        }
    }
    let total = start;
    if look.mark_target && total > 0 && !units.iter().any(|u| u.kind == Kind::Marked) {
        let cursor = i32::try_from(cursor).unwrap_or(i32::MAX);
        if cursor >= total {
            if let Some(last) = units.last_mut() {
                last.target = true;
            }
        } else if let Some(at) = units.iter().position(|u| u.start == cursor) {
            let unit = &units[at];
            let word_start = !unit.alone && (at == 0 || units[at - 1].segment != unit.segment);
            if word_start {
                let segment = unit.segment;
                for u in units.iter_mut().filter(|u| u.segment == segment) {
                    u.target = true;
                }
            } else {
                units[at].target = true;
            }
        }
    }
    let mut ranges: Vec<StyledRange> = Vec::new();
    for (i, u) in units.iter().enumerate() {
        let kind = if u.target { u.kind.target() } else { u.kind };
        let joins = i > 0 && {
            let prev = &units[i - 1];
            !u.alone && !prev.alone && prev.segment == u.segment && prev.target == u.target
        };
        match ranges.last_mut() {
            Some(last) if joins => last.end = u.end,
            _ => ranges.push(StyledRange { start: u.start, end: u.end, kind }),
        }
    }
    Some(ranges)
}

/// 這個宿主要不要標游標所在的字（TF_ATTR_TARGET_CONVERTED）：只有 Excel（#394 為它的下拉清單自動完成而加）。
///
/// 經系統相容層的 IMM32 程式依 GCS_COMPATTR 畫組字：Qt 5／6（LINE 等）把 ATTR_TARGET_CONVERTED 那段畫成
/// 選取反白（文字色當背景）並隱藏游標（qtbase qwindowsinputcontext.cpp 的 getCompositionStringConvertedRange／
/// intermediateMarkup），打字時游標前的字一直是黑框、看不到游標（#416）；微軟注音在這些程式裡也是這樣。
/// TSF 原生的宿主照顯示屬性的外觀畫，bAttr 不影響。所以其他程式維持 0.2.16 以前全標 TF_ATTR_INPUT 的做法
/// （同新酷音、小狼毫、PIME），只有 Excel 照微軟注音。
///
/// 靈犀字根在 Excel 照的是微軟倉頡、速成：它們不標目標，整串字根一段（.14 的 IMM32 探針，見測試）。微軟另外把字根放進
/// 讀音（GCS_COMPREADSTR），沒有照做：Excel 可能把讀音存成儲存格的注音標示，還沒有能編輯的 Excel 可以驗證。
pub fn current_look() -> Look {
    look_in(crate::log::exe_name(), cfg!(feature = "zigen"))
}

/// 組字給 IMM32 程式看的樣子，見 `current_look`。
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Look {
    /// 標出游標所在的字（TF_ATTR_TARGET_CONVERTED）。
    pub mark_target: bool,
    /// 連著還沒打完的符號合成一段；否則一個符號一段。
    pub pending_together: bool,
}

/// `roots`：靈犀字根，組字裡還沒打完的是字根。
fn look_in(exe: &str, roots: bool) -> Look {
    let excel = exe.eq_ignore_ascii_case("EXCEL.EXE");
    Look { mark_target: excel && !roots, pending_together: excel && roots }
}

#[implement(ITfDisplayAttributeInfo)]
pub struct InputAttribute {
    kind: Kind,
}

impl InputAttribute {
    pub fn new(kind: Kind) -> InputAttribute {
        crate::object_created();
        InputAttribute { kind }
    }
}

impl Drop for InputAttribute {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

impl ITfDisplayAttributeInfo_Impl for InputAttribute_Impl {
    fn GetGUID(&self) -> windows_core::Result<GUID> {
        crate::guarded("GetGUID", || Ok(self.kind.guid()))
    }
    fn GetDescription(&self) -> windows_core::Result<BSTR> {
        crate::guarded("GetDescription", || Ok(BSTR::from(self.kind.description())))
    }
    fn GetAttributeInfo(&self, pda: *mut TF_DISPLAYATTRIBUTE) -> windows_core::Result<()> {
        crate::guarded("GetAttributeInfo", || {
            if pda.is_null() {
                return Err(windows::Win32::Foundation::E_POINTER.into());
            }
            let da = self.kind.attributes();
            unsafe { pda.write(da) };
            Ok(())
        })
    }
    fn SetAttributeInfo(&self, _pda: *const TF_DISPLAYATTRIBUTE) -> windows_core::Result<()> {
        crate::guarded("SetAttributeInfo", || Ok(()))
    }
    fn Reset(&self) -> windows_core::Result<()> {
        crate::guarded("Reset", || Ok(()))
    }
}

#[implement(IEnumTfDisplayAttributeInfo)]
pub struct AttributeEnum {
    index: Cell<u32>,
}

impl AttributeEnum {
    pub fn new() -> AttributeEnum {
        AttributeEnum::at(0)
    }

    fn at(index: u32) -> AttributeEnum {
        crate::object_created();
        AttributeEnum {
            index: Cell::new(index),
        }
    }
}

impl Drop for AttributeEnum {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

impl IEnumTfDisplayAttributeInfo_Impl for AttributeEnum_Impl {
    fn Clone(&self) -> windows_core::Result<IEnumTfDisplayAttributeInfo> {
        crate::guarded("Clone", || {
            Ok(ComObject::new(AttributeEnum::at(self.index.get())).into_interface())
        })
    }
    fn Next(
        &self,
        count: u32,
        rginfo: *mut Option<ITfDisplayAttributeInfo>,
        fetched: *mut u32,
    ) -> windows_core::Result<()> {
        crate::guarded("Next", || {
            if (count > 0 && rginfo.is_null()) || (count != 1 && fetched.is_null()) {
                return Err(windows::Win32::Foundation::E_POINTER.into());
            }
            let mut n = 0u32;
            while n < count && (self.index.get() as usize) < KINDS.len() {
                let kind = KINDS[self.index.get() as usize];
                let info: ITfDisplayAttributeInfo =
                    ComObject::new(InputAttribute::new(kind)).into_interface();
                // [out] 陣列在呼叫端通常沒有初始化（#89）：只能 write，不能用 `*p = …`，
                // 後者會先把垃圾值當成舊的介面 Release，宿主（Outlook）當場崩潰。
                unsafe { rginfo.add(n as usize).write(Some(info)) };
                self.index.set(self.index.get() + 1);
                n += 1;
            }
            if !fetched.is_null() {
                unsafe { fetched.write(n) };
            }
            if n == count {
                Ok(())
            } else {
                Err(windows::Win32::Foundation::S_FALSE.into())
            }
        })
    }
    fn Reset(&self) -> windows_core::Result<()> {
        crate::guarded("Reset", || {
            self.index.set(0);
            Ok(())
        })
    }
    fn Skip(&self, count: u32) -> windows_core::Result<()> {
        crate::guarded("Skip", || {
            let remaining = KINDS.len() as u32 - self.index.get();
            self.index.set(
                self.index
                    .get()
                    .saturating_add(count)
                    .min(KINDS.len() as u32),
            );
            if count <= remaining {
                Ok(())
            } else {
                Err(windows::Win32::Foundation::S_FALSE.into())
            }
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::session::Segment;
    use std::ffi::c_void;
    use std::sync::atomic::{AtomicU32, Ordering};
    use windows_core::Interface;
    #[test]
    fn utf16_styles_cover_surrogates_empty_and_unknown_segments() {
        let segments = [
            ("你", "normal"),
            ("𠮷", "locked"),
            ("", "locked"),
            ("好", "corrected"),
            ("ㄋ", "pending"),
            ("a", "future"),
            ("世傑", "marked"),
            ("20", "reading"),
        ]
        .into_iter()
        .map(|(text, style)| Segment {
            text: text.into(),
            style: style.into(),
        })
        .collect::<Vec<_>>();
        let ranges = style_ranges(&segments, 10, Look { mark_target: true, pending_together: false }).unwrap();
        // 有加詞標示時不另外標目標；還沒打完的注音（pending）自成一段。
        assert_eq!(
            ranges
                .iter()
                .map(|r| (r.start, r.end, r.kind))
                .collect::<Vec<_>>(),
            vec![
                (0, 1, Kind::Input),
                (1, 3, Kind::Locked),
                (3, 4, Kind::Corrected),
                (4, 5, Kind::Input),
                (5, 6, Kind::Input),
                (6, 8, Kind::Marked),
                (8, 10, Kind::Reading)
            ]
        );
        let marked = Kind::Marked.attributes();
        assert!(marked.fBoldLine.as_bool());
        assert_eq!(marked.lsStyle, TF_LS_DOT);
        assert_eq!(marked.bAttr, TF_ATTR_TARGET_CONVERTED);
        for c in [marked.crBk, marked.crLine, marked.crText] {
            assert_eq!(c.r#type, TF_CT_COLORREF);
        }
        assert_eq!(unsafe { marked.crBk.Anonymous.cr.0 }, unsafe { GetSysColor(COLOR_HIGHLIGHT) });
        assert_eq!(unsafe { marked.crLine.Anonymous.cr.0 }, unsafe { GetSysColor(COLOR_HIGHLIGHT) });
        assert_eq!(unsafe { marked.crText.Anonymous.cr.0 }, unsafe { GetSysColor(COLOR_HIGHLIGHTTEXT) });
        // #162：按空白會組成中文的數字是灰字、灰色細點線，一般輸入屬性。
        let reading = Kind::Reading.attributes();
        assert_eq!(reading.lsStyle, TF_LS_DOT);
        assert!(!reading.fBoldLine.as_bool());
        assert_eq!(reading.bAttr, TF_ATTR_INPUT);
        assert_eq!(reading.crText.r#type, TF_CT_COLORREF);
        assert_eq!(unsafe { reading.crText.Anonymous.cr.0 }, unsafe { GetSysColor(COLOR_GRAYTEXT) });
        assert_eq!(unsafe { reading.crLine.Anonymous.cr.0 }, unsafe { GetSysColor(COLOR_GRAYTEXT) });
        // 各種屬性的 GUID 各不相同，索引就是在 KINDS 的位置（atom 陣列依此存取）。
        for (i, kind) in KINDS.into_iter().enumerate() {
            assert_eq!(kind.index(), i);
            assert!(KINDS.iter().filter(|k| k.guid() == kind.guid()).count() == 1);
        }
        assert!(Kind::Locked.attributes().fBoldLine.as_bool());
        assert_eq!(Kind::Corrected.attributes().lsStyle, TF_LS_DOT);
        assert_eq!(Kind::Input.attributes().lsStyle, TF_LS_SOLID);
    }

    fn segments(parts: &[(&str, &str)]) -> Vec<Segment> {
        parts
            .iter()
            .map(|(text, style)| Segment {
                text: (*text).into(),
                style: (*style).into(),
            })
            .collect()
    }

    fn kinds(parts: &[(&str, &str)], cursor: usize) -> Vec<(i32, i32, Kind)> {
        kinds_for(parts, cursor, true)
    }

    fn kinds_for(parts: &[(&str, &str)], cursor: usize, mark_target: bool) -> Vec<(i32, i32, Kind)> {
        style_ranges(&segments(parts), cursor, Look { mark_target, pending_together: false })
            .unwrap()
            .iter()
            .map(|r| (r.start, r.end, r.kind))
            .collect()
    }

    #[test]
    fn ranges_and_target_follow_microsoft_bopomofo_through_cuas() {
        // #394：.14 上微軟注音經相容層給 IMM32 視窗的 GCS_COMPATTR／GCS_COMPCLAUSE（見 style_ranges 的說明）。
        // 台北（核心送一個詞）在最後：游標前的「北」切出來當目標 → [INPUT, TARGET]、[0,1,2]。
        assert_eq!(
            kinds(&[("台北", "normal")], 2),
            vec![(0, 1, Kind::Input), (1, 2, Kind::InputTarget)]
        );
        // ← 一次（游標在 台|北）：游標後的「北」→ 同上。
        assert_eq!(
            kinds(&[("台北", "normal")], 1),
            vec![(0, 1, Kind::Input), (1, 2, Kind::InputTarget)]
        );
        // 再 ← 到詞的開頭：整個詞是目標、一段 → [TARGET, TARGET]、[0,2]。
        assert_eq!(kinds(&[("台北", "normal")], 0), vec![(0, 2, Kind::InputTarget)]);
        // 游標在詞中間：游標後那個字切出來，詞的前後各成一段。
        assert_eq!(
            kinds(&[("台北市", "normal")], 1),
            vec![(0, 1, Kind::Input), (1, 2, Kind::InputTarget), (2, 3, Kind::Input)]
        );
        // 台北台：前面的詞一段，最後的字是目標 → [0,2,3]。
        assert_eq!(
            kinds(&[("台北", "normal"), ("台", "normal")], 3),
            vec![(0, 2, Kind::Input), (2, 3, Kind::InputTarget)]
        );
        // 還沒打完的注音一個符號一段：台北ㄊㄞ → [0,2,3,4]，最後的 ㄞ 是目標。
        assert_eq!(
            kinds(&[("台北", "normal"), ("ㄊㄞ", "pending")], 4),
            vec![(0, 2, Kind::Input), (2, 3, Kind::Input), (3, 4, Kind::InputTarget)]
        );
        assert_eq!(
            kinds(&[("台", "normal"), ("ㄅㄟ", "pending")], 3),
            vec![(0, 1, Kind::Input), (1, 2, Kind::Input), (2, 3, Kind::InputTarget)]
        );
        assert_eq!(kinds(&[("ㄊ", "pending")], 1), vec![(0, 1, Kind::InputTarget)]);
        // 游標移到注音中間：游標後那個符號（注音不算詞的開頭）。
        assert_eq!(
            kinds(&[("ㄊㄞ", "pending")], 0),
            vec![(0, 1, Kind::InputTarget), (1, 2, Kind::Input)]
        );
        // 游標超出範圍（不該發生）：當成在最後。
        assert_eq!(
            kinds(&[("台北", "normal")], 5),
            vec![(0, 1, Kind::Input), (1, 2, Kind::InputTarget)]
        );
        // 已選字、自動修正、讀音數字的目標各有自己的版本，外觀不變。
        assert_eq!(
            kinds(&[("台", "locked"), ("北", "corrected")], 1),
            vec![(0, 1, Kind::Locked), (1, 2, Kind::CorrectedTarget)]
        );
        assert_eq!(
            kinds(&[("台", "locked"), ("北", "corrected")], 2),
            vec![(0, 1, Kind::Locked), (1, 2, Kind::CorrectedTarget)]
        );
        assert_eq!(kinds(&[("台北", "locked")], 0), vec![(0, 2, Kind::LockedTarget)]);
        assert_eq!(
            kinds(&[("20", "reading")], 2),
            vec![(0, 1, Kind::Reading), (1, 2, Kind::ReadingTarget)]
        );
        // 代理對（UTF-16 兩個單位）是一個字。
        assert_eq!(
            kinds(&[("好𠮷", "normal")], 3),
            vec![(0, 1, Kind::Input), (1, 3, Kind::InputTarget)]
        );
        assert_eq!(
            kinds(&[("𠮷好", "normal")], 2),
            vec![(0, 2, Kind::Input), (2, 3, Kind::InputTarget)]
        );
        // 游標落在代理對中間（不該發生）：不標目標。
        assert_eq!(kinds(&[("𠮷好", "normal")], 1), vec![(0, 3, Kind::Input)]);
        // 加詞標示整段一個範圍，本身就是目標；其他字不再標目標。
        assert_eq!(
            kinds(&[("台", "normal"), ("北市", "marked")], 3),
            vec![(0, 1, Kind::Input), (1, 3, Kind::Marked)]
        );
        // 空組字。
        assert_eq!(kinds(&[], 0), vec![]);
    }

    #[test]
    fn only_excel_marks_the_target() {
        // #416：Qt（LINE）把目標畫成反白並隱藏游標；只有 Excel 標目標，其他宿主全是 INPUT、分段照舊。
        assert!(look_in("EXCEL.EXE", false).mark_target);
        assert!(look_in("excel.exe", false).mark_target);
        for exe in ["LINE.exe", "notepad.exe", "WINWORD.EXE", "chrome.exe", "?", ""] {
            assert!(!look_in(exe, false).mark_target, "{exe}");
        }
        assert_eq!(kinds_for(&[("台北", "normal")], 2, false), vec![(0, 2, Kind::Input)]);
        assert_eq!(kinds_for(&[("台北", "normal")], 0, false), vec![(0, 2, Kind::Input)]);
        assert_eq!(
            kinds_for(&[("台北", "normal"), ("ㄊㄞ", "pending")], 4, false),
            vec![(0, 2, Kind::Input), (2, 3, Kind::Input), (3, 4, Kind::Input)]
        );
        assert_eq!(
            kinds_for(&[("你", "locked"), ("好", "corrected")], 2, false),
            vec![(0, 1, Kind::Locked), (1, 2, Kind::Corrected)]
        );
        // 加詞標示本身的屬性不變（#123 起就是目標，外觀也是選取色）。
        assert_eq!(
            kinds_for(&[("台", "normal"), ("北市", "marked")], 3, false),
            vec![(0, 1, Kind::Input), (1, 3, Kind::Marked)]
        );
    }

    #[test]
    fn roots_in_excel_follow_microsoft_changjie() {
        // #394：微軟倉頡、速成跟微軟注音不同，.14 的 IMM32 探針上整串字根一段、全是 ATTR_INPUT（日月 → [INPUT, INPUT]、
        // 分段 [0,2]）。字根只在 Excel 照這樣，其他程式的分段（底線一字根一段）不變。
        let look = |parts: &[(&str, &str)], cursor: usize, exe: &str| {
            style_ranges(&segments(parts), cursor, look_in(exe, true))
                .unwrap()
                .iter()
                .map(|r| (r.start, r.end, r.kind))
                .collect::<Vec<_>>()
        };
        assert_eq!(look(&[("日月", "pending")], 2, "EXCEL.EXE"), vec![(0, 2, Kind::Input)]);
        assert_eq!(look(&[("日月", "pending")], 1, "EXCEL.EXE"), vec![(0, 2, Kind::Input)]);
        // 速成選好的字與後面的字根還是分開。
        assert_eq!(look(&[("明", "normal"), ("日", "pending")], 2, "EXCEL.EXE"), vec![(0, 1, Kind::Input), (1, 2, Kind::Input)]);
        assert_eq!(look(&[("日月", "pending")], 2, "chrome.exe"), vec![(0, 1, Kind::Input), (1, 2, Kind::Input)]);
        // 靈犀注音在 Excel 仍照微軟注音：一個注音一段、最後一個是目標。
        assert_eq!(look_in("EXCEL.EXE", false), Look { mark_target: true, pending_together: false });
    }

    #[test]
    fn target_kinds_keep_the_look_and_only_change_the_attribute() {
        for kind in [Kind::Input, Kind::Locked, Kind::Corrected, Kind::Reading] {
            let target = kind.target();
            assert_ne!(target, kind);
            assert_ne!(target.guid(), kind.guid());
            let (a, b) = (kind.attributes(), target.attributes());
            assert_eq!(b.bAttr, TF_ATTR_TARGET_CONVERTED, "{kind:?}");
            assert_eq!(a.lsStyle, b.lsStyle, "{kind:?}");
            assert_eq!(a.fBoldLine.as_bool(), b.fBoldLine.as_bool(), "{kind:?}");
            assert_eq!(a.crText.r#type, b.crText.r#type, "{kind:?}");
            assert_eq!(a.crLine.r#type, b.crLine.r#type, "{kind:?}");
            assert_eq!(a.crBk.r#type, b.crBk.r#type, "{kind:?}");
            assert_eq!(target.target(), target);
        }
        assert_eq!(Kind::Marked.target(), Kind::Marked);
        // 原本的屬性不變：一般與讀音是 INPUT、已選字是 CONVERTED。
        assert_eq!(Kind::Input.attributes().bAttr, TF_ATTR_INPUT);
        assert_eq!(Kind::Corrected.attributes().bAttr, TF_ATTR_INPUT);
        assert_eq!(Kind::Reading.attributes().bAttr, TF_ATTR_INPUT);
        assert_eq!(Kind::Locked.attributes().bAttr, TF_ATTR_CONVERTED);
    }
    #[test]
    fn attribute_enumerator_batches_clones_and_reports_end() {
        let list: IEnumTfDisplayAttributeInfo =
            ComObject::new(AttributeEnum::new()).into_interface();
        unsafe {
            let mut first = [None];
            let mut fetched = 0;
            list.Next(&mut first, &mut fetched).unwrap();
            assert_eq!(fetched, 1);
            assert_eq!(
                first[0].as_ref().unwrap().GetGUID().unwrap(),
                Kind::Input.guid()
            );
            let clone = list.Clone().unwrap();
            // 一次要的比剩下的多一個：拿到其餘全部（依 KINDS 的順序），回 S_FALSE。
            let mut rest: [Option<ITfDisplayAttributeInfo>; KINDS.len()] = std::array::from_fn(|_| None);
            let _ = clone.Next(&mut rest, &mut fetched);
            assert_eq!(fetched as usize, KINDS.len() - 1);
            for (slot, kind) in rest.iter().zip(&KINDS[1..]) {
                assert_eq!(slot.as_ref().unwrap().GetGUID().unwrap(), kind.guid());
            }
            assert!(rest[KINDS.len() - 1].is_none());
            list.Next(&mut first, &mut fetched).unwrap();
            assert_eq!(
                first[0].as_ref().unwrap().GetGUID().unwrap(),
                Kind::Locked.guid()
            );
            list.Reset().unwrap();
            let _ = list.Skip(KINDS.len() as u32 + 1);
            let _ = list.Next(&mut first, &mut fetched);
            assert_eq!(fetched, 0);
        }
    }

    /// 只有 IUnknown vtable 的計數物件：記錄被 Release 幾次，當作呼叫端陣列裡的「舊值」。
    #[repr(C)]
    struct Sentinel {
        vtbl: *const windows_core::IUnknown_Vtbl,
        releases: AtomicU32,
    }
    unsafe extern "system" fn sentinel_query(
        _: *mut c_void,
        _: *const GUID,
        out: *mut *mut c_void,
    ) -> windows_core::HRESULT {
        if !out.is_null() {
            out.write(std::ptr::null_mut());
        }
        windows::Win32::Foundation::E_NOINTERFACE
    }
    unsafe extern "system" fn sentinel_add_ref(_: *mut c_void) -> u32 {
        1
    }
    unsafe extern "system" fn sentinel_release(this: *mut c_void) -> u32 {
        (*(this as *const Sentinel)).releases.fetch_add(1, Ordering::SeqCst);
        1
    }
    static SENTINEL_VTBL: windows_core::IUnknown_Vtbl = windows_core::IUnknown_Vtbl {
        QueryInterface: sentinel_query,
        AddRef: sentinel_add_ref,
        Release: sentinel_release,
    };

    #[test]
    fn next_overwrites_uninitialized_outputs_without_releasing_them() {
        // msctf（Outlook 啟動時）傳進來的 [out] 陣列沒有初始化（#89）。前五格放計數物件的指標
        // 當垃圾值：Next 必須直接覆寫、不能 Release；超出 count 的第六格填 0xDD，必須原封不動。
        let sentinel = Sentinel {
            vtbl: &SENTINEL_VTBL,
            releases: AtomicU32::new(0),
        };
        let garbage = &sentinel as *const Sentinel as *mut c_void;
        let poison = usize::from_ne_bytes([0xDD; std::mem::size_of::<usize>()]) as *mut c_void;
        let n = KINDS.len();
        let mut out = vec![garbage; n];
        out.push(poison);
        let mut fetched = 0xDDDD_DDDDu32;
        let list: IEnumTfDisplayAttributeInfo =
            ComObject::new(AttributeEnum::new()).into_interface();
        let hr = unsafe {
            (Interface::vtable(&list).Next)(Interface::as_raw(&list), n as u32, out.as_mut_ptr(), &mut fetched)
        };
        assert_eq!(hr, windows_core::HRESULT(0));
        assert_eq!(fetched as usize, n);
        assert_eq!(
            sentinel.releases.load(Ordering::SeqCst),
            0,
            "Next 把呼叫端的垃圾值當成介面 Release 了"
        );
        assert_eq!(out[n], poison, "count 以外的格子不能動");
        for (slot, kind) in out[..n].iter().zip(KINDS) {
            assert_ne!(*slot, garbage);
            let info = unsafe { ITfDisplayAttributeInfo::from_raw(*slot) };
            assert_eq!(unsafe { info.GetGUID() }.unwrap(), kind.guid());
        }
        // 已到結尾：再要一個時回 S_FALSE、fetched 為 0，輸出格同樣不讀不放。
        let mut tail = [garbage];
        let hr = unsafe {
            (Interface::vtable(&list).Next)(Interface::as_raw(&list), 1, tail.as_mut_ptr(), &mut fetched)
        };
        assert_eq!(hr, windows::Win32::Foundation::S_FALSE);
        assert_eq!(fetched, 0);
        assert_eq!(tail[0], garbage);
        assert_eq!(sentinel.releases.load(Ordering::SeqCst), 0);
    }
}
