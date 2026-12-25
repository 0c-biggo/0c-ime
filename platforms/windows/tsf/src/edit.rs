//! Edit session：在 TSF 的寫入權限內，依快照更新組字區、提交文字、放置游標。
//! 提交語意是「所見即所得」：提交時送出的就是畫面上的組字（CLAUDE.md）。
use std::cell::{Cell, RefCell};
use std::mem::ManuallyDrop;
use std::rc::Rc;

use windows::Win32::Foundation::RECT;
use windows::Win32::System::Variant::{VARIANT, VARIANT_0, VARIANT_0_0, VARIANT_0_0_0, VT_I4};
use windows::Win32::UI::TextServices::{
    ITfComposition, ITfCompositionSink, ITfContext, ITfContextComposition, ITfEditSession,
    ITfEditSession_Impl, ITfInsertAtSelection, ITfRange, GUID_PROP_ATTRIBUTE, TF_AE_NONE,
    TF_ANCHOR_END, TF_ANCHOR_START, TF_DEFAULT_SELECTION, TF_ES_ASYNCDONTCARE, TF_ES_READ, TF_ES_READWRITE,
    TF_ES_SYNC, TF_IAS_QUERYONLY, TF_SELECTION, TF_SELECTIONSTYLE,
};
use windows_core::{implement, ComObject, Interface, HRESULT};

use crate::displayattr::{style_ranges, StyledRange, KINDS};
use crate::log::{zdebug, zlog};
use crate::session::Snapshot;

static NUL: [u16; 1] = [0];

/// 傳給 TSF 的「沒有文字」：長度 0、但指標真的指向一個 NUL。Rust 的 `&[]` 是非空的懸空指標（u16 是 0x2），windows-rs 會
/// 原樣傳下去，msctf 再原樣交給宿主的文字儲存；宿主照 C++ 的習慣先讀 *pchText 就當掉。《二之國：交錯世界》（UE4）第一個
/// 組字鍵的 InsertTextAtSelection 就這樣崩潰：畫面凍結、CrashSight 上傳後遊戲被關掉（#210）。
fn no_text() -> &'static [u16] {
    &NUL[..0]
}

#[implement(ITfEditSession)]
pub struct Apply {
    ctx: ITfContext,
    sink: ITfCompositionSink,
    composition: RefCell<Option<ITfComposition>>,
    on_blur: Option<Rc<[u16]>>,
    commit: Vec<u16>,
    preedit: Vec<u16>,
    cursor: usize, // UTF-16 單位
    attr_atoms: [u32; KINDS.len()],
    styles: Vec<StyledRange>,
    caret: RefCell<Located>, // 游標的螢幕矩形（給候選窗定位）與查不到的原因
    /// 沒有組字時也要查游標矩形（這一鍵要顯示候選窗或提示）。
    want_caret: bool,
    ending: Rc<Cell<bool>>,
    /// 進行到哪一步：失敗時記進 tsf.log（只記步驟與 HRESULT，不記文字）。
    step: Cell<&'static str>,
    /// 已經對文件寫過提交文字（SetText 成功，或回報失敗但讀回確認已寫入）。之後不得再寫一次，
    /// 否則宿主會看到同一段字插入兩次（#88）。
    committed: Cell<bool>,
    /// DoEditSession 從頭到尾成功跑完：宿主回報失敗也照成功處理。
    done: Cell<bool>,
}

impl Drop for Apply {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

pub struct Applied {
    /// 同步 edit session 失敗時：只是更新組字則是呼叫前的組字物件；有提交則為 None（已改排非同步）；
    /// 提交文字已寫入後才失敗則是當時剩下的組字（不重排）。
    pub composition: Option<ITfComposition>,
    pub caret: Located,
    /// 宿主確實跑完了這次編輯。組字未更新時，不能把和快照不符當成宿主主動修改。
    pub finished: bool,
}

/// 宿主為什麼給不出游標矩形（記進 tsf.log，不含文字）。
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Miss {
    /// 沒有跑到查詢：edit session 沒成功，或這一鍵不顯示候選窗、沒有組字，不必查。
    NotRun,
    /// 按鍵沒有 context（沒有可寫入的文件）。
    NoContext,
    /// 沒有 active view。
    NoView(HRESULT),
    /// 組不出游標所在的範圍。
    Range(HRESULT),
    /// GetTextExt 失敗。Chromium（Edge、Electron、WebView2）在版面還沒從 renderer 回來時回
    /// TS_E_NOLAYOUT，之後以 OnLayoutChange 通知。
    Failed(HRESULT),
    /// GetTextExt 成功但矩形是空的。
    Empty(RECT),
}

impl std::fmt::Display for Miss {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Miss::NotRun => write!(f, "edit session 沒有完成"),
            Miss::NoContext => write!(f, "沒有 context"),
            Miss::NoView(hr) => write!(f, "GetActiveView {}", hr),
            Miss::Range(hr) => write!(f, "游標範圍 {}", hr),
            Miss::Failed(hr) if *hr == windows::Win32::UI::TextServices::TS_E_NOLAYOUT => {
                write!(f, "GetTextExt TS_E_NOLAYOUT")
            }
            Miss::Failed(hr) => write!(f, "GetTextExt {}", hr),
            Miss::Empty(r) => write!(f, "GetTextExt 空矩形 ({},{},{},{})", r.left, r.top, r.right, r.bottom),
        }
    }
}

impl Miss {
    /// tsf.log 去重用的類別：不含座標與視窗把手，同一種失敗只記一次（HRESULT 種類有限，保留）。
    pub fn class(&self) -> String {
        match self {
            Miss::NotRun => "not-run".into(),
            Miss::NoContext => "no-context".into(),
            Miss::NoView(hr) => format!("no-view {:#x}", hr.0),
            Miss::Range(hr) => format!("range {:#x}", hr.0),
            Miss::Failed(hr) => format!("failed {:#x}", hr.0),
            Miss::Empty(_) => "empty".into(),
        }
    }
}

/// 游標的螢幕矩形；拿不到時是原因。
pub type Located = Result<RECT, Miss>;

/// 範圍在螢幕上的矩形（GetTextExt）。空矩形不算：候選窗會跑到螢幕左上角。
unsafe fn text_ext(ctx: &ITfContext, ec: u32, range: &ITfRange) -> Result<RECT, Miss> {
    let view = ctx.GetActiveView().map_err(|e| Miss::NoView(e.code()))?;
    let mut rc = RECT::default();
    let mut clipped = windows_core::BOOL(0);
    view.GetTextExt(ec, range, &mut rc, &mut clipped).map_err(|e| Miss::Failed(e.code()))?;
    if rc.right > rc.left || rc.bottom > rc.top {
        Ok(rc)
    } else {
        Err(Miss::Empty(rc))
    }
}

/// 組字範圍裡、從起點算 cursor 個 UTF-16 單位的插入點。
unsafe fn composition_caret(ec: u32, comp: &ITfComposition, cursor: usize) -> windows_core::Result<ITfRange> {
    // 複製一份再移動，不動到組字本身的範圍。
    let caret = comp.GetRange()?.Clone()?;
    caret.Collapse(ec, TF_ANCHOR_START)?;
    let mut moved = 0i32;
    caret.ShiftEnd(ec, cursor as i32, &mut moved, std::ptr::null())?;
    caret.Collapse(ec, TF_ANCHOR_END)?;
    Ok(caret)
}

/// 範圍的內容是否正好是 `text`。緩衝區多留一格，範圍裡還有其他字就讀得出來、判為不符。
unsafe fn holds(ec: u32, range: &ITfRange, text: &[u16]) -> windows_core::Result<bool> {
    let mut buf = vec![0u16; text.len() + 1];
    let mut fetched = 0u32;
    range.GetText(ec, 0, &mut buf, &mut fetched)?;
    Ok(buf.get(..fetched as usize) == Some(text))
}

/// 宿主終止組字時（OnCompositionTerminated）組字範圍處理到哪裡（#322）；只記步驟與 HRESULT，不記文字。
#[derive(Debug, PartialEq)]
pub(crate) enum Settled {
    /// 範圍裡已經是要留下的文字，只清除組字的顯示屬性。
    Kept,
    /// 範圍改成了要留下的文字（拿掉未打完的注音）。
    Rewritten,
    /// 改寫失敗：文件裡仍是原本的組字。
    Failed(HRESULT),
}

unsafe fn clear_attributes(ec: u32, range: &ITfRange) {
    if let Ok(prop) = range.GetContext().and_then(|ctx| ctx.GetProperty(&GUID_PROP_ATTRIBUTE)) {
        let _ = prop.Clear(ec, range);
    }
}

/// 宿主終止組字時（#322），用 OnCompositionTerminated 給的寫入 cookie 留下 `keep`，
/// 插入點原本在組字裡就移到 `keep` 之後，不然 WPF 會留在 `keep` 前面，換輸入法接著打的字會插到它前面；
/// 使用者已經點到別處時不移動。即使不必改寫文字也要清除顯示屬性，否則 WPF 失焦後會留下組字底線。
/// 呼叫端先確認範圍裡還是外殼最後顯示的組字（`shows`）。
pub(crate) unsafe fn settle_terminated(ec: u32, range: &ITfRange, keep: &[u16]) -> Settled {
    let settled = if holds(ec, range, keep).unwrap_or(false) {
        Settled::Kept
    } else {
        let ctx = range.GetContext().ok().filter(|ctx| caret_inside(ctx, ec, range).unwrap_or(false));
        if let Err(e) = range.SetText(ec, 0, if keep.is_empty() { no_text() } else { keep }) {
            // 寫入後才回報失敗的宿主（#88）：讀回確認。
            if !holds(ec, range, keep).unwrap_or(false) {
                return Settled::Failed(e.code());
            }
        }
        if let Some(ctx) = ctx {
            let _ = range.Clone().and_then(|caret| {
                caret.Collapse(ec, TF_ANCHOR_END)?;
                select(&ctx, ec, &caret)
            });
        }
        Settled::Rewritten
    };
    clear_attributes(ec, range);
    settled
}

/// 組字範圍裡是否還是外殼最後顯示的組字（#322：宿主或別的路徑改過就不碰）。
pub(crate) unsafe fn shows(ec: u32, range: &ITfRange, shown: &[u16]) -> bool {
    holds(ec, range, shown).unwrap_or(false)
}

/// 目前選取的插入點（空組字也能開 Emoji 選單，這時沒有組字範圍）。
unsafe fn selection_caret(ctx: &ITfContext, ec: u32) -> windows_core::Result<ITfRange> {
    let mut selected = [TF_SELECTION::default()];
    let mut fetched = 0;
    ctx.GetSelection(ec, TF_DEFAULT_SELECTION, &mut selected, &mut fetched)?;
    let range = ManuallyDrop::take(&mut selected[0].range);
    let range = range.ok_or_else(|| windows_core::Error::from(windows::Win32::Foundation::E_FAIL))?;
    range.Collapse(ec, TF_ANCHOR_END)?;
    Ok(range)
}

/// 插入點是否在範圍裡，不含範圍的開頭。
unsafe fn caret_inside(ctx: &ITfContext, ec: u32, range: &ITfRange) -> windows_core::Result<bool> {
    let caret = selection_caret(ctx, ec)?;
    Ok(caret.CompareStart(ec, range, TF_ANCHOR_START)? > 0 && caret.CompareStart(ec, range, TF_ANCHOR_END)? <= 0)
}

unsafe fn select(ctx: &ITfContext, ec: u32, range: &ITfRange) -> windows_core::Result<()> {
    let mut sel = TF_SELECTION {
        range: ManuallyDrop::new(Some(range.clone())),
        style: TF_SELECTIONSTYLE {
            ase: TF_AE_NONE,
            fInterimChar: false.into(),
        },
    };
    let r = ctx.SetSelection(ec, std::slice::from_ref(&sel));
    ManuallyDrop::drop(&mut sel.range);
    r
}

/// 目前選取插入點的螢幕矩形。
unsafe fn selection_rect(ctx: &ITfContext, ec: u32) -> Located {
    let range = selection_caret(ctx, ec).map_err(|e| Miss::Range(e.code()))?;
    text_ext(ctx, ec, &range)
}

/// 游標的螢幕矩形（OnLayoutChange 重查用）：有組字就用組字裡的游標位置；組不出這個範圍（組字已結束）
/// 才改用目前選取的插入點。GetTextExt 失敗不再查選取：組字中選取就是我們放的同一個插入點，結果相同。
pub(crate) unsafe fn locate(ctx: &ITfContext, ec: u32, comp: Option<&ITfComposition>, cursor: usize) -> Located {
    match comp.map(|comp| composition_caret(ec, comp, cursor)) {
        Some(Ok(range)) => text_ext(ctx, ec, &range),
        _ => selection_rect(ctx, ec),
    }
}

/// 唯讀 edit session：版面晚到（OnLayoutChange）時重查游標矩形。
#[implement(ITfEditSession)]
pub struct Locate {
    ctx: ITfContext,
    composition: Option<ITfComposition>,
    cursor: usize,
    done: Box<dyn Fn(Located)>,
}

impl Drop for Locate {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

impl ITfEditSession_Impl for Locate_Impl {
    fn DoEditSession(&self, ec: u32) -> windows_core::Result<()> {
        crate::guarded("Locate", || {
            let located = unsafe { locate(&self.ctx, ec, self.composition.as_ref(), self.cursor) };
            (self.done)(located);
            Ok(())
        })
    }
}

/// 要一個唯讀 edit session 重查游標矩形，查到後呼叫 done（可能同步，也可能稍後才執行）。
pub(crate) fn request_locate(
    ctx: &ITfContext,
    client_id: u32,
    composition: Option<ITfComposition>,
    cursor: usize,
    done: Box<dyn Fn(Located)>,
) -> windows_core::Result<()> {
    crate::object_created();
    let es: ITfEditSession = ComObject::new(Locate {
        ctx: ctx.clone(),
        composition,
        cursor,
        done,
    })
    .into_interface();
    let hr = unsafe {
        ctx.RequestEditSession(
            client_id,
            &es,
            TF_ES_ASYNCDONTCARE | windows::Win32::UI::TextServices::TF_ES_READ,
        )
    }?;
    hr.ok()
}

/// 讀寫 edit session：照文件現在的樣子結束組字（不改文字、不動插入點），清掉組字的顯示屬性（#400）。
#[implement(ITfEditSession)]
struct EndInPlace {
    composition: ITfComposition,
    ending: Rc<Cell<bool>>,
}

impl Drop for EndInPlace {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

impl ITfEditSession_Impl for EndInPlace_Impl {
    fn DoEditSession(&self, ec: u32) -> windows_core::Result<()> {
        crate::guarded("EndInPlace", || unsafe {
            if let Ok(range) = self.composition.GetRange() {
                clear_attributes(ec, &range);
            }
            let _ending = Ending::new(self.ending.clone());
            self.composition.EndComposition(ec)
        })
    }
}

/// 組字中按鍵要交給程式、引擎卻沒辦法先結束組字時（引擎沒有回應，#400）：文件留著畫面上的組字、結束組字，
/// 程式接著處理的按鍵（例如退格）改的是一般文字。同步不被允許時改排非同步。回傳要求有沒有送出。
pub(crate) fn end_in_place(ctx: &ITfContext, client_id: u32, composition: ITfComposition, ending: Rc<Cell<bool>>) -> bool {
    crate::object_created();
    let es: ITfEditSession = ComObject::new(EndInPlace { composition, ending }).into_interface();
    let sync = unsafe { ctx.RequestEditSession(client_id, &es, TF_ES_SYNC | TF_ES_READWRITE) };
    if matches!(sync, Ok(hr) if hr.is_ok()) {
        return true;
    }
    match unsafe { ctx.RequestEditSession(client_id, &es, TF_ES_ASYNCDONTCARE | TF_ES_READWRITE) } {
        Ok(hr) if hr.is_ok() => true,
        Ok(hr) => {
            zlog!("結束組字的 edit session 回傳 {:?}", hr);
            false
        }
        Err(e) => {
            zlog!("結束組字的 RequestEditSession 失敗：{}", e.code());
            false
        }
    }
}

/// #119：送 commit 給引擎前先唯讀核對，避免學習已被宿主刪除的文字。
#[implement(ITfEditSession)]
struct CheckComposition {
    composition: ITfComposition,
    shown: Rc<[u16]>,
    changed: Cell<bool>,
}

impl Drop for CheckComposition {
    fn drop(&mut self) {
        crate::object_destroyed();
    }
}

impl ITfEditSession_Impl for CheckComposition_Impl {
    fn DoEditSession(&self, ec: u32) -> windows_core::Result<()> {
        crate::guarded("CheckComposition", || unsafe {
            self.changed.set(changed(ec, &self.composition, &self.shown));
            Ok(())
        })
    }
}

/// 只在讀到不同的內容時放棄失焦提交。不能讀取範圍的宿主保留原來的提交行為。
unsafe fn changed(ec: u32, composition: &ITfComposition, shown: &[u16]) -> bool {
    matches!(composition.GetRange().and_then(|r| holds(ec, &r, shown)), Ok(false))
}

pub(crate) fn host_changed(ctx: &ITfContext, client: u32, composition: ITfComposition, shown: Rc<[u16]>) -> bool {
    crate::object_created();
    let obj = ComObject::new(CheckComposition { composition, shown, changed: Cell::new(false) });
    let es: ITfEditSession = obj.to_interface();
    let _ = unsafe { ctx.RequestEditSession(client, &es, TF_ES_SYNC | TF_ES_READ) };
    obj.changed.get()
}

/// 套用快照時要申請新的編輯、沿用既有的寫入 cookie，或在失焦時再核對一次組字。
pub(crate) enum Request {
    New,
    InEdit(u32),
    OnBlur(Rc<[u16]>),
}

/// 以同步的讀寫 edit session 套用快照；回傳套用後仍在進行的組字（沒有就是 None）與游標矩形。
/// 有組字時每一鍵都查游標矩形（同一次組字的位置退路要跟著游標走）；沒有組字時只有 `want_caret`
/// （這一鍵要顯示候選窗或提示，例如空組字的 Emoji 選單、提交後的提示）才查選取的插入點。
/// 同步不被允許時（例如失焦、停用時不在按鍵回呼內）：有提交文字就改排非同步 edit session，
/// 由它結束組字並寫入文字，回傳 composition=None；只是更新組字則保留原本的組字物件，讓外殼狀態一致。
/// 提交文字一旦寫過就不再改排：同一個 Apply 從頭重跑會在新的組字裡再插入一次（#88）。
pub fn apply(
    ctx: &ITfContext,
    client_id: u32,
    composition: Option<ITfComposition>,
    sink: ITfCompositionSink,
    snapshot: &Snapshot,
    attr_atoms: [u32; KINDS.len()],
    request: Request,
    ending: Rc<Cell<bool>>,
    want_caret: bool,
) -> Applied {
    let (cookie, on_blur) = match request {
        Request::New => (None, None),
        Request::InEdit(ec) => (Some(ec), None),
        Request::OnBlur(shown) => (None, Some(shown)),
    };
    crate::object_created();
    let obj = ComObject::new(Apply {
        on_blur,
        ctx: ctx.clone(),
        sink,
        composition: RefCell::new(composition),
        commit: snapshot.commit.encode_utf16().collect(),
        preedit: snapshot.text().encode_utf16().collect(),
        cursor: snapshot.cursor_utf16,
        attr_atoms,
        styles: style_ranges(&snapshot.preedit, snapshot.cursor_utf16, crate::displayattr::marks_target())
            .unwrap_or_default(),
        caret: RefCell::new(Err(Miss::NotRun)),
        want_caret,
        ending,
        step: Cell::new("not_run"),
        committed: Cell::new(false),
        done: Cell::new(false),
    });
    let es: ITfEditSession = obj.to_interface();
    zdebug!("RequestEditSession sync");
    let requested = match cookie {
        Some(ec) => unsafe {
            es.DoEditSession(ec)
                .map(|_| windows::Win32::Foundation::S_OK)
        },
        None => unsafe { ctx.RequestEditSession(client_id, &es, TF_ES_SYNC | TF_ES_READWRITE) },
    };
    let ok = match requested {
        Ok(hr) if hr.is_ok() => true,
        Ok(hr) => {
            zlog!("edit session 回傳 {:?}（步驟 {}）", hr, obj.step.get());
            false
        }
        Err(e) => {
            zlog!("RequestEditSession 失敗：{}（步驟 {}）", e.code(), obj.step.get());
            false
        }
    };
    // 有些宿主跑完 edit session 仍回報失敗；文件已經是快照的樣子，不能再跑一次。
    let ok = ok || obj.done.get();
    zdebug!("RequestEditSession done ok={}", ok);
    if ok {
        let composition = obj.composition.borrow().clone();
        let caret = *obj.caret.borrow();
        return Applied { composition, caret, finished: obj.done.get() };
    }
    if obj.committed.get() {
        // 提交文字已寫進文件後才失敗（游標、結束組字或接著的新組字）：寧可少做後續，也不能重排
        // 再插入一次（#88）。剩下的組字物件照實回報，下一鍵再同步。
        zlog!("提交後 edit session 失敗（步驟 {}），不再重寫提交文字", obj.step.get());
        let composition = obj.composition.borrow().clone();
        return Applied {
            finished: false,
            composition,
            caret: Err(Miss::NotRun),
        };
    }
    if snapshot.commit.is_empty() && !snapshot.preedit.is_empty() {
        let composition = obj.composition.borrow().clone();
        return Applied {
            finished: false,
            composition,
            caret: Err(Miss::NotRun),
        };
    }
    // 提交不能丟：改排非同步 edit session（Apply 物件自己帶著組字與文字）。走到這裡表示
    // 提交文字還沒寫過：同步要求被拒（TF_E_SYNCHRONOUS）、在寫入前就失敗，或 SetText 失敗且讀回確認沒寫入。
    match unsafe { ctx.RequestEditSession(client_id, &es, TF_ES_ASYNCDONTCARE | TF_ES_READWRITE) } {
        Ok(hr) if hr.is_ok() => zlog!("提交改排非同步 edit session"),
        Ok(hr) => zlog!("非同步 edit session 回傳 {:?}，提交文字可能遺失", hr),
        Err(e) => zlog!("非同步 RequestEditSession 失敗：{}，提交文字可能遺失", e),
    }
    Applied {
        finished: false,
        composition: None,
        caret: Err(Miss::NotRun),
    }
}

/// VT_I4 的 VARIANT（TfGuidAtom）。
fn variant_i4(value: i32) -> VARIANT {
    VARIANT {
        Anonymous: VARIANT_0 {
            Anonymous: ManuallyDrop::new(VARIANT_0_0 {
                vt: VT_I4,
                wReserved1: 0,
                wReserved2: 0,
                wReserved3: 0,
                Anonymous: VARIANT_0_0_0 { lVal: value },
            }),
        },
    }
}

impl Apply {
    /// 目前的組字；沒有就在插入點開始一個。
    unsafe fn ensure(&self, ec: u32) -> windows_core::Result<ITfComposition> {
        let existing = self.composition.borrow().clone();
        if let Some(c) = existing {
            return Ok(c);
        }
        let insert: ITfInsertAtSelection = self.ctx.cast()?;
        let range = insert.InsertTextAtSelection(ec, TF_IAS_QUERYONLY, no_text())?;
        let contexts: ITfContextComposition = self.ctx.cast()?;
        let comp = contexts.StartComposition(ec, &range, &self.sink)?;
        *self.composition.borrow_mut() = Some(comp.clone());
        Ok(comp)
    }

    /// 組字範圍的內容是否正好是提交文字（SetText 回報失敗時確認宿主到底寫了沒）。
    unsafe fn holds_commit(&self, ec: u32, range: &ITfRange) -> windows_core::Result<bool> {
        holds(ec, range, &self.commit)
    }

    unsafe fn end(&self, ec: u32, comp: &ITfComposition) -> windows_core::Result<()> {
        if let (Ok(prop), Ok(range)) = (self.ctx.GetProperty(&GUID_PROP_ATTRIBUTE), comp.GetRange())
        {
            let _ = prop.Clear(ec, &range);
        }
        let _ending = Ending::new(self.ending.clone());
        let r = comp.EndComposition(ec);
        *self.composition.borrow_mut() = None;
        r
    }
}

// 即使宿主回呼出錯或 panic，也恢復旗標，讓之後真正的外部取消照常處理。
struct Ending(Rc<Cell<bool>>, bool);
impl Ending {
    fn new(flag: Rc<Cell<bool>>) -> Self {
        let previous = flag.replace(true);
        Self(flag, previous)
    }
}
impl Drop for Ending {
    fn drop(&mut self) {
        self.0.set(self.1);
    }
}

impl ITfEditSession_Impl for Apply_Impl {
    fn DoEditSession(&self, ec: u32) -> windows_core::Result<()> {
        crate::guarded("DoEditSession", || {
            let result = unsafe { self.run(ec) };
            match &result {
                Ok(()) => self.done.set(true),
                Err(e) => zlog!("edit session 失敗：步驟 {} {}", self.step.get(), e.code()),
            }
            result
        })
    }
}

impl Apply {
    unsafe fn run(&self, ec: u32) -> windows_core::Result<()> {
        // #119：失焦到真正取得寫入權限可能隔了一段時間（非同步重排）。若宿主已更動組字，
        // 不寫回舊字、不清掉宿主換上的字，也不移動插入點。
        if let Some(shown) = &self.on_blur {
            let existing = self.composition.borrow().clone();
            if let Some(comp) = existing.filter(|c| changed(ec, c, shown)) {
                let _ = self.end(ec, &comp);
                return Ok(());
            }
        }
        if !self.commit.is_empty() && !self.committed.get() {
            self.step.set("commit.start");
            let comp = self.ensure(ec)?;
            self.step.set("commit.range");
            let range = comp.GetRange()?;
            self.step.set("commit.text");
            if let Err(e) = range.SetText(ec, 0, &self.commit) {
                // 有些宿主寫入後仍回報失敗：用同一個 cookie 讀回組字範圍，內容就是提交文字才算
                // 已寫入（不能插兩次）；讀不回或不相符就照失敗處理，讓 apply 改排非同步重寫，
                // 提交文字不能遺失（#88）。
                match self.holds_commit(ec, &range) {
                    Ok(true) => zlog!("提交 SetText 回報失敗：{}，讀回確認已寫入", e.code()),
                    Ok(false) => {
                        zlog!("提交 SetText 失敗：{}，讀回內容不符，未寫入", e.code());
                        return Err(e);
                    }
                    Err(read) => {
                        zlog!(
                            "提交 SetText 失敗：{}，讀回失敗：{}，當作未寫入",
                            e.code(),
                            read.code()
                        );
                        return Err(e);
                    }
                }
            }
            self.committed.set(true);
            // 文字已在文件裡：放游標或結束組字失敗都只記錄，不讓整個 session 被當成失敗重來。
            self.step.set("commit.caret");
            let placed = range.Clone().and_then(|caret| {
                caret.Collapse(ec, TF_ANCHOR_END)?;
                select(&self.ctx, ec, &caret)
            });
            if let Err(e) = placed {
                zlog!("提交後放置游標失敗：{}", e.code());
            }
            self.step.set("commit.end");
            if let Err(e) = self.end(ec, &comp) {
                zlog!("提交後結束組字失敗：{}", e.code());
            }
        }
        self.step.set("preedit");
        if !self.preedit.is_empty() {
            let comp = self.ensure(ec)?;
            let range = comp.GetRange()?;
            range.SetText(ec, 0, &self.preedit)?;
            if let Ok(prop) = self.ctx.GetProperty(&GUID_PROP_ATTRIBUTE) {
                // 先清掉上次組字的屬性，避免縮短或換樣式後殘留粗線。
                let _ = prop.Clear(ec, &range);
                for style in &self.styles {
                    let atom = self.attr_atoms[style.kind.index()];
                    if atom == 0 {
                        continue;
                    }
                    let part = range.Clone()?;
                    part.Collapse(ec, TF_ANCHOR_START)?;
                    let mut moved = 0;
                    part.ShiftEnd(ec, style.end, &mut moved, std::ptr::null())?;
                    if moved != style.end {
                        continue;
                    }
                    part.ShiftStart(ec, style.start, &mut moved, std::ptr::null())?;
                    if moved != style.start {
                        continue;
                    }
                    if let Err(e) = prop.SetValue(ec, &part, &variant_i4(atom as i32)) {
                        zlog!("顯示屬性設定失敗：{}", e);
                    }
                }
            }
            let caret = composition_caret(ec, &comp, self.cursor)?;
            select(&self.ctx, ec, &caret)?;
            // 游標的螢幕座標：候選窗定位用，直接用剛放好的插入點。拿不到就記下原因，由外殼退回其他來源
            // 或等 OnLayoutChange。
            *self.caret.borrow_mut() = text_ext(&self.ctx, ec, &caret);
        } else {
            self.step.set("clear");
            let existing = self.composition.borrow().clone();
            if let Some(comp) = existing {
                let range = comp.GetRange()?;
                range.SetText(ec, 0, no_text())?;
                self.end(ec, &comp)?;
            }
            // 空組字也能開 Emoji 選單、提交後也可能有提示：沒有組字範圍，從目前選取的插入點取得位置。
            if self.want_caret {
                *self.caret.borrow_mut() = selection_rect(&self.ctx, ec);
            }
        }
        Ok(())
    }
}


#[cfg(test)]
pub(crate) mod tests {
    //! 以假的 ITfContext／ITfRange／ITfComposition 模擬宿主，注入「同步 edit session 被拒」
    //! 「結束組字失敗」「跑完卻回報失敗」等情況，檢查提交文字只寫進文件一次（#88）；
    //! 假的 ITfContextView 模擬 Chromium 版面還沒回來（TS_E_NOLAYOUT）與空矩形（#144）。
    //! service 的宿主測試也用這份假文件（#260：IMM32 程式的提交順序），所以 host、Doc 是 pub(crate)。
    use super::*;
    use std::collections::VecDeque;

    use windows::Win32::Foundation::{E_FAIL, E_NOTIMPL, S_OK};
    use windows::Win32::System::Com::IDataObject;
    use windows::Win32::UI::TextServices::{
        IEnumITfCompositionView, IEnumTfContextViews, IEnumTfProperties, IEnumTfRanges, ITfCompositionSink_Impl,
        ITfPropertyStore, ITfProperty_Impl, ITfReadOnlyProperty_Impl,
        ITfCompositionView, ITfComposition_Impl, ITfContextComposition_Impl, ITfContextView, ITfContextView_Impl,
        ITfContext_Impl, TS_E_NOLAYOUT,
        ITfDocumentMgr, ITfInsertAtSelection_Impl, ITfProperty, ITfRange, ITfRangeBackup, ITfRange_Impl,
        ITfReadOnlyProperty, TfAnchor, TfGravity, TfShiftDir, INSERT_TEXT_AT_SELECTION_FLAGS,
        TF_CONTEXT_EDIT_CONTEXT_FLAGS, TF_E_SYNCHRONOUS, TF_HALTCOND, TF_S_ASYNC, TS_STATUS,
    };
    use windows_core::{AsImpl, IUnknown, OutRef, Ref, BOOL, GUID, HRESULT, PCWSTR, PWSTR};

    /// 宿主怎麼處理同步（TF_ES_SYNC）的 edit session。
    #[derive(Clone, Copy)]
    pub(crate) enum Sync {
        /// 照常執行，回傳 DoEditSession 的結果。
        Run,
        /// 不在按鍵回呼內：不執行，回 TF_E_SYNCHRONOUS。
        Refuse,
        /// 執行了，卻回報失敗（RequestEditSession 本身回錯誤）。
        RunButReport,
    }

    /// 宿主的版面（GetActiveView／GetTextExt）。
    #[derive(Clone, Copy)]
    enum Layout {
        /// 沒有 view。
        NoView,
        /// Chromium 剛打的字還沒排版：GetTextExt 回 TS_E_NOLAYOUT。
        NotReady,
        /// GetTextExt 成功但矩形是空的。
        Empty,
        /// 排好了：第 n 個 UTF-16 位置的游標在 x = 100 + 10n。
        Ready,
    }

    /// 下一次 SetText 怎麼失敗（只作用一次）。
    #[derive(Clone, Copy)]
    enum SetTextFailure {
        /// 文字寫進去了，卻回報失敗。
        Written,
        /// 沒寫入就回報失敗。
        Dropped,
    }

    /// 假文件：UTF-16 文字與插入點，以及可注入的失敗。非同步 edit session 先排隊，由測試決定何時執行。
    pub(crate) struct Doc {
        text: RefCell<Vec<u16>>,
        caret: Cell<usize>,
        pub(crate) sync: Cell<Sync>,
        /// 同 WPF：查得到插入點；改寫插入點所在的範圍時，插入點落在新文字的前面。false 是查不到插入點的宿主。
        pub(crate) wpf_caret: Cell<bool>,
        fail_end: Cell<bool>,
        fail_select: Cell<bool>,
        fail_set_text: Cell<Option<SetTextFailure>>,
        ended: Cell<u32>,
        /// GetText 被呼叫的次數（讀回確認）。
        reads: Cell<u32>,
        queued: RefCell<VecDeque<ITfEditSession>>,
        layout: Cell<Layout>,
        /// GetTextExt 與 GetSelection 被呼叫的次數（每鍵不做多餘的查詢）。
        extents: Cell<u32>,
        selections: Cell<u32>,
        /// GetStatus 的 dwDynamicFlags（欄位政策看 TF_SD_READONLY）。
        dynamic: Cell<u32>,
        /// 外殼交給宿主的文字指標（InsertTextAtSelection、SetText）；宿主可能真的去讀（#210）。
        text_args: RefCell<Vec<(usize, i32)>>,
        /// 最後清除組字顯示屬性時的寫入 cookie 與 UTF-16 範圍。
        cleared: Cell<Option<(u32, usize, usize)>>,
        /// GetStatus 的 dwStaticFlags（#260：IMM32 程式經系統相容層的暫時 context 是 TS_SS_TRANSITORY）。
        pub(crate) static_flags: Cell<u32>,
        /// 進行中的組字範圍（StartComposition 到 EndComposition）。
        live: RefCell<Option<Rc<Span>>>,
        /// 指定 view 的視窗（#66）：None 時 GetActiveView 照 `layout`；Some(h) 時一律回一個 view，GetWnd 回 h（可以是 0）。
        pub(crate) view: Cell<Option<windows::Win32::Foundation::HWND>>,
    }

    impl Doc {
        /// 進行中的組字區文字（沒有組字就是空字串）。
        pub(crate) fn composing_text(&self) -> String {
            let text = self.text.borrow();
            match self.live.borrow().as_ref() {
                Some(span) => String::from_utf16(&text[span.start.get()..span.end.get()]).unwrap(),
                None => String::new(),
            }
        }
        /// 有沒有進行中的組字範圍。
        pub(crate) fn composing(&self) -> bool {
            self.live.borrow().is_some()
        }
        /// 把進行中的組字區文字換成別的內容（測試：組字區與引擎要送出的文字不同時，外殼得先換成送出文字，#66）。
        pub(crate) fn overwrite_composing(&self, new: &str) {
            let span = self.live.borrow().clone().expect("要在組字中");
            let new: Vec<u16> = new.encode_utf16().collect();
            let mut text = self.text.borrow_mut();
            let (s, e) = (span.start.get(), span.end.get());
            text.splice(s..e, new.iter().copied());
            span.end.set(s + new.len());
        }
        /// 外殼交給宿主寫入文字的次數（InsertTextAtSelection 與 SetText）。
        pub(crate) fn text_writes(&self) -> usize {
            self.text_args.borrow().len()
        }
        /// 下一次 SetText 沒寫入就回報失敗（#322：宿主終止組字時不讓外殼改寫範圍）。
        pub(crate) fn drop_next_set_text(&self) {
            self.fail_set_text.set(Some(SetTextFailure::Dropped));
        }
        pub(crate) fn caret(&self) -> usize {
            self.caret.get()
        }
        pub(crate) fn move_caret(&self, to: usize) {
            self.caret.set(to);
        }
        /// 結束組字、文字留在文件裡成為已提交（系統相容層替程式完成組字，#66）。
        pub(crate) fn end_composition(&self) {
            *self.live.borrow_mut() = None;
        }
        /// 宿主自己處理沒被輸入法吃下的退格（#400）：刪掉插入點前一個字。插入點在組字範圍裡時組字範圍跟著縮短，
        /// 同 Chromium 在組字中照樣刪字、組字還留著。
        pub(crate) fn host_backspace(&self) {
            let at = self.caret.get();
            if at == 0 {
                return;
            }
            self.text.borrow_mut().remove(at - 1);
            self.caret.set(at - 1);
            if let Some(span) = self.live.borrow().as_ref() {
                if span.start.get() < at && at <= span.end.get() {
                    span.end.set(span.end.get() - 1);
                }
            }
        }
        /// 整份文件的文字。
        pub(crate) fn all_text(&self) -> String {
            String::from_utf16(&self.text.borrow()).unwrap()
        }
        /// 已提交的文字：整份文件扣掉進行中的組字。IMM32 程式只看得到這部分（系統相容層的結果字串）。
        pub(crate) fn committed(&self) -> String {
            let text = self.text.borrow();
            let (s, e) = match self.live.borrow().as_ref() {
                Some(span) => (span.start.get(), span.end.get()),
                None => (text.len(), text.len()),
            };
            String::from_utf16(&text[..s]).unwrap() + &String::from_utf16(&text[e..]).unwrap()
        }
    }

    struct Span {
        start: Cell<usize>,
        end: Cell<usize>,
    }

    fn span(start: usize, end: usize) -> Rc<Span> {
        Rc::new(Span { start: Cell::new(start), end: Cell::new(end) })
    }

    #[implement(ITfRange)]
    struct FakeRange {
        doc: Rc<Doc>,
        span: Rc<Span>,
    }

    fn range(doc: &Rc<Doc>, span: Rc<Span>) -> ITfRange {
        ComObject::new(FakeRange { doc: doc.clone(), span }).into_interface()
    }

    impl ITfRange_Impl for FakeRange_Impl {
        fn GetText(&self, _: u32, _: u32, out: PWSTR, cch: u32, fetched: *mut u32) -> windows_core::Result<()> {
            self.doc.reads.set(self.doc.reads.get() + 1);
            let text = self.doc.text.borrow();
            let part = &text[self.span.start.get()..self.span.end.get()];
            let n = part.len().min(cch as usize);
            unsafe {
                std::ptr::copy_nonoverlapping(part.as_ptr(), out.0, n);
                *fetched = n as u32;
            }
            Ok(())
        }
        fn SetText(&self, _: u32, _: u32, text: &PCWSTR, cch: i32) -> windows_core::Result<()> {
            self.doc.text_args.borrow_mut().push((text.0 as usize, cch));
            let failure = self.doc.fail_set_text.take();
            if let Some(SetTextFailure::Dropped) = failure {
                return Err(E_FAIL.into());
            }
            let new: Vec<u16> =
                if cch > 0 { unsafe { std::slice::from_raw_parts(text.0, cch as usize) }.to_vec() } else { Vec::new() };
            let (s, e) = (self.span.start.get(), self.span.end.get());
            self.doc.text.borrow_mut().splice(s..e, new.iter().copied());
            self.span.end.set(s + new.len());
            // 插入點跟著文字移動（真的文字儲存也是）：在改寫範圍之後就平移，在範圍裡就落到新文字的結尾（WPF 是開頭）。
            let caret = self.doc.caret.get();
            self.doc.caret.set(if self.doc.wpf_caret.get() && caret > s && caret <= e {
                s
            } else if caret >= e {
                caret - (e - s) + new.len()
            } else {
                caret.min(s + new.len())
            });
            match failure {
                Some(SetTextFailure::Written) => Err(E_FAIL.into()),
                _ => Ok(()),
            }
        }
        fn GetFormattedText(&self, _: u32) -> windows_core::Result<IDataObject> {
            Err(E_NOTIMPL.into())
        }
        fn GetEmbedded(&self, _: u32, _: *const GUID, _: *const GUID) -> windows_core::Result<IUnknown> {
            Err(E_NOTIMPL.into())
        }
        fn InsertEmbedded(&self, _: u32, _: u32, _: Ref<'_, IDataObject>) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn ShiftStart(&self, _: u32, cch: i32, moved: *mut i32, _: *const TF_HALTCOND) -> windows_core::Result<()> {
            let from = self.span.start.get() as i32;
            let to = (from + cch).clamp(0, self.span.end.get() as i32);
            self.span.start.set(to as usize);
            unsafe { moved.write(to - from) };
            Ok(())
        }
        fn ShiftEnd(&self, _: u32, cch: i32, moved: *mut i32, _: *const TF_HALTCOND) -> windows_core::Result<()> {
            let from = self.span.end.get() as i32;
            let to = (from + cch).clamp(self.span.start.get() as i32, self.doc.text.borrow().len() as i32);
            self.span.end.set(to as usize);
            unsafe { moved.write(to - from) };
            Ok(())
        }
        fn ShiftStartToRange(&self, _: u32, _: Ref<'_, ITfRange>, _: TfAnchor) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn ShiftEndToRange(&self, _: u32, _: Ref<'_, ITfRange>, _: TfAnchor) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn ShiftStartRegion(&self, _: u32, _: TfShiftDir) -> windows_core::Result<BOOL> {
            Err(E_NOTIMPL.into())
        }
        fn ShiftEndRegion(&self, _: u32, _: TfShiftDir) -> windows_core::Result<BOOL> {
            Err(E_NOTIMPL.into())
        }
        fn IsEmpty(&self, _: u32) -> windows_core::Result<BOOL> {
            Ok((self.span.start.get() == self.span.end.get()).into())
        }
        fn Collapse(&self, _: u32, anchor: TfAnchor) -> windows_core::Result<()> {
            if anchor == TF_ANCHOR_START {
                self.span.end.set(self.span.start.get());
            } else {
                self.span.start.set(self.span.end.get());
            }
            Ok(())
        }
        fn IsEqualStart(&self, _: u32, _: Ref<'_, ITfRange>, _: TfAnchor) -> windows_core::Result<BOOL> {
            Err(E_NOTIMPL.into())
        }
        fn IsEqualEnd(&self, _: u32, _: Ref<'_, ITfRange>, _: TfAnchor) -> windows_core::Result<BOOL> {
            Err(E_NOTIMPL.into())
        }
        fn CompareStart(&self, _: u32, other: Ref<'_, ITfRange>, anchor: TfAnchor) -> windows_core::Result<i32> {
            let other: &FakeRange = unsafe { other.ok()?.as_impl() };
            let to = if anchor == TF_ANCHOR_START { other.span.start.get() } else { other.span.end.get() };
            Ok(self.span.start.get().cmp(&to) as i32)
        }
        fn CompareEnd(&self, _: u32, _: Ref<'_, ITfRange>, _: TfAnchor) -> windows_core::Result<i32> {
            Err(E_NOTIMPL.into())
        }
        fn AdjustForInsert(&self, _: u32, _: u32) -> windows_core::Result<BOOL> {
            Err(E_NOTIMPL.into())
        }
        fn GetGravity(&self, _: *mut TfGravity, _: *mut TfGravity) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn SetGravity(&self, _: u32, _: TfGravity, _: TfGravity) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn Clone(&self) -> windows_core::Result<ITfRange> {
            Ok(range(&self.doc, span(self.span.start.get(), self.span.end.get())))
        }
        fn GetContext(&self) -> windows_core::Result<ITfContext> {
            Ok(ComObject::new(FakeContext { doc: self.doc.clone() }).into_interface())
        }
    }

    #[implement(ITfProperty)]
    struct FakeAttribute {
        doc: Rc<Doc>,
    }

    impl ITfReadOnlyProperty_Impl for FakeAttribute_Impl {
        fn GetType(&self) -> windows_core::Result<GUID> {
            Ok(GUID_PROP_ATTRIBUTE)
        }
        fn EnumRanges(&self, _: u32, _: OutRef<'_, IEnumTfRanges>, _: Ref<'_, ITfRange>) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn GetValue(&self, _: u32, _: Ref<'_, ITfRange>) -> windows_core::Result<VARIANT> {
            Err(E_NOTIMPL.into())
        }
        fn GetContext(&self) -> windows_core::Result<ITfContext> {
            Err(E_NOTIMPL.into())
        }
    }

    impl ITfProperty_Impl for FakeAttribute_Impl {
        fn FindRange(&self, _: u32, _: Ref<'_, ITfRange>, _: OutRef<'_, ITfRange>, _: TfAnchor) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn SetValueStore(&self, _: u32, _: Ref<'_, ITfRange>, _: Ref<'_, ITfPropertyStore>) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn SetValue(&self, _: u32, _: Ref<'_, ITfRange>, _: *const VARIANT) -> windows_core::Result<()> {
            Err(E_NOTIMPL.into())
        }
        fn Clear(&self, ec: u32, range: Ref<'_, ITfRange>) -> windows_core::Result<()> {
            let r: &FakeRange = unsafe { range.ok()?.as_impl() };
            self.doc.cleared.set(Some((ec, r.span.start.get(), r.span.end.get())));
            Ok(())
        }
    }

    #[implement(ITfComposition)]
    struct FakeComposition {
        doc: Rc<Doc>,
        span: Rc<Span>,
    }

    impl ITfComposition_Impl for FakeComposition_Impl {
        fn GetRange(&self) -> windows_core::Result<ITfRange> {
            Ok(range(&self.doc, self.span.clone()))
        }
        fn ShiftStart(&self, _: u32, _: Ref<'_, ITfRange>) -> windows_core::Result<()> {
            Ok(())
        }
        fn ShiftEnd(&self, _: u32, _: Ref<'_, ITfRange>) -> windows_core::Result<()> {
            Ok(())
        }
        fn EndComposition(&self, _: u32) -> windows_core::Result<()> {
            if self.doc.fail_end.get() {
                return Err(E_FAIL.into());
            }
            self.doc.ended.set(self.doc.ended.get() + 1);
            let mut live = self.doc.live.borrow_mut();
            if live.as_ref().is_some_and(|l| Rc::ptr_eq(l, &self.span)) {
                *live = None;
            }
            Ok(())
        }
    }

    #[implement(ITfContext, ITfInsertAtSelection, ITfContextComposition)]
    struct FakeContext {
        doc: Rc<Doc>,
    }

    impl ITfContext_Impl for FakeContext_Impl {
        fn RequestEditSession(
            &self,
            _: u32,
            session: Ref<'_, ITfEditSession>,
            flags: TF_CONTEXT_EDIT_CONTEXT_FLAGS,
        ) -> windows_core::Result<HRESULT> {
            let session = session.ok()?.clone();
            if flags.0 & TF_ES_SYNC.0 == 0 {
                self.doc.queued.borrow_mut().push_back(session);
                return Ok(TF_S_ASYNC);
            }
            match self.doc.sync.get() {
                Sync::Refuse => Ok(TF_E_SYNCHRONOUS),
                Sync::Run => Ok(match unsafe { session.DoEditSession(1) } {
                    Ok(()) => S_OK,
                    Err(e) => e.code(),
                }),
                Sync::RunButReport => {
                    let _ = unsafe { session.DoEditSession(1) };
                    Err(E_FAIL.into())
                }
            }
        }
        fn InWriteSession(&self, _: u32) -> windows_core::Result<BOOL> {
            Err(E_NOTIMPL.into())
        }
        fn GetSelection(&self, _: u32, _: u32, _: u32, out: *mut TF_SELECTION, fetched: *mut u32) -> windows_core::Result<()> {
            self.doc.selections.set(self.doc.selections.get() + 1);
            if !self.doc.wpf_caret.get() {
                return Err(E_NOTIMPL.into());
            }
            let caret = self.doc.caret.get();
            unsafe {
                (*out).range = ManuallyDrop::new(Some(range(&self.doc, span(caret, caret))));
                *fetched = 1;
            }
            Ok(())
        }
        fn SetSelection(&self, _: u32, count: u32, selection: *const TF_SELECTION) -> windows_core::Result<()> {
            if self.doc.fail_select.get() || count != 1 {
                return Err(E_FAIL.into());
            }
            let r = unsafe { (*selection).range.as_ref() }.ok_or(windows_core::Error::from(E_FAIL))?;
            let r: &FakeRange = unsafe { r.as_impl() };
            self.doc.caret.set(r.span.end.get());
            Ok(())
        }
        fn GetStart(&self, _: u32) -> windows_core::Result<ITfRange> {
            Err(E_NOTIMPL.into())
        }
        fn GetEnd(&self, _: u32) -> windows_core::Result<ITfRange> {
            Err(E_NOTIMPL.into())
        }
        fn GetActiveView(&self) -> windows_core::Result<ITfContextView> {
            match self.doc.layout.get() {
                Layout::NoView if self.doc.view.get().is_none() => Err(E_NOTIMPL.into()),
                _ => Ok(ComObject::new(FakeView { doc: self.doc.clone() }).into_interface()),
            }
        }
        fn EnumViews(&self) -> windows_core::Result<IEnumTfContextViews> {
            Err(E_NOTIMPL.into())
        }
        fn GetStatus(&self) -> windows_core::Result<TS_STATUS> {
            Ok(TS_STATUS {
                dwDynamicFlags: self.doc.dynamic.get(),
                dwStaticFlags: self.doc.static_flags.get(),
            })
        }
        fn GetProperty(&self, id: *const GUID) -> windows_core::Result<ITfProperty> {
            if unsafe { id.as_ref() } != Some(&GUID_PROP_ATTRIBUTE) {
                return Err(E_NOTIMPL.into());
            }
            Ok(ComObject::new(FakeAttribute { doc: self.doc.clone() }).into_interface())
        }
        fn GetAppProperty(&self, _: *const GUID) -> windows_core::Result<ITfReadOnlyProperty> {
            Err(E_NOTIMPL.into())
        }
        fn TrackProperties(
            &self,
            _: *const *const GUID,
            _: u32,
            _: *const *const GUID,
            _: u32,
        ) -> windows_core::Result<ITfReadOnlyProperty> {
            Err(E_NOTIMPL.into())
        }
        fn EnumProperties(&self) -> windows_core::Result<IEnumTfProperties> {
            Err(E_NOTIMPL.into())
        }
        fn GetDocumentMgr(&self) -> windows_core::Result<ITfDocumentMgr> {
            Err(E_NOTIMPL.into())
        }
        fn CreateRangeBackup(&self, _: u32, _: Ref<'_, ITfRange>) -> windows_core::Result<ITfRangeBackup> {
            Err(E_NOTIMPL.into())
        }
    }

    impl ITfInsertAtSelection_Impl for FakeContext_Impl {
        fn InsertTextAtSelection(
            &self,
            _: u32,
            _: INSERT_TEXT_AT_SELECTION_FLAGS,
            text: &PCWSTR,
            cch: i32,
        ) -> windows_core::Result<ITfRange> {
            self.doc.text_args.borrow_mut().push((text.0 as usize, cch));
            let at = self.doc.caret.get();
            Ok(range(&self.doc, span(at, at)))
        }
        fn InsertEmbeddedAtSelection(&self, _: u32, _: u32, _: Ref<'_, IDataObject>) -> windows_core::Result<ITfRange> {
            Err(E_NOTIMPL.into())
        }
    }

    impl ITfContextComposition_Impl for FakeContext_Impl {
        fn StartComposition(
            &self,
            _: u32,
            at: Ref<'_, ITfRange>,
            _: Ref<'_, ITfCompositionSink>,
        ) -> windows_core::Result<ITfComposition> {
            let at: &FakeRange = unsafe { at.ok()?.as_impl() };
            let live = span(at.span.start.get(), at.span.end.get());
            *self.doc.live.borrow_mut() = Some(live.clone());
            Ok(ComObject::new(FakeComposition { doc: self.doc.clone(), span: live }).into_interface())
        }
        fn EnumCompositions(&self) -> windows_core::Result<IEnumITfCompositionView> {
            Err(E_NOTIMPL.into())
        }
        fn FindComposition(&self, _: u32, _: Ref<'_, ITfRange>) -> windows_core::Result<IEnumITfCompositionView> {
            Err(E_NOTIMPL.into())
        }
        fn TakeOwnership(
            &self,
            _: u32,
            _: Ref<'_, ITfCompositionView>,
            _: Ref<'_, ITfCompositionSink>,
        ) -> windows_core::Result<ITfComposition> {
            Err(E_NOTIMPL.into())
        }
    }

    #[implement(ITfContextView)]
    struct FakeView {
        doc: Rc<Doc>,
    }

    fn caret_at(pos: usize) -> RECT {
        let left = 100 + 10 * pos as i32;
        RECT { left, top: 200, right: left + 1, bottom: 220 }
    }

    impl ITfContextView_Impl for FakeView_Impl {
        fn GetRangeFromPoint(&self, _: u32, _: *const windows::Win32::Foundation::POINT, _: u32) -> windows_core::Result<ITfRange> {
            Err(E_NOTIMPL.into())
        }
        fn GetTextExt(&self, _: u32, range: Ref<'_, ITfRange>, rc: *mut RECT, clipped: *mut BOOL) -> windows_core::Result<()> {
            let range: &FakeRange = unsafe { range.ok()?.as_impl() };
            self.doc.extents.set(self.doc.extents.get() + 1);
            let rect = match self.doc.layout.get() {
                Layout::NotReady => return Err(TS_E_NOLAYOUT.into()),
                Layout::Empty | Layout::NoView => RECT::default(),
                Layout::Ready => caret_at(range.span.end.get()),
            };
            unsafe {
                rc.write(rect);
                clipped.write(BOOL(0));
            }
            Ok(())
        }
        fn GetScreenExt(&self) -> windows_core::Result<RECT> {
            Ok(RECT { left: 50, top: 180, right: 600, bottom: 240 })
        }
        fn GetWnd(&self) -> windows_core::Result<windows::Win32::Foundation::HWND> {
            Ok(self.doc.view.get().unwrap_or_default())
        }
    }

    #[implement(ITfCompositionSink)]
    struct NullSink;
    impl ITfCompositionSink_Impl for NullSink_Impl {
        fn OnCompositionTerminated(&self, _: u32, _: Ref<'_, ITfComposition>) -> windows_core::Result<()> {
            Ok(())
        }
    }

    /// 文件原本是「前」、插入點在它後面。
    pub(crate) fn host(sync: Sync) -> (Rc<Doc>, ITfContext) {
        let doc = Rc::new(Doc {
            text: RefCell::new("前".encode_utf16().collect()),
            caret: Cell::new(1),
            sync: Cell::new(sync),
            wpf_caret: Cell::new(false),
            fail_end: Cell::new(false),
            fail_select: Cell::new(false),
            fail_set_text: Cell::new(None),
            ended: Cell::new(0),
            reads: Cell::new(0),
            queued: RefCell::new(VecDeque::new()),
            layout: Cell::new(Layout::NoView),
            extents: Cell::new(0),
            selections: Cell::new(0),
            dynamic: Cell::new(0),
            text_args: RefCell::new(Vec::new()),
            cleared: Cell::new(None),
            static_flags: Cell::new(0),
            live: RefCell::new(None),
            view: Cell::new(None),
        });
        let ctx = ComObject::new(FakeContext { doc: doc.clone() }).into_interface();
        (doc, ctx)
    }

    #[test]
    fn host_termination_clears_only_the_settled_range_without_moving_the_caret() {
        let keep: Vec<u16> = "好".encode_utf16().collect();
        for (text, expected, writes) in [("妳好後", Settled::Kept, 0), ("妳好ㄕ後", Settled::Rewritten, 1)] {
            let (doc, _) = host(Sync::Run);
            *doc.text.borrow_mut() = text.encode_utf16().collect();
            doc.caret.set(0);
            let composing = range(&doc, span(1, doc.text.borrow().len() - 1));
            assert_eq!(unsafe { settle_terminated(7, &composing, &keep) }, expected);
            assert_eq!(doc.cleared.get(), Some((7, 1, 2)));
            assert_eq!(doc.text_writes(), writes);
            assert_eq!(doc.caret.get(), 0);
            assert_eq!(doc.committed(), "妳好後");
        }
    }

    /// 選字後的快照：提交「你好」，沒有新組字。
    fn commit(ctx: &ITfContext, cookie: Option<u32>) -> Applied {
        commit_showing(ctx, cookie, false)
    }

    /// 同上；want_caret：這一鍵還要顯示提示（例如「已加入詞庫」），要查選取的插入點。
    fn commit_showing(ctx: &ITfContext, cookie: Option<u32>, want_caret: bool) -> Applied {
        let snapshot = Snapshot {
            ok: true,
            handled: true,
            commit: "你好".into(),
            ..Default::default()
        };
        let sink: ITfCompositionSink = ComObject::new(NullSink).into_interface();
        let request = cookie.map_or(Request::New, Request::InEdit);
        apply(ctx, 1, None, sink, &snapshot, [0; KINDS.len()], request, Rc::new(Cell::new(false)), want_caret)
    }

    /// 執行排隊的非同步 edit session（宿主稍後才給寫入權限）。
    pub(crate) fn drain(doc: &Doc) {
        loop {
            let next = doc.queued.borrow_mut().pop_front();
            let Some(session) = next else { break };
            let _ = unsafe { session.DoEditSession(2) };
        }
    }

    fn text(doc: &Doc) -> String {
        String::from_utf16(&doc.text.borrow()).unwrap()
    }

    #[test]
    fn empty_text_is_never_a_dangling_pointer_to_the_host() {
        // #210：《二之國：交錯世界》（UE4）讀 InsertTextAtSelection 的 pchText，傳 `&[]` 的 0x2 當場當掉。
        // 開始組字（查詢插入點）與清掉組字（SetText 空字串）都是長度 0，指標都要讀得到 NUL。
        let (doc, ctx) = host(Sync::Run);
        let started = preedit(&ctx, 2);
        let sink: ITfCompositionSink = ComObject::new(NullSink).into_interface();
        let cleared = Snapshot { ok: true, handled: true, ..Default::default() };
        let applied = apply(
            &ctx,
            1,
            started.composition,
            sink,
            &cleared,
            [0; KINDS.len()],
            Request::New,
            Rc::new(Cell::new(false)),
            false,
        );
        assert!(applied.composition.is_none());
        assert_eq!(text(&doc), "前");
        let args = doc.text_args.borrow();
        let empty: Vec<usize> = args.iter().filter(|(_, cch)| *cch == 0).map(|(ptr, _)| *ptr).collect();
        assert_eq!(empty.len(), 2, "{args:?}");
        for ptr in empty {
            assert!(ptr >= 0x10000, "懸空指標 {ptr:#x}");
            assert_eq!(unsafe { *(ptr as *const u16) }, 0);
        }
    }

    #[test]
    fn end_composition_failure_does_not_insert_commit_again() {
        // 修正前：結束組字失敗讓整個 session 改排非同步從頭重跑，在新組字裡再插入一次「你好」。
        let (doc, ctx) = host(Sync::Run);
        doc.fail_end.set(true);
        let applied = commit(&ctx, None);
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert!(applied.composition.is_none());
    }

    #[test]
    fn host_reporting_failure_after_running_session_is_not_retried() {
        let (doc, ctx) = host(Sync::RunButReport);
        commit(&ctx, None);
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(doc.ended.get(), 1);
    }

    #[test]
    fn candidate_click_in_edit_session_commits_once_when_end_fails() {
        // 滑鼠選字：在宿主給的 edit cookie 內直接執行（select_in_edit），同樣不能重排。
        let (doc, ctx) = host(Sync::Run);
        doc.fail_end.set(true);
        commit(&ctx, Some(7));
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
    }

    #[test]
    fn caret_failure_after_commit_still_ends_composition_once() {
        let (doc, ctx) = host(Sync::Run);
        doc.fail_select.set(true);
        let applied = commit(&ctx, None);
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(doc.ended.get(), 1);
        assert!(applied.composition.is_none());
    }

    #[test]
    fn refused_sync_session_still_commits_once_asynchronously() {
        // 失焦、停用時同步 edit session 不被允許：提交不能丟，改排非同步寫一次。
        let (doc, ctx) = host(Sync::Refuse);
        commit(&ctx, None);
        assert_eq!(text(&doc), "前", "非同步 session 尚未執行");
        assert_eq!(doc.queued.borrow().len(), 1);
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(doc.ended.get(), 1);
    }

    #[test]
    fn successful_set_text_commits_once_without_reading_back() {
        let (doc, ctx) = host(Sync::Run);
        let applied = commit(&ctx, None);
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(doc.ended.get(), 1);
        assert_eq!(doc.reads.get(), 0, "SetText 成功不需要讀回");
        assert!(applied.composition.is_none());
    }

    #[test]
    fn set_text_reporting_failure_after_writing_is_not_retried() {
        // 宿主寫入後仍回報失敗：讀回確認已寫入，照常結束組字，不改排非同步、不插第二次。
        let (doc, ctx) = host(Sync::Run);
        doc.fail_set_text.set(Some(SetTextFailure::Written));
        let applied = commit(&ctx, None);
        assert!(doc.queued.borrow().is_empty(), "已寫入就不該改排非同步");
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(doc.ended.get(), 1);
        assert_eq!(doc.reads.get(), 1);
        assert!(applied.composition.is_none());
    }

    #[test]
    fn set_text_failing_without_writing_is_retried_asynchronously_once() {
        // 修正前：SetText 之前就標記已提交，SetText 失敗又沒寫入時不再改排，提交文字遺失。
        let (doc, ctx) = host(Sync::Run);
        doc.fail_set_text.set(Some(SetTextFailure::Dropped));
        let applied = commit(&ctx, None);
        assert_eq!(text(&doc), "前", "非同步 session 尚未執行");
        assert_eq!(doc.queued.borrow().len(), 1);
        assert!(applied.composition.is_none());
        drain(&doc);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(doc.ended.get(), 1);
    }

    #[test]
    fn commit_then_new_preedit_keeps_both_in_order() {
        let (doc, ctx) = host(Sync::Run);
        let snapshot = Snapshot {
            ok: true,
            handled: true,
            commit: "你好".into(),
            preedit: vec![crate::session::Segment { text: "ㄇ".into(), style: "normal".into() }],
            cursor_utf16: 1,
            ..Default::default()
        };
        let sink: ITfCompositionSink = ComObject::new(NullSink).into_interface();
        let applied = apply(&ctx, 1, None, sink, &snapshot, [0; KINDS.len()], Request::New, Rc::new(Cell::new(false)), false);
        drain(&doc);
        assert_eq!(text(&doc), "前你好ㄇ");
        assert!(applied.composition.is_some());
    }

    /// 組字「ㄋㄧ」、游標在 cursor。
    fn preedit(ctx: &ITfContext, cursor: usize) -> Applied {
        let snapshot = Snapshot {
            ok: true,
            handled: true,
            preedit: vec![crate::session::Segment { text: "ㄋㄧ".into(), style: "normal".into() }],
            cursor_utf16: cursor,
            ..Default::default()
        };
        let sink: ITfCompositionSink = ComObject::new(NullSink).into_interface();
        apply(ctx, 1, None, sink, &snapshot, [0; KINDS.len()], Request::New, Rc::new(Cell::new(false)), false)
    }

    #[test]
    fn caret_rect_follows_the_cursor_inside_the_composition() {
        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::Ready);
        // 「前」之後開始組字，游標在組字的第 1 個字後面 = 文件位置 2。
        let applied = preedit(&ctx, 1);
        assert_eq!(text(&doc), "前ㄋㄧ");
        assert_eq!(applied.caret, Ok(caret_at(2)));
        // 組字中每一鍵都查（位置退路要跟著游標），但只查剛放好的插入點一次，不另外讀選取。
        assert_eq!((doc.extents.get(), doc.selections.get()), (1, 0));
    }

    #[test]
    fn commit_without_composition_queries_the_caret_only_when_something_is_shown() {
        // 修正前：每一個只提交、不顯示任何東西的按鍵都多做一次 GetSelection 與 GetTextExt。
        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::Ready);
        let applied = commit(&ctx, None);
        assert_eq!(text(&doc), "前你好");
        assert_eq!(applied.caret, Err(Miss::NotRun));
        assert_eq!((doc.extents.get(), doc.selections.get()), (0, 0));
        // 提交後要顯示提示：查選取的插入點（假宿主不支援 GetSelection，回報原因）。
        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::Ready);
        let applied = commit_showing(&ctx, None, true);
        assert_eq!(applied.caret, Err(Miss::Range(E_NOTIMPL)));
        assert_eq!(doc.selections.get(), 1);
    }

    #[test]
    fn missing_layout_is_reported_instead_of_silently_dropping_the_position() {
        // 修正前：GetTextExt 失敗只留 None，外殼的 GetGUIThreadInfo 退路在 Chromium 也落空，
        // 候選窗靜默不顯示，tsf.log 什麼都沒有（#144）。
        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::NotReady);
        let applied = preedit(&ctx, 2);
        assert_eq!(text(&doc), "前ㄋㄧ", "拿不到位置不影響組字");
        assert!(applied.composition.is_some());
        assert_eq!(applied.caret, Err(Miss::Failed(TS_E_NOLAYOUT)));
        assert_eq!(Miss::Failed(TS_E_NOLAYOUT).to_string(), "GetTextExt TS_E_NOLAYOUT");
        // 修正前：失敗後再讀選取、再查一次 GetTextExt（選取就是同一個插入點，結果相同）。
        assert_eq!((doc.extents.get(), doc.selections.get()), (1, 0));

        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::Empty);
        let applied = preedit(&ctx, 2);
        assert!(matches!(applied.caret, Err(Miss::Empty(_))));
        // 去重類別不含座標：不同的空矩形算同一種情況。
        assert_eq!(Miss::Empty(RECT { left: 5, ..Default::default() }).class(), Miss::Empty(RECT::default()).class());

        let (_doc, ctx) = host(Sync::Run);
        let applied = preedit(&ctx, 2);
        assert!(matches!(applied.caret, Err(Miss::NoView(_))));
    }

    #[test]
    fn layout_change_requery_finds_the_caret_once_the_layout_arrives() {
        // Chromium：按鍵當下 TS_E_NOLAYOUT，renderer 排好版後送 OnLayoutChange；外殼這時以唯讀
        // edit session 重查，要查到同一個游標位置（組字起點 1 + 游標 2 = 文件位置 3）。
        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::NotReady);
        let applied = preedit(&ctx, 2);
        assert!(applied.caret.is_err());
        doc.layout.set(Layout::Ready);
        let found: Rc<Cell<Option<Located>>> = Rc::new(Cell::new(None));
        let sink = found.clone();
        request_locate(&ctx, 1, applied.composition.clone(), 2, Box::new(move |l| sink.set(Some(l)))).unwrap();
        assert_eq!(found.get(), None, "唯讀 session 由宿主排程（非同步）");
        drain(&doc);
        assert_eq!(found.get(), Some(Ok(caret_at(3))));
        assert_eq!(text(&doc), "前ㄋㄧ", "重查不改文件");
    }

    #[test]
    fn layout_change_requery_without_composition_uses_the_selection_or_reports_why() {
        // 空組字（Emoji 選單）沒有組字範圍：假宿主不支援 GetSelection，回報範圍錯誤而不是 panic。
        let (doc, ctx) = host(Sync::Run);
        doc.layout.set(Layout::Ready);
        let found: Rc<Cell<Option<Located>>> = Rc::new(Cell::new(None));
        let sink = found.clone();
        request_locate(&ctx, 1, None, 0, Box::new(move |l| sink.set(Some(l)))).unwrap();
        drain(&doc);
        assert_eq!(found.get(), Some(Err(Miss::Range(E_NOTIMPL))));
    }

    #[test]
    fn ctrl_space_toggles_when_the_host_refuses_a_sync_read_lock() {
        // #164：Word、Outlook 收到系統的 Ctrl＋Space 熱鍵當下拒絕同步唯讀鎖（TS_E_SYNCHRONOUS）。
        // 按鍵仍當成讀不到欄位而不送引擎，但熱鍵切換不讀文件、照常切換。
        use crate::privacy::{field, hotkey_allowed, Field};
        let (_, refusing) = host(Sync::Refuse);
        assert_eq!(field(Some(&refusing), 1, false), Field::Blocked);
        assert!(hotkey_allowed(Some(&refusing), 1, false));
        // 給鎖的宿主：沒有 InputScope 屬性的一般欄位，按鍵與熱鍵都照常。
        let (_, open) = host(Sync::Run);
        assert_eq!(field(Some(&open), 1, false), Field::Open);
        assert!(hotkey_allowed(Some(&open), 1, false));
        // 唯讀的欄位：不論給不給鎖都不切換。
        for sync in [Sync::Run, Sync::Refuse] {
            let (doc, readonly) = host(sync);
            doc.dynamic.set(windows::Win32::UI::TextServices::TF_SD_READONLY);
            assert_eq!(field(Some(&readonly), 1, false), Field::Blocked);
            assert!(!hotkey_allowed(Some(&readonly), 1, false));
        }
        assert!(!hotkey_allowed(None, 1, false));
    }
}
