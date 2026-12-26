import Foundation

// 靈犀字根的輸入來源（以 -D ZIGEN 建置）：讀真的 zigen/Info.plist，核對安裝時只登記、更新時照使用者的選擇，以及使用者自己加入一種。
// 不登記也不查詢系統的輸入來源。用法：zigen-input-source-test <zigen/Info.plist>
let info = NSDictionary(contentsOfFile: CommandLine.arguments[1]) as! [String: Any]
let app = "com.biggo.inputmethod.zigen", cangjie = app + ".Cangjie", quick = app + ".Quick", array = app + ".Array", dayi = app + ".Dayi", lingmi = app + ".Lingmi", table = app + ".Table"
let zhuyin = "com.biggo.inputmethod.0c"
var passed = 0
func expect(_ name: String, _ condition: Bool) {
    guard condition else { print("FAIL \(name)"); exit(1) }
    passed += 1
    print("PASS \(name)")
}
func added(_ modes: String...) -> [[String: Any]] {
    [["Bundle ID": app, "InputSourceKind": "Keyboard Input Method"]]
        + modes.map { ["Bundle ID": app, "Input Mode": $0, "InputSourceKind": "Input Mode"] }
}
func plan(_ entries: [[String: Any]]?) -> InputSourcePlan { InputSourcePlan(bundle: app, info: info, entries: entries)! }

expect("模式 ID 與種類互相對應", InputKind.offered.map(\.mode) == [cangjie, quick, array, dayi, lingmi, table]
       && plan([]).modes == [cangjie, quick, array, dayi, lingmi, table]
       && InputKind.offered.allSatisfy { InputKind(mode: $0.mode) == $0 } && InputKind(mode: app) == nil)
// 收到第一次通知之前問系統選的是哪一種（InputKind.current）。
func never() -> String? { print("FAIL 不該問系統"); exit(1) }
expect("還沒通知過時照系統選的那一種", InputKind.offered.allSatisfy { kind in
    InputKind.resolve(.cangjie, notified: false, selected: { kind.mode }) == kind })
expect("問不到或不是這個 App 的模式時不改", [nil, "com.apple.keylayout.ABC", zhuyin, zhuyin + ".Bopomofo", app, app + ".Future"].allSatisfy { id in
    InputKind.resolve(.array, notified: false, selected: { id }) == .array })
expect("通知過以後照通知，不再問", InputKind.resolve(.quick, notified: true, selected: never) == .quick)
let zhuyinEntries: [[String: Any]] = [["Bundle ID": zhuyin, "InputSourceKind": "Keyboard Input Method"],
                                      ["Bundle ID": zhuyin, "Input Mode": zhuyin + ".Bopomofo", "InputSourceKind": "Input Mode"]]
expect("第一次安裝只登記，不管有沒有裝靈犀注音", plan([]).awaitingChoice && plan(zhuyinEntries).awaitingChoice && plan(nil).awaitingChoice
       && plan(added()).awaitingChoice)
let onlyQuick = plan(added(quick)), both = plan(zhuyinEntries + added(quick, cangjie))
expect("只留速成的人更新時確認速成，不要求加倉頡", !onlyQuick.awaitingChoice && onlyQuick.enabled == [app, quick]
       && !onlyQuick.modeFollowsParent && onlyQuick.listed(added(quick)) == [app: true, quick: true])
expect("兩種都加入時確認倉頡，不停用速成", !both.awaitingChoice && both.enabled == [app, cangjie] && !both.stale(id: quick, bundle: app))
let onlyLingmi = plan(added(lingmi))
expect("只留靈米的人更新時確認靈米，不要求加其他的", !onlyLingmi.awaitingChoice && onlyLingmi.enabled == [app, lingmi])
// 從 0.9.8 更新：只確認原本加入的，新增的幾種不啟用也不詢問。
expect("更新時不加入新增的行列、大易", onlyQuick.enabled == [app, quick] && [onlyQuick, both].allSatisfy { plan in
    ![array, dayi, lingmi, table].contains { plan.enabled.contains($0) } })
expect("只留大易的人更新時確認大易", !plan(added(dayi)).awaitingChoice && plan(added(dayi)).enabled == [app, dayi])
expect("更新時不停用、不改選任何一種", [cangjie, quick, array, dayi, lingmi, table].allSatisfy {
    !both.stale(id: $0, bundle: app) && !both.shouldSelect(currentID: $0, currentBundle: app) })
// 全部移除後系統的清單裡留著最後一種，沒有父項。
expect("全部移除的人更新時不再詢問", plan([["Bundle ID": app, "Input Mode": quick, "InputSourceKind": "Input Mode"]]).awaitingChoice)
expect("正在用速成時更新不改選倉頡", !both.shouldSelect(currentID: quick, currentBundle: app))
expect("不處理、不停用、不改選靈犀注音", InputSourcePlan(bundle: zhuyin, info: info) == nil
       && InputSourcePlan(bundle: "org.zuin.inputmethod.Zuin", info: info) == nil
       && [zhuyin, zhuyin + ".Bopomofo", "org.zuin.inputmethod.Zuin"].allSatisfy { !both.stale(id: $0, bundle: zhuyin)
           && !both.stale(id: $0, bundle: "org.zuin.inputmethod.Zuin") && !both.shouldSelect(currentID: $0, currentBundle: zhuyin) })

// 使用者自己加入一種（0c-zigen --add-input-method）。
// 系統照實測的樣子（macOS 27.2.1）：詢問會打開「系統設定」並留著，它開著時的要求不問、也不回報錯誤。
func addition(_ mode: String, _ initial: Set<String>?, approve: [String: TimeInterval] = [:], settingsOpen: Bool = false, failing: Bool = false)
    -> (outcome: InputMethodAddition.Outcome, requests: [String], elapsed: TimeInterval, open: Bool) {
    var now: TimeInterval = 0, ids = initial, requests: [String] = [], pending: [String: TimeInterval] = [:], open = settingsOpen
    let outcome = InputMethodAddition.run(
        parent: app, mode: mode, settingsOpen: settingsOpen,
        listed: {
            for (id, at) in pending where now >= at { ids?.insert(id) }
            return ids
        },
        request: { id in
            requests.append(id)
            if let delay = approve[id], !open { pending[id] = now + delay }
            open = true
            return failing ? "無法啟用" : nil
        },
        closeSettings: { open = false },
        wait: { now += $0 }, clock: { now })
    return (outcome, requests, now, open)
}
let had = addition(cangjie, [app, cangjie])
expect("已加入時不送要求", had.outcome == .added && had.requests.isEmpty)
let first = addition(cangjie, [], approve: [app: 15, cangjie: 15])
expect("第一種：先問父項，關掉詢問打開的系統設定，再問選的那一種", first.outcome == .added && first.requests == [app, cangjie] && !first.open)
let second = addition(quick, [app, cangjie], approve: [quick: 3])
expect("第二種：按「允許」後寫進清單就完成，只送一次", second.outcome == .added && second.requests == [quick] && second.elapsed < 4)
let unanswered = addition(quick, [app, cangjie])
expect("沒有寫進清單時不久等，詢問留著", unanswered.outcome == .waiting && unanswered.requests == [quick] && unanswered.open
       && unanswered.elapsed <= InputMethodAddition.window + InputMethodAddition.poll)
let users = addition(cangjie, [app], approve: [cangjie: 1], settingsOpen: true)
expect("使用者自己開著系統設定時不送也不關，馬上請使用者關閉", users.outcome == .settingsOpen && users.requests.isEmpty && users.open && users.elapsed == 0)
expect("已加入時不管系統設定開著沒有", addition(quick, [app, quick], settingsOpen: true).outcome == .added)
expect("讀不到清單時不送要求", addition(cangjie, nil).outcome == .unreadable && addition(cangjie, nil).requests.isEmpty)
expect("系統回報錯誤時停止", addition(cangjie, [app], failing: true).outcome == .failed("無法啟用"))
expect("清單只算自己的來源", InputMethodAddition.listed(bundle: app, parent: app, entries: added(quick) + zhuyinEntries) == [app, quick]
       && InputMethodAddition.listed(bundle: app, parent: app, entries: nil) == nil)
expect("清單裡只剩模式、沒有父項：不算已加入", InputMethodAddition.listed(bundle: app, parent: app,
       entries: [["Bundle ID": app, "Input Mode": cangjie, "InputSourceKind": "Input Mode"]]) == [])

// 移除一種（0c-zigen --remove-input-method）。系統照實測的樣子（macOS 27.2.1）：只剩一種時停用模式沒有作用，也不回報錯誤。
func removal(_ mode: String, _ initial: Set<String>?, changeable: Bool = true, working: Bool = true, failing: Bool = false)
    -> (outcome: InputMethodRemoval.Outcome, log: [String], ids: Set<String>?, elapsed: TimeInterval) {
    var now: TimeInterval = 0, ids = initial, log: [String] = []
    let outcome = InputMethodRemoval.run(
        parent: app, modes: plan([]).modes, mode: mode, listed: initial, changeable: changeable,
        leave: { log.append("leave") },
        disable: { id in
            log.append(id)
            if working && (id == app || ids!.count > 2) { ids?.remove(id) }
            return failing ? "無法停用" : nil
        },
        remains: { ids!.contains(app) && ids!.contains(mode) },
        wait: { now += $0 }, clock: { now })
    return (outcome, log, ids, now)
}
let refused = removal(quick, [app, cangjie, quick], changeable: false)
expect("改不動系統的清單時不呼叫系統，請使用者自己移除", refused.outcome == .manual && refused.log.isEmpty)
let one = removal(quick, [app, cangjie, quick])
expect("移除一種：先換成別的來源再停用，其他的留著", one.outcome == .removed && one.log == ["leave", quick] && one.ids == [app, cangjie])
let last = removal(lingmi, [app, lingmi])
expect("移除最後一種：停用父項", last.outcome == .removed && last.log == ["leave", app])
expect("這一版不認得的模式不算還有別的", removal(quick, [app, quick, app + ".Future"]).log == ["leave", app])
expect("已經不在清單時什麼都不做", [[app, cangjie], []].allSatisfy {
    removal(table, $0).outcome == .removed && removal(table, $0).log.isEmpty && removal(table, $0, changeable: false).outcome == .removed })
let kept = removal(quick, [app, cangjie, quick], working: false)
expect("系統回報成功但還在清單時不當成移除", kept.outcome == .manual && kept.elapsed <= InputMethodRemoval.window + InputMethodRemoval.poll)
expect("讀不到清單或系統回報錯誤", removal(quick, nil).outcome == .unreadable && removal(quick, nil).log.isEmpty
       && removal(quick, [app, quick], failing: true).outcome == .failed("無法停用"))
print("\(passed) 項通過")
