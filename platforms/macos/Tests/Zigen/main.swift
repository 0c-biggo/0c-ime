import AppKit
import Carbon

// 以正式的輸入控制器走過倉頡、速成、行列與大易的規則，與引擎開不了的輸入法（以 -D ZIGEN 建置），規則同 platforms/linux-fcitx5/test/zigen_probe.py。
// 由 run.py 起引擎。參數：socket <正式> <缺詞庫，之後換成正式> <舊引擎> <啟動檔> <換引擎檔>
let codes: [String: (UInt16, String)] = [
    "Space": (49, " "), "Enter": (36, "\r"), "Escape": (53, "\u{1b}"), "Backspace": (51, "\u{7f}"), "Left": (123, "\u{f702}"),
    "KP2": (84, "2"), "a": (0, "a"), "d": (2, "d"), "f": (3, "f"), "h": (4, "h"), "i": (34, "i"), "j": (38, "j"), "p": (35, "p"),
    "q": (12, "q"), "u": (32, "u"), "v": (9, "v"), "z": (6, "z"), "1": (18, "1"), "2": (19, "2"), "3": (20, "3"), "4": (21, "4"),
    "5": (23, "5"), "7": (26, "7"), ",": (43, ","), "0": (29, "0"), "t": (17, "t"), "w": (13, "w"), "'": (39, "'"), "[": (33, "["),
    "=": (24, "="), "Down": (125, "\u{f701}"), "Tab": (48, "\t"), "BackTab": (48, "\u{19}"),
]

final class Box {
    let client = TextClient()
    lazy var controller = LingxiInputController(client: client)
    var passed: [String] = []

    init(_ mode: String? = nil) { if let mode { focus(mode) } }

    // 同 IMKit：先 activateServer，再以 setValue 通知模式。
    func focus(_ mode: String) {
        controller.activateServer(client)
        use(mode)
    }
    func blur() { controller.deactivateServer(client) }
    func use(_ mode: String) {
        controller.setValue("com.biggo.inputmethod.zigen.\(mode)", forTag: Int(kTextServiceInputModePropertyTag), client: client)
    }
    func press(_ names: String...) {
        for name in names {
            if name == "Shift" { shift(); continue }
            let (code, text) = codes[name]!
            let flags: NSEvent.ModifierFlags = name == "KP2" ? .numericPad : name == "BackTab" ? .shift : ["Left", "Down"].contains(name) ? [.numericPad, .function] : []
            let event = NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags, timestamp: ProcessInfo.processInfo.systemUptime,
                                         windowNumber: 0, context: nil, characters: text, charactersIgnoringModifiers: text,
                                         isARepeat: false, keyCode: code)!
            if !controller.handle(event, client: client) { passed.append(name) }
        }
    }
    private func shift() {
        for flags: CGEventFlags in [.maskShift, []] {
            let event = CGEvent(keyboardEventSource: nil, virtualKey: 60, keyDown: true)!
            event.type = .flagsChanged
            event.flags = flags
            event.timestamp = CGEventTimestamp(ProcessInfo.processInfo.systemUptime * 1_000_000_000)
            _ = controller.handle(NSEvent(cgEvent: event)!, client: client)
        }
        Thread.sleep(forTimeInterval: 0.6)
    }
    func expect(_ step: String, text: String = "", preedit: String = "", candidates: [String]? = nil, passed want: [String] = []) {
        let shown = (CandidatePanel.shown?.candidates?.items ?? []).map { [$0.text, $0.note].compactMap { $0 }.joined(separator: " ") }
        let got = client.inserted.joined()
        let matches = candidates.map { $0.isEmpty ? shown.isEmpty : Array(shown.prefix($0.count)) == $0 } ?? true
        guard got == text, client.marked == preedit, matches, passed == want else {
            print("FAIL \(step)：送出 \(got)、組字 \(client.marked)、候選 \(shown)、放行 \(passed)；應為 \(text)、\(preedit)、\(candidates ?? [])、\(want)")
            exit(1)
        }
        print("PASS \(step)")
        client.inserted = []
        passed = []
    }
    /// 候選窗的選字鍵標籤（空字串是不畫）與反白。
    func menu(_ step: String, _ keys: [String], highlight: Int) {
        let shown = CandidatePanel.shown, got = (shown?.candidates?.items.indices).map { $0.map { shown!.candidateKey($0) } } ?? []
        check("\(step)：標籤 \(got)、反白 \(shown?.candidates?.highlight ?? -2)", got == keys && shown?.candidates?.highlight == highlight)
    }
    func click(_ index: Int) { CandidatePanel.current!.choose!(CandidatePanel.shown!.candidates!.items[index].id) }
    func waitFor(_ text: String) {
        let deadline = Date(timeIntervalSinceNow: 10)
        while client.inserted.joined() != text, Date() < deadline { RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.02)) }
    }
}

func check(_ step: String, _ ok: Bool) {
    guard ok else { print("FAIL \(step)"); exit(1) }
    print("PASS \(step)")
}
func signal(_ index: Int) { FileManager.default.createFile(atPath: CommandLine.arguments[index], contents: nil) }

// 輸入法程式重新啟動後系統不通知模式：選的是哪一種就打哪一種。要在這個行程第一次收到通知之前測。
var selected: String?, queries = 0
InputKind.selectedID = { queries += 1; return selected }
func restart(_ source: String?) -> Box {
    selected = source
    let box = Box()
    box.controller.activateServer(box.client)
    return box
}
let app = "com.biggo.inputmethod.zigen"
// 留在同一個輸入框時連 activateServer 都沒有，第一個按鍵直接進來（macOS 27.2.1 實測）。
selected = app + ".Dayi"
var r = Box()
r.press("d", "j", "Space"); r.expect("重新啟動後直接打字仍是大易", text: "明", candidates: [])
check("直接打字時也固定美式排列，只做一次", r.client.layouts == ["com.apple.keylayout.US"])
selected = app + ".Array"
r = Box()
r.press("t", "Space"); r.expect("重新啟動後直接打字仍是行列", text: "的", candidates: [])
r = restart(app + ".Dayi")
r.press("d", "j", "Space"); r.expect("重新啟動後仍是大易", text: "明", candidates: [])
r.controller.setValue(app, forTag: Int(kTextServiceInputModePropertyTag), client: r.client)
r.press("d", "j", "Space"); r.expect("通知的不是模式時不改", text: "明", candidates: [])
r.blur()
r = restart(app + ".Array")
r.press("t", "Space"); r.expect("重新啟動後仍是行列", text: "的", candidates: [])
r.blur()
r = restart("com.apple.keylayout.ABC")
r.press("t", "Space"); r.expect("問到別的輸入法時不改", text: "的", candidates: [])
r.use("Cangjie")
r.press("h", "q", "i", "Space"); r.expect("系統通知後換成倉頡", text: "我", candidates: [])
r.blur()
let asked = queries
r = restart(app + ".Dayi")
r.press("h", "q", "i", "Space"); r.expect("通知過以後照通知，不再問", text: "我", candidates: [])
check("通知過以後不再問系統", queries == asked)
r.blur()

var b = Box("Cangjie")
b.press("h", "q", "i"); b.expect("打碼列出字與猜測", preedit: "竹手戈", candidates: ["我", "牛 猜測 竹手", "風 猜測 竹弓戈"])
b.press("Space"); b.expect("空白送出第一個字", text: "我", candidates: [])
b.press("h", "q", "i", "KP2"); b.expect("數字鍵盤選第二個", text: "牛", candidates: [])
b.press("d", "v", "p"); b.expect("沒有字的碼照收", preedit: "木女心", candidates: [])
b.press("Space"); b.expect("空白列出猜測，不送出", preedit: "木女心", candidates: ["想 猜測 木山心"])
b.press("1"); b.expect("數字選猜測", text: "想", candidates: [])
b.press("d", "u", "Backspace"); b.expect("退格刪一碼", preedit: "木")
b.press("u", "p", "Enter"); b.expect("Enter 送出字", text: "想", candidates: [])
b.press("q", "q", "q", "q", "q", "q"); b.expect("最多五碼", preedit: "手手手手手")
b.press("Escape"); b.expect("Esc 清掉碼", candidates: [])
b.press("h", "q", "i", ","); b.expect("標點先送字", text: "我，", candidates: [])
b.press("Space", "Enter", "Backspace", "Left", "7")
b.expect("沒有組字時交還按鍵", passed: ["Space", "Enter", "Backspace", "Left", "7"])
CandidatePanel.hints = []
b.press("h", "q", "i", "Shift"); b.expect("切英文時送字", text: "我", candidates: [])
b.press("a"); b.expect("英文模式", passed: ["a"])
b.press("Shift", "a", "Escape"); b.expect("切回中文", candidates: [])
check("切換提示寫倉", CandidatePanel.hints == ["英", "倉"])

b.use("Quick")
b.press("d", "p"); b.expect("滿兩碼收字", preedit: "想", candidates: ["想"])
b.press("Enter"); b.expect("Enter 送出", text: "想", candidates: [])
b.press("h", "i")
let other = b.client.marked == "我" ? "風" : "我"
let at = CandidatePanel.shown!.candidates!.items.firstIndex { $0.text == other }! + 1
b.press(String(at)); b.expect("數字選字", preedit: other)
b.press("Backspace"); b.expect("退格刪掉整個字", candidates: [])
b.press("z", "z")
let page = CandidatePanel.shown?.candidates?.page
b.press("Space")
check("候選不只一頁時空白翻頁", page != nil && CandidatePanel.shown?.candidates?.page == page! + 1 && b.client.inserted.isEmpty)
let want = CandidatePanel.shown!.candidates!.items[0].text
b.press("1"); b.expect("翻頁後選字", preedit: want)
b.press("Enter"); b.expect("送出選的字", text: want, candidates: [])
b.press("h", "i", "a", "f"); b.expect("整句依詞選字", preedit: "風景")
b.press("Enter"); b.expect("送出整句", text: "風景", candidates: [])

b.use("Array")
b.press("t", "Space"); b.expect("行列只有一個字時空白送出", text: "的", candidates: [])
b.press("p", "u"); b.menu("行列打碼中列簡碼，還沒有反白", ["1", "2"], highlight: -1)
b.expect("行列列出簡碼", preedit: "0^7^", candidates: ["明", "胃"])
b.press("2"); b.expect("行列數字選簡碼", text: "胃", candidates: [])
b.press("p", "u"); b.click(1); b.expect("沒有反白時滑鼠點選", text: "胃", candidates: [])
b.press("p", "u", "Space"); b.menu("行列有重碼時停下來選", ["1", "2"], highlight: 0)
b.press("Down", "Enter"); b.expect("行列方向鍵與 Enter 選字", text: "胃", candidates: [])
b.press("p", "u", "Down"); b.menu("沒有反白時按方向鍵開始選", ["1", "2"], highlight: 0)
b.press("Escape"); b.expect("行列 Esc 清掉", candidates: [])
b.press("w", "1"); b.expect("行列符號", preedit: "2^1", candidates: ["，", "、"])
b.press("2"); b.expect("行列數字選符號", text: "、", candidates: [])
b.press("1", "0", "KP2", "Space"); b.expect("行列沒有組字時數字交還", candidates: [], passed: ["1", "0", "KP2", "Space"])

b.use("Dayi")
b.press("d", "j", "Space"); b.expect("大易空白送出", text: "明", candidates: [])
b.press("d"); b.menu("大易按空白之前不標選字鍵，不補位置數字", ["", ""], highlight: -1)
b.press("Space"); b.menu("大易按空白之後標選字鍵", ["␣", "'"], highlight: 0)
b.expect("大易有重碼時停下來選", preedit: "日", candidates: ["日", "曰"])
b.press("'"); b.expect("大易用 ' 選第二個", text: "曰", candidates: [])
b.press("4", "Space", "Space"); b.expect("大易數字是字根，空白選第一個", text: "四", candidates: [])
b.press("'", "["); b.expect("大易沒有組字時單按打標點", text: "，。", candidates: [])
b.press("=", ","); b.expect("大易符號", preedit: "=,", candidates: ["，", "、"])
b.press("Escape", "=", "Tab"); check("大易按 = 再按 Tab 開 Emoji 選單", CandidatePanel.shown?.candidates?.items.prefix(2).map(\.text) == ["=", "😀"])
b.press("'"); b.expect("Emoji 選單用 ' 選第二個", text: "😀", candidates: [])
b.press("=", "BackTab"); check("大易按 = 再按 Shift＋Tab 開符號選單", CandidatePanel.shown?.candidates?.items.prefix(2).map(\.text) == ["，", "、"])
b.press("Escape", "KP2", "Enter"); b.expect("大易沒有組字時交還按鍵", candidates: [], passed: ["KP2", "Enter"])
for (mode, word) in [("Array", "列"), ("Dayi", "易")] {
    b.use(mode)
    CandidatePanel.hints = []
    b.press("Shift", "Shift")
    check("\(mode) 切換提示寫\(word)", CandidatePanel.hints == ["英", word])
}

b.use("Cangjie"); b.press("h", "q", "i")
b.use("Quick"); b.expect("倉頡換速成", text: "我", candidates: [])
b.press("d", "p"); b.expect("換成速成", preedit: "想")
b.use("Cangjie"); b.expect("速成換倉頡時送字", text: "想", candidates: [])
b.press("h", "q", "i")
b.use("Cangjie"); b.expect("重複通知同一個模式時不動組字", preedit: "竹手戈")
b.blur(); b.expect("換輸入框時送字", text: "我", candidates: [])
var second = Box("Cangjie")
second.press("d", "u", "p", "Space"); second.expect("另一個輸入框", text: "想", candidates: [])
second.blur()
b.focus("Cangjie"); b.press("a"); b.expect("回到第一個輸入框", preedit: "日")
b.press("Escape"); b.blur(); b.expect("回到第一個輸入框 Esc", candidates: [])

let unavailable = ["Cangjie": "靈犀倉頡無法使用", "Quick": "靈犀速成無法使用", "Array": "靈犀行列無法使用", "Dayi": "靈犀大易沒有可用的碼表，請到「靈犀字根設定」下載",
                   "Lingmi": "靈米沒有可用的碼表，請到「靈犀字根設定」匯入", "Table": "靈犀自訂碼表沒有可用的碼表，請到「靈犀字根設定」匯入"]
func refuses(_ name: String, _ mode: String) {
    CandidatePanel.hints = []
    b.press("h", "q", "i", "7", "Space", "Enter", "Shift")
    b.expect("\(name)：\(mode) 按鍵原樣交給應用程式", candidates: [], passed: ["h", "q", "i", "7", "Space", "Enter"])
    check("\(name)：\(mode) 只提示一次", CandidatePanel.hints == [unavailable[mode]!])
    check("\(name)：\(mode) 選單寫無法使用", b.controller.menu().items.first?.title == unavailable[mode])
}
b = Box("Cangjie")
b.press("h", "q", "i")
for mode in ["Lingmi", "Table", "Lingmi"] {
    b.use(mode)
    if b.client.inserted == ["我"] { b.expect("換成沒有碼表的輸入法時先送字", text: "我", candidates: []) }
    refuses("沒有碼表", mode)
}
b.use("Quick"); b.press("d", "p", "Enter"); b.expect("換回速成照常打字", text: "想", candidates: [])
b.blur()

for (index, name) in [(2, "舊引擎"), (3, "缺詞庫")] {
    ControllerTestHost.socketPath = CommandLine.arguments[index == 2 ? 3 : 2]
    for mode in ["Cangjie", "Quick", "Array", "Dayi", "Lingmi", "Table"] {
        if index == 3, mode == "Cangjie" { // 引擎還沒啟動時打的字：啟動完才知道開不了，照原樣送出
            b = Box(mode)
            b.press("h", "q")
            signal(4)
            b.waitFor("hq")
            b.expect("\(name)：啟動完才知道開不了", text: "hq", candidates: [])
        }
        b = Box(mode)
        refuses(name, mode)
        b.blur()
    }
}
b = Box("Cangjie")
b.press("h"); b.expect("換引擎前", passed: ["h"])
signal(5)
let done = CommandLine.arguments[5] + ".done", limit = Date(timeIntervalSinceNow: 15)
while !FileManager.default.fileExists(atPath: done), Date() < limit { Thread.sleep(forTimeInterval: 0.02) }
b.press("h", "q", "i", "Space"); b.waitFor("我"); b.expect("換引擎後不必重開輸入框", text: "我", candidates: [])
b.blur()
print("靈犀字根：全部通過")
