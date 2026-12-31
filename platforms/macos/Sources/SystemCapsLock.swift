import IOKit.hidsystem

/// #477：直接解除鎖定，不合成 Caps Lock 按鍵（短按可能由 macOS 切換輸入來源）。
enum SystemCapsLock {
    static var isOn: Bool? { state(turnOff: false) }
    static func turnOff() -> Bool { state(turnOff: true) == false }

    /// 讀不到、寫入失敗或讀回來仍鎖定，都不能當作已關閉。
    private static func state(turnOff: Bool) -> Bool? {
        let service = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching(kIOHIDSystemClass))
        guard service != IO_OBJECT_NULL else { return nil }
        defer { IOObjectRelease(service) }
        var connection = io_connect_t()
        guard IOServiceOpen(service, mach_task_self_, UInt32(kIOHIDParamConnectType), &connection) == KERN_SUCCESS else { return nil }
        defer { IOServiceClose(connection) }
        let selector = Int32(kIOHIDCapsLockState)
        var on = false
        guard IOHIDGetModifierLockState(connection, selector, &on) == KERN_SUCCESS else { return nil }
        if turnOff && on {
            guard IOHIDSetModifierLockState(connection, selector, false) == KERN_SUCCESS,
                  IOHIDGetModifierLockState(connection, selector, &on) == KERN_SUCCESS else { return nil }
        }
        return on
    }
}
