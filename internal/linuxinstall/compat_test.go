//go:build linux

package linuxinstall

// 與 0.2.18 的 install.py（testdata/install_0218.py，就是 #412 以前出貨的那一支，安裝與回復邏輯與改寫前的
// scripts/install_package.py 相同）逐位元組對照：
//
//   - 同一個情境分別由 Python 與 Go 執行，結果的家目錄、備份目錄與交易紀錄要一樣（只差備份目錄的亂數名稱）；
//   - 一方建立的備份由另一方回復、移除：舊版建立的備份新版讀得懂；新版建立的備份在回復到舊版後，舊版的
//     tools/install.py 也讀得懂（#412 驗收的相容性限制）。
//
// 需要 python3（3.9 以上）；沒有時略過。

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func needPython(t *testing.T) string {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("需要 python3 才能與 0.2.18 的 install.py 對照")
	}
	return py
}

// pyOps 以 0.2.18 的 install.py 依序執行 ops（["install", bundle, home]、["rollback", home, backup, restoreUser]、
// ["uninstall", home]），回傳每一步的結果（備份目錄、另存目錄或保留的檔案）。
func pyOps(t *testing.T, home string, ops ...[]any) []any {
	t.Helper()
	py := needPython(t)
	script := `
import json, sys, pathlib
sys.path.insert(0, sys.argv[1])
import install_0218 as i
out = []
for op in json.loads(sys.argv[2]):
    if op[0] == "install":
        bundle, home = pathlib.Path(op[1]), pathlib.Path(op[2])
        out.append(str(i.install(bundle, home, json.loads((bundle / "release.json").read_text()))))
    elif op[0] == "rollback":
        kept = i.rollback(pathlib.Path(op[1]), pathlib.Path(op[2]), op[3])
        out.append(str(kept) if kept else None)
    elif op[0] == "uninstall":
        out.append(i.uninstall(pathlib.Path(op[1]).resolve()))
print(json.dumps(out))
`
	raw, err := json.Marshal(ops)
	must(t, err)
	cmd := exec.Command(py, "-I", "-B", "-c", script, filepath.Join(repoRoot(t), "internal/linuxinstall/testdata"), string(raw))
	// 不是目前使用者：Python 版不碰這台機器的 gsettings、systemd 與 KDE。
	cmd.Env = []string{"HOME=" + filepath.Join(filepath.Dir(home), "someone-else"), "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if e, ok := err.(*exec.ExitError); ok {
			stderr = string(e.Stderr)
		}
		t.Fatalf("0.2.18 install.py：%v\n%s", err, stderr)
	}
	var results []any
	must(t, json.Unmarshal(out, &results))
	return results
}

// goOps 以 Go 版執行同樣的 ops。
func goOps(t *testing.T, ops ...[]any) []any {
	t.Helper()
	var results []any
	for _, op := range ops {
		switch op[0] {
		case "install":
			bundle, home := op[1].(string), op[2].(string)
			r, err := Verify(bundle)
			must(t, err)
			backup, err := Install(bundle, home, r)
			must(t, err)
			results = append(results, backup)
		case "rollback":
			kept, err := Rollback(op[1].(string), op[2].(string), op[3].(bool))
			must(t, err)
			if kept == "" {
				results = append(results, nil)
			} else {
				results = append(results, kept)
			}
		case "uninstall":
			retained, err := Uninstall(realpath(op[1].(string)))
			must(t, err)
			list := []any{}
			for _, r := range retained {
				list = append(list, r)
			}
			results = append(results, list)
		}
	}
	return results
}

// richScenario 在 root 建立一個舊安裝與一個帶齊各種檔案的新套件：舊 zuin 檔案、引擎指標、單色圖示、使用者介面設定、
// Kimpanel、舊版的 addon 搜尋路徑、自訂詞彙、神經模型目錄（含排序容易出錯的檔名）、英文資料包與選用程式。
func richScenario(t *testing.T, root string) (bundle, home string) {
	t.Helper()
	bundle, home = filepath.Join(root, "bundle"), filepath.Join(root, "home")
	write := func(path, content string, mode os.FileMode) {
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(content), mode))
		must(t, os.Chmod(path, mode))
	}
	for _, p := range payload {
		mode := os.FileMode(0o644)
		if strings.HasPrefix(p.src, "bin/") {
			mode = 0o755
		}
		write(filepath.Join(bundle, p.src), "new "+p.src, mode)
	}
	write(filepath.Join(bundle, "install.py"), "new install.py", 0o644)
	conf, err := os.ReadFile(filepath.Join(repoRoot(t), "platforms/linux-fcitx5/0c-addon.conf"))
	must(t, err)
	write(filepath.Join(bundle, addonConfSrc), string(conf), 0o644)
	for _, name := range []string{"bin/0c-settings", "bin/0c-ibus", "bin/0c-mcp"} {
		write(filepath.Join(bundle, name), "new "+name, 0o755)
	}
	for _, p := range statusIcons {
		write(filepath.Join(bundle, p.src), "<svg>"+p.src+"</svg>", 0o644)
	}
	spacing, err := os.ReadFile(filepath.Join(repoRoot(t), "platforms/linux-fcitx5/kimpanel-spacing.js"))
	must(t, err)
	write(filepath.Join(bundle, kimpanelSpacing), string(spacing), 0o644)
	for _, name := range []string{"words.bin", "bigram.bin", "manifest.json", "NOTICE.txt"} {
		write(filepath.Join(bundle, "data/english", name), "english "+name, 0o644)
	}
	// 神經模型：Python 依路徑元件排序，"select/x" 排在 "select-b" 與 "select.c" 之前（整串字串比較則相反）。
	for _, name := range []string{"0c-neural", "select/model.qsel", "select/manifest.json", "select-b/x", "select.c", "Z/upper", "a b/space"} {
		mode := os.FileMode(0o644)
		if name == "0c-neural" {
			mode = 0o755
		}
		write(filepath.Join(bundle, "neural", name), "model "+name, mode)
	}
	files := map[string]string{}
	filepath.WalkDir(bundle, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			h, _ := digest(p)
			files[rel(bundle, p)] = h
		}
		return nil
	})
	raw, _ := json.Marshal(map[string]any{"schema": 1, "product": "0c", "version": "0.2.19", "channel": "public-beta", "machine": "x86_64", "files": files})
	write(filepath.Join(bundle, "release.json"), string(raw), 0o644)

	// 家目錄：0.1.0-dev.15 以前的 zuin 安裝留下的檔案、核心更新的引擎指標、使用者的介面設定與 Kimpanel。
	h := func(relative string) string { return filepath.Join(home, relative) }
	write(h(userStore), "private learning", 0o600)
	write(h(vocabStore), `{"words":[]}`, 0o600)
	write(h(".local/bin/zuin-server"), "old zuin engine", 0o755)
	write(h(".local/lib/fcitx5/libzuin.so"), "old zuin shell", 0o644)
	write(h(".local/share/fcitx5/addon/zuin.conf"), "[Addon]\nLibrary=libzuin\n", 0o644)
	write(h(pointerPath), `{"directory": "versions/old", "version": "0.1.0-dev.1"}`, 0o644)
	for _, p := range legacyStatusIcons {
		write(h(p.dst), "<svg>mono</svg>", 0o644)
	}
	write(h(classicUI), "# 使用者註解\r\nTheme=dark\r\n\r\n[Behavior]\r\nPreferTextIcon=True\r\n", 0o600)
	write(h(kimpanelIndicator), "class Indicator {\n    _setIcon(property) {\n        this.mainIcon.gicon = property.icon;\n    }\n}\n", 0o644)
	write(h(addonEnv), "# 讓 Fcitx 5 在使用者目錄找\nFCITX_ADDON_DIRS=${HOME}/.local/lib/fcitx5:/usr/lib/x86_64-linux-gnu/fcitx5\nMY_SETTING=1\n", 0o644)
	return bundle, home
}

// tree 讀出 root 底下每個項目：目錄記 "D 權限"，檔案記 "F 權限 內容"。
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		must(t, err)
		if p == root {
			return nil
		}
		fi, err := os.Lstat(p)
		must(t, err)
		key := rel(root, p)
		switch {
		case fi.IsDir():
			out[key] = fmt.Sprintf("D %o", fi.Mode().Perm())
		case fi.Mode()&os.ModeSymlink != 0:
			link, _ := os.Readlink(p)
			out[key] = "L " + link
		default:
			b, err := os.ReadFile(p)
			must(t, err)
			out[key] = fmt.Sprintf("F %o %s", fi.Mode().Perm(), b)
		}
		return nil
	})
	return out
}

// normalized 把各自的備份目錄名稱換成 B0、B1……，交易紀錄裡收據的雜湊（收據內容含備份目錄名稱）換成記號。
func normalized(t *testing.T, root string, backups []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	replace := func(s string) string {
		for i, b := range backups {
			s = strings.ReplaceAll(s, filepath.Base(b), fmt.Sprintf("B%d", i))
		}
		return s
	}
	receiptHashes := map[string]bool{}
	for path, entry := range tree(t, root) {
		if strings.HasSuffix(path, "install-receipt.json") || strings.HasSuffix(path, "new-receipt.json") {
			if b, err := os.ReadFile(filepath.Join(root, path)); err == nil {
				receiptHashes[digestBytes(b)] = true
			}
		}
		out[replace(path)] = entry
	}
	for path, entry := range out {
		entry = replace(entry)
		for h := range receiptHashes {
			entry = strings.ReplaceAll(entry, h, "RECEIPT-HASH")
		}
		out[path] = entry
	}
	return out
}

func diffTrees(t *testing.T, label string, want, got map[string]string) {
	t.Helper()
	var keys []string
	for k := range want {
		keys = append(keys, k)
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var diffs []string
	for _, k := range keys {
		if want[k] != got[k] {
			diffs = append(diffs, fmt.Sprintf("%s\n  0.2.18: %.300q\n  Go:     %.300q", k, want[k], got[k]))
		}
	}
	if len(diffs) > 0 {
		t.Fatalf("%s：Go 與 0.2.18 的 install.py 結果不同（%d 項）：\n%s", label, len(diffs), strings.Join(diffs, "\n"))
	}
}

func strs(results []any) []string {
	var out []string
	for _, r := range results {
		if s, ok := r.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// sameAsPython 在同一個路徑先後以 Python 與 Go 執行 steps，每一段之後比對整個暫存目錄。
func sameAsPython(t *testing.T, steps [][][]any) {
	root := t.TempDir()
	scenario := filepath.Join(root, "s")
	setup := func() (string, string) {
		removeTree(scenario)
		must(t, os.Mkdir(scenario, 0o755))
		must(t, os.Mkdir(filepath.Join(scenario, "someone-else"), 0o755))
		return richScenario(t, scenario)
	}
	bundle, home := setup()
	expand := func(op []any, backups []string) []any {
		out := make([]any, len(op))
		for i, v := range op {
			switch v {
			case "$bundle":
				v = bundle
			case "$home":
				v = home
			}
			if s, ok := v.(string); ok && strings.HasPrefix(s, "$backup") {
				var n int
				fmt.Sscanf(s, "$backup%d", &n)
				v = backups[n]
			}
			out[i] = v
		}
		return out
	}
	// Python 先跑完所有段落，每段之後把整個目錄複製一份留著比對。
	// names 是兩邊各自建立的目錄（安裝備份與 restore-user 另存的詞庫），依建立順序對應。
	var pyTrees []map[string]string
	var pyBackups, pyNames []string
	for _, step := range steps {
		for _, op := range step {
			res := pyOps(t, home, expand(op, pyBackups))
			if op[0] == "install" {
				pyBackups = append(pyBackups, res[0].(string))
			}
			pyNames = append(pyNames, strs(res)...)
		}
		pyTrees = append(pyTrees, normalized(t, scenario, pyNames))
	}
	bundle, home = setup()
	var goBackups, goNames []string
	for i, step := range steps {
		for _, op := range step {
			res := goOps(t, expand(op, goBackups))
			if op[0] == "install" {
				goBackups = append(goBackups, res[0].(string))
			}
			goNames = append(goNames, strs(res)...)
		}
		diffTrees(t, fmt.Sprintf("第 %d 段", i+1), pyTrees[i], normalized(t, scenario, goNames))
	}
}

// 安裝、更新、回復兩次、重裝與移除，每一步都和 0.2.18 的 install.py 逐位元組相同。
func TestSameResultsAsInstallPy0218(t *testing.T) {
	newFixture(t) // 換掉外部環境
	sameAsPython(t, [][][]any{
		{{"install", "$bundle", "$home"}},
		{{"install", "$bundle", "$home"}},
		{{"rollback", "$home", "$backup1", false}},
		{{"rollback", "$home", "$backup0", true}},
		{{"install", "$bundle", "$home"}},
		{{"uninstall", "$home"}},
	})
}

// crossScenario：from 建立備份，to 回復與移除。
func crossScenario(t *testing.T, pythonInstalls bool) {
	root := t.TempDir()
	must(t, os.Mkdir(filepath.Join(root, "someone-else"), 0o755))
	bundle, home := richScenario(t, root)
	install := func() string {
		if pythonInstalls {
			return pyOps(t, home, []any{"install", bundle, home})[0].(string)
		}
		return goOps(t, []any{"install", bundle, home})[0].(string)
	}
	rollback := func(backup string, restoreUser bool) {
		if pythonInstalls {
			goOps(t, []any{"rollback", home, backup, restoreUser})
		} else {
			pyOps(t, home, []any{"rollback", home, backup, restoreUser})
		}
	}
	uninstall := func() {
		if pythonInstalls {
			goOps(t, []any{"uninstall", home})
		} else {
			pyOps(t, home, []any{"uninstall", home})
		}
	}
	before := tree(t, home)
	delete(before, ".local/share/zuin/backups")
	first := install()
	must(t, os.WriteFile(filepath.Join(bundle, "bin/0c-server"), []byte("next engine"), 0o755))
	var r map[string]any
	raw, _ := os.ReadFile(filepath.Join(bundle, "release.json"))
	must(t, json.Unmarshal(raw, &r))
	r["files"].(map[string]any)["bin/0c-server"] = digestBytes([]byte("next engine"))
	raw, _ = json.Marshal(r)
	must(t, os.WriteFile(filepath.Join(bundle, "release.json"), raw, 0o644))
	installed := tree(t, home)
	second := install()
	if readFile(t, filepath.Join(home, ".local/bin/0c-server")) != "next engine" {
		t.Fatal("第二次安裝沒有換上新引擎")
	}
	must(t, os.WriteFile(filepath.Join(home, userStore), []byte("learning after update"), 0o600))
	rollback(second, false)
	after := tree(t, home)
	for k, v := range installed {
		if strings.HasPrefix(k, ".local/share/zuin/backups") || k == userStore {
			continue
		}
		if after[k] != v {
			t.Fatalf("回復第二次安裝後 %s 不是第一次安裝後的內容：\n%q\n%q", k, after[k], v)
		}
	}
	if readFile(t, filepath.Join(home, userStore)) != "learning after update" {
		t.Fatal("沒有要求還原時，個人詞庫不能動")
	}
	rollback(first, true)
	after = tree(t, home)
	for k, v := range before {
		if k == ".local/share/zuin" || strings.HasPrefix(k, ".local/share/zuin/backups") {
			continue
		}
		if after[k] != v {
			t.Fatalf("回復首次安裝後 %s 不是安裝前的內容：\n%q\n%q", k, after[k], v)
		}
	}
	install()
	uninstall()
	if exists(filepath.Join(home, ".local/bin/0c-server")) || exists(filepath.Join(home, neuralDir)) {
		t.Fatal("移除後程式或神經模型還在")
	}
	if readFile(t, filepath.Join(home, userStore)) != "private learning" {
		t.Fatal("移除不能動個人詞庫")
	}
}

// 0.2.18 的 install.py 建立的備份，Go 版回復與移除（更新到 #412 之後，回復上一版）。
func TestGoRollsBackBackupsMadeByInstallPy0218(t *testing.T) { newFixture(t); crossScenario(t, true) }

// Go 版建立的備份，0.2.18 的 install.py 回復與移除（回復到 0.2.18 之後，舊版的 tools/install.py 照常運作）。
func TestInstallPy0218RollsBackBackupsMadeByGo(t *testing.T) { newFixture(t); crossScenario(t, false) }
