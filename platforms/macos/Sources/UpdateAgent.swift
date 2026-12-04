import Foundation
import ServiceManagement
import UserNotifications

// 自動更新排程以 SMAppService 註冊 App 內附的 launchd agent（Contents/Library/LaunchAgents），
// 系統設定的「登入項目與延伸功能 → 允許在背景執行」才會顯示「靈犀注音」與 App 圖示，而不是簽章的公司名稱；
// 使用者在那裡關閉時，狀態為 requiresApproval，0c-update 與輸入法可以據此提醒（#25）。
// 0c-update 以 `0c --update-agent register|unregister|status` 呼叫：SMAppService 以呼叫者的 main bundle
// 找 plist，必須由 App 本身的執行檔呼叫。
enum UpdateAgent {
    static let plistName = "com.biggo.0c.update.plist"

    static var service: SMAppService { SMAppService.agent(plistName: plistName) }

    static func label(_ status: SMAppService.Status) -> String {
        switch status {
        case .enabled: return "enabled"
        case .requiresApproval: return "requires-approval"  // 使用者在系統設定關閉了背景執行
        case .notRegistered: return "not-registered"
        case .notFound: return "not-found"
        @unknown default: return "unknown"
        }
    }

    /// 結束碼：0 已啟用、3 使用者已關閉、4 未註冊、5 找不到 plist、1 其他錯誤。狀態字串印在標準輸出第一行。
    static func run(_ action: String) -> Int32 {
        let agent = service
        switch action {
        case "register":
            do {
                try agent.register()
            } catch {
                // 使用者關閉背景執行時 register 會失敗，狀態仍可讀到；把狀態交給呼叫端判斷。
                FileHandle.standardError.write(Data("\(error.localizedDescription)\n".utf8))
            }
        case "unregister":
            do {
                try agent.unregister()
            } catch {
                FileHandle.standardError.write(Data("\(error.localizedDescription)\n".utf8))
            }
        case "status":
            break
        case "open-settings":
            SMAppService.openSystemSettingsLoginItems()
        default:
            FileHandle.standardError.write(Data("用法：0c --update-agent register|unregister|status|open-settings\n".utf8))
            return 1
        }
        let status = agent.status
        print(label(status))
        switch status {
        case .enabled: return 0
        case .requiresApproval: return 3
        case .notRegistered: return 4
        case .notFound: return 5
        @unknown default: return 1
        }
    }
}

// 背景執行被關閉時的提醒（docs/automatic-updates.md「macOS：背景執行被關閉」）。排程被關掉後無法執行，
// 只有輸入法 App（使用者打字時一定在執行、在圖形工作階段中）看得到，所以由它偵測並提醒：
// 第一次發現時一則通知，仍關閉時 30 天後再一則，之後每 90 天最多一則；手動模式、暫停中或使用者以
// 0c-update schedule remove 關閉排程時不發。輸入法選單另有固定入口。通知經 NotificationPermission.deliver 發送（#350）。

final class UpdateAgentMonitor: NSObject, UNUserNotificationCenterDelegate {
    static let shared = UpdateAgentMonitor()
    static let category = "update-agent-disabled"
    private var timer: Timer?

    /// 跟系統打交道的部分（測試換成假的，Tests/UpdateAgent）：SMAppService 的查詢與補註冊、這個行程是不是 Input Methods 裡
    /// 目前的 App、0c-update 的狀態目錄與發通知。status、register 一律在背景執行緒呼叫，其他在主執行緒。
    struct Host {
        var status: () -> SMAppService.Status = { UpdateAgent.service.status }
        var register: () -> Void = { try? UpdateAgent.service.register() }
        /// 被更新移入備份後仍在執行時不碰 SMAppService：macOS 15 會把背景項目的登記改成呼叫者現在所在的位置（備份），
        /// 排程就一直執行備份裡的舊 0c-update（#205）。這時選單不顯示排程狀態，交接後由新版的行程接手。
        var servedHere: () -> Bool = { HandoverMonitor.shared.atLaunchPath }
        var updateDir = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/0c/update")
        var notify: () -> Void = { UpdateAgentMonitor.postDisabledNotice() }
    }

    private let host: Host

    init(host: Host = Host()) {
        self.host = host
        super.init()
    }

    func start() {
        UNUserNotificationCenter.current().delegate = self
        UNUserNotificationCenter.current().setNotificationCategories(UpdateNotification.categories())
        refreshStatus()
        DispatchQueue.main.asyncAfter(deadline: .now() + 30) { [weak self] in self?.check() }
        timer = Timer.scheduledTimer(withTimeInterval: 24 * 3600, repeats: true) { [weak self] _ in self?.check() }
    }

    /// 最近一次查到的排程狀態（選單入口據此顯示）；還沒查到時為 nil。
    /// 系統每次組字更新後都會要一次選單（一個按鍵一次），SMAppService 的查詢是對系統服務的同步呼叫，
    /// 在主執行緒上每鍵要 30–90ms，服務忙時更久；所以選單只讀快取，查詢放到背景（#148）。
    private(set) var status: SMAppService.Status?
    private var statusQuerying = false
    private var lastStatusRefresh = -TimeInterval.infinity

    func refreshStatus(minimumInterval: TimeInterval = 0, now: TimeInterval = ProcessInfo.processInfo.systemUptime) {
        guard host.servedHere() else { status = nil; return }
        guard !statusQuerying, now - lastStatusRefresh >= minimumInterval else { return }
        statusQuerying = true
        lastStatusRefresh = now
        let host = self.host
        DispatchQueue.global(qos: .utility).async {
            let current = host.status()
            DispatchQueue.main.async {
                self.status = current
                self.statusQuerying = false
            }
        }
    }

    struct Preferences: Decodable {
        var mode: String?
        var paused_until: String?
        var schedule_removed: Bool?
    }

    struct Notice: Codable {
        var count = 0
        var last: Date?
    }

    /// 上一次 check 的背景查詢還沒回來：系統服務卡住時不再開新的，也不讓背景執行緒越積越多。只在主執行緒讀寫。
    private(set) var checking = false

    /// 啟動後 30 秒、之後每 24 小時一次。SMAppService 的 status 與 register() 是對系統背景項目服務的同步呼叫，
    /// 服務卡住時會一直等（.15 曾卡約兩天）；在主執行緒上等，組字就整段從 App 消失、下一個鍵以英文進文件（#391）。
    /// 所以查詢、補註冊與讀寫狀態檔都在背景，結果回主執行緒照原本的規則處理，同 refreshStatus（#148）。
    func check() {
        guard host.servedHere(), !checking else { return } // 見 Host.servedHere：備份裡的 App 補註冊會讓排程指著備份
        checking = true
        let host = self.host
        DispatchQueue.global(qos: .utility).async {
            let prefs = Self.loadPreferences(host.updateDir)
            let notice = Self.loadNotice(host.updateDir)
            let current = host.status()
            DispatchQueue.main.async { self.checked(current, prefs: prefs, notice: notice, now: Date()) }
        }
    }

    private func checked(_ current: SMAppService.Status, prefs: Preferences, notice: Notice, now: Date) {
        // 查詢卡住的期間可能已被更新移入備份：回來時再看一次，備份裡的行程不補註冊也不發通知。
        guard host.servedHere() else { finishCheck(); return }
        let host = self.host
        switch current {
        case .notRegistered:
            // 排程遺失（例如註冊時不在圖形工作階段）：直接補註冊，不打擾使用者。使用者自己移除的不重建。
            if prefs.schedule_removed != true {
                DispatchQueue.global(qos: .utility).async {
                    host.register()
                    DispatchQueue.main.async { self.finishCheck() }
                }
                return
            }
        case .enabled:
            Self.saveNoticeInBackground(Notice(), in: host.updateDir) // 重新打開後清除提醒紀錄，下次關閉時從第一則開始
        case .requiresApproval:
            // 手動更新也靠排程檢查新版、通知你下載（#340），關掉背景執行一樣要提醒。
            guard prefs.schedule_removed != true, !Self.paused(prefs, now: now), Self.due(notice, now: now) else { break }
            host.notify()
            var next = notice
            next.count += 1
            next.last = now
            Self.saveNoticeInBackground(next, in: host.updateDir)
        default:
            break
        }
        finishCheck()
    }

    private func finishCheck() {
        checking = false
        refreshStatus() // 補註冊後選單跟著顯示新狀態
    }

    /// 第一則立即；第二則距上一則 30 天；之後每 90 天。
    static func due(_ notice: Notice, now: Date) -> Bool {
        guard let last = notice.last else { return true }
        let days: Double = notice.count <= 1 ? 30 : 90
        return now.timeIntervalSince(last) >= days * 86400
    }

    private static func paused(_ prefs: Preferences, now: Date) -> Bool {
        guard let text = prefs.paused_until else { return false }
        let iso = ISO8601DateFormatter()
        iso.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let date = iso.date(from: text) ?? ISO8601DateFormatter().date(from: text)
        return date.map { $0 > now } ?? false
    }

    private static func loadPreferences(_ updateDir: URL) -> Preferences {
        guard let data = try? Data(contentsOf: updateDir.appendingPathComponent("state.json")),
              let prefs = try? JSONDecoder().decode(Preferences.self, from: data) else { return Preferences() }
        return prefs
    }

    static let noticeFile = "agent-notice.json"

    static func loadNotice(_ updateDir: URL) -> Notice {
        guard let data = try? Data(contentsOf: updateDir.appendingPathComponent(noticeFile)) else { return Notice() }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return (try? decoder.decode(Notice.self, from: data)) ?? Notice()
    }

    private static func saveNoticeInBackground(_ notice: Notice, in updateDir: URL) {
        DispatchQueue.global(qos: .utility).async { saveNotice(notice, in: updateDir) }
    }

    private static func saveNotice(_ notice: Notice, in updateDir: URL) {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        guard let data = try? encoder.encode(notice) else { return }
        try? FileManager.default.createDirectory(at: updateDir, withIntermediateDirectories: true)
        try? data.write(to: updateDir.appendingPathComponent(noticeFile), options: .atomic)
    }

    static func postDisabledNotice() {
        let content = UNMutableNotificationContent()
        content.title = "靈犀注音的自動更新已關閉"
        content.body = "在系統設定關閉背景執行後，不會再收到更新與修正。點一下開啟「登入項目」，打開「靈犀注音」即可恢復。"
        content.categoryIdentifier = Self.category
        NotificationPermission.deliver(UNNotificationRequest(identifier: Self.category, content: content, trigger: nil))
    }

    static func openSettings() { SMAppService.openSystemSettingsLoginItems() }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        UpdateNotification.handle(category: response.notification.request.content.categoryIdentifier,
                                  action: response.actionIdentifier,
                                  userInfo: response.notification.request.content.userInfo)
        if response.notification.request.content.categoryIdentifier == Self.category,
           response.actionIdentifier == "open" || response.actionIdentifier == UNNotificationDefaultActionIdentifier {
            Self.openSettings()
        }
        completionHandler()
    }

    // 輸入法是背景 App，系統通常不在前景呈現；仍允許以橫幅顯示（還沒允許、只有暫時授權時系統會安靜送進通知中心）。
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .list])
    }
}
