//go:build !zigen

package settingsapp

import _ "embed"

// hiddenPages 是可以開、但沒列進用法的頁面：0.2.0 的「我的詞彙」（#125），以及 0.2.5 拆成三頁前的「輸入設定」
// （input，#207；照樣傳給設定程式，由它導到「中英切換」，舊版設定程式照舊開輸入設定）。舊版設定程式不認得時開總覽。
var hiddenPages = []string{"vocab", "input"}

// Pages 是可以指定開啟的頁面；不認得的名稱開總覽。mode、candidates、keyboard 是「中英切換」「選字」「鍵盤與符號」（#207）。
var Pages = []string{"overview", "styles", "mode", "candidates", "keyboard", "output", "update", "troubleshoot", "about", "models"}

// icon 與 platforms/settings/icons/128x128.png 相同（測試核對）；寫到使用者的圖示目錄，
// 應用程式選單、Dock 與切換視窗才會顯示品牌圖示。
//
//go:embed icon.png
var icon []byte

// ico 是品牌圖示的 ico 檔（16–256 px），與 platforms/settings/icons/icon.ico 相同（測試核對）。
//
//go:embed icon.ico
var ico []byte
