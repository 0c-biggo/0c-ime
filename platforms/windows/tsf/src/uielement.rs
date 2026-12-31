//! 候選清單 UI 元件（ITfCandidateListUIElement）。
//!
//! UI-less 模式（#86）：遊戲等自己畫候選的宿主（例如英雄聯盟遊戲內聊天）以
//! `TF_TMAE_UIELEMENTENABLEDONLY` 啟用輸入法，只接受註冊了 UIELEMENTENABLED 的輸入法，
//! 並從 ITfCandidateListUIElement 讀候選清單自己畫。
//!
//! 一般程式（#394）：每個執行緒都照 TSF 的規矩在候選窗開啟時 BeginUIElement、內容變了 UpdateUIElement、
//! 收起時 EndUIElement（微軟注音、mozc、小狼毫、新酷音都這麼做）。IMM32 程式經系統相容層（CUAS）因此收到
//! IMN_OPENCANDIDATE／IMN_CHANGECANDIDATE／IMN_CLOSECANDIDATE，也能用 ImmGetCandidateList 讀到候選；
//! 以前只有 UI-less 執行緒才開元件，Excel 這類 IMM32 程式完全不知道候選窗開了。
//!
//! 宿主回 pbShow=FALSE（或之後 Show(FALSE)）表示它自己畫候選，外殼不顯示候選窗：IMM32 程式清掉
//! ISC_SHOWUICANDIDATEWINDOW、TSF 程式的 ITfUIElementSink 回 FALSE 都是這個意思，微軟注音也照做。
//! 清單只放目前這一頁（核心只送目前頁；四排以上是選字鍵所在的兩排，見 host_range），翻頁照常用按鍵。
//!
//! 沒有候選、只有補全提示（Tab）、提示訊息或加詞標示說明時，沒有對應的 UI 元件可交給宿主。
//! UI-less 執行緒不畫自己的視窗：遊戲在獨佔全螢幕時，任何疊上去的視窗都會讓它失去全螢幕並跳回桌面（#159）；
//! 一般執行緒照常畫。
use std::cell::{Cell, RefCell};

use windows::Win32::Foundation::{E_INVALIDARG, E_NOTIMPL, E_POINTER};
use windows::Win32::UI::TextServices::{
    ITfCandidateListUIElement, ITfCandidateListUIElement_Impl, ITfDocumentMgr, ITfUIElementMgr,
    ITfUIElement_Impl, TF_CLUIE_COUNT, TF_CLUIE_CURRENTPAGE, TF_CLUIE_DOCUMENTMGR, TF_CLUIE_PAGEINDEX,
    TF_CLUIE_SELECTION, TF_CLUIE_STRING,
};
use windows_core::{implement, ComObject, BOOL, BSTR, GUID};
use zuin_win_common::UiMessage;

use crate::log::zlog;

/// 本元件的識別碼（ITfUIElement::GetGUID）；宿主只用來分辨元件，不需要註冊。
const ELEMENT_GUID: GUID = crate::guids::own(0xda0ca60a_1a05_4b70_980d_a964070868e1);
const ALL_FLAGS: u32 =
    TF_CLUIE_DOCUMENTMGR | TF_CLUIE_COUNT | TF_CLUIE_SELECTION | TF_CLUIE_STRING | TF_CLUIE_PAGEINDEX | TF_CLUIE_CURRENTPAGE;

#[implement(ITfCandidateListUIElement)]
struct CandidateList {
    items: RefCell<Vec<String>>,
    selection: Cell<u32>,
    document: RefCell<Option<ITfDocumentMgr>>,
    flags: Cell<u32>,
    /// 外殼是否該畫自己的候選窗：BeginUIElement 的 pbShow，之後宿主可用 Show 改變。
    shown: Cell<bool>,
}

impl Drop for CandidateList {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

impl ITfUIElement_Impl for CandidateList_Impl {
    fn GetDescription(&self) -> windows_core::Result<BSTR> {
        crate::guarded("UIElement.GetDescription", || Ok(BSTR::from("候選字")))
    }
    fn GetGUID(&self) -> windows_core::Result<GUID> {
        crate::guarded("UIElement.GetGUID", || Ok(ELEMENT_GUID))
    }
    fn Show(&self, show: BOOL) -> windows_core::Result<()> {
        // 下一次更新候選時依此決定是否畫自己的候選窗。
        crate::guarded("UIElement.Show", || {
            self.shown.set(show.as_bool());
            Ok(())
        })
    }
    fn IsShown(&self) -> windows_core::Result<BOOL> {
        crate::guarded("UIElement.IsShown", || Ok(self.shown.get().into()))
    }
}

impl ITfCandidateListUIElement_Impl for CandidateList_Impl {
    fn GetUpdatedFlags(&self) -> windows_core::Result<u32> {
        crate::guarded("UIElement.GetUpdatedFlags", || Ok(self.flags.replace(0)))
    }
    fn GetDocumentMgr(&self) -> windows_core::Result<ITfDocumentMgr> {
        crate::guarded("UIElement.GetDocumentMgr", || {
            self.document.borrow().clone().ok_or_else(|| E_NOTIMPL.into())
        })
    }
    fn GetCount(&self) -> windows_core::Result<u32> {
        crate::guarded("UIElement.GetCount", || Ok(self.items.borrow().len() as u32))
    }
    fn GetSelection(&self) -> windows_core::Result<u32> {
        crate::guarded("UIElement.GetSelection", || Ok(self.selection.get()))
    }
    fn GetString(&self, index: u32) -> windows_core::Result<BSTR> {
        crate::guarded("UIElement.GetString", || {
            self.items
                .borrow()
                .get(index as usize)
                .map(|text| BSTR::from(text.as_str()))
                .ok_or_else(|| E_INVALIDARG.into())
        })
    }
    fn GetPageIndex(&self, index: *mut u32, size: u32, count: *mut u32) -> windows_core::Result<()> {
        // 只有一頁，從 0 開始。index 為 null 時只回頁數（宿主先問大小）。
        crate::guarded("UIElement.GetPageIndex", || {
            if count.is_null() {
                return Err(E_POINTER.into());
            }
            unsafe {
                count.write(1);
                if !index.is_null() && size >= 1 {
                    index.write(0);
                }
            }
            Ok(())
        })
    }
    fn SetPageIndex(&self, _index: *const u32, _count: u32) -> windows_core::Result<()> {
        crate::guarded("UIElement.SetPageIndex", || Err(E_NOTIMPL.into()))
    }
    fn GetCurrentPage(&self) -> windows_core::Result<u32> {
        crate::guarded("UIElement.GetCurrentPage", || Ok(0))
    }
}

/// 交給宿主的候選。宿主只拿得到文字、自己從 1 編號，所以要跟選字鍵對得上：四排以上（#474）一頁有好幾組選字鍵，
/// 只給反白所在的那兩排，宿主看到的跟兩排時一樣；其他排列整頁給。靈犀字根沒有四排，沒有選字鍵的候選是接著還能打字根。
fn host_range(message: &UiMessage) -> std::ops::Range<usize> {
    let count = message.candidates.len();
    let keyed = message.candidates.iter().filter(|c| c.key.as_deref() != Some("")).count();
    let group = 2 * message.columns;
    if cfg!(feature = "zigen") || message.highlight < 0 || group == 0 || count <= group || keyed == 0 || keyed == count {
        return 0..count;
    }
    let start = (message.highlight as usize).min(count - 1) / group * group;
    start..(start + group).min(count)
}

/// 一個 TSF 執行緒的候選清單元件；Activate 時建立，Deactivate 前結束。
pub struct Elements {
    mgr: ITfUIElementMgr,
    element: ComObject<CandidateList>,
    id: Option<u32>,
    /// 以 UI-less 啟用的執行緒（TF_TMAE_UIELEMENTENABLEDONLY）：沒有候選的提示也不畫（#159）。
    ui_less: bool,
}

impl Elements {
    pub fn new(mgr: ITfUIElementMgr, ui_less: bool) -> Elements {
        crate::object_created(); // CandidateList 的 Drop 扣回
        Elements {
            ui_less,
            mgr,
            element: ComObject::new(CandidateList {
                items: RefCell::new(Vec::new()),
                selection: Cell::new(0),
                document: RefCell::new(None),
                flags: Cell::new(0),
                shown: Cell::new(true),
            }),
            id: None,
        }
    }

    /// 更新候選清單並回傳外殼是否要畫自己的視窗。只有宿主讓外殼畫（pbShow=TRUE）的候選清單才畫。
    /// 沒有候選（只有補全提示、提示訊息或標示說明）時結束元件；UI-less 執行緒不畫（#159），一般執行緒照常畫。
    /// 內容沒變（版面變動後重送同一個畫面）時不再 UpdateUIElement，宿主不會多收到一次 IMN_CHANGECANDIDATE。
    pub fn present(&mut self, message: &UiMessage, document: Option<ITfDocumentMgr>) -> bool {
        if !message.show {
            self.end();
            return true; // 收起：讓呼叫端照常送出隱藏訊息
        }
        if message.candidates.is_empty() {
            self.end();
            return !self.ui_less;
        }
        let element = &self.element;
        let range = host_range(message);
        // 沒有反白（-1）時報第一個：介面沒有「沒有選取」，行列與大易這時按空白或方向鍵也是先反白第一個。
        let selection = message.highlight.clamp(range.start as i64, range.end as i64 - 1) as u32 - range.start as u32;
        let items: Vec<String> = message.candidates[range].iter().map(|c| c.text.clone()).collect();
        let mut changed = 0;
        if *element.items.borrow() != items {
            changed |= TF_CLUIE_COUNT | TF_CLUIE_STRING | TF_CLUIE_PAGEINDEX | TF_CLUIE_CURRENTPAGE;
        }
        if element.selection.get() != selection {
            changed |= TF_CLUIE_SELECTION;
        }
        if *element.document.borrow() != document {
            changed |= TF_CLUIE_DOCUMENTMGR;
        }
        *element.items.borrow_mut() = items;
        element.selection.set(selection);
        *element.document.borrow_mut() = document;
        match self.id {
            Some(id) => {
                if changed != 0 {
                    element.flags.set(element.flags.get() | changed);
                    unsafe {
                        let _ = self.mgr.UpdateUIElement(id);
                    }
                }
            }
            None => {
                element.flags.set(ALL_FLAGS);
                // ITfUIElement 是基底介面，衍生介面可直接當參數傳。
                let interface: ITfCandidateListUIElement = element.to_interface();
                let mut show = BOOL(1);
                let mut id = 0;
                match unsafe { self.mgr.BeginUIElement(&interface, &mut show, &mut id) } {
                    Ok(()) => {
                        if !show.as_bool() {
                            if self.ui_less {
                                zlog!("ui: 宿主自行繪製候選（UI-less）");
                            } else {
                                zlog!("ui: 宿主自行繪製候選（BeginUIElement pbShow=FALSE）exe={}", crate::log::exe_name());
                            }
                        }
                        element.shown.set(show.as_bool());
                        self.id = Some(id);
                        // 開啟後立刻送一次內容（同 mozc）：IMM32 程式經相容層在這時讀 ImmGetCandidateList。
                        unsafe {
                            let _ = self.mgr.UpdateUIElement(id);
                        }
                    }
                    // 沒有元件管理員可用：照常畫自己的候選窗。
                    Err(_) => return true,
                }
            }
        }
        element.shown.get()
    }

    /// 候選窗關閉：通知宿主結束這個元件。下次開啟是新的清單。
    pub fn end(&mut self) {
        if let Some(id) = self.id.take() {
            unsafe {
                let _ = self.mgr.EndUIElement(id);
            }
        }
        *self.element.document.borrow_mut() = None;
        self.element.items.borrow_mut().clear();
        self.element.selection.set(0);
        self.element.shown.set(true);
    }
}

impl Drop for Elements {
    fn drop(&mut self) {
        self.end();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use windows::Win32::UI::TextServices::{IEnumTfUIElements, ITfUIElement, ITfUIElementMgr_Impl};
    use windows_core::Ref;
    use zuin_win_common::UiCandidate;

    /// 模擬宿主的 UI 元件管理員：BeginUIElement 回傳指定的 pbShow，並記下呼叫次數。
    #[implement(ITfUIElementMgr)]
    struct Host {
        show: bool,
        begun: Cell<u32>,
        updated: Cell<u32>,
        ended: Cell<u32>,
    }

    impl ITfUIElementMgr_Impl for Host_Impl {
        fn BeginUIElement(&self, _element: Ref<'_, ITfUIElement>, show: *mut BOOL, id: *mut u32) -> windows_core::Result<()> {
            self.begun.set(self.begun.get() + 1);
            unsafe {
                show.write(self.show.into());
                id.write(7);
            }
            Ok(())
        }
        fn UpdateUIElement(&self, _id: u32) -> windows_core::Result<()> {
            self.updated.set(self.updated.get() + 1);
            Ok(())
        }
        fn EndUIElement(&self, _id: u32) -> windows_core::Result<()> {
            self.ended.set(self.ended.get() + 1);
            Ok(())
        }
        fn GetUIElement(&self, _id: u32) -> windows_core::Result<ITfUIElement> {
            Err(E_NOTIMPL.into())
        }
        fn EnumUIElements(&self) -> windows_core::Result<IEnumTfUIElements> {
            Err(E_NOTIMPL.into())
        }
    }

    fn host_for(show: bool, ui_less: bool) -> (ComObject<Host>, Elements) {
        let host = ComObject::new(Host { show, begun: Cell::new(0), updated: Cell::new(0), ended: Cell::new(0) });
        let elements = Elements::new(host.to_interface(), ui_less);
        (host, elements)
    }

    /// UI-less 執行緒（TF_TMAE_UIELEMENTENABLEDONLY）。
    fn host(show: bool) -> (ComObject<Host>, Elements) {
        host_for(show, true)
    }

    fn candidates() -> UiMessage {
        UiMessage {
            show: true,
            candidates: vec![UiCandidate { id: 1, text: "價".into(), ..Default::default() }],
            ..Default::default()
        }
    }

    #[test]
    fn uiless_host_never_gets_our_window_for_hints_without_candidates() {
        // #159：英雄聯盟（UI-less）打「價」只有補全提示「格」，0c-ui 的視窗疊在獨佔全螢幕的遊戲上，
        // 遊戲失去前景並跳回桌面。補全提示、提示訊息、標示說明都沒有 UI 元件可交給宿主，一律不畫。
        let (host, mut elements) = host(false);
        for message in [
            UiMessage { show: true, suggestion: "格".into(), ..Default::default() },
            UiMessage { show: true, notice: "已加入詞庫".into(), ..Default::default() },
            UiMessage { show: true, marking: true, notice: "按 Enter 加入詞庫".into(), ..Default::default() },
        ] {
            assert!(!elements.present(&message, None), "{message:?}");
        }
        assert_eq!(host.begun.get(), 0, "hints are not handed to the host as candidate lists");
        // 候選清單交給宿主畫，外殼不畫；之後只剩補全提示時結束元件，仍不畫。
        assert!(!elements.present(&candidates(), None));
        assert_eq!(host.begun.get(), 1);
        assert!(!elements.present(&UiMessage { show: true, suggestion: "格".into(), ..Default::default() }, None));
        assert_eq!(host.ended.get(), 1);
        // 收起照常放行（呼叫端送隱藏訊息）。
        assert!(elements.present(&UiMessage::default(), None));
    }

    fn two(highlight: i64) -> UiMessage {
        UiMessage {
            show: true,
            candidates: vec![
                UiCandidate { id: 1, text: "台北".into(), ..Default::default() },
                UiCandidate { id: 2, text: "臺北".into(), ..Default::default() },
            ],
            highlight,
            ..Default::default()
        }
    }

    #[cfg(not(feature = "zigen"))]
    #[test]
    fn hosts_get_the_two_rows_that_the_selection_keys_pick_from() {
        // #474：宿主只拿得到文字、自己從 1 編號。四排以上只給選字鍵所在的兩排，編號才對得上，也不會超過以前的個數。
        let tall = |highlight: i64, columns: usize, keys: &str, total: usize| {
            let start = highlight as usize / (2 * columns) * (2 * columns);
            let candidates = (0..total)
                .map(|i| {
                    let key = i.checked_sub(start).and_then(|i| keys.chars().nth(i)).map(String::from).unwrap_or_default();
                    UiCandidate { id: i as i64, text: format!("字{i}"), key: Some(key), ..Default::default() }
                })
                .collect();
            UiMessage { show: true, candidates, columns, highlight, ..Default::default() }
        };
        let (_host, mut elements) = host_for(true, false);
        for (message, first, count, selection) in [
            (tall(0, 5, "1234567890", 30), 0, 10, 0),
            (tall(17, 5, "1234567890", 30), 10, 10, 7),
            (tall(29, 5, "1234567890", 30), 20, 10, 9),
            (tall(9, 4, "1234qwer", 16), 8, 8, 1),
            (tall(9, 5, "123456789", 20), 0, 10, 9), // 每頁 9 個：第 10 個沒有選字鍵，仍要看得到
            (tall(12, 5, "1234567890", 13), 10, 3, 2), // 最後一頁
        ] {
            elements.present(&message, None);
            let items = elements.element.items.borrow();
            assert_eq!((items.len(), items[0].as_str()), (count, format!("字{first}").as_str()));
            assert_eq!(elements.element.selection.get(), selection);
        }
        // 每頁 10 個、每排四個的多排（三排）全部有選字鍵，英文補字全部沒有：都照舊整頁給。
        for keys in ["1234qweras", ""] {
            elements.present(&tall(0, 4, keys, 10), None);
            assert_eq!(elements.element.items.borrow().len(), 10);
        }
    }

    #[test]
    fn ordinary_thread_tells_the_host_when_the_candidate_window_opens_changes_and_closes() {
        // #394：一般程式（IMM32 經相容層）也要收到候選開、換、關的通知，跟微軟注音一樣：
        // 開啟時 BeginUIElement 接著 UpdateUIElement（相容層送 IMN_OPENCANDIDATE、IMN_CHANGECANDIDATE）。
        let (host, mut elements) = host_for(true, false);
        assert!(elements.present(&two(0), None), "host lets us draw: our window shows");
        assert_eq!((host.begun.get(), host.updated.get()), (1, 1));
        assert_eq!(elements.element.flags.get(), ALL_FLAGS);
        // 版面變動後重送同一個畫面：內容沒變，不多送通知。
        assert!(elements.present(&two(0), None));
        assert_eq!(host.updated.get(), 1);
        // 移動選擇：只更新選擇。
        elements.element.flags.set(0);
        assert!(elements.present(&two(1), None));
        assert_eq!(host.updated.get(), 2);
        assert_eq!(elements.element.flags.get(), TF_CLUIE_SELECTION);
        assert!(elements.present(&two(-1), None));
        assert_eq!(elements.element.selection.get(), 0, "沒有反白");
        // 換頁（清單內容變了）。
        elements.element.flags.set(0);
        assert!(elements.present(&candidates(), None));
        assert_eq!(host.updated.get(), 4);
        assert_ne!(elements.element.flags.get() & TF_CLUIE_STRING, 0);
        // 只剩補全提示：結束元件，一般程式照常畫提示。
        assert!(elements.present(&UiMessage { show: true, suggestion: "格".into(), ..Default::default() }, None));
        assert_eq!(host.ended.get(), 1);
        // 再開一次是新的元件；收起時結束。
        assert!(elements.present(&two(0), None));
        assert_eq!(host.begun.get(), 2);
        assert!(elements.present(&UiMessage::default(), None));
        assert_eq!(host.ended.get(), 2);
        // 沒有開著的元件時收起不重複結束。
        assert!(elements.present(&UiMessage::default(), None));
        assert_eq!(host.ended.get(), 2);
    }

    #[test]
    fn ordinary_host_that_draws_its_own_candidates_gets_the_list_without_our_window() {
        // IMM32 程式清掉 ISC_SHOWUICANDIDATEWINDOW（自己用 ImmGetCandidateList 畫）時相容層回 pbShow=FALSE：
        // 照 TSF 規範不畫候選窗（微軟注音也是）；提示不是候選清單，照常畫。
        let (host, mut elements) = host_for(false, false);
        assert!(!elements.present(&two(0), None));
        assert_eq!((host.begun.get(), host.updated.get()), (1, 1));
        assert!(elements.present(&UiMessage { show: true, notice: "已加入詞庫".into(), ..Default::default() }, None));
        assert_eq!(host.ended.get(), 1);
    }

    #[test]
    fn uiless_host_that_lets_us_draw_still_sees_our_candidate_window() {
        let (host, mut elements) = host(true);
        assert!(elements.present(&candidates(), None));
        assert_eq!(host.begun.get(), 1);
    }

    fn list() -> ComObject<CandidateList> {
        crate::object_created();
        ComObject::new(CandidateList {
            items: RefCell::new(vec!["我".into(), "窩".into()]),
            selection: Cell::new(1),
            document: RefCell::new(None),
            flags: Cell::new(ALL_FLAGS),
            shown: Cell::new(true),
        })
    }

    #[test]
    fn candidate_list_reports_current_page_to_host() {
        let element: ITfCandidateListUIElement = list().into_interface();
        unsafe {
            assert_eq!(element.GetCount().unwrap(), 2);
            assert_eq!(element.GetSelection().unwrap(), 1);
            assert_eq!(element.GetString(0).unwrap().to_string(), "我");
            assert!(element.GetString(2).is_err());
            assert_eq!(element.GetUpdatedFlags().unwrap(), ALL_FLAGS);
            assert_eq!(element.GetUpdatedFlags().unwrap(), 0, "flags reset after read");
            let mut pages = 0;
            element.GetPageIndex(&mut [], &mut pages).unwrap();
            assert_eq!(pages, 1);
            let mut index = [7u32; 1];
            element.GetPageIndex(&mut index, &mut pages).unwrap();
            assert_eq!(index, [0]);
            assert_eq!(element.GetCurrentPage().unwrap(), 0);
            let base: ITfUIElement = windows_core::Interface::cast(&element).unwrap();
            assert!(base.IsShown().unwrap().as_bool());
            base.Show(false.into()).unwrap();
            assert!(!base.IsShown().unwrap().as_bool());
            assert_eq!(base.GetGUID().unwrap(), ELEMENT_GUID);
        }
    }
}
