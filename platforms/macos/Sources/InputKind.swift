import Carbon
import Foundation

/// 一種輸入法是一個輸入模式，共用外殼與引擎。
enum InputKind: String {
    case zhuyin, cangjie, quick, array, dayi, lingmi, table

    /// 這個 App 有的幾種：靈犀注音只有注音，靈犀字根是其餘的。
    static let offered = Product.methods.compactMap(InputKind.init(rawValue:))

    /// 目前的模式；啟用、第一個按鍵、建立 session 都讀這裡。這個行程重新啟動後（更新、當掉），使用者留在同一個輸入框時系統
    /// 不再通知選的是哪一種（macOS 26.6.2、27.2.1 實測），所以收到第一次通知之前每次都問系統。在主執行緒讀。
    static var current: InputKind {
        known = resolve(known, notified: notified, selected: selectedID)
        return known
    }
    private static var known = offered[0]
    /// 系統在這個行程通知過模式。沒有之前 `known` 只是預設或問到的。
    private static var notified = false

    /// 系統通知的模式。
    static func note(_ kind: InputKind) {
        known = kind
        notified = true
    }

    /// 系統目前選的輸入來源 ID；模式的就是 `mode`（zigen/Info.plist）。測試替換用。
    static var selectedID: () -> String? = {
        guard let source = TISCopyCurrentKeyboardInputSource()?.takeRetainedValue(),
              let id = TISGetInputSourceProperty(source, kTISPropertyInputSourceID) else { return nil }
        return Unmanaged<CFString>.fromOpaque(id).takeUnretainedValue() as String
    }

    /// 通知過就照通知，不再問；只有一種模式時不必問。問不到或不是這個 App 的模式（例如切換途中還是別的輸入法）時不改。
    static func resolve(_ current: InputKind, notified: Bool, selected: () -> String?) -> InputKind {
        guard !notified, offered.count > 1, let id = selected() else { return current }
        return InputKind(mode: id) ?? current
    }

    /// Info.plist 宣告的模式 ID，發布後不能改。
    var mode: String {
        switch self {
        case .zhuyin: return Product.bundle + ".Bopomofo"
        case .cangjie: return Product.bundle + ".Cangjie"
        case .quick: return Product.bundle + ".Quick"
        case .array: return Product.bundle + ".Array"
        case .dayi: return Product.bundle + ".Dayi"
        case .lingmi: return Product.bundle + ".Lingmi"
        case .table: return Product.bundle + ".Table"
        }
    }

    /// 系統用 setValue(_:forTag:client:) 通知的模式 ID；不是這個 App 的模式（例如父項）時是 nil，呼叫端不改目前的模式。
    init?(mode: String) {
        guard let kind = Self.offered.first(where: { $0.mode == mode }) else { return nil }
        self = kind
    }

    /// 開啟 session 時送的種類；注音不送，與舊引擎相容。
    var wire: String? { self == .zhuyin ? nil : rawValue }

    var name: String {
        switch self {
        case .zhuyin: return "靈犀注音"
        case .cangjie: return "靈犀倉頡"
        case .quick: return "靈犀速成"
        case .array: return "靈犀行列"
        case .dayi: return "靈犀大易"
        case .lingmi: return "靈米"
        case .table: return "靈犀自訂碼表"
        }
    }

    /// 碼表需要下載或匯入，未準備好時引擎開不了這個模式。
    var needsTable: Bool { self == .dayi || self == .lingmi || self == .table }

    /// 引擎開不了時的提示與選單第一行。沒有碼表的那一句同 internal/product 的 InputMethod.NoTable。
    var unavailable: String {
        if self == .dayi { return name + "沒有可用的碼表，請到「\(Product.settings)」下載" }
        return name + (needsTable ? "沒有可用的碼表，請到「\(Product.settings)」匯入" : "無法使用")
    }

    /// 切回中文時在游標旁顯示的字。
    var indicator: String {
        switch self {
        case .zhuyin: return "中"
        case .cangjie: return "倉"
        case .quick: return "速"
        case .array: return "列"
        case .dayi: return "易"
        case .lingmi: return "米"
        case .table: return "自"
        }
    }
}
