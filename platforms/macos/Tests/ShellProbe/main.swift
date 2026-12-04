import Foundation

// ShellProbe（#393）：對一個 NSConnection 名稱問根物件——服務正常時回 responsive，服務的主執行緒卡住時在時限內回
// unresponsive、不留當機，名稱沒人登記時回 none。用自己另開的行程當假的輸入法程式（同 IMKServer：主執行緒的 run loop
// 服務登記的名稱），不碰真的輸入法、系統設定或使用者資料。

let arguments = CommandLine.arguments
let me = URL(fileURLWithPath: arguments[0]).standardizedFileURL.path

/// 假的輸入法程式：登記 name；live 時跑主 run loop 服務它，stuck 時登記完就讓主執行緒睡著（同 0.2.16 卡在 SMAppService）。
func serve(name: String, stuck: Bool) -> Never {
    guard let type = NSClassFromString("NSConnection") as? NSObject.Type else { exit(3) }
    let connection = type.init()
    connection.setValue(NSObject(), forKey: "rootObject")
    let ok = connection.perform(NSSelectorFromString("registerName:"), with: name) != nil
    guard ok else {
        print("register failed")
        exit(3)
    }
    print("ready")
    fflush(stdout)
    if stuck {
        Thread.sleep(forTimeInterval: 120)
        exit(0)
    }
    RunLoop.main.run(until: Date().addingTimeInterval(120))
    exit(0)
}

if arguments.count == 4, arguments[1] == "serve" {
    serve(name: arguments[2], stuck: arguments[3] == "stuck")
}
if arguments.count == 3, arguments[1] == "probe" {
    ShellProbe.run(name: arguments[2], timeout: 1)
}

var checks = 0
func check(_ condition: Bool, _ message: String) {
    checks += 1
    if !condition { fatalError(message) }
}

func run(_ args: [String], stdout: Pipe = Pipe()) throws -> Process {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: me)
    p.arguments = args
    p.standardOutput = stdout
    p.standardError = FileHandle.nullDevice
    try p.run()
    return p
}

/// 執行一次 probe，回傳輸出、結束碼與花了多久。
func probe(_ name: String) throws -> (String, Int32, TimeInterval) {
    let out = Pipe()
    let started = Date()
    let p = try run(["probe", name], stdout: out)
    p.waitUntilExit()
    let text = String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
    return (text.trimmingCharacters(in: .whitespacesAndNewlines), p.terminationStatus, Date().timeIntervalSince(started))
}

/// 啟動假的輸入法程式，等它登記好名稱。
func server(_ name: String, stuck: Bool) throws -> Process {
    let out = Pipe()
    let p = try run(["serve", name, stuck ? "stuck" : "live"], stdout: out)
    let line = String(decoding: out.fileHandleForReading.availableData, as: UTF8.self)
    check(line.hasPrefix("ready"), "fake input method registered its name (got \(line))")
    return p
}

let base = "com.biggo.0c.test.probe.\(getpid())"
let crashLogs = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Logs/DiagnosticReports")
func crashReports() -> Set<String> {
    Set(((try? FileManager.default.contentsOfDirectory(atPath: crashLogs.path)) ?? []).filter { $0.contains("shell-probe-test") })
}
let reportsBefore = crashReports()

do {
    var (out, status, _) = try probe(base + ".absent")
    check(out == "none" && status == 2, "nobody registered the name: none (got \(out) \(status))")

    let live = try server(base + ".live", stuck: false)
    var took: TimeInterval
    (out, status, took) = try probe(base + ".live")
    check(out == "responsive" && status == 0, "serving main run loop: responsive (got \(out) \(status))")
    check(took < 1, "responsive answer does not wait for the timeout (\(took)s)")
    live.terminate()
    live.waitUntilExit()

    let stuck = try server(base + ".stuck", stuck: true)
    (out, status, took) = try probe(base + ".stuck")
    check(out == "unresponsive" && status == 1, "main thread blocked: unresponsive (got \(out) \(status))")
    check(took >= 0.9 && took < 10, "gives up after the timeout (\(took)s)")
    stuck.terminate()
    stuck.waitUntilExit()
} catch {
    fatalError("cannot run helper processes: \(error)")
}
check(ShellProbe.flag == "--probe-input-method", "0c-update looks for this exact flag in the binary")
check(crashReports() == reportsBefore, "an unanswered probe exits cleanly, without a crash report")
print("shell probe: \(checks) checks passed")
