import AppKit
import Carbon

// 以正式的輸入控制器走過倉頡與速成的規則（以 -D ZIGEN 建置），規則同 platforms/linux-fcitx5/test/zigen_probe.py。
// 由 run.py 起引擎。參數：socket <正式> <缺詞庫，之後換成正式> <舊引擎> <啟動檔> <換引擎檔>
let codes: [String: (UInt16, String)] = [
    "Space": (49, " "), "Enter": (36, "\r"), "Escape": (53, "\u{1b}"), "Backspace": (51, "\u{7f}"), "Left": (123, "\u{f702}"),
    "KP2": (84, "2"), "a": (0, "a"), "d": (2, "d"), "f": (3, "f"), "h": (4, "h"), "i": (34, "i"), "j": (38, "j"), "p": (35, "p"),
    "q": (12, "q"), "u": (32, "u"), "v": (9, "v"), "z": (6, "z"), "1": (18, "1"), "2": (19, "2"), "3": (20, "3"), "4": (21, "4"),
    "5": (23, "5"), "7": (26, "7"), ",": (43, ","),
]

final class Box {
    let client = TextClient()
    lazy var controller = LingxiInputController(client: client)
    var passed: [String] = []

    init(_ mode: String) { focus(mode) }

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
            let flags: NSEvent.ModifierFlags = name == "KP2" ? .numericPad : name == "Left" ? [.numericPad, .function] : []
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

for (index, name) in [(2, "舊引擎"), (3, "缺詞庫")] {
    ControllerTestHost.socketPath = CommandLine.arguments[index == 2 ? 3 : 2]
    for mode in ["Cangjie", "Quick"] {
        if index == 3, mode == "Cangjie" { // 引擎還沒啟動時打的字：啟動完才知道開不了，照原樣送出
            b = Box(mode)
            b.press("h", "q")
            signal(4)
            b.waitFor("hq")
            b.expect("\(name)：啟動完才知道開不了", text: "hq", candidates: [])
        }
        b = Box(mode)
        CandidatePanel.hints = []
        b.press("h", "q", "i", "7", "Space", "Enter", "Shift")
        b.expect("\(name)：\(mode) 按鍵原樣交給應用程式", candidates: [], passed: ["h", "q", "i", "7", "Space", "Enter"])
        check("\(name)：\(mode) 只提示一次", CandidatePanel.hints == [mode == "Cangjie" ? "靈犀倉頡無法使用" : "靈犀速成無法使用"])
        check("\(name)：\(mode) 選單寫無法使用", b.controller.menu().items.first?.title == CandidatePanel.hints[0])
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
print("倉頡與速成：全部通過")
