import Foundation

/// 一種輸入法是一個輸入模式，共用外殼與引擎。
enum InputKind: String {
    case zhuyin, cangjie, quick

    /// 這個 App 有的幾種：靈犀注音只有注音，靈犀字根是倉頡與速成。
    static let offered = Product.methods.compactMap(InputKind.init(rawValue:))

    /// 最近一次系統通知的模式。新的輸入控制器在收到自己的通知前先照它。
    static var current = offered[0]

    /// Info.plist 宣告的模式 ID，發布後不能改。
    var mode: String {
        switch self {
        case .zhuyin: return Product.bundle + ".Bopomofo"
        case .cangjie: return Product.bundle + ".Cangjie"
        case .quick: return Product.bundle + ".Quick"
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
        }
    }

    /// 切回中文時在游標旁顯示的字。
    var indicator: String {
        switch self {
        case .zhuyin: return "中"
        case .cangjie: return "倉"
        case .quick: return "速"
        }
    }
}
