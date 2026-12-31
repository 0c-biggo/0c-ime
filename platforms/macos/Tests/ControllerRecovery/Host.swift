import AppKit

// Headless host substitutes only: the production controller and IPC code run unchanged.
protocol IMKTextInput: AnyObject {
    func bundleIdentifier() -> String!
    func overrideKeyboard(withKeyboardNamed: String!)
    func insertText(_ text: Any!, replacementRange: NSRange)
    func selectedRange() -> NSRange
    func markedRange() -> NSRange
    func attributedSubstring(from: NSRange) -> NSAttributedString!
    func attributes(forCharacterIndex: Int, lineHeightRectangle: UnsafeMutablePointer<NSRect>!) -> [AnyHashable: Any]!
    func firstRect(forCharacterRange: NSRange, actualRange: NSRangePointer!) -> NSRect
    func windowLevel() -> Int32
    func setMarkedText(_ text: Any!, selectionRange: NSRange, replacementRange: NSRange)
}
class IMKInputController: NSObject {
    private let textClient: IMKTextInput
    init(client: IMKTextInput) { textClient = client; super.init() }
    func client() -> IMKTextInput! { textClient }
    func recognizedEvents(_ sender: Any!) -> Int { 0 }
    func handle(_ event: NSEvent!, client sender: Any!) -> Bool { false }
    func menu() -> NSMenu! { nil }
    func activateServer(_ sender: Any!) {}
    func setValue(_ value: Any!, forTag tag: Int, client sender: Any!) {}
    func deactivateServer(_ sender: Any!) {}
    func commitComposition(_ sender: Any!) {}
    func hidePalettes() {}
    func inputControllerWillClose() {}
}
/// 蓋過 Carbon 的同名函式：控制器測試不看這台電腦當下的安全輸入狀態，由測試自己開關。
func IsSecureEventInputEnabled() -> Bool { ControllerTestHost.secureInput }
// #477：測試不連系統 HID，也不改這台電腦的 Caps Lock。
enum SystemCapsLock {
    static var isOn = false
    static var deny = false
    static var attempts = 0
    static func turnOff() -> Bool {
        attempts += 1
        guard !deny else { return false }
        isOn = false
        return true
    }
}
final class CandidatePanel {
    static var hints: [String] = []
    /// 游標旁還沒收掉的提示。
    static var hintShown: String?
    private var hinting = false
    var choose: ((Int) -> Void)?
    var level = NSWindow.Level.popUpMenu
    /// 目前畫著的快照；收起時是 nil。
    static var shown: Snapshot?
    /// 最近一次畫出的面板：測試用它的 choose 當作滑鼠點選。
    static weak var current: CandidatePanel?
    func orderOut(_ sender: Any?) {
        Self.shown = nil
        if hinting { hinting = false; Self.hintShown = nil }
    }
    static var compositions: [String] = []
    /// 每次畫出的候選頁與反白（#283）：看方向鍵有沒有真的進到候選窗。
    static var candidates: [(page: Int, highlight: Int)] = []
    func show(_ snapshot: Snapshot, at: NSRect, composition: Bool = false) {
        Self.shown = snapshot
        Self.current = self
        if composition { Self.compositions.append(snapshot.text) }
        if let list = snapshot.candidates { Self.candidates.append((list.page, list.highlight)) }
    }
    func showHint(_ text: String, at: NSRect, for duration: TimeInterval = 1) {
        Self.hints.append(text)
        Self.hintShown = text
        hinting = true
    }
}
final class RetireMonitor { static let shared = RetireMonitor(); func noteKey() {} }
final class ShellStats {
    static let shared = ShellStats()
    var floating: [(String?, Bool)] = []
    var secureNotices = 0
    var keys = 0
    func noteKey() { keys += 1 }
    func noteActivate() {}
    func noteDeactivate() {}
    func noteFloating(bundle: String?, field: Bool) { floating.append((bundle, field)) }
    func noteSecureInputNotice() { secureNotices += 1 }
    func mark() -> TimeInterval { 0 }
    func noteStall(_ source: String, since: TimeInterval) {}
}
final class ModelStatusMonitor {
    static let shared = ModelStatusMonitor()
    var labels: [String] { [] }
    func refresh() {}
    func refreshForMenu() {}
}
final class UpdateMenuMonitor {
    struct Status { var outputSimplified: Bool? }
    static let shared = UpdateMenuMonitor()
    static let menuRefreshInterval: TimeInterval = 2
    var status: Status?
    func refreshForMenu() {}
    func append(to: NSMenu, target: AnyObject, action: Selector) {}
    func setSimplified(_ on: Bool) {}
    func perform(_ item: Int) {}
    static func selectedItem(from: Any?) -> Int? { nil }
}
final class UpdateAgentMonitor {
    enum Status { case requiresApproval, enabled, missing }
    static let shared = UpdateAgentMonitor()
    var status: Status?
    func refreshStatus(minimumInterval: TimeInterval) {}
    static func openSettings() {}
}
enum ControllerTestHost {
    static var socketPath = CommandLine.arguments[1]
    static var secureInput = false
    static func session(inputAllowed: @escaping () -> Bool) -> EngineSession {
        EngineSession(connection: EngineConnection(path: socketPath), inputAllowed: inputAllowed)
    }
}
final class TextClient: IMKTextInput {
    var marked = ""
    var inserted: [String] = []
    var onNextMarked: (() -> Void)?
    var markedLength: Int { marked.utf16.count }
    var insertedLength: Int { inserted.reduce(0) { $0 + $1.utf16.count } }
    func bundleIdentifier() -> String! { bundle }
    /// 外殼要求固定的鍵盤排列。
    var layouts: [String] = []
    var bundle: String? = "test.controller"
    func overrideKeyboard(withKeyboardNamed: String!) { layouts.append(withKeyboardNamed) }
    func insertText(_ text: Any!, replacementRange: NSRange) {
        inserted.append((text as? String) ?? (text as? NSAttributedString)?.string ?? "")
        marked = ""
    }
    func selectedRange() -> NSRange { NSRange(location: 0, length: 0) }
    func markedRange() -> NSRange { NSRange(location: markedLength == 0 ? NSNotFound : 0, length: markedLength) }
    func attributedSubstring(from: NSRange) -> NSAttributedString! { nil }
    func attributes(forCharacterIndex: Int, lineHeightRectangle: UnsafeMutablePointer<NSRect>!) -> [AnyHashable: Any]! { [:] }
    func firstRect(forCharacterRange: NSRange, actualRange: NSRangePointer!) -> NSRect { .zero }
    func windowLevel() -> Int32 { 0 }
    func setMarkedText(_ text: Any!, selectionRange: NSRange, replacementRange: NSRange) {
        marked = (text as? NSAttributedString)?.string ?? ""
        let callback = onNextMarked
        onNextMarked = nil
        callback?()
    }
}
