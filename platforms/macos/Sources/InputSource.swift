import AppKit
import Carbon
import Foundation

// 安裝與回復時由 0c-update 呼叫（0c --activate-input-source <App 路徑>）：登記該 App 的輸入來源並啟用，
// 停用靈犀注音其他版本留下的來源。0.1.0-dev.21 以前的 App 是 org.zuin.inputmethod.Zuin，之後是 com.biggo.inputmethod.0c；
// 0.1.0-dev.59 之後的 App 另宣告輸入模式 com.biggo.inputmethod.0c.Bopomofo（#87），父項與模式都要在系統的啟用清單裡。
// 0.2.15 起模式預設啟用（#348）：只送父項的要求，使用者按一次「允許」系統就把兩個一起寫進清單。清單裡只有父項的舊安裝
// 換上這一版後補不進模式（.unlisted，說明請使用者移除再加入）；新版安裝程式會在換掉 App 之前先以舊 App 補上
// （cmd/0c-update/input_source_legacy_*.go；見 InputSourceApproval 與 Info.plist 的說明）。
enum InputSourceSetup {
    static func sources(includeAll: Bool) -> [TISInputSource] {
        guard let list = TISCreateInputSourceList(nil, includeAll)?.takeRetainedValue() as? [TISInputSource] else { return [] }
        return list
    }

    static func string(_ source: TISInputSource, _ key: CFString) -> String? {
        guard let raw = TISGetInputSourceProperty(source, key) else { return nil }
        return Unmanaged<CFString>.fromOpaque(raw).takeUnretainedValue() as String
    }

    static func bool(_ source: TISInputSource, _ key: CFString) -> Bool {
        guard let raw = TISGetInputSourceProperty(source, key) else { return false }
        return CFBooleanGetValue(Unmanaged<CFBoolean>.fromOpaque(raw).takeUnretainedValue())
    }

    static func plan(_ appPath: String) -> InputSourcePlan? {
        guard let bundle = Bundle(url: URL(fileURLWithPath: appPath)), let id = bundle.bundleIdentifier,
              let info = bundle.infoDictionary else { return nil }
        return InputSourcePlan(bundle: id, info: info, entries: enabledList())
    }

    static func error(_ message: String) {
        FileHandle.standardError.write("\(message)\n".data(using: .utf8)!)
    }

    // 回傳行程結束碼：0 成功，1 參數或 App 錯誤，2 登記或啟用失敗。
    // force：簽章身分改變（例如 ad-hoc 換成 Developer ID）時，系統會默默撤銷原本的核准但仍顯示已啟用；
    // 必須再呼叫一次啟用，系統才會跳出核准詢問。
    static func activate(appPath: String, force: Bool = false) -> Int32 {
        let url = URL(fileURLWithPath: appPath)
        guard let plan = plan(appPath) else {
            error("不是\(Product.name)的 App：\(appPath)")
            return 1
        }
        // 系統啟動「系統設定」或子行程卡住時也要結束，不讓安裝程式與排程一直等（#238）。
        DispatchQueue.global().asyncAfter(deadline: .now() + InputSourceApproval.deadline) {
            error("等待系統啟用 \(plan.selectable) 超過 \(Int(InputSourceApproval.deadline)) 秒，先結束；登入後會再試。")
            exit(2)
        }
        let registered = TISRegisterInputSource(url as CFURL)
        if registered != noErr {
            error("無法登記輸入來源（\(registered)）")
            return 2
        }
        if plan.awaitingChoice {
            print("已登記，等使用者選擇要加入的輸入法")
            return 0
        }
        let start = Date()
        let outcome = InputSourceApproval.run(
            ids: plan.enabled,
            forced: force ? plan.parent : nil,
            follows: plan.modeFollowsParent,
            state: { readState(appPath) ?? cachedState(plan) },
            request: { request($0) },
            wait: { Thread.sleep(forTimeInterval: $0) },
            clock: { Date().timeIntervalSince(start) }
        )
        switch outcome {
        case .enabled:
            break
        case .failed(let message):
            error(message)
            return 2
        case .pending(let id):
            error("已要求啟用 \(id)，但 \(Int(InputSourceApproval.window)) 秒內系統尚未啟用（可能還在等「允許」）；登入後會再試。")
            return 2
        case .unlisted(let id):
            // 啟用清單只有父項（#348）：送模式的要求系統照樣會問，但允許了也不寫進清單，所以不送，請使用者移除再加入。
            error("\(id) 不在系統的輸入方式清單裡，無法自動加入。請到「系統設定 → 鍵盤 → 文字輸入 → 編輯」，選「\(Product.name)」按「−」移除，再按「＋」→「繁體中文」加入「\(Product.name)」並允許。")
            return 2
        }
        _ = readState(appPath, select: true) // 正在用升級前的父項時改選這一版的模式
        // 新來源可用後才停用舊來源；登記、查詢或啟用失敗時保留使用者原有的輸入方式。
        for old in sources(includeAll: true) {
            guard let id = string(old, kTISPropertyInputSourceID),
                  plan.stale(id: id, bundle: string(old, kTISPropertyBundleID)) else { continue }
            _ = TISDisableInputSource(old)
        }
        print("已啟用 \(plan.selectable)")
        return 0
    }

    // 對一個來源送出啟用要求（系統會跳出「允許」詢問）；回傳錯誤訊息，成功為 nil。
    static func request(_ id: String) -> String? {
        guard let source = InputSourceLookup.find(
            list: { sources(includeAll: true) },
            matches: { string($0, kTISPropertyInputSourceID) == id },
            wait: { Thread.sleep(forTimeInterval: $0) },
            missing: { attempt in error("輸入來源登記回傳成功，但清單尚未包含 \(id)（第 \(attempt)/3 次查詢）") }
        ) else {
            return "重查兩次後仍找不到輸入來源 \(id)；請登出再登入後確認。"
        }
        let status = TISEnableInputSource(source)
        return status == noErr ? nil : "無法啟用 \(id)（\(status)）；請在系統設定確認是否允許。"
    }

    // 本行程快取的狀態：子行程讀不到時退而求其次，避免對已啟用（已核准）的來源再送要求而多跳一次詢問。
    static func cachedState(_ plan: InputSourcePlan) -> [String: Bool] {
        state(plan, list: sources(includeAll: true))
    }

    // 各來源是否已啟用：TIS 顯示已啟用，而且在系統的啟用清單裡（#348，見 InputSourcePlan.listed）。
    static func state(_ plan: InputSourcePlan, list: [TISInputSource]) -> [String: Bool] {
        var tis: [String: Bool] = [:]
        for source in list {
            if let id = string(source, kTISPropertyInputSourceID), plan.enabled.contains(id) {
                tis[id] = bool(source, kTISPropertyInputSourceIsEnabled)
            }
        }
        return plan.effective(tis: tis, listed: plan.listed(enabledList()))
    }

    // 系統的輸入來源啟用清單（見 InputSourcePlan.mergeLists）；兩份都讀不到時為 nil。每次都向 cfprefsd 重讀，不用本行程的快取。
    static func enabledList() -> [[String: Any]]? {
        func read(_ key: String, _ domain: String) -> [[String: Any]]? {
            CFPreferencesAppSynchronize(domain as CFString)
            return CFPreferencesCopyAppValue(key as CFString, domain as CFString) as? [[String: Any]]
        }
        return InputSourcePlan.mergeLists(thirdParty: read("AppleEnabledThirdPartyInputSources", "com.apple.inputsources"),
                                          system: read("AppleEnabledInputSources", "com.apple.HIToolbox"))
    }

    // 子行程回讀最多等這麼久；卡住就結束它、當成讀不到。
    static let readTimeout: TimeInterval = 10

    // TIS 在行程內快取輸入來源的狀態，本行程重查清單仍是舊值；在新的子行程回讀各來源是否已啟用。
    // select 為 false 時用 --query-input-source（只查詢）；true 時用 --confirm-input-source（已啟用時改選這一版的模式）。
    // 子行程讀不到結果、逾時或失敗時回傳 nil（當成未啟用）。
    static func readState(_ appPath: String, select: Bool = false) -> [String: Bool]? {
        child([select ? "--confirm-input-source" : "--query-input-source", appPath]).map(InputSourceApproval.parse)
    }

    // 在新的子行程執行這個程式，回傳它的輸出；逾時或失敗時為 nil。
    private static func child(_ arguments: [String]) -> String? {
        let process = Process()
        process.executableURL = Bundle.main.executableURL ?? URL(fileURLWithPath: CommandLine.arguments[0])
        process.arguments = arguments
        let output = Pipe()
        process.standardOutput = output
        let done = DispatchSemaphore(value: 0)
        process.terminationHandler = { _ in done.signal() }
        guard (try? process.run()) != nil else { return nil }
        var data = Data()
        let reader = DispatchQueue(label: Product.id + ".input-source.read")
        reader.async { data = output.fileHandleForReading.readDataToEndOfFile() }
        if done.wait(timeout: .now() + readTimeout) == .timedOut {
            process.terminate()
            return nil
        }
        reader.sync {}
        return process.terminationStatus == 0 ? String(decoding: data, as: UTF8.self) : nil
    }

    // 0c --inspect-input-source <App 路徑>（0.2.15 起，#351）：更新交接後 0c-update 檢查輸入來源還能不能用。只查詢，
    // 不登記、不啟用、不改選。輸出一行 JSON，sources 依啟用順序（父項在前，可選取的來源在最後）：
    // {"sources":[{"id":…,"present":…,"enabled":…,"listed":…,"select_capable":…,"selected":…}]}
    // 使用者還沒加入任何一種時（靈犀字根）多一個 "awaiting_choice":true，這時只登記、沒有啟用是正常的。
    // present：TIS 清單（含未啟用的）有這個來源，也就是系統還登記著這個 App；enabled：TIS 顯示已啟用而且在系統的啟用清單裡
    // （#348）；listed：在啟用清單裡（讀不到清單時省略）；select_capable：可以選取
    // （輸入法選單裡不是灰的）。--query-input-source 的輸出格式舊的 0c-update 也在讀，不能加欄位，所以另開這個參數。
    static func inspect(appPath: String) -> Int32 {
        guard let plan = plan(appPath) else { return 1 }
        let list = sources(includeAll: true)
        let listed = plan.listed(enabledList())
        let enabled = state(plan, list: list)
        var items: [[String: Any]] = []
        for id in plan.enabled {
            let source = list.first { string($0, kTISPropertyInputSourceID) == id }
            var item: [String: Any] = [
                "id": id,
                "present": source != nil,
                "enabled": source != nil && enabled[id] == true,
                "select_capable": source.map { bool($0, kTISPropertyInputSourceIsSelectCapable) } ?? false,
                "selected": source.map { bool($0, kTISPropertyInputSourceIsSelected) } ?? false,
            ]
            if let listed { item["listed"] = listed[id] ?? false }
            items.append(item)
        }
        var report: [String: Any] = ["sources": items]
        if plan.awaitingChoice { report["awaiting_choice"] = true }
        guard let data = try? JSONSerialization.data(withJSONObject: report, options: [.sortedKeys]) else { return 1 }
        print(String(decoding: data, as: UTF8.self))
        return 0
    }

    // 子行程（0c --confirm-input-source <App 路徑>）：逐行輸出「<ID> enabled|disabled|missing」。
    // 可選取的來源已啟用時，若目前選取的是靈犀注音的其他來源（例如升級前的父項），改選這一版的來源，再輸出「<ID> selected」。
    // select 為 false（0c --query-input-source，0.2.4 起；排程在背景確認使用者是不是自己加入了，#195）時只查詢，
    // 絕不改選：背景的喚起不能切換使用者正在用的輸入來源。
    static func reportState(appPath: String, select: Bool = true) -> Int32 {
        guard let plan = plan(appPath) else { return 1 }
        let list = sources(includeAll: true)
        let current = state(plan, list: list) // 看啟用清單（#348）：舊的 0c-update 也讀這份輸出，看到的就是正確的狀態
        var ready = false
        for id in plan.enabled {
            let source = list.first { string($0, kTISPropertyInputSourceID) == id }
            let enabled = source != nil && current[id] == true
            if id == plan.selectable { ready = enabled }
            print("\(id) \(source == nil ? "missing" : enabled ? "enabled" : "disabled")")
        }
        guard ready, select else { return 0 }
        let selected = TISCopyCurrentKeyboardInputSource().takeRetainedValue()
        if plan.shouldSelect(currentID: string(selected, kTISPropertyInputSourceID), currentBundle: string(selected, kTISPropertyBundleID)),
           let source = list.first(where: { string($0, kTISPropertyInputSourceID) == plan.selectable }),
           TISSelectInputSource(source) == noErr {
            print("\(plan.selectable) selected")
        }
        return 0
    }

    // 0c --input-methods <App 路徑>：輸出一行 JSON，各種輸入法在不在系統的啟用清單裡，例如
    // {"cangjie":true,"quick":false}。讀不到清單時結束碼 2，不猜。
    static func listMethods(appPath: String) -> Int32 {
        guard let plan = plan(appPath) else { return 1 }
        guard let ids = InputMethodAddition.listed(bundle: plan.bundle, parent: plan.parent, entries: enabledList()) else {
            error("讀不到系統的輸入方式清單")
            return 2
        }
        return printJSON(Dictionary(uniqueKeysWithValues: InputKind.offered.map { ($0.rawValue, ids.contains($0.mode)) }))
    }

    // 0c --add-input-method <App 路徑> <種類>：請系統加入一種，已加入時不送要求。系統用呼叫的 App
    // 的名稱詢問，所以由 App 自己呼叫，不由 0c-update。輸出一行 JSON：{"added":…,"settings_open":…}；settings_open 是使用者開著
    // 「系統設定」，這時系統不問，所以沒有送要求（InputMethodAddition.run）。
    static func addMethod(appPath: String, kind name: String) -> Int32 {
        guard let plan = plan(appPath), let kind = InputKind(rawValue: name), plan.modes.contains(kind.mode) else {
            error("這個 App 沒有這種輸入法：\(name)")
            return 1
        }
        func systemSettings() -> [NSRunningApplication] {
            NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.systempreferences")
        }
        let start = Date()
        let outcome = InputMethodAddition.run(
            parent: plan.parent, mode: kind.mode,
            settingsOpen: !systemSettings().isEmpty,
            listed: { InputMethodAddition.listed(bundle: plan.bundle, parent: plan.parent, entries: enabledList()) },
            request: { request($0) },
            closeSettings: {
                Thread.sleep(forTimeInterval: 1) // 剛寫進清單，讓它把「允許」處理完
                systemSettings().forEach { $0.terminate() }
                for _ in 0..<30 where !systemSettings().isEmpty { Thread.sleep(forTimeInterval: 0.1) }
            },
            wait: { Thread.sleep(forTimeInterval: $0) },
            clock: { Date().timeIntervalSince(start) }
        )
        switch outcome {
        case .added, .waiting, .settingsOpen:
            return printJSON(["added": outcome == .added, "settings_open": outcome == .settingsOpen])
        case .unreadable:
            error("讀不到系統的輸入方式清單")
        case .failed(let message):
            error(message)
        }
        return 2
    }

    // 0c --remove-input-method <App 路徑> <種類>：移出這個帳號的清單，已經不在時不變動，也沒有輸出。要使用者自己移除時
    // 打開系統設定的清單，輸出要按哪裡；兩種結束碼都是 0。
    static func removeMethod(appPath: String, kind name: String) -> Int32 {
        guard let plan = plan(appPath), let kind = InputKind(rawValue: name), plan.modes.contains(kind.mode) else {
            error("這個 App 沒有這種輸入法：\(name)")
            return 1
        }
        let start = Date()
        let outcome = InputMethodRemoval.run(
            parent: plan.parent, modes: plan.modes, mode: kind.mode,
            listed: InputMethodAddition.listed(bundle: plan.bundle, parent: plan.parent, entries: enabledList()),
            changeable: listChangeable(),
            leave: { leave(kind.mode) },
            disable: { disable($0) },
            remains: { // 另開行程讀：系統沒有寫進去時，這個行程讀到的仍是改過的
                let output = child(["--input-methods", appPath]) ?? ""
                return (try? JSONSerialization.jsonObject(with: Data(output.utf8)) as? [String: Bool])?[name] ?? true
            },
            wait: { Thread.sleep(forTimeInterval: $0) },
            clock: { Date().timeIntervalSince(start) }
        )
        switch outcome {
        case .removed:
            return 0
        case .manual:
            let list = URL(string: "x-apple.systempreferences:com.apple.Keyboard-Settings.extension?InputSources")!
            let place = NSWorkspace.shared.open(list) ? "已打開「系統設定」的輸入方式清單，請" : "請到「系統設定 → 鍵盤 → 文字輸入 → 編輯」"
            print("macOS 不讓程式移除輸入法。\(place)選「\(kind.name)」，再按下面的「−」。")
            return 0
        case .unreadable:
            error("讀不到系統的輸入方式清單")
        case .failed(let message):
            error(message)
        }
        return 2
    }

    // 這個行程改不改得動系統的啟用清單（見 InputMethodRemoval）。還沒有這個檔案時不知道，當成可以。
    private static func listChangeable() -> Bool {
        access(NSHomeDirectory() + "/Library/Preferences/com.apple.inputsources.plist", W_OK) == 0 || errno == ENOENT
    }

    // 正在用 id 時換成最近用過的英文輸入來源（ABC）。停用後系統也會自己換，先換好就不依賴它。
    private static func leave(_ id: String) {
        guard string(TISCopyCurrentKeyboardInputSource().takeRetainedValue(), kTISPropertyInputSourceID) == id else { return }
        TISSelectInputSource(TISCopyCurrentASCIICapableKeyboardInputSource().takeRetainedValue())
    }

    // 停用一個來源；回傳錯誤訊息，成功為 nil。
    private static func disable(_ id: String) -> String? {
        guard let source = sources(includeAll: true).first(where: { string($0, kTISPropertyInputSourceID) == id }) else {
            return "找不到輸入來源 \(id)"
        }
        let status = TISDisableInputSource(source)
        return status == noErr ? nil : "無法停用 \(id)（\(status)）"
    }

    private static func printJSON(_ value: [String: Bool]) -> Int32 {
        guard let data = try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]) else { return 1 }
        print(String(decoding: data, as: UTF8.self))
        return 0
    }
}
