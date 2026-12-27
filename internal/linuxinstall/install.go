//go:build linux

package linuxinstall

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// kv／ordered：依加入順序寫出的 JSON 物件（收據與 transaction.json 的欄位順序與舊版 install.py 相同）。
type kv struct {
	k string
	v any
}
type ordered []kv

func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.k)
		b.Write(k)
		b.WriteByte(':')
		v, err := json.Marshal(e.v)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// pyJSON 是 json.dumps(v, indent=2) + "\n"。
func pyJSON(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func jsonString(s string) (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}

func rel(home, p string) string {
	r, err := filepath.Rel(home, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

// firstInstall：沒有更早的 0c 或 zuin 安裝，換不到任何正在使用的檔案，桌面可以繼續執行。
func firstInstall(home string) bool {
	paths := []string{receiptPath}
	for _, name := range product.LinuxServers {
		paths = append(paths, ".local/bin/"+name)
	}
	for _, name := range product.LinuxShells {
		paths = append(paths, ".local/lib/fcitx5/"+name)
	}
	return !slices.ContainsFunc(paths, func(p string) bool { return exists(filepath.Join(home, p)) })
}

// readReceipt 讀安裝收據（保留所有欄位）；沒有收據時回傳 nil。
func readReceipt(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r map[string]any
	if err = json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("%s：%v", path, err)
	}
	return r, nil
}

type target struct {
	src, dst string
}

// Install 把已驗證的套件裝進 home，回傳這次的備份目錄。
//
// 舊檔先複製到備份，再逐檔以同目錄改名原子取代；任何一步失敗都把已換的檔案放回原狀再回報錯誤。收據最後才寫，
// 中途被中斷（斷電、被殺）時收據仍是舊版本：更新器會再試一次完整安裝，排程用的穩定副本也還是原本那一份。
func Install(bundle, home string, r *Release) (string, error) {
	home = realpath(home)
	var targets []target
	for _, p := range payload {
		d, err := destination(home, p.dst)
		if err != nil {
			return "", err
		}
		targets = append(targets, target{p.src, d})
	}
	var old []string
	for _, l := range legacy {
		d, err := destination(home, l)
		if err != nil {
			return "", err
		}
		old = append(old, d)
	}
	for _, p := range optional {
		d, err := destination(home, p.dst)
		if err != nil {
			return "", err
		}
		if isFile(filepath.Join(bundle, p.src)) {
			targets = append(targets, target{p.src, d})
		} else {
			old = append(old, d)
		}
	}
	receipt, err := destination(home, receiptPath)
	if err != nil {
		return "", err
	}
	// 只在套件帶齊自有圖示時套用；舊套件與降版維持既有介面設定。
	var iconConfigs []change
	allIcons := true
	for _, p := range statusIcons {
		if !isFile(filepath.Join(bundle, p.src)) {
			allIcons = false
		}
	}
	if allIcons {
		if iconConfigs, err = statusIconConfigChanges(home); err != nil {
			return "", err
		}
	}
	spacingSrc := filepath.Join(bundle, kimpanelSpacing)
	var spacing []change
	var spacingBytes []byte
	if isFile(spacingSrc) {
		if spacingBytes, err = os.ReadFile(spacingSrc); err != nil {
			return "", err
		}
		text, err := decodeUTF8(spacingBytes, spacingSrc)
		if err != nil {
			return "", err
		}
		if spacing, err = kimpanelSpacingChanges(home, &text, true); err != nil {
			return "", err
		}
	} else {
		var installed map[string]any
		if isFile(receipt) {
			if installed, err = readReceipt(receipt); err != nil {
				return "", err
			}
		}
		snippet, owned, err := ownedKimpanelSnippet(home, installed)
		if err != nil {
			return "", err
		}
		if owned {
			if spacing, err = kimpanelSpacingChanges(home, &snippet, false); err != nil {
				return "", err
			}
		}
		record, err := destination(home, kimpanelRecord)
		if err != nil {
			return "", err
		}
		old = append(old, record)
	}
	configChanges := append(append([]change{}, iconConfigs...), spacing...)
	if spacingBytes != nil {
		record, err := destination(home, kimpanelRecord)
		if err != nil {
			return "", err
		}
		configChanges = append(configChanges, change{record, kimpanelRecordBody(spacingBytes)})
	}
	// 舊套件的 addon 設定同樣改寫，降版也不必再靠 FCITX_ADDON_DIRS；套件裡的 environment.conf 不再安裝。
	rawConf, err := os.ReadFile(filepath.Join(bundle, addonConfSrc))
	if err != nil {
		return "", err
	}
	generatedConf, err := addonConf(rawConf, home)
	if err != nil {
		return "", err
	}
	envChange, err := addonEnvChange(home)
	if err != nil {
		return "", err
	}
	if envChange != nil && envChange.content == nil {
		old = append(old, envChange.path)
	} else if envChange != nil {
		configChanges = append(configChanges, *envChange)
	}
	neuralSrc := filepath.Join(bundle, "neural")
	neuralDst := ""
	if isDir(neuralSrc) {
		if neuralDst, err = treeDestination(home, neuralDir); err != nil {
			return "", err
		}
	}
	checks := make([]string, 0, len(targets)+1)
	for _, t := range targets {
		checks = append(checks, t.dst)
	}
	if neuralDst != "" {
		checks = append(checks, neuralDst)
	}
	for _, t := range checks {
		if isRelativeTo(realpath(t), realpath(bundle)) {
			return "", fmt.Errorf("安裝目標不接受符號連結：%s 指到套件目錄 %s", t, bundle)
		}
	}

	if product.Zigen {
		base := filepath.Join(home, managedDir)
		if err := zigen.PreserveDayi(base, filepath.Join(base, "data"), filepath.Join(bundle, "data")); err != nil {
			return "", err
		}
	}
	backups := filepath.Join(home, backupsDir)
	if _, err = destination(home, backupsDir+"/placeholder"); err != nil {
		return "", err
	}
	if err = os.MkdirAll(backups, 0o777); err != nil {
		return "", err
	}
	backup, err := mkdtemp(backups, "0c-install-")
	if err != nil {
		return "", err
	}
	for _, s := range []struct{ store, saved string }{{userStore, savedUser}, {vocabStore, savedVocab}} {
		p, err := destination(home, s.store)
		if err != nil {
			return "", err
		}
		if exists(p) {
			if err = mkdirMode(filepath.Join(backup, filepath.Dir(s.saved)), 0o700); err != nil {
				return "", err
			}
			if err = copyFile(p, filepath.Join(backup, s.saved)); err != nil {
				return "", err
			}
		}
	}
	previous := map[string]string{}
	saveList := make([]string, 0)
	for _, t := range targets {
		saveList = append(saveList, t.dst)
	}
	saveList = append(append(saveList, old...), receipt)
	for _, c := range configChanges {
		saveList = append(saveList, c.path)
	}
	for _, dst := range saveList {
		if !exists(dst) {
			continue
		}
		saved := filepath.Join(backup, rel(home, dst))
		if err = os.MkdirAll(filepath.Dir(saved), 0o777); err != nil {
			return "", err
		}
		if err = copyFile(dst, saved); err != nil {
			return "", err
		}
		previous[dst] = saved
	}

	var applied []string
	movedNeural, placedNeural, staged := "", false, ""
	neuralBefore, neuralAfter := "", ""
	undo := func() {
		for i := len(applied) - 1; i >= 0; i-- {
			dst := applied[i]
			if saved, ok := previous[dst]; ok {
				if e := atomicCopy(saved, dst); e != nil {
					fmt.Fprintf(stderr, "還原 %s 失敗：%v\n", dst, e)
				}
			} else {
				os.Remove(dst)
			}
		}
		if placedNeural {
			removeTree(neuralDst)
		}
		if movedNeural != "" && exists(movedNeural) {
			os.Rename(movedNeural, neuralDst)
		}
	}
	defer func() {
		if staged != "" {
			removeTree(staged)
		}
	}()
	err = func() error {
		for _, t := range targets {
			if t.src == addonConfSrc {
				stagedFile := filepath.Join(backup, "new-"+filepath.Base(t.dst))
				if err := os.WriteFile(stagedFile, generatedConf, 0o666); err != nil {
					return err
				}
				if err := copyMode(filepath.Join(bundle, t.src), stagedFile); err != nil {
					return err
				}
				if err := atomicCopy(stagedFile, t.dst); err != nil {
					return err
				}
			} else if err := atomicCopy(filepath.Join(bundle, t.src), t.dst); err != nil {
				return err
			}
			applied = append(applied, t.dst)
		}
		for _, c := range configChanges {
			replacement := filepath.Join(backup, "new-"+filepath.Base(c.path))
			if err := os.WriteFile(replacement, c.content, 0o666); err != nil {
				return err
			}
			if saved, ok := previous[c.path]; ok {
				if err := copyMode(saved, replacement); err != nil {
					return err
				}
			}
			if err := atomicCopy(replacement, c.path); err != nil {
				return err
			}
			applied = append(applied, c.path)
		}
		for _, dst := range old {
			applied = append(applied, dst)
			if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if neuralDst != "" {
			var err error
			if staged, err = mkdtemp(filepath.Dir(neuralDst), ".neural-"); err != nil {
				return err
			}
			if err = copyTree(neuralSrc, filepath.Join(staged, "neural")); err != nil {
				return err
			}
			if neuralAfter, err = treeDigest(filepath.Join(staged, "neural")); err != nil {
				return err
			}
			src, err := treeDigest(neuralSrc)
			if err != nil {
				return err
			}
			if neuralAfter != src {
				return fmt.Errorf("神經模型目錄複製後內容不符")
			}
			if exists(neuralDst) {
				moved := filepath.Join(backup, neuralDir)
				if err = os.MkdirAll(filepath.Dir(moved), 0o777); err != nil {
					return err
				}
				if neuralBefore, err = treeDigest(neuralDst); err != nil {
					return err
				}
				if err = rename(neuralDst, moved); err != nil {
					return err
				}
				movedNeural = moved
			}
			if err = rename(filepath.Join(staged, "neural"), neuralDst); err != nil {
				return err
			}
			placedNeural = true
		}
		files := ordered{}
		for _, t := range targets {
			d, err := digest(t.dst)
			if err != nil {
				return err
			}
			files = append(files, kv{rel(home, t.dst), d})
		}
		if placedNeural {
			files = append(files, kv{neuralDir, neuralAfter})
		}
		body, err := pyJSON(ordered{{"version", r.Version}, {"files", files}, {"backup", backup}, {"active", true}})
		if err != nil {
			return err
		}
		newReceipt := filepath.Join(backup, "new-receipt.json")
		if err = os.WriteFile(newReceipt, body, 0o666); err != nil {
			return err
		}
		if err = atomicCopy(newReceipt, receipt); err != nil {
			return err
		}
		applied = append(applied, receipt)
		preference := map[string]bool{}
		for _, c := range iconConfigs {
			preference[c.path] = true
		}
		spaced := map[string]bool{}
		for _, c := range spacing {
			spaced[c.path] = true
		}
		transaction := ordered{}
		seen := map[string]int{}
		for _, dst := range applied {
			var before, after any
			if saved, ok := previous[dst]; ok {
				if before, err = digest(saved); err != nil {
					return err
				}
			}
			if exists(dst) {
				if after, err = digest(dst); err != nil {
					return err
				}
			}
			entry := ordered{{"before", before}, {"after", after}}
			if preference[dst] {
				entry = append(entry, kv{"preference", "PreferTextIcon"})
			}
			if spaced[dst] {
				entry = append(entry, kv{"kimpanel_spacing", true})
			}
			key := rel(home, dst)
			if i, dup := seen[key]; dup { // 與 Python 的 dict 相同：同一個路徑只留一項（值是最後一次）
				transaction[i].v = entry
				continue
			}
			seen[key] = len(transaction)
			transaction = append(transaction, kv{key, entry})
		}
		if placedNeural {
			var before any
			if movedNeural != "" {
				before = neuralBefore
			}
			transaction = append(transaction, kv{neuralDir, ordered{{"before", before}, {"after", neuralAfter}, {"tree", true}}})
		}
		body, err = pyJSON(transaction)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(backup, "transaction.json"), body)
	}()
	if err != nil {
		undo()
		return "", err
	}
	refreshStableUpdater(bundle, home)
	return backup, nil
}

// 可在測試中替換以注入失敗（Python 測試以 patch 做同樣的事）。
var (
	rename    = os.Rename
	writeFile = func(path string, data []byte) error { return os.WriteFile(path, data, 0o666) }
)

func mkdirMode(path string, mode os.FileMode) error {
	if err := os.Mkdir(path, mode); err != nil && !os.IsExist(err) {
		return err
	}
	return nil
}

// pruneBackups 在安裝成功後只留這次的備份 keep（收據 backup 指到的那一份），刪掉更早的安裝備份（#179）。
//
// 每份備份都含整個舊的神經模型目錄（約 500 MB），以前從不刪，越積越多。回復（0c-update rollback、更新器核對失敗時的
// 自動回復）只用收據記錄的這一份；macOS、Windows 也只保留上一版。備份目錄是符號連結時照舊拒絕，什麼都不刪；只刪自己命名
// 格式、真正的目錄；刪除失敗只警告，不影響安裝結果。
func pruneBackups(home, keep string) []string {
	backups, err := treeDestination(home, backupsDir)
	var entries []os.DirEntry
	if err == nil && isDir(backups) {
		entries, err = os.ReadDir(backups)
	}
	if err != nil {
		fmt.Fprintf(stderr, "警告：沒有清理舊備份（%v）\n", err)
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var removed []string
	for _, name := range names {
		if name == filepath.Base(keep) || !installBackup.MatchString(name) {
			continue
		}
		entry := filepath.Join(backups, name)
		if isSymlink(entry) || !isDir(entry) {
			continue
		}
		if err := removeTree(entry); err != nil {
			fmt.Fprintf(stderr, "警告：舊備份暫不刪除 %s：%v\n", entry, err)
			continue
		}
		removed = append(removed, entry)
	}
	return removed
}

// iconFiles 是家目錄 hicolor 主題裡自有圖示（0c-*）的雜湊。
func iconFiles(home string) map[string]string {
	root := filepath.Join(home, iconTheme)
	out := map[string]string{}
	if !isDir(root) || isSymlink(root) {
		return out
	}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "0c-") || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if h, err := digest(p); err == nil {
			out[rel(root, p)] = h
		}
		return nil
	})
	return out
}

// refreshKDEIcons 通知目前工作階段的 KIconLoader 重新掃描圖示目錄（#227）。
//
// KDE 在載入主題時記住當時存在的目錄，首次安裝才建立的 scalable/status 不會因 touch hicolor 被加入。使用與
// KIconLoader::emitChange 相同的廣播；不啟動桌面服務、不改主題。安裝到別的 --home 或沒有工作階段匯流排時，
// 不影響目前使用者的桌面。
func refreshKDEIcons(home string) bool {
	if !sameHome(home) || getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return false
	}
	if which("busctl") {
		out, err := run(3*time.Second, "busctl", "--user", "emit", "/KIconLoader", "org.kde.KIconLoader", "iconChanged", "i", "0")
		return err == nil && out.Code == 0
	}
	if which("dbus-send") {
		out, err := run(3*time.Second, "dbus-send", "--session", "--type=signal", "/KIconLoader", "org.kde.KIconLoader.iconChanged", "int32:0")
		return err == nil && out.Code == 0
	}
	return false
}

// refreshIconTheme：自有圖示有增刪改時，讓登入中的 GNOME Shell／KDE 重讀圖示主題。
//
// GNOME Shell 只在應用程式清單變動時、依 hicolor 目錄本身的時間判斷要不要重讀；只換 scalable/status 裡的檔案，
// 工作階段會一直沿用登入時的結果。兩個目錄都更新時間，就不必重新登入。
func refreshIconTheme(home string, before map[string]string) bool {
	after := iconFiles(home)
	if len(after) == len(before) {
		same := true
		for k, v := range after {
			if before[k] != v {
				same = false
			}
		}
		if same {
			return false
		}
	}
	now := time.Now()
	for _, relative := range []string{iconTheme, applicationsDir} {
		p := filepath.Join(home, relative)
		if isDir(p) && !isSymlink(p) {
			os.Chtimes(p, now, now) // 只影響登入中的桌面何時換圖，不影響安裝結果
		}
	}
	refreshKDEIcons(home)
	return true
}

// updaterSelftest：新版 0c-update 換上穩定副本前的自我測試（#293）：
// 結束碼 0 通過、75 是連不上索引等環境問題、其他是失敗。只有通過才換。
func updaterSelftest(updater string) (bool, string) {
	out, err := run(120*time.Second, updater, "selftest", "-json")
	switch {
	case err != nil:
		return false, fmt.Sprintf("無法執行：%v", err)
	case out.Code == 0:
		return true, ""
	case out.Code == selftestTemporary:
		return false, "連不上更新索引等環境問題"
	}
	return false, fmt.Sprintf("結束碼 %d", out.Code)
}

// refreshStableUpdater 讓排程與選單用的 0c-update（穩定副本）跟上這次安裝的版本。
//
// 自動更新由舊版更新器代為執行安裝，更新器建立排程時只會把「自己」複製成穩定副本，副本就永遠停在舊版：新版才有的子命令
// 舊副本不認得。這裡跑的是新套件的程式碼，所以升級時也能換掉舊副本。沒有排程（沒有穩定副本）就不建立；失敗不影響安裝，
// 但會警告。穩定副本由更新器管理，核心更新也會換它，所以不放進收據與交易；它只往新版走。
func refreshStableUpdater(bundle, home string) bool {
	stable, err := destination(realpath(home), StableUpdater)
	if err == nil {
		newUpdater := filepath.Join(bundle, "bin/"+product.ID+"-update")
		if !isFile(stable) {
			return false
		}
		var a, b string
		if a, err = digest(stable); err == nil {
			if b, err = digest(newUpdater); err == nil && a == b {
				return false
			}
		}
		if err == nil {
			if passed, detail := updaterSelftest(newUpdater); !passed {
				fmt.Fprintf(stderr, "警告：新版 "+product.ID+"-update 沒有通過自我測試（%s），排程用的 "+product.ID+"-update 保留原本的；之後的背景更新會再試。\n", detail)
				return false
			}
			if err = atomicCopy(newUpdater, stable); err == nil {
				err = os.Chmod(stable, 0o700)
			}
		}
		if err == nil {
			return true
		}
	}
	fmt.Fprintf(stderr, "警告：排程用的 "+product.ID+"-update 沒有換成新版（%v）。可執行 ~/.local/bin/"+product.ID+"-update schedule install 補上。\n", err)
	return false
}

// afterInstall：使用者直接執行安裝工具時，請剛裝好的 0c-update 做一行安裝裝完後的步驟（#276）。
//
// 自動更新排程與應用程式選單的「靈犀注音設定」都由 0c-update 在安裝後建立（afterInstall，與 Windows、macOS 同一套核對），
// 經過 0c-update 的安裝與自動更新都會做；使用者自己執行安裝工具時沒有人做。由 0c-update 執行時（ZC_UPDATER）交給它；
// 裝到別的 --home、或測試環境（ZC_NO_SCHEDULE）時不碰目前使用者的排程與選單。失敗不影響安裝。
func afterInstall(home string) bool {
	if getenv("ZC_UPDATER") == "1" || getenv("ZC_MANAGED_RELOAD") == "1" || getenv("ZC_NO_SCHEDULE") != "" {
		return false
	}
	if !sameHome(home) {
		return false
	}
	updater := filepath.Join(home, lookup(payload, "bin/"+product.ID+"-update"))
	if !isFile(updater) {
		return false
	}
	out, err := run(60*time.Second, updater, "after-install")
	return err == nil && out.Code == 0
}
