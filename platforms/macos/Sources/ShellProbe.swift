import Foundation

// 輸入法程式有沒有回應（#393）。
//
// App 送按鍵給輸入法程式走的是 IMK 的連線（Info.plist 的 InputMethodConnectionName，IMKServer 以 NSConnection 登記
// 這個名稱，在主執行緒的 run loop 上服務）。主執行緒卡住時（0.2.16 在系統背景項目服務卡住時卡在 SMAppService，#391），
// 系統把按鍵直接以英文字母交給 App，組字留在引擎裡收不掉；處理 SIGTERM 的也是主佇列，請它結束也不會結束。
// 0c-update 用這個一次性工具判斷「舊的輸入法程式已經不能用了」，才把它結束、讓安裝與交接繼續；
// 判斷的就是 App 會用到的那一條連線：取得根物件要主執行緒回覆，時限內沒回就是沒有回應。
//
// 用法：0c --probe-input-method，印出一行 responsive／unresponsive／none，結束碼 0／1／2。
// 要在使用者的圖形工作階段裡執行（排程、終端機、設定程式都是）；ssh 之類找不到這個名稱，印 none，呼叫端當成無法判斷。
// 這個參數字串也是 0c-update 判斷 App 內附的 0c 認不認得它的依據（更早的 0c 不認得的參數會當成輸入法程式啟動）。
enum ShellProbe {
    static let flag = "--probe-input-method"
    static let timeout: TimeInterval = 3

    /// 對 name 這個 IMK 連線問一次根物件，印出結果並結束行程。NSConnection 在 Swift 裡不能直接用，以 Objective-C
    /// 執行期呼叫；逾時時它丟出 NSPortTimeoutException（Swift 接不住），由未攔截例外的處理函式印出結果後結束，不留當機報告。
    static func run(name: String, timeout: TimeInterval = timeout) -> Never {
        NSSetUncaughtExceptionHandler { _ in
            print("unresponsive")
            fflush(stdout)
            exit(1)
        }
        guard let type = NSClassFromString("NSConnection") as AnyObject?,
              let connection = type.perform(NSSelectorFromString("connectionWithRegisteredName:host:"), with: name, with: nil)?
                  .takeUnretainedValue() as? NSObject else {
            print("none")
            exit(2)
        }
        connection.setValue(timeout, forKey: "requestTimeout")
        connection.setValue(timeout, forKey: "replyTimeout")
        _ = connection.perform(NSSelectorFromString("rootProxy"))
        print("responsive")
        exit(0)
    }
}
