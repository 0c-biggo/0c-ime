import AppKit
import InputMethodKit
import Carbon

@objc(LingxiInputController)
final class LingxiInputController: IMKInputController {
    private lazy var session = EngineHost.shared.session { [weak self] in
        !SecureInputPolicy.bypass(secure: IsSecureEventInputEnabled(), client: self?.client()?.bundleIdentifier())
    }
    private lazy var panel: CandidatePanel = {
        let panel = CandidatePanel()
        panel.choose = { [weak self] id in
            guard let self, let client = self.client() else { return }
            _ = self.send(Request(type: "select", index: id), to: client)
        }
        return panel
    }()
    private var snapshot: Snapshot? {
        didSet {
            guard snapshot == nil else { return }
            shownMarked = nil
            // 重設、失焦、改插入文字：下一段組字重新決定要不要浮動（#84）。
            floating.compositionEnded()
        }
    }
    // 上一次交給 App 的組字；內容相同時不重送（#108）。snapshot 清空（重設、失焦、改插入文字）時一併忘記。
    private var shownMarked: MarkedText.Shown?
    private var rendering = false
    // 最近一次提交的代號與文字：每段組字前確認游標仍緊接其後，才請引擎以它作為前文。確認過的代號是 0，組字清掉之後
    // 還要再確認：點到別處、刪字時 App 不一定通知輸入法。
    private var pendingContext: (id: UInt64, text: String)?
    private let replacement = NSRange(location: NSNotFound, length: 0)
    // 引擎冷啟動期間暫存的請求（含原始字元，引擎不處理時補送給 App），連上後依序重送。
    private let queued = RequestQueue()
    private var retry: Timer?
    // 浮動組字（#84，FloatingComposition.swift）：App 在組字中途自己結束組字的欄位，組字改畫在面板。
    private var floating = FloatingComposition()
    // 組字開頭的游標行（#84）：Chrome 沒有組字時給不出游標位置，在每段組字開頭（App 裡還有組字時）先記下，
    // 浮動組字的面板放在這裡，欄位改成固定浮動時也用它認欄位。
    private var compositionAnchor: NSRect?

    // 更新交接（#170，Retire.swift）：任一個輸入控制器還在組字時，收到 SIGTERM 也先不結束。
    private static let live = NSHashTable<LingxiInputController>.weakObjects()
    static func anyComposing() -> Bool { live.allObjects.contains { $0.snapshot?.composing == true || !$0.queued.isEmpty } }

    // Retain InputMethodKit's default mouse handling: clicking outside marked
    // text commits it. System shortcuts switch input sources (no Shift hook).
    override func recognizedEvents(_ sender: Any!) -> Int {
        Int(NSEvent.EventTypeMask.keyDown.rawValue | NSEvent.EventTypeMask.flagsChanged.rawValue)
    }

    // 單按 Shift（按下到放開之間沒有其他按鍵、也沒有 Command／Control／Option，按住不超過 0.3 秒）切換注音／英文，
    // 與 Windows、Linux 相同；保留已組好的字，英數插入游標處，切到英文時清掉未打完的注音（#90）。
    // 哪一側切換看設定「中英切換」（#117 toggle-key，預設右 Shift）；不切換的一側照舊交給系統（Shift 加字母仍是大寫）。
    // Caps Lock 另見 capsMode。左右各用一個 RightShiftTap（名稱沿用右 Shift，判斷規則兩側相同，也一樣忽略 Chromium／Electron 重複送的按下）。
    private var rightShift = RightShiftTap()
    private var leftShift = RightShiftTap()
    // 上一個操作是成功的切換：再按一次 Shift 時請核心放回切到英文時清掉的未打完注音（#90 防誤觸）。
    // 任何按鍵、其他請求、點選或失焦都清除。
    private var toggleArmed = false
    private lazy var hint = CandidatePanel()

    // Caps Lock 是英文大寫模式（#84，與 Windows 同樣輸出大寫）。Info.plist 宣告 TICapsLockLanguageSwitchCapable（#67），
    // 系統的「用大寫鎖定鍵切換 ABC」開著時短按由系統切換輸入法，按住才開大寫鎖定、走到這裡：開啟時先送出組字、切到英文並提示「英」，字母輸出大寫
    // （Shift＋字母也是大寫，同系統行為）；要中英混在同一段組字裡用右 Shift。
    // 關閉時回到開啟前的模式（#219）：由核心記住（caps_lock 請求，與 Windows、Linux 的 #173 同一套），Shift 切到英文再開關
    // Caps Lock 仍是英文；開著期間單按 Shift 切換過就照切換後的模式。提示照核心回覆的模式（#146）。
    // 以每個按鍵當下的 Caps Lock 狀態為準。
    private var capsMode = false
    // 這次開啟送的是 mode（舊引擎沒有 caps_lock_request，或剛登入引擎還沒起來問不到）：關閉也送 mode，照舊回注音／共用的模式。
    private var capsViaMode = false
    // #477：系統剛確認已解除鎖定時，App 排隊中的事件可能還帶著大寫。看到第一個未鎖定的事件或
    // 系統真的又鎖定就恢復只看事件。平常打字不查 HID。
    private var awaitingCapsRelease = false

    private func capsLock(_ event: NSEvent) -> Bool {
        let on = event.modifierFlags.contains(.capsLock)
        if awaitingCapsRelease {
            if on, SystemCapsLock.isOn == false { return false }
            awaitingCapsRelease = false
        }
        return on
    }

    private func syncCaps(_ on: Bool, client: IMKTextInput, showHint: Bool) {
        // 沒變化時不碰引擎能力（剛登入還不知道時會同步問一次引擎）。核心忘了 Caps Lock（mode 請求、重開 session）時重新告訴它。
        guard on != capsMode || !capsViaMode && (snapshot?.capsLock ?? false) != on else { return }
        let tried = !capsViaMode && session.capsLockRequests
        if tried {
            if send(Request(type: "caps_lock", on: on), to: client) {
                capsMode = on
                if showHint { showModeHint(client) }
                return
            }
            // 引擎回覆沒處理（交接中換成不認得 caps_lock 的引擎）才改送 mode；送不出去（失敗、安全輸入）就等下一個按鍵。
            guard snapshot?.handled == false, on != capsMode else { return }
        } else if on == capsMode { return }
        if on, snapshot?.composing == true || !queued.isEmpty {
            _ = send(Request(type: "commit"), to: client)
        }
        guard send(Request(type: "mode", on: on), to: client) else { return }
        // 冷啟動的 open 可能剛在上面取得能力，補同步 Caps 的來源（小寫風格要靠它打小寫）；關閉照舊送 mode。
        if on, !tried, session.capsLockRequests { _ = send(Request(type: "caps_lock", on: true), to: client) }
        capsMode = on
        capsViaMode = on
        if showHint { showModeHint(client) }
    }

    private func showModeHint(_ client: IMKTextInput) {
        // #388：設定「切換中英時在游標旁提示」關閉時不畫（選單列的圖示照常）。
        // #146：Caps 關閉不一定回注音；只顯示核心已確認的模式。
        // 冷啟動／排隊時快照仍可能是舊的，與 Shift 一樣不先猜測提示。
        guard session.modeSwitchHint, !queued.isProcessing, queued.isEmpty, let mode = snapshot?.mode else { return }
        hint.level = panel.level
        hint.showHint(mode == "english" ? "英" : session.kind.indicator, at: caretRect(client))
    }

    private func handleFlags(_ event: NSEvent, client: IMKTextInput) -> Bool {
        let caps = capsLock(event)
        let key = FlagsKey.of(keyCode: event.keyCode, capsLock: caps, capsMode: capsMode)
        if key == .capsLock {
            syncCaps(caps, client: client, showHint: true)
            return false
        }
        guard key != .other else {
            rightShift.reset()
            leftShift.reset()
            return false
        }
        // 遠端桌面送來的 Shift 分不出左右：「中英切換」開了右 Shift 就當右側，否則當左側，開了哪一側都能切換（#308）。
        let left = key == .remoteShift ? !session.shiftToggles(left: false) : key == .leftShift
        // 另一側 Shift 的變化讓這一側不再是單按。
        if left { rightShift.reset() } else { leftShift.reset() }
        let modified = !event.modifierFlags.intersection([.command, .control, .option]).isEmpty
        let pressed = event.modifierFlags.contains(.shift)
        let limit = session.shiftTapLimit
        // 這一側 Shift 此刻實際上是否按著；Chromium 晚到的重複按下送來時鍵早已放開（#148）。
        // 遠端注入的事件沒有 Shift 的 keyCode，改看系統的修飾鍵狀態。
        let held = !pressed || (key == .remoteShift ? CGEventSource.flagsState(.combinedSessionState).contains(.maskShift)
                                                    : CGEventSource.keyState(.combinedSessionState, key: CGKeyCode(event.keyCode)))
        let at = RightShiftTap.eventTime(timestamp: event.timestamp, now: ProcessInfo.processInfo.systemUptime,
                                         sinceLastModifierChange: CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: .flagsChanged))
        let toggle = left ? leftShift.flags(pressed: pressed, modified: modified, at: at, limit: limit, held: held)
                          : rightShift.flags(pressed: pressed, modified: modified, at: at, limit: limit, held: held)
        // 確定是單按時才看設定（快取，不等引擎）；這一側沒開時照舊交給系統。
        guard toggle, session.shiftToggles(left: left) else { return false }
        guard send(Request(type: "toggle", restore: toggleArmed ? true : nil), to: client) else { return false }
        // 只有單按 Shift 的這次 toggle 已確認從英文切回注音才解除鎖定（#477）。
        // activateServer、setValue 也會在換文件時發生，排隊中的請求則還沒有切換結果。
        if caps, !queued.isProcessing, queued.isEmpty, snapshot?.mode == "zhuyin",
           session.capsLockOffOnZhuyin, SystemCapsLock.turnOff() {
            awaitingCapsRelease = true
            syncCaps(false, client: client, showHint: false)
        }
        toggleArmed = true
        showModeHint(client)
        return true
    }

    override func handle(_ event: NSEvent!, client sender: Any!) -> Bool {
        // 主執行緒停頓（#391）：這個鍵連同引擎往返與對 App 的呼叫花了 0.3 秒以上就記一次（ShellStats）。
        let started = ShellStats.shared.mark()
        defer { ShellStats.shared.noteStall("key", since: started) }
        guard let event, let client = sender as? IMKTextInput else { return false }
        if !prepared {
            prepare(client)
            Product.log("key before activateServer; using %@", session.kind.rawValue)
        }
        RetireMonitor.shared.noteKey()
        if event.type == .keyDown {
            floating.keyArrives(composing: snapshot?.composing == true)
        }
        Self.live.add(self)
        guard !bypassSecureInput(client) else {
            if event.type == .keyDown { explainSecureInput(client, modifiers: event.modifierFlags) }
            return false
        }
        if secureWarned { // 安全輸入放掉了：提示還在畫面上就收掉
            secureWarned = false
            hint.orderOut(nil)
        }
        if event.type == .flagsChanged { return handleFlags(event, client: client) }
        guard event.type == .keyDown else { return false }
        // 安全輸入期間直接交還終端機的按鍵不列入診斷次數和時間。
        ShellStats.shared.noteKey()
        rightShift.otherKey()
        leftShift.otherKey()
        toggleArmed = false // 交還 App 的快捷鍵與未對應的按鍵也算切換之後的操作
        // 用快捷鍵切換簡體字（#192）：設定開著（引擎回報 simplified_hotkey）時吃掉 ⌃⇧F11，跟選單的「輸出簡體字」同一條路：
        // 組字不動、游標旁提示「已切換為輸出簡體字／繁體字」，選單打勾跟著變。設定關閉或舊引擎時照一般快捷鍵交給 App。
        if KeyMapping.simplifiedHotkey(code: event.keyCode, modifiers: event.modifierFlags), session.simplifiedHotkey {
            simplifiedMenuAction(nil)
            return true
        }
        let caps = capsLock(event)
        syncCaps(caps, client: client, showHint: false)
        var modifiers = event.modifierFlags
        var text = event.characters
        if !caps, modifiers.contains(.capsLock) {
            modifiers.remove(.capsLock)
            if !modifiers.contains(.shift) { text = text?.lowercased() }
        }
        // Ctrl＋標點打全形（#168）：注音模式、引擎回報 ctrl_punctuation 時交給引擎插進組字區，沒在組字時也一樣。
        // 引擎沒處理（設定剛關掉、模式不同步）就照下面的一般快捷鍵先送出組字再交給 App。
        if let ctrl = KeyMapping.ctrlPunct(code: event.keyCode, modifiers: modifiers),
           session.ctrlPunct(key: ctrl), !capsMode, snapshot?.mode != "english" {
            confirmDocumentContext(client)
            if send(Request(type: "key", key: ctrl), to: client, characters: KeyMapping.ctrlPunctText[ctrl]) { return true }
            if !flushQueuedEnglish(to: client) { commitNow(client) }
            forgetDigit(client)
            return false
        }
        let digit = KeyMapping.previewDigit(code: event.keyCode, modifiers: modifiers)
        if let digit, !queued.isProcessing, !rendering, queued.isEmpty, let selection = snapshot?.previewSelection(digit) {
            return send(selection, to: client)
        }
        guard let key = KeyMapping.key(code: event.keyCode, characters: text,
                                       modifiers: modifiers, vocabKeys: session.vocabKeys,
                                       styleShiftSpace: session.styleShiftSpace, capsLower: session.styleCapsLower) else {
            if !flushQueuedEnglish(to: client) { commitNow(client) }
            forgetDigit(client) // ⌘V 等快捷鍵之後游標前不一定還是數字（#337）
            return false
        }
        confirmDocumentContext(client)
        let characters = KeyMapping.text(for: key)
        // 英文模式下沒有組字時引擎交還字母，App 照 Caps Lock 收到大寫，與右 Shift 的英文模式同一條路。
        return send(Request(type: "key", key: key, digitBefore: digitBefore(client, characters: characters)),
                    to: client, characters: characters, previewDigit: digit)
    }

    // 輸入法選單（選單列的輸入來源選單）：背景執行被關閉時固定顯示回去的入口，不只靠通知。
    // 系統每次組字更新後都會要一次選單（一個按鍵一次），這裡只讀快取、不做同步查詢，查詢都丟到背景並節流（#148）：
    // 主執行緒卡住時系統把按鍵原樣交給 App（變英文），選單裡靈犀的項目只剩「……」。
    override func menu() -> NSMenu! {
        let started = ShellStats.shared.mark()
        defer { ShellStats.shared.noteStall("menu", since: started) }
        let menu = NSMenu()
        menu.autoenablesItems = false
        UpdateMenuMonitor.shared.refreshForMenu()
        UpdateMenuMonitor.shared.append(to: menu, target: self, action: #selector(updateMenuAction(_:)))
        // 「輸出簡體字」（#169）：可以打勾，放在「我的詞彙…」下面（append 的第一個分隔線之前）。引擎能即時切換時照引擎
        // 目前的值；舊引擎照 0c-update 回報的設定檔。都不知道時（0.2.1 以前的 0c-update、引擎沒在執行）不顯示。
        if let on = Self.simplifiedState() {
            let item = NSMenuItem(title: "輸出簡體字", action: #selector(simplifiedMenuAction(_:)), keyEquivalent: "")
            item.target = self
            item.state = on ? .on : .off
            item.isEnabled = true
            let at = menu.items.firstIndex(where: \.isSeparatorItem) ?? menu.items.count
            menu.insertItem(item, at: at)
        }
        if session.refused {
            let item = NSMenuItem(title: session.kind.unavailable, action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.insertItem(item, at: 0)
            menu.insertItem(.separator(), at: 1)
        }
        ModelStatusMonitor.shared.refreshForMenu()
        let models = ModelStatusMonitor.shared.labels
        if !models.isEmpty { menu.addItem(.separator()) }
        for title in models {
            let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        }
        UpdateAgentMonitor.shared.refreshStatus(minimumInterval: UpdateMenuMonitor.menuRefreshInterval)
        guard let status = UpdateAgentMonitor.shared.status else { return menu } // 啟動後第一次查詢還沒回來
        menu.addItem(.separator())
        switch status {
        case .requiresApproval:
            menu.addItem(NSMenuItem(title: "自動更新已關閉 — 開啟背景執行…", action: #selector(openLoginItems(_:)), keyEquivalent: ""))
        case .enabled:
            let item = NSMenuItem(title: "背景排程：已開啟", action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        default:
            let item = NSMenuItem(title: "背景排程：未設定", action: nil, keyEquivalent: "")
            item.isEnabled = false
            menu.addItem(item)
        }
        return menu
    }

    @objc func openLoginItems(_ sender: Any?) { UpdateAgentMonitor.openSettings() }

    static func simplifiedState() -> Bool? {
        if EngineSession.simplifiedLive { return EngineSession.outputSimplified }
        return UpdateMenuMonitor.shared.status?.outputSimplified
    }

    /// 選單的「輸出簡體字」（#169）：引擎能即時切換時直接在這個欄位的 session 送請求（組字不動、之後送出的字立刻照新設定，
    /// 引擎寫設定檔），在游標旁提示「已切換為輸出簡體字／繁體字」。IMKit 的 sender 是 infoDictionary，這裡不需要它。
    /// 舊引擎或引擎還沒起來時退回 0c-update set output-simplified … -apply -notify。
    @objc func simplifiedMenuAction(_ sender: Any?) {
        let started = ShellStats.shared.mark()
        defer { ShellStats.shared.noteStall("menu_action", since: started) }
        let on = !(Self.simplifiedState() ?? false)
        // 跟按鍵一樣在 queued.perform 裡請求與畫出：組字中切換時 render 要把換過字的組字交給 App（queued.present），
        // 不在 perform 裡就踩到 RequestQueue 的 precondition，整個輸入法當掉（#347）。
        if EngineSession.simplifiedLive, let client = client(), !bypassSecureInput(client), !queued.isProcessing, queued.isEmpty,
           let next = try? queued.perform({ () throws -> Snapshot? in
               let next = try session.handle(Request(type: "output_simplified", on: on))
               guard next.handled else { return nil }
               var shown = next
               shown.notices = nil // 提示用游標旁的小面板，不留在候選窗
               render(shown, to: client)
               return next
           }) {
            EngineSession.note(next)
            if let notice = next.visibleNotices.first {
                hint.level = panel.level
                hint.showHint(notice, at: caretRect(client), for: 1.6)
            }
            ModelStatusMonitor.shared.refresh()
            return
        }
        UpdateMenuMonitor.shared.setSimplified(on)
    }

    @objc func updateMenuAction(_ sender: Any?) {
        if let item = UpdateMenuMonitor.selectedItem(from: sender) { UpdateMenuMonitor.shared.perform(item) }
    }

    override func activateServer(_ sender: Any!) {
        let started = ShellStats.shared.mark()
        defer { ShellStats.shared.noteStall("activate", since: started) }
        ShellStats.shared.noteActivate()
        prepare(sender as? IMKTextInput)
    }

    /// 這個控制器做過 `prepare`。
    private var prepared = false

    /// 開始在一個輸入框打字前的準備：清掉狀態、確定是哪一種輸入法、固定鍵盤排列。平常由 activateServer 做；這個行程重新啟動後
    /// （更新、當掉）使用者留在同一個輸入框時，App 那邊以為還啟用著，系統不再呼叫 activateServer，第一個按鍵直接進來
    /// （macOS 27.2.1 實測），由 handle 補做一次。
    private func prepare(_ client: IMKTextInput?) {
        prepared = true
        secureWarned = false
        floating.reset()
        compositionAnchor = nil
        dropQueued()
        capsMode = false
        capsViaMode = false
        toggleArmed = false
        rightShift.reset()
        leftShift.reset()
        hint.orderOut(nil)
        snapshot = nil
        pendingContext = nil
        lastCaret = nil
        session.reset()
        session.use(.current)
        kindWarned = false
        panel.orderOut(nil)
        // 從設定程式改完切換鍵回到 App 時，在背景先把新設定讀進快取；單按 Shift 不在主執行緒上問引擎（#148）。
        ModelStatusMonitor.shared.refresh()
        client?.overrideKeyboard(withKeyboardNamed: "com.apple.keylayout.US")
    }

    override func deactivateServer(_ sender: Any!) {
        let started = ShellStats.shared.mark()
        defer { ShellStats.shared.noteStall("deactivate", since: started) }
        ShellStats.shared.noteDeactivate()
        leave(sender as? IMKTextInput)
    }

    /// 系統通知目前的輸入模式：每次切過來在 activateServer 之後，以及在同一套的幾種輸入法之間切換時。
    /// 這個行程重新啟動後留在同一個輸入框時沒有通知，見 InputKind.current。
    override func setValue(_ value: Any!, forTag tag: Int, client sender: Any!) {
        if tag == Int(kTextServiceInputModePropertyTag), let mode = value as? String, let kind = InputKind(mode: mode) {
            InputKind.note(kind)
            if kind != session.kind {
                leave(sender as? IMKTextInput)
                session.use(kind)
                kindWarned = false
            }
        }
        super.setValue(value, forTag: tag, client: sender)
    }

    /// 送出組字，忘掉這個欄位的狀態。
    private func leave(_ client: IMKTextInput?) {
        dropQueued()
        capsMode = false
        capsViaMode = false
        toggleArmed = false
        rightShift.reset()
        leftShift.reset()
        hint.orderOut(nil)
        if let client { commitNow(client) }
        floating.reset()
        dropQueued() // callbacks from the old client must not survive focus loss
        pendingContext = nil
        lastCaret = nil
        session.reset()
        snapshot = nil
        panel.orderOut(nil)
    }

    /// App 要求結束組字（點到別處、網頁把輸入框 blur 等）。輸入法自己因按鍵、失焦送出組字走 commitNow，不經過這裡。
    /// 剛把組字交給 App 就被結束的是 App 自己結束的（#84）：這段組字不送出，改畫在面板。
    override func commitComposition(_ sender: Any!) {
        let started = ShellStats.shared.mark()
        defer { ShellStats.shared.noteStall("commit", since: started) }
        toggleArmed = false // 點到別處等由系統結束組字的時機；沒有組字時也不再放回注音
        guard let client = sender as? IMKTextInput else { return }
        forgetDigit(client) // 點到別處：游標不一定還在剛打的數字後面（#337）；組字中由下面的送出清掉
        let composing = snapshot?.composing == true && queued.isEmpty && !queued.isProcessing
        let shown = shownMarked?.text.string
        // App 回報的組字位置：Chrome 這時已結束組字，回報的仍是剛結束的那段（殘字的位置）。只在可能救回時才問。
        var location: Int?
        if composing, shown != nil {
            let range = client.markedRange()
            if range.location != NSNotFound { location = range.location }
        }
        let wasSticky = floating.sticky
        switch floating.appEndsComposition(at: ProcessInfo.processInfo.systemUptime, composing: composing, shown: shown,
                                           location: location, line: compositionAnchor) {
        case .ignore:
            return
        case .rescue:
            shownMarked = nil // App 已經把組字留成文字，App 裡沒有組字了
            let field = floating.sticky && !wasSticky
            ShellStats.shared.noteFloating(bundle: client.bundleIdentifier(), field: field)
            Product.log("the app ended the composition; showing it in the panel%@", field ? " (field switched to floating)" : "")
            if let snapshot, !rendering { showPanel(snapshot, client: client) }
        case .commit:
            commitNow(client)
        }
    }

    /// #337：上一個交還 App 的是數字，之後又有不經過核心的事時，沒在組字、沒有排隊的請求才讓核心清掉那個位元。
    private func forgetDigit(_ client: IMKTextInput) {
        guard session.digitPassed, !queued.isProcessing, queued.isEmpty, !rendering,
              snapshot?.composing != true, !bypassSecureInput(client) else { return }
        session.forgetDigit()
    }

    private func commitNow(_ client: IMKTextInput) {
        toggleArmed = false
        guard !bypassSecureInput(client), snapshot?.composing == true || !queued.isEmpty else { return }
        _ = send(Request(type: "commit"), to: client)
    }

    override func hidePalettes() { panel.orderOut(nil) }
    override func inputControllerWillClose() {
        floating.reset()
        dropQueued()
        pendingContext = nil
        panel.orderOut(nil)
        session.reset()
        snapshot = nil
        super.inputControllerWillClose()
    }

    /// 只比對游標（無選取）前的文字是否正好是剛提交的內容；讀到的文字不送出、不記錄。
    private func confirmDocumentContext(_ client: IMKTextInput) {
        guard !queued.isProcessing, queued.isEmpty, !rendering,
              snapshot?.composing != true, let pending = pendingContext else { return }
        pendingContext = nil
        guard session.isOpen else { return }
        let confirmed = CaretText.before(selection: client.selectedRange(), length: (pending.text as NSString).length,
                                         read: { client.attributedSubstring(from: $0)?.string }) == pending.text
        if confirmed { pendingContext = (0, pending.text) }
        if confirmed == (pending.id != 0) {
            _ = try? session.handle(Request(type: "context", on: confirmed, contextID: pending.id))
        }
    }

    /// 游標前一個字是不是阿拉伯數字（#337）：沒在組字時有字的按鍵（可能開始組字）才讀，只把是／不是交給引擎，不送、不記那個字。
    /// 在 ABC 打的數字（macOS 預設不用 Shift 切換）完全不經過輸入法；沒在組字時點到別處 IMKit 也不通知輸入法——
    /// 這兩種都只有讀游標前一個字才知道，讀到「不是數字」就讓引擎清掉英文模式交還數字時記下的位元。同 Windows 外殼。
    /// 英文模式（右 Shift、Caps Lock）、組字中、前文確認關閉（ZUIN_DOCUMENT_CONTEXT=0）、還有排隊或處理中的請求時不讀；
    /// 使用者的前文設定、暫停由引擎決定。私人欄位：密碼欄位系統切到 ABC、不經過輸入法，終端機的安全輸入在 handle 開頭就放行了。
    /// 讀法、限制與已確認前文相同（CaretText）。
    private func digitBefore(_ client: IMKTextInput, characters: String?) -> Bool? {
        guard characters != nil, session.contextEnabled, !capsMode, snapshot?.mode != "english",
              snapshot?.composing != true, !queued.isProcessing, queued.isEmpty, !rendering else { return nil }
        return CaretText.digitBefore(selection: client.selectedRange(), read: { client.attributedSubstring(from: $0)?.string })
    }

    private func dropQueued() {
        awaitingCapsRelease = false
        retry?.invalidate()
        retry = nil
        if !queued.isEmpty { capsMode = false; capsViaMode = false }
        queued.clear()
    }

    // Terminal 的安全鍵盤輸入仍可能把事件交給 IMK。必須在解析按鍵、讀取前文及
    // 重播前攔下；只保留已顯示的舊組字，不請引擎提交（避免評分／學習）。
    // 只看客戶端是不是終端機：別的 App 留著的安全輸入不能讓這裡停擺（見 SecureInputPolicy）。
    private func bypassSecureInput(_ client: IMKTextInput) -> Bool {
        guard SecureInputPolicy.bypass(secure: IsSecureEventInputEnabled(), client: client.bundleIdentifier()) else { return false }
        dropQueued()
        rightShift.reset()
        leftShift.reset()
        capsMode = false
        capsViaMode = false
        pendingContext = nil
        lastCaret = nil
        panel.orderOut(nil)
        if !secureWarned { hint.orderOut(nil) } // 接著打的鍵不能把安全輸入的提示收掉
        let text = snapshot?.text ?? ""
        snapshot = nil
        session.reset()
        if !rendering, !text.isEmpty {
            rendering = true
            client.insertText(text, replacementRange: replacement)
            rendering = false
        }
        return true
    }

    // 安全輸入的提示，每次切過來、或中間恢復過之後，只在第一個原樣交給 App 的鍵出現一次。
    private var secureWarned = false

    /// 終端機裡安全輸入開著，這個鍵原樣交給 App（bypassSecureInput）。不看是哪個鍵，也不讀 App 的文字，只問游標位置。
    /// 只記提示出現的次數，不逐鍵計數：這時打的可能是密碼，次數會洩漏長度。
    private func explainSecureInput(_ client: IMKTextInput, modifiers: NSEvent.ModifierFlags) {
        guard modifiers.intersection([.command, .control, .option]).isEmpty else { return } // 快捷鍵本來就交給 App
        // 第一次事件可能還查不到客戶端，等能辨識時才判斷是否提示。
        guard !secureWarned, let bundle = client.bundleIdentifier() else { return }
        secureWarned = true
        guard !SecureInputPolicy.entryEnabled(bundle) else { return }
        hint.level = panel.level
        hint.showHint(SecureInputPolicy.notice, at: caretRect(client), for: 3)
        ShellStats.shared.noteSecureInputNotice()
    }

    // 引擎啟動中：每 50ms 檢查一次，連上後依序重送；5 秒內都沒起來就放棄（按鍵遺失，記錄原因）。
    private func scheduleReplay(_ client: IMKTextInput) {
        guard retry == nil else { return }
        let started = ProcessInfo.processInfo.systemUptime
        retry = Timer.scheduledTimer(withTimeInterval: 0.05, repeats: true) { [weak self] _ in
            guard let self else { return }
            let tick = ShellStats.shared.mark() // 不能叫 started：下面的 5 秒放棄用的是排程開始的時間
            defer { ShellStats.shared.noteStall("replay", since: tick) }
            guard !self.bypassSecureInput(client), !self.queued.isProcessing, !self.rendering else { return }
            if self.session.ready() {
                self.retry?.invalidate()
                self.retry = nil
                self.replay(client)
            } else if ProcessInfo.processInfo.systemUptime - started > 5 {
                Product.log("engine did not start; dropped %d queued keys", self.queued.count)
                self.dropQueued()
            }
        }
    }

    // 開不了這一種輸入法的提示，每次切過來只出現一次。
    private var kindWarned = false

    private func warnUnavailable(_ client: IMKTextInput) {
        guard !kindWarned else { return }
        kindWarned = true
        hint.level = panel.level
        hint.showHint(session.kind.unavailable, at: caretRect(client), for: session.kind.needsTable ? 3 : 1.6) // 沒有碼表的那句較長
    }

    private func replay(_ client: IMKTextInput) {
        guard !queued.isProcessing, !bypassSecureInput(client) else { return }
        Product.log("replay started (%d requests)", queued.count)
        defer { Product.log("replay ended (%d pending requests)", queued.count) }
        do {
            try queued.drain { item in
                guard !bypassSecureInput(client) else { return }
                let generation = queued.cancellationGeneration
                // 前面的按鍵可能剛開啟、翻頁或收起預覽。依上一筆回覆選字，沒有對應項目就送原鍵。
                let selection = item.previewDigit.flatMap { snapshot?.previewSelection($0) }
                let next = try session.handle(selection ?? item.request)
                render(next, to: client)
                guard queued.cancellationGeneration == generation, !queued.isEmpty, !bypassSecureInput(client) else { return }
                if !next.handled, let characters = item.characters, !characters.isEmpty {
                    // Keep this callback inside the queue's processing guard too.
                    queued.present { client.insertText(characters, replacementRange: replacement) }
                }
            }
        } catch EngineError.starting {
            scheduleReplay(client)
        } catch EngineError.kindUnavailable {
            // 引擎啟動完才知道開不了：暫存的按鍵照原本的字交給 App。
            let text = queued.characters
            _ = fail(EngineError.kindUnavailable, client: client)
            rendering = true
            if !text.isEmpty { client.insertText(text, replacementRange: replacement) }
            rendering = false
        } catch {
            Product.log("replay failed (%@)", String(describing: error))
            dropQueued()
        }
    }

    /// IMKTextInput can insert text but cannot replay a host command. If the
    /// engine is still starting or presenting a known synchronous reply, deliver
    /// the known English text and queued letters, then release the native key.
    @discardableResult
    private func flushQueuedEnglish(to client: IMKTextInput) -> Bool {
        guard (!rendering || queued.isPresenting), !bypassSecureInput(client),
              snapshot?.text.isEmpty != false || snapshot?.englishPending == true,
              let text = queued.englishLiteral(initial: snapshot?.text ?? "",
                                               english: snapshot?.mode == "english",
                                               pending: snapshot?.englishPending == true) else { return false }
        let caps = capsMode, viaMode = capsViaMode
        let placeholder = placeholderShown // 下面重設會清掉記錄；App 裡的佔位（#283）要跟著拿掉
        // Caps Lock 帶來的英文（#219）在新 session 用 caps_lock 還原，關掉 Caps Lock 才會回到開啟前的模式。
        let restore = snapshot?.capsEnglish == true ? Request(type: "caps_lock", on: true) : Request(type: "mode", on: true)
        dropQueued()
        capsMode = caps
        capsViaMode = viaMode
        let generation = queued.cancellationGeneration
        session.reset()
        snapshot = nil
        pendingContext = nil
        panel.orderOut(nil)
        queued.append(restore)
        let wasRendering = rendering
        rendering = true
        if !text.isEmpty || placeholder {
            let deliver = {
                if text.isEmpty { self.clearMarkedText(client) }
                else { client.insertText(text, replacementRange: self.replacement) }
            }
            if queued.isProcessing { queued.present(deliver) }
            else { queued.perform { queued.present(deliver) } }
        }
        rendering = wasRendering
        // A focus/security callback may have invalidated this controller.
        guard queued.cancellationGeneration == generation, !bypassSecureInput(client), !queued.isEmpty else { return true }
        scheduleReplay(client)
        return true
    }

    private func enqueue(_ request: Request, characters: String?, client: IMKTextInput, previewDigit: String? = nil) {
        let wasEmpty = queued.isEmpty
        queued.append(request, characters: characters, previewDigit: previewDigit)
        if wasEmpty { Product.log("requests queued") }
        if !queued.isProcessing && !rendering { scheduleReplay(client) }
    }

    /// 多欄英文補字的 ← →：頭尾的交給程式。還有暫存按鍵時快照是舊的，重播時引擎不吃的方向鍵還不回程式，所以不算。
    private func movesEnglishHighlight(_ key: String?) -> Bool {
        guard queued.isEmpty, let list = snapshot?.candidates, (list.columns ?? 0) > 1 else { return false }
        return key == "Right" && list.highlight + 1 < list.items.count || key == "Left" && list.highlight > 0
    }

    @discardableResult
    private func send(_ request: Request, to client: IMKTextInput, characters: String? = nil, previewDigit: String? = nil) -> Bool {
        if request.type != "toggle" { toggleArmed = false }
        guard !bypassSecureInput(client) else { return false }
        // Enter 只送出英文單字、不交給 App（#235）：排隊中也照順序交給引擎，不先送出再放行。
        let bufferConsumesNamedKey = snapshot?.englishPending == true &&
            (["Backspace", "ShiftBackspace", "Escape", "Enter"].contains(request.key ?? "") ||
             snapshot?.candidates != nil && ["Tab", "Up", "Down"].contains(request.key ?? "") ||
             movesEnglishHighlight(request.key))
        if request.type == "key", characters == nil, !bufferConsumesNamedKey,
           flushQueuedEnglish(to: client) { return false }
        if queued.isProcessing || rendering || !queued.isEmpty {
            // Mode-only startup and a completed commit cannot consume idle
            // host commands. Named keys cannot be restored with insertText.
            if request.type == "key", characters == nil,
               queued.canPassNamedKey(composing: snapshot?.composing == true) { return false }
            // 前面還有暫存的按鍵：排在後面，保持順序。
            enqueue(request, characters: characters, client: client, previewDigit: previewDigit)
            return true
        }
        defer {
            if !queued.isEmpty { scheduleReplay(client) }
        }
        func perform(_ request: Request) throws -> Bool {
            try queued.perform {
                let next = try session.handle(request)
                render(next, to: client)
                return next.handled
            }
        }
        // 引擎在這個欄位還連著時結束了（更新交接、套用設定重啟、當掉，#119）：沒有組字時開新連線重送這個鍵一次，
        // 引擎還沒起來就照冷啟動暫存。舊 session 裡沒有畫面上的東西，這個鍵也沒被處理過，不會重複提交；
        // 英文模式在新 session 先還原。沒這樣做時這個鍵原樣交給 App：句首的「5」加空白變成「5 」，↓ 也開不了候選。
        // 組字中斷線照下面的通則：畫面上的組字保留成文字、按鍵交還 App。
        var restoreMode: Request?
        var reopened = false
        while true {
            do {
                if let mode = restoreMode {
                    _ = try perform(mode)
                    restoreMode = nil
                }
                return try perform(request)
            } catch EngineError.disconnected where !reopened && snapshot?.composing != true {
                reopened = true
                // Caps Lock 帶來的英文（#219）用 caps_lock 還原，關掉 Caps Lock 才會回到開啟前的模式。
                if snapshot?.capsEnglish == true { restoreMode = Request(type: "caps_lock", on: true) }
                else if snapshot?.mode == "english" { restoreMode = Request(type: "mode", on: true) }
                Product.log("engine restarted; reconnecting")
            } catch EngineError.starting {
                if let mode = restoreMode { enqueue(mode, characters: nil, client: client) }
                // 沒有組字、也沒有排隊中的按鍵時，Enter、Backspace、方向鍵這類具名鍵引擎一定不處理：
                // 直接交還 App 照常執行（例如選取文字後按刪除），不暫存、不吞掉。
                if request.type == "key", characters == nil, snapshot?.composing != true { return false }
                enqueue(request, characters: characters, client: client, previewDigit: previewDigit)
                return true
            } catch {
                return fail(error, client: client)
            }
        }
    }

    /// App 裡的組字只是候選窗開著時的佔位（#283），不是引擎的文字：結束時拿掉，不能當成文字送出。
    private var placeholderShown: Bool { shownMarked != nil && snapshot?.text.isEmpty != false }

    private func clearMarkedText(_ client: IMKTextInput) {
        shownMarked = nil
        client.setMarkedText(NSAttributedString(string: ""), selectionRange: NSRange(location: 0, length: 0),
                             replacementRange: replacement)
    }

    /// 引擎無法使用：畫面上的組字照原樣留成文字，按鍵交還 App；下一個按鍵開新的 session。
    private func fail(_ error: Error, client: IMKTextInput) -> Bool {
        dropQueued()
        // EngineSession discarded its session. Reapply held Caps Lock to the
        // next one even when there were no queued requests to drop.
        capsMode = false
        capsViaMode = false
        // Preserve the visible composition as literal text on failure, then
        // release the original key. The next key starts a fresh session.
        rendering = true
        if let text = snapshot?.text, !text.isEmpty {
            client.insertText(text, replacementRange: replacement)
        } else if placeholderShown {
            clearMarkedText(client) // 候選窗開著時的佔位（#283）不能留在 App 裡
        }
        snapshot = nil
        pendingContext = nil
        panel.orderOut(nil)
        rendering = false
        // A callback during the fallback must not resurrect old requests.
        dropQueued()
        if case EngineError.kindUnavailable = error {
            warnUnavailable(client)
            return false
        }
        Product.log("engine unavailable (%@)", String(describing: error))
        return false
    }

    // 同一個有效矩形提供 x、y。混用 firstRect 的 x 與快取行矩形的 y，會在
    // TextEdit 移動視窗後只移動候選的水平位置；零高度矩形也不能覆蓋有效的行錨點。
    private var lastCaret: NSRect?

    /// 浮動組字（#84）時 App 裡沒有組字、游標不動，以組字開頭（index 0）定位。
    private func caretRect(_ client: IMKTextInput) -> NSRect {
        var line = NSRect.zero
        let index = floating.floating ? 0 : max(0, (snapshot?.cursor.utf16 ?? 0) - 1)
        _ = client.attributes(forCharacterIndex: index, lineHeightRectangle: &line)
        if !CaretGeometry.valid(line), index != 0 {
            _ = client.attributes(forCharacterIndex: 0, lineHeightRectangle: &line)
        }
        var cursor = NSRect.zero
        let selected = client.selectedRange()
        if selected.location != NSNotFound {
            cursor = client.firstRect(forCharacterRange: NSRange(location: selected.location, length: 0), actualRange: nil)
        }
        guard let caret = CaretGeometry.resolve(cursor: cursor, line: line, screens: NSScreen.screens.map(\.frame))
        else { return (floating.floating ? compositionAnchor : nil) ?? lastCaret ?? .zero }
        lastCaret = caret
        return caret
    }

    private func render(_ next: Snapshot, to client: IMKTextInput) {
        guard !bypassSecureInput(client) else { return }
        rendering = true
        defer { rendering = false }
        let generation = queued.cancellationGeneration
        // App 裡有組字：引擎的組字，或候選窗開著時的佔位（#283，引擎那邊沒有文字）。
        let hadMarkedText = !(snapshot?.text.isEmpty ?? true) || shownMarked != nil
        let wasComposing = snapshot?.composing == true
        snapshot = next
        EngineSession.note(next) // 「輸出簡體字」在別處切換後跟上（#169）
        if next.bell == true {
            NSSound.beep() // 打錯注音時提示（#300）：系統的提示音（NSBeep），照使用者的音效設定
            Product.log("bell")
        }
        if !wasComposing, next.composing {
            var line: NSRect?, caret: Int?
            if floating.needsField {
                line = fieldLine(client)
                let selection = client.selectedRange()
                if selection.location != NSNotFound, selection.length == 0 { caret = selection.location }
            }
            floating.compositionStarts(line: line, caret: caret)
        }
        let now = ProcessInfo.processInfo.systemUptime
        if let commit = next.commit, !commit.isEmpty {
            shownMarked = nil // insertText 取代了 App 裡的組字
            var range = leftoverRange(client) ?? replacement
            // 浮動組字送出一個字（#84）：App 裡沒有組字時，Chromium 把只有一個 UTF-16 單位的文字當成這個按鍵打出的字元，
            // 跟在原本的按鍵後面送給網頁；網頁攔下那個鍵（搜尋框按 Enter 開啟結果時 preventDefault）字就不見了。
            // 給明確的位置（目前的游標）讓 Chromium 直接插入；兩個字以上本來就直接插入（網頁收到 keyCode 229）。
            if range.location == NSNotFound, floating.floating, (commit as NSString).length == 1 {
                let selection = client.selectedRange()
                if selection.location != NSNotFound, selection.length == 0 { range = selection }
            }
            // 浮動組字送出後游標應在哪裡：下一段組字開始時用來判斷是不是換了輸入框（App 裡沒有組字，插在游標處）。
            var start: Int?
            if floating.floating {
                let selection = range.location != NSNotFound ? range : client.selectedRange()
                if selection.location != NSNotFound { start = selection.location }
            }
            queued.present { client.insertText(commit, replacementRange: range) }
            floating.textInserted(at: now)
            floating.caretAfterInsert(start.map { $0 + (commit as NSString).length })
            guard queued.cancellationGeneration == generation else { return }
            pendingContext = session.contextEnabled ? next.contextID.map { ($0, commit) } : nil
        } else if !next.composing, let range = leftoverRange(client) {
            // 救回的組字被取消（Esc、刪光）：App 留下的殘字也一起刪掉。
            queued.present { client.insertText("", replacementRange: range) }
            floating.textInserted(at: now)
            guard queued.cancellationGeneration == generation else { return }
        }
        // 沒有組字但候選窗開著（沒在打字時按 ` 開的符號表等）時交給 App 一個佔位組字（#283）：Office 與終端機一類的 App
        // 沒有組字時方向鍵、Esc 不經過輸入法。
        let shown = MarkedText.presented(next.preedit ?? [], cursor: next.cursor.utf16, candidates: next.candidates != nil)
        let marked = shown.text
        if floating.floating {
            shownMarked = nil // 浮動組字（#84）：組字畫在面板，App 裡不放組字，也不送空的組字
        } else if marked.length > 0 || (hadMarkedText && (next.commit ?? "").isEmpty),
           !MarkedText.unchanged(shown, last: shownMarked, clientMarkedRange: { client.markedRange() }) {
            shownMarked = marked.length > 0 ? shown : nil // 先記：送出途中的回呼若重設狀態會清掉它
            queued.present {
                client.setMarkedText(marked, selectionRange: NSRange(location: shown.cursor, length: 0),
                                     replacementRange: replacement)
            }
            if marked.length > 0 { floating.markedTextShown(at: now) }
            if marked.length > 0, !wasComposing { noteCompositionAnchor(client) }
        }
        if !next.composing { floating.compositionEnded() }
        guard queued.cancellationGeneration == generation else { return }
        // 提示（加入詞庫、反悔鍵的結果，#123）與標示中的說明跟候選一起畫在同一個面板；只有提示時面板幾秒後自己收起。
        // 讀音提示（#162）也畫在這個面板。
        showPanel(next, client: client)
    }

    private func showPanel(_ next: Snapshot, client: IMKTextInput) {
        let composition = floating.floating && next.composing
        if composition || next.candidates != nil || next.suggestion != nil || !next.visibleNotices.isEmpty || next.markedText != nil || next.visibleReading != nil {
            let caret = caretRect(client)
            panel.level = NSWindow.Level(rawValue: max(NSWindow.Level.popUpMenu.rawValue, Int(client.windowLevel()) + 1))
            panel.show(next, at: caret, composition: composition)
        } else { panel.orderOut(nil) }
    }

    /// 組字開頭的位置（#84）：App 結束組字後（Chrome）就問不到了，浮動組字的面板放在這裡。每段組字開頭一次查詢。
    private func noteCompositionAnchor(_ client: IMKTextInput) {
        var line = NSRect.zero
        _ = client.attributes(forCharacterIndex: 0, lineHeightRectangle: &line)
        compositionAnchor = CaretGeometry.resolve(cursor: .zero, line: line, screens: NSScreen.screens.map(\.frame))
    }

    /// 欄位所在的行（#84）：只在已改成浮動的欄位開始新的組字時查，用來分辨游標是不是換到別的輸入框。
    private func fieldLine(_ client: IMKTextInput) -> NSRect? {
        var line = NSRect.zero
        _ = client.attributes(forCharacterIndex: 0, lineHeightRectangle: &line)
        var cursor = NSRect.zero
        let selected = client.selectedRange()
        if selected.location != NSNotFound {
            cursor = client.firstRect(forCharacterRange: NSRange(location: selected.location, length: 0), actualRange: nil)
        }
        return CaretGeometry.resolve(cursor: cursor, line: line, screens: NSScreen.screens.map(\.frame))
    }

    /// App 結束組字時留下的殘字（#84）：送出或取消救回的組字時取走（只試一次），游標仍緊接在它後面才回傳它的範圍，
    /// 否則（使用者點到別處、網頁沒留下）不動 App 裡的文字。
    private func leftoverRange(_ client: IMKTextInput) -> NSRange? {
        guard let leftover = floating.takeLeftover() else { return nil }
        let range = FloatingComposition.leftoverRange(leftover, selection: client.selectedRange()) {
            client.attributedSubstring(from: $0)?.string
        }
        if range == nil { Product.log("the text the app kept from the composition is no longer before the caret; leaving it") }
        return range
    }
}
