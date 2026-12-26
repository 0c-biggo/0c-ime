import AppKit
import Carbon

// 真機探針：在登入的桌面裡開兩個文字框，切換輸入模式，把按鍵事件交給系統的 NSTextInputContext（走 IMKit 到輸入法）。
// 不需要輔助使用權限。要先裝好靈犀注音與靈犀字根的完整套件（候選順序照出貨字典），三種輸入法都加入。只在測試帳號執行。
// 用法：desktop <報告.txt> [unavailable | 模式…]。給了模式（Bopomofo、Cangjie、Quick、Array、Dayi）就只各打一個字，移除其中一套後用。
let codes: [String: (CGKeyCode, CGEventFlags)] = [
    "Space": (49, []), "Enter": (36, []), "Escape": (53, []), "Backspace": (51, []), "KP2": (84, .maskNumericPad),
    "a": (0, []), "d": (2, []), "f": (3, []), "h": (4, []), "i": (34, []), "j": (38, []), "p": (35, []), "q": (12, []),
    "u": (32, []), "v": (9, []), "1": (18, []), "3": (20, []), "7": (26, []), ",": (43, []),
]
let options = Array(CommandLine.arguments.dropFirst(2))
var report = ""

func pump(_ seconds: TimeInterval) {
    let until = Date(timeIntervalSinceNow: seconds)
    while Date() < until {
        if let event = NSApp.nextEvent(matching: .any, until: Date(timeIntervalSinceNow: 0.01), inMode: .default, dequeue: true) { NSApp.sendEvent(event) }
    }
}
func property(_ source: TISInputSource, _ key: CFString) -> String? {
    TISGetInputSourceProperty(source, key).map { Unmanaged<CFString>.fromOpaque($0).takeUnretainedValue() as String }
}
func use(_ id: String) {
    let list = TISCreateInputSourceList([kTISPropertyInputSourceID: id] as CFDictionary, false)?.takeRetainedValue() as? [TISInputSource] ?? []
    let status = list.first.map { TISSelectInputSource($0) } ?? -1
    pump(0.5)
    let now = property(TISCopyCurrentKeyboardInputSource().takeRetainedValue(), kTISPropertyInputSourceID)
    if now != id { finish("FAIL 切換到 \(id)：\(status)，目前是 \(now ?? "-")") }
}
func mode(_ name: String) { use((name == "Bopomofo" ? "com.biggo.inputmethod.0c." : "com.biggo.inputmethod.zigen.") + name) }
func finish(_ line: String) -> Never {
    report += line + "\n"
    try? report.write(toFile: CommandLine.arguments[1], atomically: true, encoding: .utf8)
    exit(line.hasPrefix("FAIL") ? 1 : 0)
}

final class Box {
    let view: NSTextView
    init(_ frame: NSRect, _ window: NSWindow) {
        view = NSTextView(frame: frame)
        view.font = .systemFont(ofSize: 28)
        view.isAutomaticSpellingCorrectionEnabled = false
        view.isAutomaticTextCompletionEnabled = false
        window.contentView!.addSubview(view)
    }
    func focus() { view.window!.makeFirstResponder(view); pump(0.3) }
    func press(_ names: String...) {
        for name in names {
            if name == "Shift" {
                for flags: CGEventFlags in [.maskShift, []] {
                    let event = CGEvent(keyboardEventSource: nil, virtualKey: 60, keyDown: flags == .maskShift)!
                    event.type = .flagsChanged; event.flags = flags
                    event.timestamp = CGEventTimestamp(ProcessInfo.processInfo.systemUptime * 1_000_000_000)
                    _ = view.inputContext!.handleEvent(NSEvent(cgEvent: event)!)
                }
                pump(0.7)
                continue
            }
            let (code, flags) = codes[name]!
            let event = CGEvent(keyboardEventSource: nil, virtualKey: code, keyDown: true)!
            event.flags = flags
            event.timestamp = CGEventTimestamp(ProcessInfo.processInfo.systemUptime * 1_000_000_000)
            view.keyDown(with: NSEvent(cgEvent: event)!)
            pump(0.08)
        }
        pump(0.1)
    }
    /// text：文字框的全部內容；marked：其中組字的部分。
    func expect(_ step: String, _ text: String, marked: String = "") {
        let range = view.markedRange()
        let got = range.length > 0 && range.location != NSNotFound ? (view.string as NSString).substring(with: range) : ""
        if view.string != text || got != marked { finish("FAIL \(step)：\(view.string)（組字 \(got)），應為 \(text)（\(marked)）") }
        report += "PASS \(step)\n"
    }
    func clear() { view.string = "" }
}

let app = NSApplication.shared
app.setActivationPolicy(.regular)
let window = NSWindow(contentRect: NSRect(x: 300, y: 350, width: 640, height: 320), styleMask: [.titled], backing: .buffered, defer: false)
window.title = "0c zigen"
let box = Box(NSRect(x: 10, y: 170, width: 620, height: 140), window), other = Box(NSRect(x: 10, y: 10, width: 620, height: 140), window)
app.finishLaunching()
window.makeKeyAndOrderFront(nil)
app.activate(ignoringOtherApps: true)
pump(1)
box.focus()

if options == ["unavailable"] {
    for name in ["Cangjie", "Quick"] {
        mode(name)
        box.press("h", "q", "i", "7", "Space"); box.expect("\(name) 開不了時按鍵原樣交給 App", "hqi7 ")
        box.clear()
    }
    mode("Bopomofo"); box.press("j"); box.expect("注音照常", "ㄨ", marked: "ㄨ")
    box.press("Escape"); box.expect("注音 Esc", "")
    finish("全部通過")
}
if !options.isEmpty {
    for name in options {
        mode(name)
        switch name {
        case "Cangjie": box.press("h", "q", "i", "Space")
        case "Quick": box.press("d", "p", "Enter")
        case "Array": box.press("a", "a", "Space")
        case "Dayi": box.press("d", "j", "Space")
        default: box.press("j", "i", "3", "Enter")
        }
        box.expect("\(name) 打得出字", ["Quick": "想", "Array": "二", "Dayi": "明"][name] ?? "我"); box.clear()
    }
    finish("全部通過")
}
mode("Cangjie")
box.press("h", "q", "i"); box.expect("打碼顯示字根", "竹手戈", marked: "竹手戈")
pump(3) // 留時間截候選窗
box.press("Space"); box.expect("空白送出第一個字", "我"); box.clear()
box.press("h", "q", "i", "KP2"); box.expect("數字鍵盤選第二個", "牫"); box.clear()
box.press("d", "v", "p", "Space"); box.expect("空白列出猜測，不送出", "木女心", marked: "木女心")
box.press("1"); box.expect("數字選猜測", "民"); box.clear()
box.press("d", "u", "Backspace"); box.expect("退格刪一碼", "木", marked: "木")
box.press("u", "p", "Enter"); box.expect("Enter 送出字", "想"); box.clear()
box.press("q", "q", "q", "q", "q", "q"); box.expect("最多五碼", "手手手手手", marked: "手手手手手")
box.press("Escape"); box.expect("Esc 清掉碼", "")
box.press("h", "q", "i", ","); box.expect("標點先送字", "我，"); box.clear()
box.press("7", "Space", "7", "Backspace"); box.expect("沒有組字時交還按鍵", "7 "); box.clear()
mode("Quick")
box.press("d", "p"); box.expect("速成滿兩碼收字", "想", marked: "想")
box.press("Enter"); box.expect("速成 Enter 送出", "想"); box.clear()
box.press("h", "i", "a", "f"); box.expect("整句依詞選字", "風景", marked: "風景")
pump(2)
box.press("Enter"); box.expect("送出整句", "風景"); box.clear()
mode("Cangjie"); box.press("h", "q", "i")
mode("Quick"); box.expect("倉頡換速成時送字", "我")
box.press("d", "p"); box.expect("換成速成", "我想", marked: "想")
mode("Bopomofo"); box.expect("速成換注音時送字", "我想")
box.press("j"); box.expect("換成注音", "我想ㄨ", marked: "ㄨ")
box.press("Escape"); box.expect("注音 Esc", "我想")
mode("Cangjie"); box.press("h", "q", "i")
use("com.apple.keylayout.ABC"); box.expect("倉頡換英文鍵盤時送字", "我想我")
mode("Quick"); box.press("d", "p", "Enter"); box.expect("從英文鍵盤換成速成", "我想我想"); box.clear()
mode("Cangjie"); box.press("h", "q", "i")
other.focus(); box.expect("換輸入框時送字", "我")
other.press("d", "u", "p", "Space"); other.expect("另一個輸入框", "想")
box.focus(); box.press("a"); box.expect("回到第一個輸入框", "我日", marked: "日")
box.press("Escape"); box.expect("回到第一個輸入框 Esc", "我")
finish("全部通過")
