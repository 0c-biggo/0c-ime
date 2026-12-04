import Foundation
import ServiceManagement

// 背景排程的每日檢查（#391）：SMAppService 的查詢與補註冊換成假的，不碰系統的背景項目服務、不發通知、不讀使用者資料。
// 查詢卡住時主執行緒照常轉、不重入；結果回來後照原本的規則補註冊、發提醒與記錄。
var checks = 0
func check(_ condition: Bool, _ message: String) {
    precondition(condition, message)
    checks += 1
}

/// 讓主執行緒處理排進來的工作，直到條件成立或逾時。
@discardableResult
func spin(_ seconds: TimeInterval = 3, until done: () -> Bool) -> Bool {
    let deadline = Date(timeIntervalSinceNow: seconds)
    while !done() && Date() < deadline { RunLoop.current.run(until: Date(timeIntervalSinceNow: 0.01)) }
    return done()
}

/// 背景執行緒與主執行緒都會碰的計數；用鎖保護。
final class Probe {
    private let lock = NSLock()
    private var _statusCalls = 0
    private var _registerCalls = 0
    private var _offMain = true
    var statusCalls: Int { lock.lock(); defer { lock.unlock() }; return _statusCalls }
    var registerCalls: Int { lock.lock(); defer { lock.unlock() }; return _registerCalls }
    var offMain: Bool { lock.lock(); defer { lock.unlock() }; return _offMain }
    func noteStatus() { lock.lock(); _statusCalls += 1; _offMain = _offMain && !Thread.isMainThread; lock.unlock() }
    func noteRegister() { lock.lock(); _registerCalls += 1; _offMain = _offMain && !Thread.isMainThread; lock.unlock() }
}

final class Fixture {
    let directory = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("0c-agent-\(UUID().uuidString)")
    let probe = Probe()
    var current: SMAppService.Status
    var servedHere = true
    var notices = 0
    /// 有值時，第一次查詢等它放行（模擬卡住的背景項目服務）。
    var gate: DispatchSemaphore?
    lazy var monitor: UpdateAgentMonitor = {
        var host = UpdateAgentMonitor.Host()
        let gate = self.gate
        let probe = self.probe
        host.status = { [unowned self] in
            probe.noteStatus()
            if probe.statusCalls == 1, let gate { gate.wait() }
            return self.current
        }
        host.register = { probe.noteRegister() }
        host.servedHere = { [unowned self] in self.servedHere }
        host.updateDir = directory
        host.notify = { [unowned self] in self.notices += 1 }
        return UpdateAgentMonitor(host: host)
    }()

    init(_ status: SMAppService.Status, state: String? = nil, gate: DispatchSemaphore? = nil) {
        current = status
        self.gate = gate
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        if let state { try? Data(state.utf8).write(to: directory.appendingPathComponent("state.json")) }
    }
    deinit { try? FileManager.default.removeItem(at: directory) }

    var notice: UpdateAgentMonitor.Notice { UpdateAgentMonitor.loadNotice(directory) }
    var noticeSaved: Bool { FileManager.default.fileExists(atPath: directory.appendingPathComponent(UpdateAgentMonitor.noticeFile).path) }

    /// 跑一次檢查，等它（連同之後重新整理選單狀態）結束。
    func runCheck() {
        monitor.check()
        spin { !self.monitor.checking && self.monitor.status != nil }
    }
}

// 系統服務卡住：check() 立即返回，主執行緒照常處理別的工作；卡住期間的第二次 check 不再開新的查詢。
do {
    let gate = DispatchSemaphore(value: 0)
    let f = Fixture(.notRegistered, gate: gate)
    let started = Date()
    f.monitor.check()
    check(Date().timeIntervalSince(started) < 0.5, "check() returns while the service is stuck")
    var mainRan = false
    DispatchQueue.main.async { mainRan = true }
    check(spin(1) { mainRan && f.probe.statusCalls == 1 }, "the main thread keeps running while the status query waits")
    check(f.monitor.checking, "the check is still in flight")
    f.monitor.check()
    spin(0.2) { false }
    check(f.probe.statusCalls == 1, "a second check while the first is stuck does not query again")
    check(f.probe.registerCalls == 0, "nothing is registered before the status comes back")
    gate.signal()
    check(spin { f.probe.registerCalls == 1 && !f.monitor.checking }, "not registered: registers once the status comes back")
    check(spin { f.monitor.status == .notRegistered }, "the menu status is refreshed after registering")
    check(f.probe.offMain, "status and register never run on the main thread")
    check(f.notices == 0, "a lost schedule is re-registered without a notice")
}

// 使用者以 0c-update schedule remove 關掉的排程不重建。
do {
    let f = Fixture(.notRegistered, state: #"{"schedule_removed":true}"#)
    f.runCheck()
    check(f.probe.registerCalls == 0 && f.notices == 0, "schedule removed by the user stays removed")
}

// 查詢卡住的期間被更新移入備份：回來時不補註冊、不發通知，選單也不顯示排程狀態。
do {
    let gate = DispatchSemaphore(value: 0)
    let f = Fixture(.requiresApproval, gate: gate)
    f.monitor.check()
    check(spin(1) { f.probe.statusCalls == 1 }, "query started")
    f.servedHere = false
    gate.signal()
    check(spin { !f.monitor.checking }, "the check finishes")
    spin(0.2) { false }
    check(f.probe.registerCalls == 0 && f.notices == 0 && !f.noticeSaved, "moved to the backup while waiting: nothing is touched")
    check(f.monitor.status == nil, "no schedule status from the backup")
    f.monitor.check()
    spin(0.2) { false }
    check(f.probe.statusCalls == 1, "a process in the backup does not query at all")
}

// 背景執行被關閉：第一則立即，之後照節流（30 天內不再發）；重新打開後清掉提醒紀錄。
do {
    let f = Fixture(.requiresApproval)
    f.runCheck()
    check(f.notices == 1, "first notice right away")
    check(spin { f.notice.count == 1 && f.notice.last != nil }, "the notice is recorded")
    f.runCheck()
    check(f.notices == 1, "no second notice within 30 days")
    f.current = .enabled
    f.runCheck()
    check(spin { f.notice.count == 0 && f.notice.last == nil }, "turning it back on clears the record")
    f.current = .requiresApproval
    f.runCheck()
    check(f.notices == 2, "turned off again: a new first notice")
    check(spin { f.notice.count == 1 }, "the new notice is recorded")
}

// 暫停更新與移除排程時不提醒。
do {
    let f = Fixture(.requiresApproval, state: #"{"paused_until":"2999-01-01T00:00:00Z"}"#)
    f.runCheck()
    let g = Fixture(.requiresApproval, state: #"{"schedule_removed":true}"#)
    g.runCheck()
    check(f.notices == 0 && g.notices == 0, "paused or removed: no notice")
}

print("update agent checks passed: \(checks)")
