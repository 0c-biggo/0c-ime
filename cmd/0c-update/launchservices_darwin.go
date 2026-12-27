//go:build darwin

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/update"
)

// 每次更新都把舊 0c.app 整包移入 backups/，移動後 LaunchServices 仍記著它，且與新版同一個 bundle ID。
// dev.58 以前各版的 CFBundleVersion 都是 1，系統分不出哪份較新，可能開到備份裡的舊外殼：候選窗回到
// #67 的位置，更新也一直停在「重新登入後生效」（#77）。這裡把備份裡的 App 從 LaunchServices 取消登記；
// 回復時 RollbackMac 把 App 搬回 Input Methods，再由 registerInstalledApp 重新登記。
const lsregister = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

// lsForgotten 記下已取消登記的備份目錄，之後每次背景更新只處理新出現的備份。
// 清理備份（#179）時已刪除的目錄會從紀錄中拿掉，這裡寫回時也只留還在的目錄。
const lsForgotten = update.MacLSForgotten

func backupBundles(dir string) []string {
	var out []string
	for _, pattern := range []string{"*.app", "*.app/Contents/Helpers/*.app", "*.app/Contents/Library/*.app"} {
		m, _ := filepath.Glob(filepath.Join(dir, pattern))
		out = append(out, m...)
	}
	return out
}

// runLSRegister 的最後一個參數是 App 路徑。backups 是符號連結時（例如移到外接磁碟），LaunchServices
// 可能記著解析後的路徑，也可能記著搬移前的連結路徑；兩個都送，連結路徑掃不到時的錯誤（-10814）忽略。
// 任一路徑成功即回傳 true；沒有 lsregister 或全部失敗時回傳 false，呼叫端下次再試。
// 測試替換掉，不登記這台機器的 App。
var runLSRegister = func(args ...string) bool {
	if _, err := os.Stat(lsregister); err != nil || len(args) == 0 {
		return false
	}
	paths := []string{args[len(args)-1]}
	if real, err := filepath.EvalSymlinks(paths[0]); err == nil && real != paths[0] {
		paths = append([]string{real}, paths...)
	}
	ok := false
	for _, path := range paths {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		ok = exec.CommandContext(ctx, lsregister, append(args[:len(args)-1:len(args)-1], path)...).Run() == nil || ok
		cancel()
	}
	return ok
}

// forgetBackupApps 盡力而為：只有該備份裡的 App 都取消登記成功才記為已處理，失敗（逾時、外接磁碟
// 尚未掛上）時下次背景更新再試。
func forgetBackupApps() {
	backups := filepath.Join(basePath(), "backups")
	dirs, err := filepath.Glob(filepath.Join(backups, "macos-*"))
	if err != nil || len(dirs) == 0 {
		return
	}
	marker := filepath.Join(backups, lsForgotten)
	b, _ := os.ReadFile(marker)
	var done []string
	changed := false
	for _, name := range strings.Fields(string(b)) {
		if slices.Contains(dirs, filepath.Join(backups, name)) {
			done = append(done, name)
		} else {
			changed = true // 備份已刪除
		}
	}
	for _, dir := range dirs {
		name := filepath.Base(dir)
		if slices.Contains(done, name) {
			continue
		}
		ok := true
		for _, app := range backupBundles(dir) {
			ok = runLSRegister("-u", app) && ok
		}
		if !ok {
			continue
		}
		done = append(done, name)
		changed = true
	}
	if changed {
		slices.Sort(done)
		_ = os.WriteFile(marker, []byte(strings.Join(done, "\n")+"\n"), 0o600)
	}
}

// forgetStaleShells 把仍在執行的舊外殼所屬的 App（例如 backups 裡已記為處理過、卻仍被系統開啟的副本）
// 從 LaunchServices 取消登記，再登記目前安裝的 App，重新登入後系統改開新版（#98）。
func forgetStaleShells(apps []string) {
	installed := installedApp()
	for _, app := range apps {
		if app == installed {
			continue // 同一路徑的舊執行檔：App 已換新，重新登入即可
		}
		runLSRegister("-u", app)
		for _, nested := range []string{"Contents/Helpers/*.app", "Contents/Library/*.app"} {
			m, _ := filepath.Glob(filepath.Join(app, nested))
			for _, bundle := range m {
				runLSRegister("-u", bundle)
			}
		}
	}
	registerInstalledApp(installed)
}

// registerInstalledApp 讓 LaunchServices 以目前安裝的 App 為準（含內附的設定程式）。
func registerInstalledApp(app string) {
	if app != "" {
		runLSRegister("-f", "-R", app)
		dropKeyboardSettingsCache()
	}
}

// 系統替每個程式各存一份輸入來源的清單（<快取目錄>/<bundle ID>/com.apple.IntlDataCache.le*），程式打開時讀。macOS 15.8.2 實測：
// 安裝或更新 App 之後，沙箱程式的那一份不會重建，要登出再登入才好。在那之前：
//   - 「系統設定 → 鍵盤」的清單裡沒有新加的輸入法，請系統加入時它會打開，卻不詢問「允許」。
//   - 更新前開過的程式（例如「文字編輯」）切不到新加的輸入法，關掉重開也一樣。用 Control＋空白或地球鍵切過去時程式會閃退：
//     系統的切換提示框在那個程式裡查不到這個輸入法，拿到 NULL 照樣 CFRelease（#422，macOS 27.3 還是這樣）。
// 刪掉之後由系統重建，刪除時不會詢問。這是修復輸入來源清單的已知做法（https://help.keyman.com/kb/108）。已經開著的程式另外要重新開啟。

// dropKeyboardSettingsCache 只刪「系統設定 → 鍵盤」的。
func dropKeyboardSettingsCache() { dropInputSourceCaches("com.apple.Keyboard-Settings.extension") }

// dropAllInputSourceCaches 在輸入法變多時（第一次安裝、加入一種）刪每個程式的。
func dropAllInputSourceCaches() { dropInputSourceCaches("*") }

// renewInputSourceCaches 在 App 換好、向系統登記之前呼叫。更新時（first 為 false）只刪還沒有這一版每一種輸入法的：之前安裝時
// 沒清到的，以及更新才多出來的輸入法。系統只比對輸入法資料夾等處的時間，不看清單的內容，重新登入或開機前不會發現。
func renewInputSourceCaches(first bool) {
	if first {
		dropAllInputSourceCaches()
		return
	}
	lists, _ := filepath.Glob(filepath.Join(userCacheDir(), "*", "com.apple.IntlDataCache.le.kbdx"))
	for _, list := range lists {
		b, err := os.ReadFile(list)
		if err == nil && slices.ContainsFunc(product.InputMethods, func(m product.InputMethod) bool { return !bytes.Contains(b, []byte(m.MacMode())) }) {
			dropInputSourceCaches(filepath.Base(filepath.Dir(list)))
		}
	}
}

func dropInputSourceCaches(app string) {
	dir := userCacheDir()
	if !filepath.IsAbs(dir) {
		return
	}
	files, _ := filepath.Glob(filepath.Join(dir, app, "com.apple.IntlDataCache.le*"))
	for _, file := range files {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, product.ID+"-update: 無法清除系統的輸入來源快取：", err)
		}
	}
}

// userCacheDir 是這個帳號的暫存快取目錄（/var/folders/…/C）。測試替換用。
var userCacheDir = func() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "/usr/bin/getconf", "DARWIN_USER_CACHE_DIR").Output()
	return strings.TrimSpace(string(out))
}
