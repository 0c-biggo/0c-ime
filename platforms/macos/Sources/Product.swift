import Foundation

/// 這個 App 是哪一套輸入法：靈犀注音，或以 -D ZIGEN 建置的靈犀字根（make PRODUCT=zigen，docs/zigen-product.md）。
/// 會互相認錯的名稱、識別碼與路徑都從這裡取，不在別處寫死。與 internal/product 是同一張表，由那裡的 macos_test.go 核對。
enum Product {
#if ZIGEN
    static let id = "0c-zigen"
    static let name = "靈犀字根"
    static let settings = "靈犀字根設定"
    static let bundle = "com.biggo.inputmethod.zigen"
    static let legacyBundle = ""
    static let data = "Library/Application Support/0c-zigen"
    static let caches = "Library/Caches/0c-zigen"
    static let agent = "com.biggo.zigen.update"
    static let methods = ["cangjie", "quick", "array", "dayi", "lingmi", "table"]
#else
    static let id = "0c" // 程式名的前綴：0c、0c-server、0c-update
    static let name = "靈犀注音"
    static let settings = "靈犀注音設定"
    static let bundle = "com.biggo.inputmethod.0c"
    static let legacyBundle = "org.zuin.inputmethod.Zuin" // 0.1.0-dev.21 以前的 Zuin.app
    static let data = "Library/Application Support/0c" // 家目錄底下：個人詞庫、設定、收據、備份
    static let caches = "Library/Caches/0c" // 引擎連線
    static let agent = "com.biggo.0c.update" // 自動更新的背景排程
    static let methods = ["zhuyin"] // 提供的輸入法（InputKind），依選單順序
#endif

    static func dataURL(_ path: String) -> URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(data).appendingPathComponent(path)
    }

    static var engineSocket: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(caches).appendingPathComponent("engine.sock")
    }

    /// 系統記錄，每行以產品代號開頭。
    static func log(_ format: String, _ arguments: CVarArg...) {
        withVaList(arguments) { NSLogv(id + ": " + format, $0) }
    }
}
