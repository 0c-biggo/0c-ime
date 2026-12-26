import Foundation

/// 一種輸入法是一個輸入模式，共用外殼與引擎。
enum InputKind: String {
    case zhuyin, cangjie, quick, array, dayi, lingmi, table

    /// 這個 App 有的幾種：靈犀注音只有注音，靈犀字根是其餘的。
    static let offered = Product.methods.compactMap(InputKind.init(rawValue:))

    /// 最近一次系統通知的模式。新的輸入控制器在收到自己的通知前先照它。
    static var current = offered[0]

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

    /// 系統用 setValue(_:forTag:client:) 通知的模式 ID；不認得的（升級前的父項）是第一種。
    init(mode: String) { self = Self.offered.first { $0.mode == mode } ?? Self.offered[0] }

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

    /// 碼表由使用者匯入（docs/zigen-tables.md）：沒有碼表時引擎開不了，而這兩種裝好就在系統的清單裡，藏不住。行列、大易的碼表在資料包裡。
    var needsTable: Bool { self == .lingmi || self == .table }

    /// 引擎開不了時的提示與選單第一行。沒有碼表的那一句同 internal/product 的 InputMethod.NoTable。
    var unavailable: String {
        name + (needsTable ? "沒有可用的碼表，請到「\(Product.settings)」匯入" : "無法使用")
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
