import AppKit

// Run in a logged-in graphical macOS session; never activate an input source.
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let panel = CandidatePanel()
defer { panel.orderOut(nil) }
func descendants<T: NSView>(_ root: NSView, of type: T.Type) -> [T] {
    (root as? T).map { [$0] } ?? root.subviews.flatMap { descendants($0, of: type) }
}
let snapshot = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"麻婆","style":"normal"}],"candidates":{"items":[{"id":17,"text":"麻婆"},{"id":23,"text":"媽婆"}],"page":0,"pages":3,"highlight":1,"title":"修改「麻婆」 · Tab 切換詞長"},"suggestion":"豆腐"}"#.utf8))
let bounds = NSScreen.main?.visibleFrame ?? NSRect(x: 0, y: 0, width: 1440, height: 900)
if NSScreen.screens.isEmpty { print("No display available; checking panel layout with fallback screen bounds") }
panel.show(snapshot, at: NSRect(x: bounds.maxX - 1, y: bounds.minY + 1, width: 1, height: 20))
panel.contentView!.layoutSubtreeIfNeeded()
precondition(panel.frame.width > 100 && panel.frame.height > 70, "panel must fit its rows")
precondition(bounds.contains(panel.frame), "panel must remain on screen at bottom-right edge")
precondition(!panel.canBecomeKey && !panel.canBecomeMain, "candidate window must not steal focus")
precondition(descendants(panel.contentView!, of: NSTextField.self).contains { $0.stringValue == "修改「麻婆」 · Tab 切換詞長" }, "ordinary candidate header must show the actual replacement and shortcut")
let buttons = descendants(panel.contentView!, of: NSButton.self)
precondition(buttons.count == 2 && buttons.allSatisfy { $0.frame.height > 0 }, "candidate rows must be visible")
var selected: Int?
panel.choose = { selected = $0 }
buttons[1].performClick(nil)
precondition(selected == 23, "click must send the engine ID, not the row index")
// 舊引擎沒有 key：依位置畫 1、2（#112）。Tab 補全提示跟候選同字級（#118）。
precondition(buttons[0].title == "1  麻婆" && buttons[1].title == "2  媽婆", "legacy payload numbers rows by position")
let suggestionField = descendants(panel.contentView!, of: NSTextField.self).first { $0.accessibilityIdentifier() == "suggestion" }
precondition(suggestionField?.stringValue == "豆腐", "suggestion line shows the completion")
precondition(suggestionField?.font?.pointSize == 18, "suggestion uses the candidate font size, not the 13pt label default")
// 前面的鍵帽寫出 Tab，在提示左邊、高度不超過提示列。
let keycaps = descendants(panel.contentView!, of: NSBox.self).filter { $0.accessibilityIdentifier() == "suggestion-key" }
precondition(keycaps.count == 1 && descendants(keycaps[0], of: NSTextField.self).first?.stringValue == "Tab", "the hint names the key that accepts it")
if let row = keycaps[0].superview, let field = suggestionField {
    precondition(keycaps[0].frame.width > 0 && keycaps[0].frame.maxX < field.frame.minX && keycaps[0].frame.height <= row.frame.height, "keycap sits before the hint")
}
if CommandLine.arguments.count > 1, let view = panel.contentView, let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
    view.cacheDisplay(in: view.bounds, to: bitmap)
    if let png = bitmap.representation(using: .png, properties: [:]) {
        try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("suggestion.png"))
    }
}
// 輸入習慣把 Tab 用在斷詞或換字時，提示改用 → 接受，鍵帽跟著換。
let rightHint = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"麻婆","style":"normal"}],"suggestion":"豆腐","suggestion_key":"Right"}"#.utf8))
panel.show(rightHint, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
let rightKeycaps = descendants(panel.contentView!, of: NSBox.self).filter { $0.accessibilityIdentifier() == "suggestion-key" }
precondition(rightKeycaps.count == 1 && descendants(rightKeycaps[0], of: NSTextField.self).first?.stringValue == "→", "the keycap follows the key that accepts the hint")
// #112：引擎給的選字鍵照畫（1234qweras 的第 5 項是 q）；英文模式的補字候選不畫鍵標。
let keyed = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","candidates":{"items":[{"id":1,"text":"是","key":"1"},{"id":2,"text":"事","key":"2"},{"id":3,"text":"市","key":"3"},{"id":4,"text":"試","key":"4"},{"id":5,"text":"式","key":"q"},{"id":6,"text":"世","key":"w"},{"id":7,"text":"室","key":"e"},{"id":8,"text":"士","key":"r"},{"id":9,"text":"視","key":"a"},{"id":10,"text":"示","key":"s"}],"page":0,"pages":2,"highlight":0}}"#.utf8))
panel.show(keyed, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
panel.contentView!.layoutSubtreeIfNeeded()
let keyedRows = descendants(panel.contentView!, of: NSButton.self)
precondition(keyedRows.map { String($0.title.prefix(1)) } == ["1", "2", "3", "4", "q", "w", "e", "r", "a", "s"], "rows show the engine's selection keys")
if CommandLine.arguments.count > 1, let view = panel.contentView, let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
    view.cacheDisplay(in: view.bounds, to: bitmap)
    if let png = bitmap.representation(using: .png, properties: [:]) {
        try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("selection-keys.png"))
    }
}
// #458：字母鍵標寬度不同，候選字仍要從同一個位置開始（直排與多排），文字內容不變。
for columns in [1, 4] {
    let items = zip("qwerasdf", "是事飾式市士視四").enumerated().map { (id, row) in
        #"{"id":\#(id),"text":"\#(row.1)","key":"\#(row.0)"}"#
    }
    let json = #"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","candidates":{"items":["# + items.joined(separator: ",")
        + #"],"page":0,"pages":1,"highlight":0,"columns":\#(columns)}}"#
    panel.show(try JSONDecoder().decode(Snapshot.self, from: Data(json.utf8)), at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
    panel.contentView!.layoutSubtreeIfNeeded()
    let rows = descendants(panel.contentView!, of: NSButton.self)
    precondition(rows.map(\.title).first == "q  是" && rows.count == 8, "padding must not change the text")
    let starts = rows.map { descendants($0, of: NSTextField.self)[0].attributedStringValue.attributedSubstring(from: NSRange(location: 0, length: 3)).size().width }
    precondition(starts.max()! - starts.min()! < 0.5, "candidates must start at the same x: \(starts)")
    if CommandLine.arguments.count > 1, let view = panel.contentView, let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
        view.cacheDisplay(in: view.bounds, to: bitmap)
        if let png = bitmap.representation(using: .png, properties: [:]) {
            try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("letter-keys-\(columns).png"))
        }
    }
}
// 行列與大易（docs/zigen-tables.md「候選的選字鍵標籤」）：引擎給的標籤照畫，空字串不補位置數字、候選照樣對齊；highlight 是 -1 時沒有反白，
// 滑鼠照樣點得到。直排、多排、橫排都一樣。
func showKeyed(_ words: String, _ keys: [String], highlight: Int, columns: Int) throws -> [NSButton] {
    let items = zip(words, keys).enumerated().map { ["id": $0 + 40, "text": String($1.0), "key": $1.1] as [String: Any] }
    let json: [String: Any] = ["handled": true, "cursor": ["utf16": 2], "mode": "zhuyin",
                               "candidates": ["items": items, "page": 0, "pages": 1, "highlight": highlight, "columns": columns] as [String: Any]]
    panel.show(try JSONDecoder().decode(Snapshot.self, from: JSONSerialization.data(withJSONObject: json)),
               at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
    panel.contentView!.layoutSubtreeIfNeeded()
    return descendants(panel.contentView!, of: NSButton.self)
}
/// 候選字在自己那一列（格）裡從哪裡開始。
func textStart(_ row: NSButton) -> CGFloat {
    let field = descendants(row, of: NSTextField.self)[0]
    return field.frame.minX + field.attributedStringValue.attributedSubstring(from: NSRange(location: 0, length: row.title.utf16.count - 1)).size().width
}
for points: CGFloat in [18, 32] {
    CandidateSize.fontSize = points
    for (columns, layout) in [(1, "vertical"), (5, "grid"), (10, "horizontal")] {
        for (name, words, keys, highlight) in [("array", "明胃盟", ["1", "2", "7"], -1), ("dayi", "殼穀轂嗀彀", ["␣", "'", "[", "]", "-"], 0),
                                               ("dayi-typing", "比麀庀廘", ["", "", "", ""], -1), ("some-keys", "天地人", ["1", "", "3"], 0)] {
            let rows = try showKeyed(words, keys, highlight: highlight, columns: columns)
            let titles = zip(words, keys).map { $1.isEmpty ? String($0) : "\($1)  \($0)" }
            precondition(rows.map(\.title) == titles, "\(layout) \(name) keeps the engine's labels: \(rows.map(\.title))")
            precondition(rows.map { $0.accessibilityLabel() ?? "" } == titles.map { $0.replacingOccurrences(of: "␣", with: "空白鍵") }, "\(layout) \(name) VoiceOver")
            let starts = rows.map(textStart) // 格寬不是整數時，各格對齊像素會差 1 點
            precondition(starts.max()! - starts.min()! < (columns == 1 ? 0.5 : 1.5), "\(layout) \(name) candidates start at the same x: \(starts)")
            let heights = rows.map(\.frame.height) // 少見的字換字型時會差 1 點
            precondition(heights.max()! - heights.min()! <= 1, "\(layout) \(name) rows have the same height: \(heights)")
            for row in rows {
                let field = descendants(row, of: NSTextField.self)[0]
                precondition(row.bounds.contains(field.frame) && field.frame.width >= field.attributedStringValue.size().width, "\(layout) \(name) \(row.title) is not cut off")
            }
            precondition(rows.enumerated().allSatisfy { ($1.layer?.backgroundColor != nil) == ($0 == highlight) }, "\(layout) \(name) highlights row \(highlight)")
            selected = nil
            rows[2].performClick(nil)
            precondition(selected == 42, "\(layout) \(name) can be clicked without a highlight or a label")
            if points == 18 { try save("\(name)-\(layout).png") }
        }
    }
}
CandidateSize.fontSize = CandidateSize.standard
let tenth = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","candidates":{"items":[{"id":1,"text":"一"},{"id":2,"text":"二"},{"id":3,"text":"三"},{"id":4,"text":"四"},{"id":5,"text":"五"},{"id":6,"text":"六"},{"id":7,"text":"七"},{"id":8,"text":"八"},{"id":9,"text":"九"},{"id":10,"text":"十"}],"page":0,"pages":1,"highlight":0}}"#.utf8))
precondition(tenth.candidateKey(9) == "0", "legacy tenth row is 0, the key that selects it")
let completion = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":3},"mode":"english","preedit":[{"text":"hel","style":"normal"}],"candidates":{"items":[{"id":0,"text":"hello"},{"id":1,"text":"help"}],"page":0,"pages":1,"highlight":0,"title":"按 Tab 補全或修正拼字 · Esc 關閉"}}"#.utf8))
panel.show(completion, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
panel.contentView!.layoutSubtreeIfNeeded()
precondition(descendants(panel.contentView!, of: NSButton.self).map(\.title) == ["hello", "help"], "English completions have no key labels")
// #193：核心說 j/k 會換字（step_keys）時頁尾才寫 J K 換字；混打按鍵、注音打到一半、英文補字、Emoji、
// 選字鍵 asdfghjkl; 等核心不送，外殼不自己從 length、kind、選字鍵猜（以前猜錯時頁尾寫了、按 j/k 沒反應）。
func footerHasJK(_ candidates: String) -> Bool {
    let json = #"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","candidates":"# + candidates + "}"
    let snap = try! JSONDecoder().decode(Snapshot.self, from: Data(json.utf8))
    panel.show(snap, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
    panel.contentView!.layoutSubtreeIfNeeded()
    return descendants(panel.contentView!, of: NSTextField.self).contains { $0.stringValue.hasSuffix("J\u{00A0}K\u{00A0}換\u{2060}字") }
}
precondition(footerHasJK(#"{"items":[{"id":1,"text":"是","key":"1"}],"page":0,"pages":1,"highlight":0,"start":0,"length":1,"step_keys":true}"#), "ordinary candidates show the J/K hint")
precondition(footerHasJK(#"{"items":[{"id":1,"text":"是","key":"1"}],"page":0,"pages":1,"highlight":0,"start":0,"length":2,"columns":5,"step_keys":true}"#), "ordinary grid shows the J/K hint")
precondition(!footerHasJK(#"{"items":[{"id":1,"text":"是","key":"1"}],"page":0,"pages":1,"highlight":0,"start":0,"length":1}"#), "no step_keys (mixed keys, pending zhuyin, asdfghjkl;) has no J/K hint even with length > 0")
precondition(!footerHasJK(#"{"items":[{"id":1,"text":"是","key":"1"}],"page":0,"pages":1,"highlight":0,"start":0,"length":1,"step_keys":false}"#), "step_keys false has no J/K hint")
precondition(!footerHasJK(#"{"items":[{"id":1,"text":"是"}],"page":0,"pages":1,"highlight":0}"#), "legacy payload without step_keys has no J/K hint")

// 標題與頁尾寫成一行：候選比它們窄時（速成、單字的改字）由它們撐開面板，左右留白相同，各字級都一樣。
func hintLines(_ candidates: String) -> [NSTextField] {
    let json = #"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","candidates":"# + candidates + "}"
    panel.show(try! JSONDecoder().decode(Snapshot.self, from: Data(json.utf8)), at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
    panel.contentView!.layoutSubtreeIfNeeded()
    return descendants(panel.contentView!, of: NSStackView.self).first!.arrangedSubviews.compactMap { $0 as? NSTextField }
}
let edited = #"{"items":[{"id":1,"text":"想","key":"1"}],"page":0,"pages":3,"highlight":0,"step_keys":true,"title":"修改「想」 · Tab 切換詞長"}"#
// 速成自動列出的候選（auto_listed）：方向鍵不選字，頁尾只寫空白鍵翻頁；組字區的字不在這一頁時沒有反白（highlight -1）。
func autoListed(pages: Int) -> String {
    #"{"items":[{"id":1,"text":"景","key":"1"}],"page":0,"pages":\#(pages),"highlight":-1,"auto_listed":true}"#
}
func preview(pages: Int) -> String {
    #"{"items":[{"id":0,"text":"景","key":"1"}],"page":0,"pages":\#(pages),"highlight":-1,"preview":true,"title":"Shift＋數字選字 · Esc 收起"}"#
}
for points: CGFloat in [18, 24, 32] {
    CandidateSize.fontSize = points
    for (candidates, want) in [(edited, ["修改「想」 · Tab 切換詞長", "1 / 3　← → 翻頁 · J\u{00A0}K\u{00A0}換\u{2060}字"]),
                               (autoListed(pages: 3), ["1 / 3　空白鍵翻頁"]),
                               (preview(pages: 3), ["Shift＋數字選字 · Esc 收起", "1 / 3　PgUp/PgDn 翻頁"]),
                               (preview(pages: 1), ["Shift＋數字選字 · Esc 收起", "1 / 1"])] {
        let lines = hintLines(candidates)
        precondition(lines.map(\.stringValue) == want, "title and footer: \(lines.map(\.stringValue))")
        for line in lines {
            let oneLine = NSTextField(labelWithString: line.stringValue)
            oneLine.font = line.font
            precondition(line.frame.width >= oneLine.fittingSize.width - 1 && line.frame.height <= oneLine.fittingSize.height + 1,
                         "\(points)pt \(line.stringValue) stays on one line when the candidates are narrower: \(line.frame)")
            precondition(line.frame.maxX <= line.superview!.frame.width - line.frame.minX,
                         "\(points)pt \(line.stringValue) has the same margin on both sides: \(line.frame) in \(line.superview!.frame)")
        }
    }
}
CandidateSize.fontSize = CandidateSize.standard
precondition(hintLines(autoListed(pages: 1)).map(\.stringValue) == ["1 / 1"], "Space types a space when there is only one page")
// 比螢幕還寬的標題才折行，面板留在螢幕裡、文字不截掉。
let long = hintLines(edited.replacingOccurrences(of: "「想」", with: "「" + String(repeating: "想", count: 200) + "」"))[0]
precondition(bounds.contains(panel.frame) && long.frame.height > 20 && long.frame.height >= long.intrinsicContentSize.height - 0.5,
             "a title wider than the screen wraps: \(long.frame) in \(panel.frame)")

// Grids retain stable engine IDs and actual row/column geometry. Cache the
// rendered NSView only when an explicit output directory is supplied.
for (columns, count, kind) in [(5, 10, "emoji"), (5, 7, "ordinary"), (2, 10, "kaomoji")] {
    let values: [[String: Any]] = (0..<count).map { index in
        ["id": 101 + index * 3, "text": kind == "emoji" ? ["😀", "🇹🇼", "👨‍👩‍👧‍👦", "👍🏽", "❤️"][index % 5]
            : kind == "kaomoji" ? "(づ｡◕‿‿◕｡)づ" : "一般候選文字"]
    }
    let data = try JSONSerialization.data(withJSONObject: [
        "handled": true, "cursor": ["utf16": 0], "mode": "zhuyin",
        "candidates": ["items": values, "page": 0, "pages": 3, "highlight": 6,
            "columns": columns, "kind": kind, "title": "自選選單 · Tab 切換"]
    ])
    let grid = try JSONDecoder().decode(Snapshot.self, from: data)
    panel.show(grid, at: NSRect(x: bounds.maxX - 1, y: bounds.minY + 1, width: 1, height: 20))
    panel.contentView!.layoutSubtreeIfNeeded()
    let cells = descendants(panel.contentView!, of: NSButton.self)
    precondition(cells.count == count, "grid must preserve all visible candidates")
    let first = cells[0].convert(NSPoint.zero, to: panel.contentView)
    let second = cells[1].convert(NSPoint.zero, to: panel.contentView)
    let nextRow = cells[columns].convert(NSPoint.zero, to: panel.contentView)
    precondition(abs(first.y - second.y) < 1 && second.x > first.x, "row must have multiple columns")
    precondition(abs(first.x - nextRow.x) < 1 && abs(first.y - nextRow.y) > 20, "next row must align")
    precondition(bounds.contains(panel.frame), "grid must remain inside screen")
    for cell in cells {
        selected = nil
        cell.performClick(nil)
        precondition(selected == cell.tag, "grid click must preserve engine ID")
        precondition(cell.frame.width > 20 && cell.frame.height > 20, "grid cell must be visible")
    }
    if CommandLine.arguments.count > 1,
       let bitmap = panel.contentView!.bitmapImageRepForCachingDisplay(in: panel.contentView!.bounds) {
        panel.contentView!.cacheDisplay(in: panel.contentView!.bounds, to: bitmap)
        if let png = bitmap.representation(using: .png, properties: [:]) {
            try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("\(kind)-grid.png"))
        }
    }
}
// 模糊音近音候選：附註接在候選文字之後，點擊仍送引擎 ID；沒有附註的候選不變。
let near = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","preedit":[{"text":"ㄘ","style":"normal"}],"candidates":{"items":[{"id":3,"text":"吃","note":"近音 ㄔ"},{"id":4,"text":"ㄘ"}],"page":0,"pages":1,"highlight":0}}"#.utf8))
panel.show(near, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
panel.contentView!.layoutSubtreeIfNeeded()
let nearButtons = descendants(panel.contentView!, of: NSButton.self)
precondition(nearButtons.count == 2, "near-reading candidates must be listed")
precondition(nearButtons[0].attributedTitle.string.contains("吃") && nearButtons[0].attributedTitle.string.contains("近音 ㄔ"), "near-reading note must follow the candidate")
precondition(!nearButtons[1].title.contains("近音"), "exact candidates must have no note")
selected = nil
nearButtons[0].performClick(nil)
precondition(selected == 3, "near-reading click must send the engine ID")
// 標籤分欄靠右、整列可點，不影響舊引擎 payload、未知值或近音提示。
let labeled = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","candidates":{"items":[{"id":20,"text":"景","label":"common"},{"id":21,"text":"井","label":"related"},{"id":22,"text":"丼","label":"personal"},{"id":23,"text":"警","label":"future"},{"id":24,"text":"頸","label":"personal","note":"近音 ㄐㄧㄥˇ"}],"page":0,"pages":1,"highlight":2}}"#.utf8))
for appearanceName in [NSAppearance.Name.aqua, .darkAqua] {
    panel.appearance = NSAppearance(named: appearanceName)
    panel.show(labeled, at: NSRect(x: bounds.maxX - 1, y: bounds.minY + 1, width: 1, height: 20))
    panel.contentView!.layoutSubtreeIfNeeded()
    precondition(bounds.contains(panel.frame), "labeled panel must remain within screen bounds")
    precondition(!panel.isOpaque && panel.backgroundColor == .clear && panel.alphaValue == 1,
                 "only background should be translucent; text must retain opacity")
    let effects = descendants(panel.contentView!, of: NSVisualEffectView.self)
    precondition(effects.count == 1 && effects[0].blendingMode == .behindWindow && effects[0].state == .active,
                 "non-key candidate window must blend the actual background")
    let rows = descendants(panel.contentView!, of: NSButton.self)
    let expected = ["常用", "關聯", "個人常用", "", ""]
    var labelRight: CGFloat?
    for (i, row) in rows.enumerated() {
        let fields = descendants(row, of: NSTextField.self)
        let badge = fields.last!
        precondition(badge.stringValue == expected[i], "unknown labels or near notes must not create extra badges")
        precondition(fields[0].frame.maxX + 12 <= badge.frame.minX, "badge must not overlap candidate text: \(fields[0].frame) vs \(badge.frame), row \(row.frame)")
        precondition(abs(row.frame.width - rows[0].frame.width) < 0.5, "selection must cover the entire row")
        let right = row.convert(badge.frame, to: panel.contentView).maxX
        if let previous = labelRight { precondition(abs(previous - right) < 0.5, "badges must align on the right") }
        labelRight = right
        selected = nil
        row.performClick(nil)
        precondition(selected == 20 + i, "labeled row must retain its engine ID")
        if !expected[i].isEmpty {
            let point = row.convert(NSPoint(x: badge.frame.midX, y: badge.frame.midY), to: panel.contentView)
            precondition(panel.contentView!.hitTest(point) === row, "clicking badge must hit the candidate row")
        }
        let highlighted = i == 2
        precondition(badge.textColor == (highlighted ? .selectedMenuItemTextColor : .secondaryLabelColor),
                     "badge colors must follow highlight and system appearance")
        row.effectiveAppearance.performAsCurrentDrawingAppearance {
            precondition(row.layer?.backgroundColor == (highlighted ? NSColor.selectedContentBackgroundColor.cgColor : nil),
                         "selection background must resolve in the current appearance")
        }
    }
}
// 開著面板切換外觀，不靠重新建構列更新反白色。
panel.appearance = NSAppearance(named: .aqua)
panel.contentView!.layoutSubtreeIfNeeded()
let highlightedRow = descendants(panel.contentView!, of: NSButton.self)[2]
highlightedRow.effectiveAppearance.performAsCurrentDrawingAppearance {
    precondition(highlightedRow.layer?.backgroundColor == NSColor.selectedContentBackgroundColor.cgColor,
                 "open panel must update selection on appearance change")
}
// 注入輔助使用設定的讀取值；不更動使用者的系統偏好。
var reduceTransparency = false
let accessibleSurface = CandidateSurface(NSStackView(views: [NSTextField(labelWithString: "中")]),
                                         reduceTransparency: { reduceTransparency })
let accessibleEffect = descendants(accessibleSurface, of: NSVisualEffectView.self)[0]
precondition(!accessibleEffect.isHidden && accessibleSurface.layer?.backgroundColor == nil, "normal backdrop must remain translucent")
reduceTransparency = true
NSWorkspace.shared.notificationCenter.post(name: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil)
precondition(accessibleEffect.isHidden && accessibleSurface.layer?.backgroundColor != nil, "reduce transparency must switch to a solid background")
reduceTransparency = false
NSWorkspace.shared.notificationCenter.post(name: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil)
precondition(!accessibleEffect.isHidden && accessibleSurface.layer?.backgroundColor == nil, "restoring transparency must restore the effect")
panel.showHint("中", at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
precondition(descendants(panel.contentView!, of: NSVisualEffectView.self).count == 1 && !panel.canBecomeKey,
             "mode hints must share the translucent surface without stealing focus")
// 提示（#123）：候選窗開著時排在最上面、候選照常可點；只有提示時幾秒後自己收起；下一個快照沒有提示就消失。
let noticed = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","notices":["已從詞庫刪除：世傑（可在設定程式復原）"],"candidates":{"items":[{"id":5,"text":"世界"},{"id":6,"text":"視界"}],"page":0,"pages":1,"highlight":0}}"#.utf8))
panel.show(noticed, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
panel.contentView!.layoutSubtreeIfNeeded()
let noticeFields = descendants(panel.contentView!, of: NSTextField.self).filter { $0.accessibilityIdentifier() == "notice" }
precondition(noticeFields.count == 1 && noticeFields[0].stringValue == "已從詞庫刪除：世傑（可在設定程式復原）", "notice must show with the candidates")
let noticeButtons = descendants(panel.contentView!, of: NSButton.self)
precondition(noticeButtons.count == 2, "candidates stay listed under the notice")
let noticeTop = noticeFields[0].convert(NSRect(origin: .zero, size: noticeFields[0].bounds.size), to: nil).midY
let firstRow = noticeButtons[0].convert(NSRect(origin: .zero, size: noticeButtons[0].bounds.size), to: nil).midY
precondition(noticeTop > firstRow, "notice sits above the candidates")
precondition(!panel.hidesAutomatically, "a panel with candidates stays until the next key")
selected = nil
noticeButtons[1].performClick(nil)
precondition(selected == 6, "candidate under a notice keeps its engine ID")
let onlyNotice = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"世傑","style":"locked"}],"notices":["已加入詞庫：世傑"]}"#.utf8))
panel.show(onlyNotice, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
precondition(panel.isVisible && panel.hidesAutomatically, "a notice alone shows and then hides by itself")
precondition(descendants(panel.contentView!, of: NSTextField.self).contains { $0.stringValue == "已加入詞庫：世傑" }, "notice text is shown")
if CommandLine.arguments.count > 1,
   let bitmap = panel.contentView!.bitmapImageRepForCachingDisplay(in: panel.contentView!.bounds) {
    panel.contentView!.cacheDisplay(in: panel.contentView!.bounds, to: bitmap)
    if let png = bitmap.representation(using: .png, properties: [:]) {
        try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("notice.png"))
    }
}
// 標示中：面板說明 Enter 會加入哪幾個字（VS Code 等看不出底線樣式的 App 也看得到）；補全照常顯示，不自動收起。
let marking = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"我和","style":"normal"},{"text":"世傑","style":"marked"}],"suggestion":"們"}"#.utf8))
panel.show(marking, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
let markFields = descendants(panel.contentView!, of: NSTextField.self).filter { $0.accessibilityIdentifier() == "mark" }
precondition(panel.isVisible && markFields.count == 1 && markFields[0].stringValue == "Enter 加入詞庫：世傑　Esc 取消", "marking hint names the marked text")
precondition(descendants(panel.contentView!, of: NSTextField.self).contains { $0.stringValue == "們" }, "suggestion stays visible while marking")
precondition(!panel.hidesAutomatically, "marking hint stays until the mark ends")
// 新引擎以提示送出說明時，不再重複顯示外殼自己的說明列。
let engineHint = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"我和","style":"normal"},{"text":"世傑","style":"marked"}],"notices":["Enter 加入詞庫：世傑（ㄕˋ ㄐㄧㄝˊ）　Esc 取消"]}"#.utf8))
panel.show(engineHint, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
precondition(descendants(panel.contentView!, of: NSTextField.self).filter { $0.accessibilityIdentifier() == "mark" }.isEmpty
             && descendants(panel.contentView!, of: NSTextField.self).contains { $0.stringValue == "Enter 加入詞庫：世傑（ㄕˋ ㄐㄧㄝˊ）　Esc 取消" },
             "the engine hint replaces the shell's own marking line")
precondition(!panel.hidesAutomatically, "the engine's marking hint stays until the mark ends")
let afterNotice = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"世傑","style":"locked"}]}"#.utf8))
panel.show(afterNotice, at: .zero)
precondition(!panel.isVisible, "the next snapshot without notices hides it")
panel.noticeSeconds = 0.05
panel.show(onlyNotice, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
RunLoop.main.run(until: Date().addingTimeInterval(0.3))
precondition(!panel.isVisible, "a notice alone hides after its timeout")
// #162：中英混打打 20 時面板只顯示讀音 ㄉㄢ（按空白出「單」、Enter 留 20），不自動收起；數字以虛線底線加灰字交給 App。
let digits = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"20","style":"reading"}],"reading_hint":{"start":0,"length":2,"text":"ㄉㄢ"}}"#.utf8))
precondition(digits.visibleReading == "ㄉㄢ", "reading hint decodes")
panel.show(digits, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 40, width: 1, height: 20))
let readingFields = descendants(panel.contentView!, of: NSTextField.self).filter { $0.accessibilityIdentifier() == "reading" }
precondition(panel.isVisible && readingFields.count == 1 && readingFields[0].stringValue == "ㄉㄢ" && !panel.hidesAutomatically,
             "reading hint shows the syllable under the caret and stays while composing")
precondition(descendants(panel.contentView!, of: NSButton.self).isEmpty, "reading hint alone has no candidate rows")
if CommandLine.arguments.count > 1, let view = panel.contentView, let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
    view.cacheDisplay(in: view.bounds, to: bitmap)
    if let png = bitmap.representation(using: .png, properties: [:]) {
        try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("reading.png"))
    }
}
let readingMarked = MarkedText.attributed(digits.preedit ?? [])
let readingUnderline = readingMarked.attribute(.underlineStyle, at: 0, effectiveRange: nil) as? Int ?? 0
precondition(readingUnderline & NSUnderlineStyle.patternDash.rawValue != 0
             && readingMarked.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? NSColor == MarkedText.readingColor,
             "reading digits are dashed and gray")
let plainMarked = MarkedText.attributed([Snapshot.Segment(text: "20", style: "pending")])
precondition(plainMarked.attribute(.foregroundColor, at: 0, effectiveRange: nil) == nil, "ordinary composition keeps the app's color")
let legacy = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"20","style":"pending"}]}"#.utf8))
precondition(legacy.visibleReading == nil, "old engines without reading_hint show nothing new")
// #84 浮動組字：組字畫在面板最上面一列（候選之上），沒有候選時也顯示；一般組字（composition: false）不畫。
let composing = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","preedit":[{"text":"數","style":"locked"},{"text":"ㄨㄟ","style":"normal"}]}"#.utf8))
panel.show(composing, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 200, width: 1, height: 20), composition: true)
panel.contentView!.layoutSubtreeIfNeeded()
let line = descendants(panel.contentView!, of: CompositionLine.self)
precondition(panel.isVisible && line.count == 1 && line[0].accessibilityValue() as? String == "數ㄨㄟ" && line[0].cursor == 1, "floating composition line shows the preedit and cursor")
precondition(line[0].frame.width > 30 && line[0].frame.height >= 22, "composition line has room for its text")
let withCandidates = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":1},"mode":"zhuyin","preedit":[{"text":"數","style":"normal"}],"candidates":{"items":[{"id":1,"text":"數"},{"id":2,"text":"術"}],"page":0,"pages":1,"highlight":0}}"#.utf8))
panel.show(withCandidates, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 200, width: 1, height: 20), composition: true)
panel.contentView!.layoutSubtreeIfNeeded()
let stackView = descendants(panel.contentView!, of: NSStackView.self).first!
precondition(stackView.arrangedSubviews.first is CompositionLine, "composition line sits above the candidates")
if CommandLine.arguments.count > 1, let view = panel.contentView, let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
    view.cacheDisplay(in: view.bounds, to: bitmap)
    if let png = bitmap.representation(using: .png, properties: [:]) {
        try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent("floating-composition.png"))
    }
}
panel.show(composing, at: NSRect(x: bounds.minX + 40, y: bounds.minY + 200, width: 1, height: 20))
precondition(!panel.isVisible || descendants(panel.contentView!, of: CompositionLine.self).isEmpty, "inline composition is not drawn in the panel")
let empty = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":false,"cursor":{"utf16":0},"mode":"zhuyin"}"#.utf8))
panel.show(empty, at: .zero)
precondition(!panel.isVisible, "empty snapshot must hide the panel")
// #396：候選字大小。特大（32 點）時候選字、選字鍵、附註、頁碼、提示、浮動組字與「中」「英」一起放大，
// 直排、多排、橫排的列與格子不重疊、不截斷，面板留在螢幕內；標準 18 點的排版跟以前相同。
func save(_ name: String) throws {
    guard CommandLine.arguments.count > 1, let view = panel.contentView,
          let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) else { return }
    view.cacheDisplay(in: view.bounds, to: bitmap)
    if let png = bitmap.representation(using: .png, properties: [:]) {
        try png.write(to: URL(fileURLWithPath: CommandLine.arguments[1]).appendingPathComponent(name))
    }
}
func fontSize(_ field: NSTextField, at index: Int = 0) -> CGFloat? {
    (field.attributedStringValue.attribute(.font, at: index, effectiveRange: nil) as? NSFont)?.pointSize ?? field.font?.pointSize
}
func frames(_ views: [NSView]) -> [NSRect] { views.map { $0.convert($0.bounds, to: panel.contentView) } }
func noOverlap(_ rects: [NSRect]) -> Bool {
    for (i, a) in rects.enumerated() { for b in rects[(i + 1)...] where a.insetBy(dx: 0.5, dy: 0.5).intersects(b) { return false } }
    return true
}
let sizedJSON = #"{"handled":true,"cursor":{"utf16":2},"mode":"zhuyin","preedit":[{"text":"世界","style":"normal"}],"candidates":{"items":[{"id":1,"text":"世界","key":"1","label":"common"},{"id":2,"text":"視界","key":"2"},{"id":3,"text":"市界","key":"3","note":"近音 ㄕˋ ㄐㄧㄝˋ"},{"id":4,"text":"試","key":"4"},{"id":5,"text":"式","key":"5"},{"id":6,"text":"世","key":"6"},{"id":7,"text":"室","key":"7"},{"id":8,"text":"士","key":"8"},{"id":9,"text":"視","key":"9"},{"id":10,"text":"示","key":"0"}],"page":0,"pages":4,"highlight":0,"title":"修改「世界」 · Tab 切換詞長","step_keys":true COLUMNS},"suggestion":"和平"}"#
var heights: [CGFloat: CGFloat] = [:]
for points: CGFloat in [18, 24, 32] {
    CandidateSize.fontSize = points
    for (layout, columns) in [("vertical", ""), ("grid", #","columns":5"#), ("horizontal", #","columns":10"#)] {
        let sized = try JSONDecoder().decode(Snapshot.self, from: Data(sizedJSON.replacingOccurrences(of: " COLUMNS", with: columns).utf8))
        // 右下角：放不下時往上、往左移，仍在螢幕內。
        panel.show(sized, at: NSRect(x: bounds.maxX - 1, y: bounds.minY + 1, width: 1, height: 20), composition: true)
        panel.contentView!.layoutSubtreeIfNeeded()
        precondition(bounds.contains(panel.frame), "\(layout) \(points)pt panel stays on screen at the bottom-right edge: \(panel.frame) in \(bounds)")
        // 放不下時縮字級（橫排十個候選在一般螢幕上放不下一排）；以下照實際的字級檢查。標準字級不縮、只排一次。
        let requested = points
        let points = panel.fittedPoints!
        precondition(points <= requested && points >= 18 && (requested > 18 || panel.measuredSizes == [18]), "\(layout) \(requested)pt fitted \(points)")
        let rows = descendants(panel.contentView!, of: NSButton.self)
        precondition(rows.count == 10, "\(layout) \(points)pt keeps every candidate")
        let rowFrames = frames(rows)
        precondition(noOverlap(rowFrames), "\(layout) \(points)pt candidate rows must not overlap: \(rowFrames)")
        precondition(rowFrames.allSatisfy { panel.contentView!.bounds.contains($0) }, "\(layout) \(points)pt rows stay inside the panel")
        for row in rows {
            let fields = descendants(row, of: NSTextField.self)
            precondition(fontSize(fields[0]) == points, "\(layout) candidate text is \(points)pt")
            let text = fields[0].convert(fields[0].bounds, to: row)
            precondition(text.height >= fields[0].intrinsicContentSize.height - 0.5 && row.bounds.contains(text.insetBy(dx: 0.5, dy: 0.5)),
                         "\(layout) \(points)pt candidate text is not clipped: \(text) in \(row.bounds), intrinsic \(fields[0].intrinsicContentSize), text \(fields[0].stringValue)")
            if let badge = fields.last, badge !== fields[0], !badge.stringValue.isEmpty {
                precondition(badge.font?.pointSize == 12 * points / 18, "badge scales with the candidates")
                let badgeFrame = badge.convert(badge.bounds, to: row)
                precondition(!badgeFrame.insetBy(dx: 0.5, dy: 0.5).intersects(text) && row.bounds.contains(badgeFrame.insetBy(dx: 0.5, dy: 0.5)),
                             "\(layout) \(points)pt badge must not overlap or clip: \(badgeFrame) \(text)")
            }
        }
        let near = descendants(rows[2], of: NSTextField.self)[0]
        let noteAt = (near.attributedStringValue.string as NSString).range(of: "近音").location
        precondition(fontSize(near, at: noteAt) == 12 * points / 18, "near-reading note scales")
        let texts = descendants(panel.contentView!, of: NSTextField.self)
        let footer = texts.first { $0.stringValue.hasPrefix("1 / 4") }!
        let heading = texts.first { $0.stringValue == "修改「世界」 · Tab 切換詞長" }!
        let suggestion = texts.first { $0.accessibilityIdentifier() == "suggestion" }!
        precondition(footer.font?.pointSize == 12 * points / 18 && heading.font?.pointSize == 12 * points / 18, "footer and title scale")
        precondition(fontSize(suggestion) == points, "suggestion stays at the candidate size")
        let composition = descendants(panel.contentView!, of: CompositionLine.self)
        precondition(composition.count == 1 && composition[0].frame.height >= points, "floating composition scales")
        // 頁尾、標題、補全、浮動組字與候選彼此不重疊，也都在面板裡（換行的頁尾不被截斷）。
        let all = frames([heading, footer, suggestion, composition[0]]) + [rowFrames.reduce(rowFrames[0]) { $0.union($1) }]
        precondition(noOverlap(all) && all.allSatisfy { panel.contentView!.bounds.contains($0.insetBy(dx: 0.5, dy: 0.5)) },
                     "\(layout) \(points)pt lines must not overlap or clip: \(all)")
        precondition(footer.frame.height >= footer.intrinsicContentSize.height - 0.5, "footer is not cut off")
        // 放大的多排、橫排：選字鍵＋候選不在格子裡折行（#396；縮字級而不是折行）。沒有附註的格子只有一行字。
        if layout != "vertical", requested > 18 {
            let line = ceil(NSFont.systemFont(ofSize: points).boundingRectForFont.height)
            for row in rows where !(row.accessibilityLabel() ?? "").contains("近音") {
                let field = descendants(row, of: NSTextField.self)[0]
                precondition(field.frame.height < line * 1.5, "\(layout) \(requested)pt candidate wraps in its cell: \(field.frame) \(field.stringValue) at \(points)pt")
            }
        }
        if layout == "vertical" { heights[requested] = panel.frame.height }
        try save("size-\(Int(requested))-\(layout).png")
        // 同一個大小的下一個快照（換選取的候選）從上次縮到的字級開始，只排一次。
        let next = try JSONDecoder().decode(Snapshot.self, from: Data(sizedJSON.replacingOccurrences(of: " COLUMNS", with: columns)
            .replacingOccurrences(of: #""highlight":0"#, with: #""highlight":3"#).utf8))
        panel.show(next, at: NSRect(x: bounds.maxX - 1, y: bounds.minY + 1, width: 1, height: 20), composition: true)
        precondition(panel.fittedPoints == points && panel.measuredSizes == [points], "\(layout) \(requested)pt next key lays out once: \(panel.measuredSizes)")
    }
    panel.showHint("英", at: NSRect(x: bounds.minX + 40, y: bounds.minY + 200, width: 1, height: 20))
    let hintLabel = descendants(panel.contentView!, of: NSTextField.self)[0]
    precondition(hintLabel.font?.pointSize == points && panel.frame.height > points, "the 中／英 hint scales")
    try save("size-\(Int(points))-hint.png")
}
precondition(heights[18]! < heights[24]! && heights[24]! < heights[32]!, "larger sizes make a taller window: \(heights)")
// 比螢幕還高時縮小字級重排，最後一列候選與頁碼不被截掉（引擎回報的上限 64 點、直排十個候選加提示）。
CandidateSize.fontSize = 64
let huge = try JSONDecoder().decode(Snapshot.self, from: Data(sizedJSON.replacingOccurrences(of: " COLUMNS", with: "").utf8))
panel.show(huge, at: NSRect(x: bounds.midX, y: bounds.midY, width: 1, height: 20), composition: true)
panel.contentView!.layoutSubtreeIfNeeded()
precondition(bounds.contains(panel.frame) && panel.contentView!.fittingSize.height <= bounds.height, "an oversized panel shrinks to fit: \(panel.frame)")
precondition(descendants(panel.contentView!, of: NSTextField.self).contains { $0.stringValue.hasPrefix("1 / 4") }, "the footer is still there")
// 提示收起、換成短的快照後長回要求的字級（存的是要求的字級，不是上次縮到的）。
let tight = try JSONDecoder().decode(Snapshot.self, from: Data(#"{"handled":true,"cursor":{"utf16":0},"mode":"zhuyin","candidates":{"items":[{"id":1,"text":"世界","key":"1"}],"page":0,"pages":1,"highlight":0}}"#.utf8))
panel.show(tight, at: NSRect(x: bounds.midX, y: bounds.midY, width: 1, height: 20))
precondition(panel.fittedPoints == 64, "a short panel grows back to the requested size: \(String(describing: panel.fittedPoints))")
precondition(CandidatePanel.ladder(32) == [32, 30, 28, 26, 24, 22, 20, 18] && CandidatePanel.ladder(25) == [25, 23, 21, 19, 18]
             && CandidatePanel.ladder(18) == [18] && CandidatePanel.ladder(12) == [12], "size ladder")
// 從哪一級開始找都得到同一個字級，跟從最大一級往下找相同；從上次的字級開始只排一次。
let ladder32 = CandidatePanel.ladder(32)
for box in [NSSize(width: 2000, height: 2000), NSSize(width: 1024, height: 708), NSSize(width: 700, height: 500), NSSize(width: 300, height: 300)] {
    let measure = { (i: Int) in NSSize(width: ladder32[i] * 30 + 2, height: ladder32[i] * 22 + 2) }
    let top = ladder32.indices.first { !CandidatePanel.overflows(measure($0), NSRect(origin: .zero, size: box)) } ?? ladder32.count - 1
    for start in ladder32.indices {
        var calls = 0
        let found = CandidatePanel.search(ladder32, start: start, bounds: box) { calls += 1; return measure($0) }
        precondition(found == top && calls <= 3 && (start != top || calls == 1), "search \(box) from \(start): \(found) vs \(top), \(calls) layouts")
    }
}
precondition(CandidatePanel.overflows(NSSize(width: 10, height: 901), NSRect(x: 0, y: 0, width: 1440, height: 900))
             && !CandidatePanel.overflows(NSSize(width: 1440, height: 900), NSRect(x: 0, y: 0, width: 1440, height: 900)), "overflow check")
CandidateSize.fontSize = CandidateSize.standard
precondition(CandidateSize.fontSize(from: [:]) == 18 && CandidateSize.fontSize(from: ["candidate_font_size": "32"]) == 32
             && CandidateSize.fontSize(from: ["candidate_font_size": "2"]) == 12, "info parsing defaults and clamps")
// 位置：下方放得下放下方；放不下、上方放得下放上方；上下都放不下時放空間大的一邊再推回螢幕內（不再一律往上、推回來蓋住游標）。
let screenBox = NSRect(x: 0, y: 0, width: 1440, height: 875)
let tall = NSSize(width: 300, height: 600)
precondition(CandidatePanel.origin(for: NSSize(width: 300, height: 200), below: NSRect(x: 100, y: 500, width: 1, height: 20), in: screenBox).y == 296, "below the caret when it fits")
precondition(CandidatePanel.origin(for: NSSize(width: 300, height: 200), below: NSRect(x: 100, y: 100, width: 1, height: 20), in: screenBox).y == 124, "above when only above fits")
precondition(CandidatePanel.origin(for: tall, below: NSRect(x: 100, y: 300, width: 1, height: 20), in: screenBox).y == 324 - 49, "neither fits, more room above: above, pushed back on screen")
precondition(CandidatePanel.origin(for: tall, below: NSRect(x: 100, y: 560, width: 1, height: 20), in: screenBox).y == 0, "neither fits, more room below: below, pushed back on screen")
precondition(CandidatePanel.origin(for: tall, below: NSRect(x: 1400, y: 560, width: 1, height: 20), in: screenBox).x == 1140, "right edge moves left")
// #194：App 是隱藏狀態時解除隱藏、不搶前景。以 open -j 隱藏啟動的情況這裡模擬不出來（行程內 hide 之後
// orderFrontRegardless 自己會解除），真的隱藏啟動要在真機驗收（platforms/macos/README.md）。
app.hide(nil)
precondition(app.isHidden, "test setup: app must be hidden")
CandidatePanel.revealApp(app)
precondition(!app.isHidden && !app.isActive, "revealApp unhides without activating")
print("Passed native candidate panel checks: legacy payload, near notes, labels, light/dark layout, hit testing, focus, accessibility fallback, hints and notices, floating composition, candidate sizes 18/24/32 and placement, hidden app")
