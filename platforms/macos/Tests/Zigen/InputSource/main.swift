import Foundation

// 靈犀字根的輸入來源（以 -D ZIGEN 建置）：讀真的 zigen/Info.plist，核對安裝時只登記、更新時照使用者的選擇，以及使用者自己加入一種。
// 不登記也不查詢系統的輸入來源。用法：zigen-input-source-test <zigen/Info.plist>
let info = NSDictionary(contentsOfFile: CommandLine.arguments[1]) as! [String: Any]
let app = "com.biggo.inputmethod.zigen", cangjie = app + ".Cangjie", quick = app + ".Quick", zhuyin = "com.biggo.inputmethod.0c"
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

expect("模式 ID 與種類互相對應", InputKind.offered.map(\.mode) == [cangjie, quick] && plan([]).modes == [cangjie, quick]
       && InputKind.offered.allSatisfy { InputKind(mode: $0.mode) == $0 } && InputKind(mode: app) == .cangjie)
let zhuyinEntries: [[String: Any]] = [["Bundle ID": zhuyin, "InputSourceKind": "Keyboard Input Method"],
                                      ["Bundle ID": zhuyin, "Input Mode": zhuyin + ".Bopomofo", "InputSourceKind": "Input Mode"]]
expect("第一次安裝只登記，不管有沒有裝靈犀注音", plan([]).awaitingChoice && plan(zhuyinEntries).awaitingChoice && plan(nil).awaitingChoice
       && plan(added()).awaitingChoice)
let onlyQuick = plan(added(quick)), both = plan(zhuyinEntries + added(quick, cangjie))
expect("只留速成的人更新時確認速成，不要求加倉頡", !onlyQuick.awaitingChoice && onlyQuick.enabled == [app, quick]
       && !onlyQuick.modeFollowsParent && onlyQuick.listed(added(quick)) == [app: true, quick: true])
expect("兩種都加入時確認倉頡，不停用速成", !both.awaitingChoice && both.enabled == [app, cangjie] && !both.stale(id: quick, bundle: app))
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
print("\(passed) 項通過")
