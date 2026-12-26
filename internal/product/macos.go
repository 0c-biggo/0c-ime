package product

// macModes 是各種輸入法在 macOS 的輸入模式 ID，接在 App 的識別碼後面。記在使用者的輸入方式清單裡，發布後不能改。
var macModes = map[string]string{"zhuyin": "Bopomofo", "cangjie": "Cangjie", "quick": "Quick", "lingmi": "Lingmi", "table": "Table", "array": "Array", "dayi": "Dayi"}

// MacMode 是這種輸入法的輸入模式 ID（Info.plist 的 ComponentInputModeDict）。
func (m InputMethod) MacMode() string { return MacBundle + "." + macModes[m.Kind] }
