//go:build zigen

package settingsapp

import _ "embed"

// 靈犀字根沒有「輸入習慣」「模型」，也沒有舊版的「輸入設定」要導向（#433）。
var hiddenPages []string

var Pages = []string{"overview", "mode", "candidates", "keyboard", "output", "vocab", "update", "troubleshoot", "about"}

// 圖示由 scripts/make_zigen_icons.py 產生，與 platforms/settings/icons/zigen 的同名檔案相同（測試核對）。
//
//go:embed icon-zigen.png
var icon []byte

//go:embed icon-zigen.ico
var ico []byte
