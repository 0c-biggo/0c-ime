//go:build nativegolden && (linux || darwin || windows)

package nativecheck

// 其他資料包交給 make test-native，用該份字典即時計算答案。
func (p *ipcProbe) packExpected(flags int) ipcExpected {
	p.Helper()
	golden := readPackage0219(p.T)
	if manifestDigest(p.T, p.data) != golden.Data || !golden.matchesEnglish(p.T, p.data) {
		p.Skip("完整資料包與 0.2.19 不同，請用 make test-native 對照")
	}
	var records map[string]ipcRecord
	if err := loadRecorded("IPC_0219", &records); err != nil {
		p.Fatal(err)
	}
	return p.replayIPC(flags, records)
}
