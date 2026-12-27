package product

// InputMethod 是一種輸入法登記在系統裡的名稱。Kind、Fcitx、IBus、TSF 記在使用者的輸入法清單裡，發布後不能改。
type InputMethod struct {
	Kind   string // 引擎開啟工作階段的種類：zhuyin、cangjie、quick、array、dayi、lingmi、table
	Name   string // 系統輸入法清單上的名稱
	Short  string // 切換提示與選單裡的簡稱；空的時候照鍵盤排列寫「注音」或「拼音」
	Symbol string // 只放得下一個字的地方（IBus 的 symbol）
	Icon   string // 狀態圖示（icons/ 底下的檔名，不含副檔名）
	Fcitx  string // Fcitx5 的輸入法 ID，也是登記檔的檔名
	IBus   string // IBus 的 engine 名稱
	TSF    string // Windows 的 TSF 語言 profile
	Table  bool   // 碼表由使用者匯入（docs/zigen-tables.md），沒有碼表時打不出字
}

// NoTable 是沒有可用的碼表時，外殼在輸入法旁提示一次的文字。各平台外殼用同一句。
func (m InputMethod) NoTable() string {
	if m.Kind == "dayi" {
		return m.Name + "沒有可用的碼表，請到「" + Settings + "」下載"
	}
	return m.Name + "沒有可用的碼表，請到「" + Settings + "」匯入"
}

// IsFcitx：這個 Fcitx5 輸入法 ID 屬於這套產品。
func IsFcitx(id string) bool {
	for _, m := range InputMethods {
		if m.Fcitx == id {
			return true
		}
	}
	return false
}

// IsIBus：這個 IBus engine 屬於這套產品。
func IsIBus(engine string) bool {
	for _, m := range InputMethods {
		if m.IBus == engine {
			return true
		}
	}
	return false
}

// Others 是同一份原始碼的其他產品。移除這一套時，和它們共用的桌面設定（IBus 的元件路徑等）要留著。
func Others() []string {
	var out []string
	for _, id := range []string{"0c", "0c-zigen"} {
		if id != ID {
			out = append(out, id)
		}
	}
	return out
}
