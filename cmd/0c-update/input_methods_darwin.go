package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 靈犀字根的輸入法（#433）由已安裝的 App 自己查詢、加入與移除：系統詢問「要允許…」時寫的是呼叫的程式，要顯示成靈犀字根。

const (
	listMethodsFlag  = "--input-methods"
	addMethodFlag    = "--add-input-method"
	removeMethodFlag = "--remove-input-method"
)

func platformInputMethods() (map[string]bool, error) {
	out, err := inputMethodTool(10*time.Second, listMethodsFlag)
	if err != nil {
		return nil, err
	}
	var added map[string]bool
	if err := json.Unmarshal(out, &added); err != nil {
		return nil, fmt.Errorf("看不懂輸入法的查詢結果：%w", err)
	}
	return added, nil
}

// platformAddInputMethod：App 每送一個要求最多等 20 秒（InputMethodAddition.window），第一次加入要送兩個。加入前重啟輸入法選單的系統程式：它在
// App 更新前就載入了輸入法的名稱，不重讀的話新加入的在選單裡是一列空白（見 inputSourceCheck.reloadMenu；更新後的檢查
// 可能還沒輪到）。
func platformAddInputMethod(kind string) (string, error) {
	added, err := platformInputMethods()
	if err != nil || added[kind] {
		return "", err
	}
	if !inputMenuCurrent() {
		if err := reloadInputMenu(); err != nil {
			fmt.Fprintln(os.Stderr, product.ID+"-update: 無法重新載入輸入法選單：", err)
		}
	}
	dropAllInputSourceCaches()
	old := newSince098(kind) && replaceOldShell()
	out, err := inputMethodTool(90*time.Second, addMethodFlag, kind)
	if err != nil {
		return "", err
	}
	note, err := addMethodNote(out)
	switch {
	case note != "" || err != nil:
	case old:
		note = "已加入，登出再登入後就能使用。"
	case keepsOldMethods(macVersion()) && !loggedInSinceInstall():
		note = "按 Control＋空白切換。先前就開著的程式切不到的話，重新開啟就好。"
	}
	return note, err
}

// keepsOldMethods：這一版 macOS 上，安裝前就開著的程式不會重讀輸入法清單（見 dropInputSourceCaches），要重新開啟。15.8.2 實測如此；
// 27.2.1 會自己重讀。26 沒有實測，它的快取在更新後也沒有重建，照舊版處理。看不出版本時不提醒。
func keepsOldMethods(version string) bool {
	major, err := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	return err == nil && major <= 26
}

// 測試替換用。
var (
	macVersion = func() string {
		version, _ := syscall.Sysctl("kern.osproductversion")
		return version
	}
	loggedInSinceInstall = func() bool {
		receipt, err := readMacReceiptFile(receiptPath())
		if err != nil {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		session, _ := macAquaSession(ctx)
		crossed, _ := macShellBoundary(receiptPath(), receipt.Version, session, macBootTime())
		return crossed
	}
)

// reloadInputMenu 測試替換用：不重啟這台機器的輸入法選單。
var reloadInputMenu = restartTextInputMenuAgent

// macRemoved：收據記著 App 已經解除安裝。安裝、回復會改寫收據，要在那之前查。
func macRemoved() bool {
	r, err := readMacReceiptFile(receiptPath())
	return err == nil && r != nil && !r.Active
}

// showRestoredMethods 在解除安裝後又裝回來時重新載入輸入法選單。選單在解除安裝時重讀過一次，這時已加入的輸入法再裝回來，
// 系統不通知它：設定程式顯示已加入，選單裡卻沒有，要登出再登入才出現（macOS 27.2.1）。
func showRestoredMethods(removed bool) {
	if !removed {
		return
	}
	if err := reloadInputMenu(); err != nil {
		fmt.Println("選單列沒有" + product.Methods + "的話，登出再登入就會出現。")
	}
}

// addMethodNote：out 是 App 的輸出。
func addMethodNote(out []byte) (string, error) {
	var r struct {
		Added        bool `json:"added"`
		SettingsOpen bool `json:"settings_open"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return "", fmt.Errorf("看不懂加入輸入法的結果：%w", err)
	}
	switch {
	case r.Added:
		return "", nil
	case r.SettingsOpen:
		// 「系統設定」開著時系統不跳詢問，也不回報錯誤（macOS 27.2.1）。
		return "請先關閉「系統設定」，再加入一次。", nil
	}
	return "請在系統的詢問中按「允許」。沒看到詢問的話，先關閉「系統設定」再加入一次。", nil
}

// helperAddsMethods：這個 0c 執行檔認得這兩個參數。更早的 0c 會把不認得的參數當成輸入法程式啟動，不能呼叫。
// 只找 addMethodFlag：Swift 把 15 bytes 以內的字串（listMethodsFlag）直接編進指令，執行檔裡找不到。
func helperAddsMethods(binary []byte) bool { return bytes.Contains(binary, []byte(addMethodFlag)) }

// installedMethods 是 tool 這個 0c 提供幾種可以加入的輸入法；只有一種（靈犀注音）時是 0，不必重讀輸入法選單。
func installedMethods(tool string) int {
	if len(inputMethodNames) < 2 {
		return 0
	}
	if b, err := os.ReadFile(tool); err != nil || !helperAddsMethods(b) {
		return 0
	}
	return len(inputMethodNames)
}

// inputMethodTool 執行 App 內附的 0c。
func inputMethodTool(timeout time.Duration, flag string, args ...string) ([]byte, error) {
	app := installedApp()
	tool := update.MacShell(app)
	binary, err := os.ReadFile(tool)
	if err != nil {
		return nil, fmt.Errorf("找不到已安裝的"+product.Name+"：%w", err)
	}
	if !helperAddsMethods(binary) {
		return nil, errors.New("目前安裝的版本不能選擇輸入法，請先更新")
	}
	// 0.9.8 只能加入。
	if flag == removeMethodFlag && !bytes.Contains(binary, []byte(removeMethodFlag)) {
		return nil, errors.New("目前安裝的版本不能移除輸入法，請先更新")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, append([]string{flag, app}, args...)...)
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("系統的輸入方式設定沒有回應，請稍後再試")
	}
	if err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return nil, errors.New(message)
		}
		return nil, err
	}
	return out, nil
}

// platformRemoveInputMethod：macOS 通常不讓程式改啟用清單，這時 App 打開系統設定的清單，輸出要按哪裡（InputMethodRemoval）。
func platformRemoveInputMethod(kind string) (string, error) {
	out, err := inputMethodTool(30*time.Second, removeMethodFlag, kind)
	return strings.TrimSpace(string(out)), err
}
