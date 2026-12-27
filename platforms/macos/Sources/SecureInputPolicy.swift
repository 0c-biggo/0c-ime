import Foundation

// 系統的安全輸入（IsSecureEventInputEnabled）是全系統狀態，CGSession 回報的 PID 也只是當下前景的 App，
// 分不出是誰開的。背景 App 忘了關（密碼管理器、鎖定畫面後的 loginwindow 等）時若一律放行，所有 App 都
// 打不出中文、右 Shift 也沒反應（#71）。密碼欄位系統本來就切到 ABC，不會把按鍵交給輸入法；安全輸入中
// 仍會交給輸入法的是終端機的「安全鍵盤輸入」，只對這些 App 放行（#30：不送模型、不學習、不記錄）。
enum SecureInputPolicy {
    /// 終端機與它記「安全鍵盤輸入」（選單裡的開關）的設定鍵。
    static let entryKeys = ["com.apple.Terminal": "SecureKeyboardEntry", "com.googlecode.iterm2": "Secure Input",
                            "com.mitchellh.ghostty": "SecureInput"]
    static let terminals = Set(entryKeys.keys)

    /// 查不到客戶端時視為終端機，維持放行。
    static func bypass(secure: Bool, client: String?) -> Bool {
        guard secure else { return false }
        guard let client else { return true }
        return terminals.contains(client)
    }

    /// 終端機裡按鍵被放行時在游標旁的提示：選單列還是靈犀，打出來卻是英文，不說明就像輸入法壞了。
    static let notice = "安全輸入開啟中，暫時只能打英文"

    /// 使用者自己在這個終端機的選單開著「安全鍵盤輸入」：本來就只能打英文，不必提示。只用來決定要不要提示，不能用來
    /// 決定要不要放行：設定關著時，終端機在密碼提示也會自己開安全輸入，和別的程式開的分不出來。測試替換用。
    static var entryEnabled: (_ client: String) -> Bool = { client in
        guard let key = entryKeys[client] else { return false }
        CFPreferencesAppSynchronize(client as CFString)
        return CFPreferencesGetAppBooleanValue(key as CFString, client as CFString, nil)
    }
}
