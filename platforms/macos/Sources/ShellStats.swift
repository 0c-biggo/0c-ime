import Foundation

/// 輸入法外殼的診斷計數（#266）：喚醒後打不出中文時，分辨按鍵有沒有進到輸入法。
/// 只記次數、時間與浮動組字（#84）用在哪些 App（bundle ID），不記按鍵、文字或欄位內容。
/// 安全輸入卡住（#349）、終端機裡因安全輸入只能打英文的提示只記次數與時間，不記是哪個程式。
/// 主執行緒停頓（#391）：系統叫輸入法做的事（按鍵、選單、切換欄位）或輸入法自己的計時工作在主執行緒上做了 0.3 秒以上的次數、
/// 最長多久與發生在哪一類工作（來源是固定的幾個名稱，見 noteStall）。主執行緒卡住時系統把按鍵原樣交給 App、組字從 App 消失。
/// 寫進 ~/Library/Application Support/0c/input-method-stats.json，由 0c-update status -json -diagnostics
/// 附在「匯出狀態」的 shell.input_method_stats。合併寫入：有變化後最多每 writeDelay 秒寫一次。
final class ShellStats {
    static let shared = ShellStats(path: Product.dataURL("input-method-stats.json"))
    static let fileName = "input-method-stats.json"
    static let maxApps = 20

    struct Counts: Equatable {
        var activations = 0
        var deactivations = 0
        var keys = 0
        var activationsSinceWake = 0
        var keysSinceWake = 0
        var lastActivate: Date?
        var lastKey: Date?
        var lastWake: Date?
        var lastSleep: Date?
        var floatingRescues = 0
        var floatingFields = 0
        var floatingApps: [String: Int] = [:]
        var secureStuck = 0
        var secureWarnings = 0
        var lastSecureStuck: Date?
        var lastSecureReleased: Date?
        var secureNotices = 0
        var lastSecureNotice: Date?
        var stalls = 0
        var stallSources: [String: Int] = [:]
        var longestStallMs = 0
        var lastStall: Date?
        var lastStallSource: String?
    }

    /// 主執行緒上一段工作超過這麼久才記（#391）。IMKit 等不到輸入法回覆時就把按鍵交給 App；打字感覺得到的停頓也在這個量級。
    static let stallThreshold: TimeInterval = 0.3

    private(set) var counts = Counts()
    private let path: URL
    private let started: Date
    private let now: () -> Date
    private let writeDelay: TimeInterval
    private let uptime: () -> TimeInterval
    private var pending: Timer?
    // 原子寫檔會等 fsync。依序寫入，避免阻塞 IMKit 主執行緒或讓舊計數蓋過新計數。
    let writer = DispatchQueue(label: Product.id + ".shell-stats", qos: .utility)

    init(path: URL, now: @escaping () -> Date = Date.init, writeDelay: TimeInterval = 5,
         uptime: @escaping () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }) {
        self.path = path
        self.now = now
        self.started = now()
        self.writeDelay = writeDelay
        self.uptime = uptime
    }

    func noteActivate() {
        counts.activations += 1
        counts.activationsSinceWake += 1
        counts.lastActivate = now()
        changed()
    }

    func noteDeactivate() {
        counts.deactivations += 1
        changed()
    }

    /// handle(_:client:) 收到的 keyDown，排除安全輸入放行的按鍵與修飾鍵的 flagsChanged。
    func noteKey() {
        counts.keys += 1
        counts.keysSinceWake += 1
        counts.lastKey = now()
        changed()
    }

    func noteWake() {
        counts.lastWake = now()
        counts.activationsSinceWake = 0
        counts.keysSinceWake = 0
        changed(soon: true)
    }

    func noteSleep() {
        counts.lastSleep = now()
        changed(soon: true)
    }

    /// 浮動組字：rescue 是一段組字被 App 結束、改畫在面板；field 是欄位改成一開始就用浮動。
    func noteFloating(bundle: String?, field: Bool) {
        if field { counts.floatingFields += 1 } else { counts.floatingRescues += 1 }
        let id = bundle.flatMap { $0.isEmpty ? nil : String($0.prefix(128)) } ?? "unknown"
        if counts.floatingApps[id] != nil || counts.floatingApps.count < Self.maxApps {
            counts.floatingApps[id, default: 0] += 1
        }
        changed(soon: true)
    }

    /// 安全輸入被背景程式卡住（#349，SecureInputWatch）：確定卡住的次數與時間、跳出提醒的次數，以及放掉的時間。
    func noteSecureInputStuck(warned: Bool) {
        counts.secureStuck += 1
        if warned { counts.secureWarnings += 1 }
        counts.lastSecureStuck = now()
        changed(soon: true)
    }

    func noteSecureInputReleased() {
        counts.lastSecureReleased = now()
        changed(soon: true)
    }

    /// 在游標旁提示終端機裡因安全輸入只能打英文（InputController.explainSecureInput）。一次提示記一次，不記按了幾個鍵。
    func noteSecureInputNotice() {
        counts.secureNotices += 1
        counts.lastSecureNotice = now()
        changed()
    }

    /// 主執行緒上一段工作的開始時間（開機後的秒數，不含睡眠），結束時交給 noteStall(_:since:)：
    /// `let started = ShellStats.shared.mark(); defer { ShellStats.shared.noteStall("key", since: started) }`。
    func mark() -> TimeInterval { uptime() }

    /// 主執行緒停頓（#391）：source 是固定的名稱（key、menu、menu_action、activate、deactivate、commit、replay、
    /// secure_input），不含按鍵或 App。未滿 stallThreshold 的不記；只在主執行緒呼叫。
    func noteStall(_ source: String, since start: TimeInterval) {
        let seconds = uptime() - start
        guard seconds >= Self.stallThreshold else { return }
        counts.stalls += 1
        let id = String(source.prefix(32))
        if counts.stallSources[id] != nil || counts.stallSources.count < Self.maxApps {
            counts.stallSources[id, default: 0] += 1
        }
        counts.longestStallMs = max(counts.longestStallMs, Int((seconds * 1000).rounded()))
        counts.lastStall = now()
        counts.lastStallSource = id
        changed() // 合併寫入：App 忙著時可能連續好幾個鍵都慢，不在每一次停頓後再寫檔
    }

    private func changed(soon: Bool = false) {
        if soon {
            pending?.invalidate()
            pending = nil
            write()
            return
        }
        guard pending == nil else { return }
        pending = Timer.scheduledTimer(withTimeInterval: writeDelay, repeats: false) { [weak self] _ in
            self?.pending = nil
            self?.write()
        }
    }

    func json() -> [String: Any] {
        let format = ISO8601DateFormatter()
        var out: [String: Any] = [
            "schema": 1,
            "pid": Int(ProcessInfo.processInfo.processIdentifier),
            "started_at": format.string(from: started),
            "written_at": format.string(from: now()),
            "activations": counts.activations,
            "deactivations": counts.deactivations,
            "keys": counts.keys,
            "activations_since_wake": counts.activationsSinceWake,
            "keys_since_wake": counts.keysSinceWake,
            "floating": ["rescues": counts.floatingRescues, "fields": counts.floatingFields, "apps": counts.floatingApps],
        ]
        var secure: [String: Any] = ["stuck": counts.secureStuck, "warnings": counts.secureWarnings,
                                     "notices": counts.secureNotices]
        if let date = counts.lastSecureNotice { secure["last_notice_at"] = format.string(from: date) }
        if let date = counts.lastSecureStuck { secure["last_stuck_at"] = format.string(from: date) }
        if let date = counts.lastSecureReleased { secure["last_released_at"] = format.string(from: date) }
        out["secure_input"] = secure
        var stalls: [String: Any] = ["count": counts.stalls, "longest_ms": counts.longestStallMs, "sources": counts.stallSources]
        if let date = counts.lastStall { stalls["last_at"] = format.string(from: date) }
        if let source = counts.lastStallSource { stalls["last_source"] = source }
        out["main_thread_stalls"] = stalls
        if let version = Bundle.main.object(forInfoDictionaryKey: "ZCBuildVersion") as? String { out["version"] = version }
        for (key, date) in [("last_activate_at", counts.lastActivate), ("last_key_at", counts.lastKey),
                            ("last_wake_at", counts.lastWake), ("last_sleep_at", counts.lastSleep)] {
            if let date { out[key] = format.string(from: date) }
        }
        return out
    }

    func write() {
        // 計數和時鐘只在主執行緒讀取，背景工作只收到當下的資料和路徑。
        guard let data = try? JSONSerialization.data(withJSONObject: json(), options: [.sortedKeys]) else { return }
        writer.async { [path] in
            try? FileManager.default.createDirectory(at: path.deletingLastPathComponent(), withIntermediateDirectories: true,
                                                     attributes: [.posixPermissions: 0o700])
            try? data.write(to: path, options: .atomic)
        }
    }
}
