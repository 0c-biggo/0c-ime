import AppKit

final class CandidatePanel: NSPanel {
    var choose: ((Int) -> Void)?

    init() {
        super.init(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel],
                   backing: .buffered, defer: false)
        level = .popUpMenu
        isFloatingPanel = true
        hasShadow = true
        hidesOnDeactivate = false
        collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        isOpaque = false
        backgroundColor = .clear
        isReleasedWhenClosed = false
    }
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    /// App 是隱藏狀態時，面板排好版、orderFrontRegardless 也不會上螢幕：以 open -j（隱藏啟動）開起來的輸入法程式整個是隱藏的，
    /// 空白鍵、↓ 叫不出選字窗（#194，0.2.3 自動換版後以 open -g -j 啟動新版）。啟動時與每次顯示前解除隱藏，不搶前景。
    static func revealApp(_ app: NSApplication? = NSApp) {
        if let app, app.isHidden { app.unhideWithoutActivation() }
    }

    /// composition：浮動組字（#84），組字不在 App 裡，畫在面板最上面（提示之下）。
    func show(_ snapshot: Snapshot, at caret: NSRect, composition: Bool = false) {
        // #396：候選字大小。字級與留白一起照比例放大，排版靠 Auto Layout 撐開。
        // 放大後整個面板比螢幕的可用範圍還大（小螢幕、特大字級的直排加上提示、橫排的候選放不下一排）時
        // 一次縮小 2 點重排，最小到標準，不讓下面的候選或頁碼被截掉、候選不在格子裡折行。
        // 從上一次縮到的字級開始找（每個快照都從要求的字級一級一級縮，按一個鍵要重排好幾次面板）。
        let screen = NSScreen.screens.first { $0.frame.intersects(caret) } ?? NSScreen.main
        let bounds = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        let requested = CandidateSize.fontSize
        let sizes = Self.ladder(requested)
        let start = fitMemo.flatMap { memo in
            memo.requested == requested && memo.bounds == bounds ? sizes.firstIndex(of: memo.points) : nil
        } ?? 0
        let stack: NSStackView
        if sizes.count == 1 {
            // 標準字級（或更小）沒有別的字級可選，不必量，跟 0.2.16 以前一樣排一次。
            stack = makeStack(snapshot, caret: caret, composition: composition, scale: requested / CandidateSize.standard).0
            measuredSizes = [requested]
            fitMemo = (requested, bounds, requested)
            guard !stack.arrangedSubviews.isEmpty else { orderOut(nil); return }
            contentView = CandidateSurface(stack)
        } else {
            var built: [Int: (NSStackView, CandidateSurface)] = [:]
            let at = Self.search(sizes, start: start, bounds: bounds.size) { index in
                let (stack, naturalWidth) = makeStack(snapshot, caret: caret, composition: composition,
                                                      scale: sizes[index] / CandidateSize.standard, natural: true)
                let surface = CandidateSurface(stack)
                built[index] = (stack, surface)
                guard !stack.arrangedSubviews.isEmpty else { return .zero }
                // 放進面板才量：會折行的提示、標題、頁尾要在視窗裡才照面板的寬度折行，單獨量只算一行高，
                // 會把放不下的面板當成放得下（特大字級的直排加上提示，比螢幕高、下面被截掉）。
                contentView = surface
                let fitting = stack.fittingSize
                return NSSize(width: max(fitting.width, naturalWidth), height: fitting.height)
            }
            fitMemo = (requested, bounds, sizes[at])
            measuredSizes = built.keys.sorted().map { sizes[$0] }
            let surface: CandidateSurface
            (stack, surface) = built[at]!
            guard !stack.arrangedSubviews.isEmpty else { orderOut(nil); return }
            if contentView !== surface { contentView = surface }
        }
        let notices = snapshot.visibleNotices
        hideTimer?.invalidate()
        place(stack.fittingSize, below: caret)
        Self.revealApp()
        orderFrontRegardless()
        // 只有提示、沒有候選與補全時，幾秒後自己收起（沒有下一個按鍵時不一直擋在游標下方）；
        // 標示中的說明（引擎每個快照都送）留到標示結束。
        if !notices.isEmpty, stack.arrangedSubviews.count == notices.count, snapshot.markedText == nil {
            hideTimer = Timer.scheduledTimer(withTimeInterval: noticeSeconds, repeats: false) { [weak self] _ in self?.orderOut(nil) }
        }
    }

    /// 上一次縮到的字級（#396）：要求的字級與螢幕範圍都相同時，下一個快照從這一級開始找。
    private var fitMemo: (requested: CGFloat, bounds: NSRect, points: CGFloat)?
    /// 上一次 show 實際用的字級（測試用）。
    var fittedPoints: CGFloat? { fitMemo?.points }
    /// 上一次 show 排過哪些字級（測試用：從上次的字級開始時通常只排一次）。
    private(set) var measuredSizes: [CGFloat] = []

    /// 面板放不進螢幕的可用範圍（#396 縮小字級重排的條件）。
    static func overflows(_ size: NSSize, _ bounds: NSRect) -> Bool {
        size.height > bounds.height || size.width > bounds.width
    }

    /// 可以用的字級（#396）：從要求的字級每次小 2 點，最小到標準；要求的字級不大於標準時只有它自己。
    static func ladder(_ requested: CGFloat) -> [CGFloat] {
        var sizes = [requested]
        while let last = sizes.last, last > CandidateSize.standard {
            sizes.append(max(CandidateSize.standard, last - 2))
        }
        return sizes
    }

    /// 照比例估面板大小時多給的餘裕：文字排版逐行取整數，實際大小跟等比估計會差一點；寧可多排一次，
    /// 不要漏掉放得下的字級。
    static let estimateSlack: CGFloat = 1.03

    /// 在字級表（由大到小）裡找放得進 bounds 的最大字級，回傳它的位置；最小的一級放不下也用它。
    /// measure 排出某一級的面板、回傳它的大小（多排是候選不折行時的寬度）。從 start（上一次縮到的那一級）開始：
    /// 字級、留白都照比例放大，面板大小也大約照比例變，所以照排出來的大小估其他字級，放得下就往大的估、
    /// 放不下就往小的估，直接排估出來放得下的最大一級；估不下的字級不排。排過放得下與放不下的字級夾出範圍，
    /// 結果跟從最大一級一級一級往下排相同，通常排一兩次就好。
    static func search(_ sizes: [CGFloat], start: Int, bounds: NSSize, measure: (Int) -> NSSize) -> Int {
        let box = NSRect(origin: .zero, size: bounds)
        func roughlyFits(_ size: NSSize, from: CGFloat, to: CGFloat) -> Bool {
            size.width * to / from <= bounds.width * estimateSlack && size.height * to / from <= bounds.height * estimateSlack
        }
        let last = sizes.count - 1
        var good: Int? // 排過放得下的最大字級
        var bad: Int? // 排過放不下的最小字級
        var i = min(max(0, start), last)
        while true {
            let size = measure(i)
            if !overflows(size, box) {
                good = i
                guard let j = ((bad.map { $0 + 1 } ?? 0)..<i).first(where: { roughlyFits(size, from: sizes[i], to: sizes[$0]) }) else { return i }
                i = j
            } else {
                bad = i
                let upper = good.map { $0 - 1 } ?? last
                if i >= upper { return good ?? i }
                i = ((i + 1)...upper).first { roughlyFits(size, from: sizes[i], to: sizes[$0]) } ?? upper
            }
        }
    }

    /// 照快照排好面板內容；scale 是候選字大小對標準 18 點的比例（#396）。
    /// 回傳排好的面板與多排時候選不折行所需的寬度（直排是 0，面板自己的寬度就是）。
    /// natural：要不要算多排候選不折行的寬度（有別的字級可選時才需要）。
    private func makeStack(_ snapshot: Snapshot, caret: NSRect, composition: Bool, scale: CGFloat,
                           natural: Bool = false) -> (NSStackView, CGFloat) {
        let stack = NSStackView()
        stack.orientation = .vertical
        stack.alignment = .leading
        stack.spacing = 2 * scale
        let inset = NSEdgeInsets(top: 8 * scale, left: 10 * scale, bottom: 8 * scale, right: 10 * scale)
        stack.edgeInsets = inset
        var naturalWidth: CGFloat = 0
        if let candidates = snapshot.candidates {
            let columns = max(1, min(candidates.columns ?? 1, 10))
            let screen = NSScreen.screens.first { $0.frame.intersects(caret) } ?? NSScreen.main
            let gap = 6 * scale
            let available = max(100, (screen?.visibleFrame.width ?? 1440) - inset.left - inset.right)
            let widest = (candidates.kind == "kaomoji" ? 240 : 160) * scale
            let cellWidth = min(widest, (available - CGFloat(columns - 1) * gap) / CGFloat(columns))
            if columns > 1 { stack.widthAnchor.constraint(equalToConstant: cellWidth * CGFloat(columns) + CGFloat(columns - 1) * gap + inset.left + inset.right).isActive = true }
            // 標題與頁尾：候選比較窄（速成、單字的改字）時由它們撐開面板，寫成一行；比螢幕寬、或多排的格子已經決定寬度時才折行。
            // 折行標籤預設幾乎不抗壓縮（水平 250），不調高的話面板只有候選那麼寬，說明折成兩三行。
            @discardableResult
            func addLine(_ text: String) -> NSTextField {
                let label = NSTextField(wrappingLabelWithString: text)
                label.font = .systemFont(ofSize: 12 * scale)
                label.setContentCompressionResistancePriority(.defaultHigh, for: .horizontal)
                stack.addArrangedSubview(label)
                // NSStackView 不替撐開面板的標籤留右邊的空白，要自己限制。
                label.widthAnchor.constraint(lessThanOrEqualTo: stack.widthAnchor, constant: -(inset.left + inset.right)).isActive = true
                label.widthAnchor.constraint(lessThanOrEqualToConstant: available).isActive = true
                return label
            }
            if let title = candidates.title, !title.isEmpty { addLine(title).textColor = .secondaryLabelColor }
            var row: NSStackView?
            var rowButtons: [NSButton] = []
            var content: CGFloat = 0 // 多排：最寬的候選（選字鍵＋候選）不折行要多寬
            func finishRow() {
                let height = rowButtons.map { $0.intrinsicContentSize.height }.max() ?? 0
                for button in rowButtons { button.heightAnchor.constraint(equalToConstant: height).isActive = true }
                rowButtons = []
            }
            // 字母鍵標的寬度不同（w 寬、f 窄），候選從這一頁最寬的鍵標之後開始，上下列才對齊（#458）。
            let keyWidth = candidates.items.indices.map { CandidateRow.prefixWidth(snapshot.candidateKey($0), scale: scale) }.max() ?? 0
            for (index, candidate) in candidates.items.enumerated() {
                let button = CandidateRow(candidate, key: snapshot.candidateKey(index), keyWidth: keyWidth,
                                          highlighted: index == candidates.highlight,
                                          gridWidth: columns > 1 ? cellWidth : nil,
                                          largeEmoji: candidates.kind == "emoji", scale: scale)
                button.target = self
                button.action = #selector(selectCandidate(_:))
                if natural, columns > 1 { content = max(content, button.singleLineWidth) }
                if columns > 1 {
                    if index % columns == 0 {
                        finishRow()
                        let next = NSStackView()
                        next.orientation = .horizontal
                        next.alignment = .top
                        next.spacing = gap
                        stack.addArrangedSubview(next)
                        row = next
                    }
                    row?.addArrangedSubview(button)
                    button.widthAnchor.constraint(equalToConstant: cellWidth).isActive = true
                    rowButtons.append(button)
                } else {
                    stack.addArrangedSubview(button)
                    button.widthAnchor.constraint(equalTo: stack.widthAnchor, constant: -(inset.left + inset.right)).isActive = true
                }
            }
            finishRow()
            // 多排的格寬以螢幕寬為上限，放不下就在格子裡折行（標準字級照舊）；放大的字級在候選本身要折行之前
            // 先縮小（#396），所以回報候選不折行所需的總寬，超過螢幕就由 show 縮字級。附註照舊在格子裡折行。
            if natural, columns > 1 {
                naturalWidth = min(widest, content) * CGFloat(columns) + CGFloat(columns - 1) * gap + inset.left + inset.right
            }
            // 自動列出的候選不靠方向鍵翻頁，只有一頁時省略操作提示。
            var keys: String
            if candidates.preview == true {
                keys = candidates.pages > 1 ? "PgUp/PgDn 翻頁" : ""
            } else if candidates.autoListed == true {
                keys = candidates.pages > 1 ? "空白鍵翻頁" : ""
            } else {
                keys = columns > 1 ? "方向鍵移動 · PgUp/PgDn 翻頁" : "← → 翻頁"
            }
            // 改字的候選按 j／k 換前後一個字（#193）；按了有沒有作用由核心判斷（step_keys），外殼不自己猜。
            if candidates.stepKeys == true {
                keys += " · J\u{00A0}K\u{00A0}換\u{2060}字" // 折行時「J K 換字」整段移到下一行
            }
            addLine("\(candidates.page + 1) / \(candidates.pages)" + (keys.isEmpty ? "" : "　" + keys))
        }
        if let suggestion = snapshot.suggestion, !suggestion.isEmpty {
            // Tab 補全提示（長詞補全、近音修正、神經次佳、英文補全共用）跟候選同字級（#118）。
            // 前面畫成鍵帽的 Tab；以前用 ⇥，看不出是哪個鍵。
            let label = NSTextField(labelWithString: suggestion)
            label.font = .systemFont(ofSize: 18 * scale)
            label.textColor = .labelColor
            label.setAccessibilityIdentifier("suggestion")
            let row = NSStackView(views: [Self.keycap(snapshot.suggestionKey == "Right" ? "→" : "Tab", scale: scale), label])
            row.spacing = 8 * scale
            stack.addArrangedSubview(row)
        }
        // 讀音提示（#162）：中英混打打 20 時在游標下方顯示 ㄉㄢ，比照常見注音輸入法在數字下方附注音，事先看得出按空白會出中文
        // （Enter 留數字）。只有讀音本身，面板很小、不擋字；開候選時引擎不送。
        if let reading = snapshot.visibleReading {
            let label = NSTextField(labelWithString: reading)
            label.font = .systemFont(ofSize: 15 * scale)
            label.textColor = .labelColor
            label.setAccessibilityIdentifier("reading")
            stack.addArrangedSubview(label)
        }
        if composition, let preedit = snapshot.preedit, !snapshot.text.isEmpty {
            stack.insertArrangedSubview(CompositionLine(preedit, cursor: snapshot.cursor.utf16, scale: scale), at: 0)
        }
        // 標示中（Shift＋←／→，#123）說明 Enter 會加入哪幾個字：VS Code 等自己畫組字的 App 看不出底線樣式，
        // 這行在每個 App 都看得到。新引擎會以提示送出說明（含讀音與不能加入的原因），這時不重複顯示。
        if let marked = snapshot.markedText, snapshot.visibleNotices.isEmpty {
            let label = NSTextField(wrappingLabelWithString: "Enter 加入詞庫：\(marked)　Esc 取消")
            label.font = .systemFont(ofSize: 14 * scale)
            label.textColor = .secondaryLabelColor
            label.setAccessibilityIdentifier("mark")
            stack.insertArrangedSubview(label, at: 0)
        }
        // 提示（例如「已加入詞庫：世傑」、反悔鍵的結果，#123）放在最上面，候選窗開著時也看得到；
        // 下一個按鍵的快照沒有提示就消失。
        let notices = snapshot.visibleNotices
        for (offset, notice) in notices.enumerated() {
            let label = NSTextField(wrappingLabelWithString: notice)
            label.font = .systemFont(ofSize: 14 * scale, weight: .medium)
            label.textColor = .labelColor
            label.setAccessibilityIdentifier("notice")
            stack.insertArrangedSubview(label, at: offset)
        }
        return (stack, naturalWidth)
    }

    /// 畫成鍵帽的按鍵名稱：圓角外框加小字。NSBox 的外框顏色會跟著深淺色外觀換。
    private static func keycap(_ name: String, scale: CGFloat) -> NSView {
        let label = NSTextField(labelWithString: name)
        label.font = .systemFont(ofSize: 12 * scale, weight: .medium)
        label.textColor = .labelColor
        label.translatesAutoresizingMaskIntoConstraints = false
        let box = NSBox()
        box.boxType = .custom
        box.titlePosition = .noTitle
        box.cornerRadius = 4 * scale
        box.borderWidth = 1
        box.borderColor = .secondaryLabelColor
        box.fillColor = .clear
        box.setAccessibilityIdentifier("suggestion-key")
        box.addSubview(label)
        NSLayoutConstraint.activate([
            label.leadingAnchor.constraint(equalTo: box.leadingAnchor, constant: 5 * scale),
            label.trailingAnchor.constraint(equalTo: box.trailingAnchor, constant: -5 * scale),
            label.topAnchor.constraint(equalTo: box.topAnchor, constant: 2 * scale),
            label.bottomAnchor.constraint(equalTo: box.bottomAnchor, constant: -2 * scale)
        ])
        return box
    }

    /// 只有提示時面板停留的秒數。
    var noticeSeconds: TimeInterval = 3
    /// 只有提示的面板是否排定自動收起（測試用）。
    var hidesAutomatically: Bool { hideTimer?.isValid == true }

    private var hideTimer: Timer?

    /// 在游標下方短暫顯示一段提示（例如切換中英時的「中」「英」），一段時間後自動隱藏。
    func showHint(_ text: String, at caret: NSRect, for seconds: TimeInterval = 0.8) {
        let scale = CandidateSize.scale // #396：跟候選字一起放大
        let label = NSTextField(labelWithString: text)
        label.font = .systemFont(ofSize: 18 * scale, weight: .medium)
        let stack = NSStackView(views: [label])
        stack.edgeInsets = NSEdgeInsets(top: 4 * scale, left: 10 * scale, bottom: 4 * scale, right: 10 * scale)
        contentView = CandidateSurface(stack)
        place(stack.fittingSize, below: caret)
        Self.revealApp()
        orderFrontRegardless()
        hideTimer?.invalidate()
        hideTimer = Timer.scheduledTimer(withTimeInterval: seconds, repeats: false) { [weak self] _ in self?.orderOut(nil) }
    }

    private func place(_ size: NSSize, below caret: NSRect) {
        let screen = NSScreen.screens.first { $0.frame.intersects(caret) } ?? NSScreen.main
        let bounds = screen?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
        setFrame(NSRect(origin: Self.origin(for: size, below: caret, in: bounds), size: size), display: true)
    }

    /// 面板左下角的位置：游標下方，放不下就放上方，不超出螢幕的可用範圍。上下都放不下時（特大字級的直排候選、
    /// 游標在螢幕中間附近，#396）放在空間較大的一邊再推回螢幕內，蓋住游標那一行的機會最小；以前一律翻到上方，
    /// 游標在下半部時面板被推回來蓋住游標。
    static func origin(for size: NSSize, below caret: NSRect, in bounds: NSRect) -> NSPoint {
        let x = min(max(caret.minX, bounds.minX), max(bounds.minX, bounds.maxX - size.width))
        let roomBelow = caret.minY - 4 - bounds.minY
        let roomAbove = bounds.maxY - caret.maxY - 4
        var y = caret.minY - size.height - 4
        if size.height > roomBelow && (size.height <= roomAbove || roomAbove > roomBelow) { y = caret.maxY + 4 }
        y = min(max(y, bounds.minY), max(bounds.minY, bounds.maxY - size.height))
        return NSPoint(x: x, y: y)
    }

    @objc private func selectCandidate(_ sender: NSButton) { choose?(sender.tag) }
}

/// 背景使用系統毛玻璃；輸入法面板永不取得 key，因此效果明確設為 active。
/// 降低透明度時隱藏效果，改用系統實色；外觀與輔助使用設定可在面板開啟時變更。
final class CandidateSurface: NSView {
    private let effect = NSVisualEffectView()
    private var accessibilityObserver: NSObjectProtocol?
    private let reduceTransparency: () -> Bool

    init(_ stack: NSStackView, reduceTransparency: @escaping () -> Bool = {
        NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency
    }) {
        self.reduceTransparency = reduceTransparency
        super.init(frame: .zero)
        wantsLayer = true
        layer?.cornerRadius = 10
        layer?.masksToBounds = true
        layer?.borderWidth = 0.5
        effect.material = .popover
        effect.blendingMode = .behindWindow
        effect.state = .active
        for view in [effect, stack] {
            view.translatesAutoresizingMaskIntoConstraints = false
            addSubview(view)
            NSLayoutConstraint.activate([
                view.leadingAnchor.constraint(equalTo: leadingAnchor),
                view.trailingAnchor.constraint(equalTo: trailingAnchor),
                view.topAnchor.constraint(equalTo: topAnchor),
                view.bottomAnchor.constraint(equalTo: bottomAnchor)
            ])
        }
        accessibilityObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil, queue: .main
        ) { [weak self] _ in self?.updateSurface() }
        updateSurface()
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    deinit {
        if let observer = accessibilityObserver { NSWorkspace.shared.notificationCenter.removeObserver(observer) }
    }
    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        updateSurface()
    }
    private func updateSurface() {
        let reduceTransparency = reduceTransparency()
        effect.isHidden = reduceTransparency
        effectiveAppearance.performAsCurrentDrawingAppearance {
            layer?.backgroundColor = reduceTransparency ? NSColor.windowBackgroundColor.cgColor : nil
            layer?.borderColor = NSColor.separatorColor.cgColor
        }
    }
}

/// 浮動組字（#84）的組字列：跟 App 裡的組字一樣的底線樣式（MarkedText），加上游標。
final class CompositionLine: NSView {
    let text: NSAttributedString
    let cursor: Int
    private let scale: CGFloat

    /// scale 是候選字大小（#396）對標準 18 點的比例。
    init(_ segments: [Snapshot.Segment], cursor: Int, scale: CGFloat = 1) {
        self.scale = scale
        let styled = NSMutableAttributedString(attributedString: MarkedText.attributed(segments))
        let whole = NSRange(location: 0, length: styled.length)
        styled.addAttribute(.font, value: NSFont.systemFont(ofSize: 18 * scale), range: whole)
        styled.enumerateAttribute(.foregroundColor, in: whole) { value, range, _ in
            if value == nil { styled.addAttribute(.foregroundColor, value: NSColor.labelColor, range: range) }
        }
        text = styled
        self.cursor = min(max(0, cursor), styled.length)
        super.init(frame: .zero)
        setAccessibilityIdentifier("composition")
        setAccessibilityElement(true)
        setAccessibilityRole(.staticText)
        setAccessibilityValue(styled.string)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    override var intrinsicContentSize: NSSize {
        let size = text.size()
        return NSSize(width: ceil(size.width) + 4, height: max(ceil(size.height), 22 * scale) + 4)
    }

    override func draw(_ dirtyRect: NSRect) {
        let size = text.size()
        let y = (bounds.height - size.height) / 2
        text.draw(at: NSPoint(x: 1, y: y))
        let x = 1 + text.attributedSubstring(from: NSRange(location: 0, length: cursor)).size().width
        NSColor.controlAccentColor.setFill()
        NSRect(x: floor(x), y: y + 1, width: max(2, floor(2 * scale)), height: size.height - 2).fill()
    }
}

/// 文字不攔截滑鼠，整列（包含右側標籤）都送同一個候選 ID。
private final class CandidateText: NSTextField {
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}

private final class CandidateRow: NSButton {
    private let textField = CandidateText(labelWithString: "")
    private let labelField = CandidateText(labelWithString: "")
    private let candidateHighlighted: Bool
    private let gridWidth: CGFloat?
    private let scale: CGFloat
    private let line: NSAttributedString
    /// 這一頁有鍵標、這一項沒有（自訂碼表的選字鍵同時是字根的那一格）時，候選往右讓出鍵標的寬度，上下列才對齊。
    private let indent: CGFloat
    /// 多排格子裡選字鍵＋候選（不含會折行的附註）不折行要多寬，含左右留白（#396 判斷要不要縮字級）。
    /// 文字框左右各有 2 點的行距留白（lineFragmentPadding）。
    var singleLineWidth: CGFloat { indent + ceil(line.size().width) + 4 + 2 * 8 * scale }

    private static func prefix(_ key: String) -> String { key.isEmpty ? "" : "\(key)  " }
    /// 鍵標連同後面的空白有多寬；沒有鍵標時是 0。
    static func prefixWidth(_ key: String, scale: CGFloat) -> CGFloat {
        NSAttributedString(string: prefix(key), attributes: [.font: NSFont.systemFont(ofSize: 18 * scale)]).size().width
    }

    /// key 是鍵標（#112，1、q、;）；空字串時不畫（英文模式的補字候選、現在按不到選字鍵的字）。keyWidth 是這一頁最寬的鍵標（prefixWidth）。
    /// scale 是候選字大小（#396）對標準 18 點的比例。
    init(_ candidate: Snapshot.Candidate, key: String, keyWidth: CGFloat, highlighted: Bool, gridWidth: CGFloat? = nil, largeEmoji: Bool = false,
         scale: CGFloat = 1) {
        self.candidateHighlighted = highlighted
        self.gridWidth = gridWidth
        self.scale = scale
        let prefix = Self.prefix(key)
        indent = prefix.isEmpty ? keyWidth : 0
        // 較窄的鍵標把差距補在最後一個空白的字距上，文字內容不變。
        let padding = max(0, keyWidth - Self.prefixWidth(key, scale: scale))
        func pad(_ text: NSMutableAttributedString) {
            guard !prefix.isEmpty, padding > 0 else { return }
            text.addAttribute(.kern, value: padding, range: NSRange(location: prefix.utf16.count - 1, length: 1))
        }
        let line = NSMutableAttributedString(string: prefix + candidate.text, attributes: [.font: NSFont.systemFont(ofSize: 18 * scale)])
        if largeEmoji {
            line.addAttribute(.font, value: NSFont.systemFont(ofSize: 32 * scale),
                range: NSRange(location: prefix.utf16.count, length: candidate.text.utf16.count))
        }
        pad(line)
        self.line = line
        super.init(frame: .zero)
        tag = candidate.id
        isBordered = false
        alignment = .left
        font = .systemFont(ofSize: 18 * scale)
        title = prefix + candidate.text
        contentTintColor = highlighted ? .selectedMenuItemTextColor : .labelColor
        let color: NSColor = highlighted ? .selectedMenuItemTextColor : .labelColor
        let attributed = NSMutableAttributedString(string: title, attributes: [
            .font: NSFont.systemFont(ofSize: 18 * scale), .foregroundColor: color
        ])
        if largeEmoji {
            attributed.addAttribute(.font, value: NSFont.systemFont(ofSize: 32 * scale),
                range: NSRange(location: prefix.utf16.count, length: candidate.text.utf16.count))
        }
        pad(attributed)
        if let note = candidate.note, !note.isEmpty {
            // 用動態次要文字色，避免背景輸入法行程切換外觀後附註變成白底白字。
            let noteColor: NSColor = highlighted ? .selectedMenuItemTextColor : .secondaryLabelColor
            attributed.append(NSAttributedString(string: "  \(note)", attributes: [
                .font: NSFont.systemFont(ofSize: 12 * scale), .foregroundColor: noteColor
            ]))
        }
        // NSButton 的 cell 不重複畫文字；attributedTitle 保留內容供輔助工具／既有檢查讀取。
        attributedTitle = attributed
        textField.attributedStringValue = attributed
        switch candidate.note?.isEmpty == false ? nil : candidate.label {
        case "common": labelField.stringValue = "常用"
        case "related": labelField.stringValue = "關聯"
        case "personal": labelField.stringValue = "個人常用"
        default: break // 舊引擎沒有標籤或新版未知值時安全略過
        }
        labelField.font = .systemFont(ofSize: 12 * scale)
        labelField.textColor = highlighted ? .selectedMenuItemTextColor : .secondaryLabelColor
        labelField.alignment = .right
        for field in [textField, labelField] {
            field.translatesAutoresizingMaskIntoConstraints = false
            field.setContentCompressionResistancePriority(gridWidth == nil ? .required : .defaultLow, for: .horizontal)
            addSubview(field)
            if gridWidth == nil { field.centerYAnchor.constraint(equalTo: centerYAnchor).isActive = true }
        }
        let side = 8 * scale, leading = side + indent
        if let width = gridWidth {
            textField.maximumNumberOfLines = 0
            textField.lineBreakMode = .byWordWrapping
            textField.preferredMaxLayoutWidth = max(20, width - leading - side)
            NSLayoutConstraint.activate([
                textField.leadingAnchor.constraint(equalTo: leadingAnchor, constant: leading),
                textField.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -side),
                textField.topAnchor.constraint(equalTo: topAnchor, constant: 6 * scale),
                labelField.leadingAnchor.constraint(equalTo: leadingAnchor, constant: side),
                labelField.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -side),
                labelField.topAnchor.constraint(greaterThanOrEqualTo: textField.bottomAnchor, constant: 2 * scale),
                labelField.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -6 * scale)
            ])
        } else { NSLayoutConstraint.activate([
            textField.leadingAnchor.constraint(equalTo: leadingAnchor, constant: leading),
            labelField.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -side),
            labelField.leadingAnchor.constraint(greaterThanOrEqualTo: textField.trailingAnchor, constant: 16 * scale)
        ]) }
        wantsLayer = true
        layer?.cornerRadius = 6 * scale
        let spoken = key == "␣" ? "空白鍵  " + candidate.text : title // 旁白要唸得出是哪個鍵
        setAccessibilityLabel([spoken, candidate.note ?? "", labelField.stringValue].filter { !$0.isEmpty }.joined(separator: " "))
        updateHighlight()
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    override var intrinsicContentSize: NSSize {
        if let width = gridWidth {
            let rect = textField.attributedStringValue.boundingRect(with: NSSize(width: max(20, width - 16 * scale - indent), height: .greatestFiniteMagnitude), options: [.usesLineFragmentOrigin, .usesFontLeading])
            // 字放大後（#396）只算文字本身的高度會少掉文字框自己的上下留白，折成兩行的附註底下被切掉 1 點；
            // 取文字框照格寬折行後的高度，兩者取大，標準字級的格子高度不變。
            let text = max(ceil(rect.height), ceil(textField.intrinsicContentSize.height))
            return NSSize(width: width, height: text + labelField.intrinsicContentSize.height + 14 * scale)
        }
        return NSSize(width: indent + textField.intrinsicContentSize.width + labelField.intrinsicContentSize.width + 32 * scale,
               height: max(20 * scale, textField.intrinsicContentSize.height) + 8 * scale)
    }
    override func draw(_ dirtyRect: NSRect) {} // 文字由子視圖繪製，整列仍是可點擊的 NSButton
    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        updateHighlight()
    }
    private func updateHighlight() {
        effectiveAppearance.performAsCurrentDrawingAppearance {
            layer?.backgroundColor = candidateHighlighted ? NSColor.selectedContentBackgroundColor.cgColor : nil
        }
    }
}
