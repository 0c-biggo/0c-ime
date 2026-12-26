package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// commandNames 是用法列出的命令；notInProduct 的不列。
var commandNames = []string{"status", "settings", "profile", "set", "models", "vocab", "api", "personal", "input-methods", "tables", "open-settings", "engine", "auto", "finish", "mode", "pause", "resume", "snooze", "schedule", "verify", "check", "notes", "download", "download-now", "apply", "install", "rollback", "uninstall", "bundle"}

// notInProduct 回報這套輸入法沒有的命令，執行時和打錯字一樣回「未知命令」。靈犀字根沒有輸入習慣、模型、自訂詞彙、
// 本機 API 與學習資料；靈犀注音只有一種輸入法，安裝時就加好了，不用 input-methods（#433），也不能匯入碼表（tables，#463）。
func notInProduct(command string) bool {
	if product.Zigen {
		return slices.Contains([]string{"profile", "models", "vocab", "api", "personal"}, command)
	}
	return command == "input-methods" || command == "tables"
}

func usage() string {
	names := slices.DeleteFunc(slices.Clone(commandNames), notInProduct)
	return "用法：" + product.ID + "-update " + strings.Join(names, "|") + " [選項]"
}

// productView 是契約裡的「這是哪一套輸入法」：設定程式的名稱、品牌與命令列範例都從這裡取。
type productView struct {
	ID       string `json:"id"`       // 0c、0c-zigen；命令列的更新器是 <id>-update
	Name     string `json:"name"`     // 靈犀注音、靈犀字根
	Settings string `json:"settings"` // 設定程式的名稱
}

var thisProduct = productView{ID: product.ID, Name: product.Name, Settings: product.Settings}

// listItems 是靈犀字根的 settings 文字輸出：每一項一行，值與設定程式上的名稱、說明。
func listItems(w io.Writer, r settings.Report, path string) {
	fmt.Fprintf(w, "設定檔：%s\n", r.Path)
	if r.Path != path {
		fmt.Fprintf(w, "下次修改儲存至：%s\n", path)
	}
	for _, it := range r.Settings.Items() {
		fmt.Fprintf(w, "%s=%s（%s：%s可用 %s）\n", it.Key, it.Value, it.Label, it.Description, strings.Join(it.Values, "、"))
	}
}

// itemsUsage 是靈犀字根的 set 用法，從項目清單產生。
func itemsUsage() string {
	keys := settings.Keys()
	var names []string
	for key := range keys {
		names = append(names, key)
	}
	slices.Sort(names)
	var b strings.Builder
	for i, key := range names {
		if i > 0 {
			b.WriteString("、")
		}
		b.WriteString("set " + key + " " + keys[key])
	}
	return "用法：" + product.ID + "-update " + b.String() + " [鍵 值 ...] [-apply] [-notify] [-json] [-repair]"
}
