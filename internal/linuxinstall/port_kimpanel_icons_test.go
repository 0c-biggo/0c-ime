//go:build linux

package linuxinstall

// 移植自 0.2.18 以前 scripts/test_release.py 的 ReleaseTests：Kimpanel 留白修正、狀態圖示、圖示偏好、圖示主題刷新、
// afterInstall 與直接安裝建立選單項目。Python 以 patch 替換的函式，這裡改換套件變數（run、lookPath、homeDir、getenv
// 經 f.env、atomicCopy、getuid、machine）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// paPlatform 讀 platforms/linux-fcitx5 裡的檔案（Python 的 packager.PLATFORM / name）。
func paPlatform(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join(repoRoot(t), "platforms/linux-fcitx5", name))
}

// paAddStatusIcons 對應 add_status_icons：套件帶上彩色狀態圖示。
func paAddStatusIcons(f *fixture) {
	for _, p := range statusIcons {
		f.put(p.src, paPlatform(f.t, p.src))
	}
}

const paIndicatorOriginal = "class Indicator {\n    _setIcon(property) {\n        this.mainIcon.gicon = property.icon;\n    }\n}\n"

// paAddKimpanelSpacing 對應 add_kimpanel_spacing：套件帶上留白修正，家目錄有一份認得的 Kimpanel indicator.js。
func paAddKimpanelSpacing(f *fixture) (string, string) {
	paAddStatusIcons(f)
	f.put(kimpanelSpacing, paPlatform(f.t, "kimpanel-spacing.js"))
	indicator := f.path(kimpanelIndicator)
	must(f.t, os.MkdirAll(filepath.Dir(filepath.Dir(indicator)), 0o755))
	must(f.t, os.Mkdir(filepath.Dir(indicator), 0o755))
	must(f.t, os.WriteFile(indicator, []byte(paIndicatorOriginal), 0o644))
	return indicator, paIndicatorOriginal
}

// paAddLegacyStatusIcons 對應 add_legacy_status_icons。
func paAddLegacyStatusIcons(f *fixture) {
	paAddStatusIcons(f)
	for _, p := range legacyStatusIcons {
		f.put(p.src, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"16\" height=\"16\"/>\n")
	}
}

// paRemoveLegacyStatusIcons 對應 remove_legacy_status_icons。
func paRemoveLegacyStatusIcons(f *fixture) {
	for _, p := range legacyStatusIcons {
		f.drop(p.src)
	}
}

// paReceipt 是安裝收據的內容。
func paReceipt(f *fixture) map[string]any {
	f.t.Helper()
	var r map[string]any
	must(f.t, json.Unmarshal([]byte(f.read(receiptPath)), &r))
	return r
}

func paReceiptFiles(f *fixture) map[string]any {
	f.t.Helper()
	files, ok := paReceipt(f)["files"].(map[string]any)
	if !ok {
		f.t.Fatalf("收據沒有 files")
	}
	return files
}

// paFailCopy 讓 atomicCopy 在 fail 回傳 true 時以 msg 失敗（Python 的 patch.object(installer, "atomic_copy", side_effect=...)）。
func paFailCopy(t *testing.T, msg string, fail func(src, dst string) bool) {
	real := atomicCopy
	t.Cleanup(func() { atomicCopy = real })
	atomicCopy = func(src, dst string) error {
		if fail(src, dst) {
			return errors.New(msg)
		}
		return real(src, dst)
	}
}

// paReadFile 讀檔；檔案不在時回傳 ok=false。
func paReadFile(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func paReadAll(f *fixture, relatives []string) map[string]string {
	out := map[string]string{}
	for _, r := range relatives {
		out[r] = f.read(r)
	}
	return out
}

func paDsts(pairs []pair) []string {
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p.dst
	}
	return out
}

func paEqualMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// paMakeUpgradeSpacing 模擬 scripts/upgrade.py 的 install({}, [])（PLATFORM 只有 kimpanel-spacing.js）對家目錄做的事：
// 給認得的 indicator.js 加上修正區塊，寫入修正片段 .local/share/0c/gnome/kimpanel-spacing.js 與共用紀錄
// kimpanel-spacing.json，並在 backups/upgrade-* 留下改動前的檔案與個人詞庫。什麼都不必改時回傳 false（Python 回傳 None）。
func paMakeUpgradeSpacing(f *fixture) bool {
	f.t.Helper()
	raw := paPlatform(f.t, "kimpanel-spacing.js")
	snippet := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n") // read_text 的通用換行
	var block strings.Builder
	block.WriteString(kimpanelStart)
	for _, line := range strings.Split(strings.TrimSuffix(snippet, "\n"), "\n") {
		block.WriteString("        " + line + "\n")
	}
	block.WriteString(kimpanelEnd)
	type write struct {
		path    string
		content []byte
	}
	var writes []write
	indicator := f.path(kimpanelIndicator)
	content, ok := paReadFile(indicator)
	if ok && strings.Count(content, kimpanelStart) == 0 && strings.Count(content, kimpanelEnd) == 0 &&
		!strings.Contains(content, "0c compact brand icons") && strings.Count(content, kimpanelHook) == 1 &&
		strings.Contains(content, "this.mainIcon") && strings.Contains(content, "property.icon") {
		content = strings.Replace(content, kimpanelHook, kimpanelHook+block.String(), 1)
		writes = append(writes, write{indicator, []byte(content)})
	}
	if strings.Count(content, block.String()) == 1 {
		sum := sha256.Sum256([]byte(snippet))
		record := fmt.Sprintf("{\n  \"schema\": 1,\n  \"snippet_sha256\": \"%s\"\n}\n", hex.EncodeToString(sum[:]))
		for _, w := range []write{{f.path(optionalDst(kimpanelSpacing)), []byte(snippet)}, {f.path(kimpanelRecord), []byte(record)}} {
			if old, ok := paReadFile(w.path); !ok || old != string(w.content) {
				writes = append(writes, w)
			}
		}
	}
	if len(writes) == 0 {
		return false
	}
	backup := filepath.Join(f.home, backupsDir, time.Now().Format("upgrade-20060102-150405-")+"test")
	must(f.t, os.MkdirAll(backup, 0o755))
	for _, w := range writes {
		if old, ok := paReadFile(w.path); ok {
			saved := filepath.Join(backup, rel(f.home, w.path))
			must(f.t, os.MkdirAll(filepath.Dir(saved), 0o755))
			must(f.t, os.WriteFile(saved, []byte(old), 0o644))
		}
	}
	if user, ok := paReadFile(f.user); ok {
		must(f.t, os.Mkdir(filepath.Join(backup, "personal"), 0o700))
		must(f.t, os.WriteFile(filepath.Join(backup, "personal/user.json"), []byte(user), 0o644))
	}
	for _, w := range writes {
		must(f.t, os.MkdirAll(filepath.Dir(w.path), 0o755))
		mode := os.FileMode(0o644)
		if st, err := os.Stat(w.path); err == nil {
			mode = st.Mode().Perm()
		}
		tmp := w.path + ".tmp-upgrade"
		must(f.t, os.WriteFile(tmp, w.content, mode))
		must(f.t, os.Rename(tmp, w.path))
	}
	return true
}

// paApplyMakeUpgradeSpacing 對應 apply_make_upgrade_spacing：執行一次，再執行一次時沒有事要做。
func paApplyMakeUpgradeSpacing(f *fixture) {
	f.t.Helper()
	paMakeUpgradeSpacing(f)
	if paMakeUpgradeSpacing(f) {
		f.t.Fatal("第二次 make upgrade 應該沒有事要做")
	}
}

// paCall 是假的外部程式收到的一次呼叫。
type paCall struct {
	timeout time.Duration
	name    string
	args    []string
}

func (c paCall) argv() string { return strings.Join(append([]string{c.name}, c.args...), " ") }

// paCLI 讓 Command 的 install 走得完：一般使用者（Python 的 getuid → 1000）、RuntimeCheck 的架構與 fcitx5 都符合、
// 外部程式一律成功（Python 測試把 runtime_check 整個換掉）。available 是 lookPath 找得到的其他程式。
func paCLI(f *fixture, available ...string) {
	getuid = func() int { return 1000 }
	machine = func() string { return "x86_64" }
	f.release.Machine = "x86_64"
	f.saveRelease()
	found := map[string]bool{"fcitx5": true}
	for _, a := range available {
		found[a] = true
	}
	lookPath = func(name string) (string, error) {
		if found[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errNoProgram
	}
}

// 對應 test_release.py 的 test_kimpanel_spacing_install_repeat_rollback_and_uninstall
func TestKimpanelSpacingInstallRepeatRollbackAndUninstall(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	backup := f.install()
	compact := readFile(t, indicator)
	if !strings.Contains(compact, "padding: 0; margin: 0;") {
		t.Fatalf("沒有加上留白修正：%q", compact)
	}
	if _, ok := paReceiptFiles(f)[kimpanelIndicator]; ok {
		t.Fatal("indicator.js 不該在收據裡")
	}
	second := f.install()
	if got := readFile(t, indicator); got != compact {
		t.Fatalf("重裝後 = %q", got)
	}
	f.rollback(second)
	if got := readFile(t, indicator); got != compact {
		t.Fatalf("回復第二次安裝後 = %q", got)
	}
	f.rollback(backup)
	if got := readFile(t, indicator); got != original {
		t.Fatalf("回復第一次安裝後 = %q", got)
	}
	f.install()
	f.uninstall()
	if got := readFile(t, indicator); got != original {
		t.Fatalf("移除後 = %q", got)
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_downgrade_removes_patch_and_rollback_restores_it
func TestKimpanelDowngradeRemovesPatchAndRollbackRestoresIt(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	f.install()
	compact := readFile(t, indicator)
	f.drop(kimpanelSpacing)
	f.release.Channel = "preview"
	f.saveRelease()
	// 經由支援的命令列：新版安裝工具驗證並安裝較舊的套件。
	paCLI(f)
	run = func(time.Duration, string, ...string) (result, error) { return result{}, nil }
	if code := Command([]string{"install", "--bundle", f.bundle, "--home", f.home}, f.bundle, "0c-update bundle", &f.out, &f.errOut); code != 0 {
		t.Fatalf("install 結束碼 %d：%s", code, f.errOut.String())
	}
	backup, _ := paReceipt(f)["backup"].(string)
	if got := readFile(t, indicator); got != original {
		t.Fatalf("降版後 = %q", got)
	}
	f.rollback(backup)
	if got := readFile(t, indicator); got != compact {
		t.Fatalf("回復後 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_downgrade_rollback_restores_block_amid_user_edits
func TestKimpanelDowngradeRollbackRestoresBlockAmidUserEdits(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	f.install()
	compact := readFile(t, indicator)
	must(t, os.Remove(filepath.Join(f.bundle, kimpanelSpacing)))
	backup := f.install()
	if got := readFile(t, indicator); got != original {
		t.Fatalf("降版後 = %q", got)
	}
	edited := strings.Replace(original, "class Indicator {", "class Indicator {\n    // user customization", -1) + "// trailing edit\n"
	must(t, os.WriteFile(indicator, []byte(edited), 0o644))
	f.rollback(backup)
	want := strings.Replace(compact, "class Indicator {", "class Indicator {\n    // user customization", -1) + "// trailing edit\n"
	if got := readFile(t, indicator); got != want {
		t.Fatalf("回復後 = %q，預期 %q", got, want)
	}
	f.uninstall()
	if got := readFile(t, indicator); got != edited {
		t.Fatalf("移除後 = %q", got)
	}
}

// 對應 test_release.py 的 test_make_upgrade_then_package_downgrade_rollback_and_uninstall
func TestMakeUpgradeThenPackageDowngradeRollbackAndUninstall(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	// 從不認得留白修正的套件開始。
	f.drop(kimpanelSpacing)
	f.install()
	receipt := f.read(receiptPath)
	paApplyMakeUpgradeSpacing(f)
	compact := readFile(t, indicator)
	if compact == original {
		t.Fatal("make upgrade 沒有加上修正")
	}
	if got := f.read(receiptPath); got != receipt {
		t.Fatal("make upgrade 不該改收據")
	}
	backup := f.install()
	if got := readFile(t, indicator); got != original {
		t.Fatalf("降版後 = %q", got)
	}
	must(t, os.WriteFile(indicator, []byte(original+"// edit after downgrade\n"), 0o644))
	f.rollback(backup)
	if got := readFile(t, indicator); got != compact+"// edit after downgrade\n" {
		t.Fatalf("回復後 = %q", got)
	}
	f.uninstall()
	if got := readFile(t, indicator); got != original+"// edit after downgrade\n" {
		t.Fatalf("移除後 = %q", got)
	}
	if f.exists(optionalDst(kimpanelSpacing)) {
		t.Fatal("修正片段應已移除")
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_make_upgrade_then_package_uninstall_without_downgrade
func TestMakeUpgradeThenPackageUninstallWithoutDowngrade(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	f.drop(kimpanelSpacing)
	f.install()
	paApplyMakeUpgradeSpacing(f)
	f.uninstall()
	if got := readFile(t, indicator); got != original {
		t.Fatalf("移除後 = %q", got)
	}
	if f.exists(optionalDst(kimpanelSpacing)) {
		t.Fatal("修正片段應已移除")
	}
}

// 對應 test_release.py 的 test_kimpanel_downgrade_rollback_preserves_updated_hook_or_other_patch
func TestKimpanelDowngradeRollbackPreservesUpdatedHookOrOtherPatch(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	f.install()
	compact := readFile(t, indicator)
	must(t, os.Remove(filepath.Join(f.bundle, kimpanelSpacing)))
	backup := f.install()
	for i, changed := range []string{strings.Replace(original, "_setIcon(property)", "_newSetIcon(property)", -1),
		strings.Replace(compact, "padding: 0;", "padding: 3px;", -1)} {
		if i > 0 {
			must(t, os.WriteFile(indicator, []byte(compact), 0o644))
			backup = f.install()
		}
		must(t, os.WriteFile(indicator, []byte(changed), 0o644))
		f.rollback(backup)
		if got := readFile(t, indicator); got != changed {
			t.Errorf("第 %d 種修改：回復後 = %q，預期 %q", i, got, changed)
		}
	}
}

// 對應 test_release.py 的 test_kimpanel_legacy_receipt_without_shared_record_can_remove_patch
func TestKimpanelLegacyReceiptWithoutSharedRecordCanRemovePatch(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	f.install()
	must(t, os.Remove(f.path(kimpanelRecord)))
	f.uninstall()
	if got := readFile(t, indicator); got != original {
		t.Fatalf("移除後 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_provenance_tracks_actual_fragment_bytes
func TestKimpanelProvenanceTracksActualFragmentBytes(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	source := filepath.Join(f.bundle, kimpanelSpacing)
	f.put(kimpanelSpacing, strings.ReplaceAll(readFile(t, source), "\n", "\r\n"))
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	f.install()
	_, owned, err := ownedKimpanelSnippet(f.home, nil)
	if err != nil || !owned {
		t.Fatalf("修正片段應認得是自己放的：owned=%v err=%v", owned, err)
	}
	f.uninstall()
	if got := readFile(t, indicator); got != original {
		t.Fatalf("移除後 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_altered_provenance_does_not_authorize_patch_removal
func TestKimpanelAlteredProvenanceDoesNotAuthorizePatchRemoval(t *testing.T) {
	f := newFixture(t)
	indicator, _ := paAddKimpanelSpacing(f)
	f.install()
	compact := readFile(t, indicator)
	record := f.path(kimpanelRecord)
	must(t, os.WriteFile(record, []byte(`{"schema": 1, "snippet_sha256": "wrong"}`), 0o644))
	f.uninstall()
	if got := readFile(t, indicator); got != compact {
		t.Fatalf("移除後 = %q", got)
	}
	if !exists(record) {
		t.Fatal("被改過的紀錄應保留")
	}
}

// 對應 test_release.py 的 test_kimpanel_rollback_and_uninstall_preserve_other_extension_edits
func TestKimpanelRollbackAndUninstallPreserveOtherExtensionEdits(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	backup := f.install()
	must(t, os.WriteFile(indicator, []byte(readFile(t, indicator)+"// user customization\n"), 0o644))
	f.rollback(backup)
	if got := readFile(t, indicator); got != original+"// user customization\n" {
		t.Fatalf("回復後 = %q", got)
	}
	f.install()
	must(t, os.WriteFile(indicator, []byte(readFile(t, indicator)+"// another edit\n"), 0o644))
	f.uninstall()
	if got := readFile(t, indicator); got != original+"// user customization\n// another edit\n" {
		t.Fatalf("移除後 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_extension_update_and_edited_patch_survive_rollback
func TestKimpanelExtensionUpdateAndEditedPatchSurviveRollback(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	backup := f.install()
	upgraded := strings.Replace(original, "_setIcon", "_newSetIcon", -1)
	must(t, os.WriteFile(indicator, []byte(upgraded), 0o644))
	f.rollback(backup)
	if got := readFile(t, indicator); got != upgraded {
		t.Fatalf("延伸套件更新後回復 = %q", got)
	}
	must(t, os.WriteFile(indicator, []byte(original), 0o644))
	backup = f.install()
	customized := strings.Replace(readFile(t, indicator), "padding: 0;", "padding: 2px;", -1)
	must(t, os.WriteFile(indicator, []byte(customized), 0o644))
	f.rollback(backup)
	if got := readFile(t, indicator); got != customized {
		t.Fatalf("改過修正後回復 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_failed_install_restores_extension_and_programs
func TestKimpanelFailedInstallRestoresExtensionAndPrograms(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	receipt := filepath.Join(realpath(f.home), receiptPath)
	paFailCopy(t, "receipt failure", func(src, dst string) bool { return dst == receipt })
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "receipt failure")
	if got := readFile(t, indicator); got != original {
		t.Fatalf("失敗後 = %q", got)
	}
	if f.exists(optionalDst(kimpanelSpacing)) {
		t.Fatal("修正片段不該留下")
	}
}

// 對應 test_release.py 的 test_kimpanel_unknown_structure_and_absent_extension_are_untouched
func TestKimpanelUnknownStructureAndAbsentExtensionAreUntouched(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	unknown := strings.Replace(original, "_setIcon(property)", "_setIcon(data)", -1)
	must(t, os.WriteFile(indicator, []byte(unknown), 0o644))
	f.install()
	if got := readFile(t, indicator); got != unknown {
		t.Fatalf("不認得的結構被改了：%q", got)
	}
	must(t, os.Remove(indicator))
	f.install()
	if exists(indicator) {
		t.Fatal("沒有延伸套件時不該建立 indicator.js")
	}
}

// 對應 test_release.py 的 test_legacy_bundle_does_not_inspect_unrelated_kimpanel_symlink
func TestLegacyBundleDoesNotInspectUnrelatedKimpanelSymlink(t *testing.T) {
	f := newFixture(t)
	indicator := f.path(kimpanelIndicator)
	must(t, os.MkdirAll(filepath.Dir(indicator), 0o755))
	external := filepath.Join(f.root, "indicator.js")
	must(t, os.WriteFile(external, []byte("unrelated extension"), 0o644))
	must(t, os.Symlink(external, indicator))
	f.install()
	f.uninstall()
	if got := readFile(t, external); got != "unrelated extension" {
		t.Fatalf("外部檔案 = %q", got)
	}
}

// 對應 test_release.py 的 test_kimpanel_symlink_is_rejected_without_modifying_target
func TestKimpanelSymlinkIsRejectedWithoutModifyingTarget(t *testing.T) {
	f := newFixture(t)
	indicator, original := paAddKimpanelSpacing(f)
	must(t, os.Remove(indicator))
	external := filepath.Join(f.root, "indicator.js")
	must(t, os.WriteFile(external, []byte(original), 0o644))
	must(t, os.Symlink(external, indicator))
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "符號連結")
	if got := readFile(t, external); got != original {
		t.Fatalf("外部檔案 = %q", got)
	}
	if f.exists(receiptPath) {
		t.Fatal("不該寫入收據")
	}
}

// 對應 test_release.py 的 test_kimpanel_tampered_replacement_backup_rejected
func TestKimpanelTamperedReplacementBackupRejected(t *testing.T) {
	f := newFixture(t)
	indicator, _ := paAddKimpanelSpacing(f)
	backup := f.install()
	must(t, os.WriteFile(indicator, []byte(readFile(t, indicator)+"// user customization\n"), 0o644))
	current := readFile(t, indicator)
	must(t, os.WriteFile(filepath.Join(backup, "new-indicator.js"), []byte("tampered"), 0o644))
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "備份雜湊")
	if got := readFile(t, indicator); got != current {
		t.Fatalf("拒絕回復後 = %q", got)
	}
}

// 對應 test_release.py 的 test_color_icons_remove_old_symbolic_and_support_rollback_and_downgrade
func TestColorIconsRemoveOldSymbolicAndSupportRollbackAndDowngrade(t *testing.T) {
	f := newFixture(t)
	legacyDsts := paDsts(legacyStatusIcons)
	paAddLegacyStatusIcons(f)
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	f.install()
	old := paReadAll(f, legacyDsts)
	paRemoveLegacyStatusIcons(f)
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	backup := f.install()
	for _, name := range legacyDsts {
		if f.exists(name) {
			t.Fatalf("單色圖應已移除：%s", name)
		}
	}
	files := paReceiptFiles(f)
	for _, name := range legacyDsts {
		if _, ok := files[name]; ok {
			t.Fatalf("收據不該有 %s", name)
		}
	}
	for _, name := range paDsts(statusIcons) {
		if !isFile(f.path(name)) {
			t.Fatalf("彩色圖不在：%s", name)
		}
	}
	f.rollback(backup)
	if got := paReadAll(f, legacyDsts); !paEqualMaps(got, old) {
		t.Fatalf("回復後的單色圖 = %v", got)
	}
	f.install()
	paAddLegacyStatusIcons(f)
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	f.install()
	if got := paReadAll(f, legacyDsts); !paEqualMaps(got, old) {
		t.Fatalf("降版後的單色圖 = %v", got)
	}
	f.uninstall()
	for _, name := range legacyDsts {
		if f.exists(name) {
			t.Fatalf("移除後單色圖還在：%s", name)
		}
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_icon_changes_refresh_running_gnome_icon_theme
func TestIconChangesRefreshRunningGnomeIconTheme(t *testing.T) {
	f := newFixture(t)
	theme := f.path(iconTheme)
	applications := f.path(applicationsDir)
	paAddLegacyStatusIcons(f)
	f.install()
	must(t, os.MkdirAll(filepath.Dir(applications), 0o755))
	must(t, os.Mkdir(applications, 0o755))
	aged := time.Unix(1_000_000, 0)
	for _, p := range []string{theme, applications} {
		must(t, os.Chtimes(p, aged, aged))
	}
	mtime := func(p string) time.Time {
		st, err := os.Stat(p)
		must(t, err)
		return st.ModTime()
	}
	// 同樣的圖示重裝：不動目錄時間，桌面不必重讀。
	before := iconFiles(f.home)
	f.install()
	if refreshIconTheme(f.home, before) {
		t.Fatal("圖示沒變卻刷新了")
	}
	for _, p := range []string{theme, applications} {
		if !mtime(p).Equal(aged) {
			t.Fatalf("%s 的時間被改了：%v", p, mtime(p))
		}
	}
	// 移除單色圖：hicolor 與應用程式目錄都要換時間，GNOME Shell 才會重讀並改用彩色圖。
	paRemoveLegacyStatusIcons(f)
	before = iconFiles(f.home)
	f.install()
	if !refreshIconTheme(f.home, before) {
		t.Fatal("圖示變了卻沒刷新")
	}
	for _, p := range []string{theme, applications} {
		if !mtime(p).After(aged) {
			t.Fatalf("%s 的時間沒更新：%v", p, mtime(p))
		}
	}
}

// 對應 test_release.py 的 test_failed_color_icon_upgrade_restores_removed_symbolic_icons
func TestFailedColorIconUpgradeRestoresRemovedSymbolicIcons(t *testing.T) {
	f := newFixture(t)
	legacyDsts := paDsts(legacyStatusIcons)
	paAddLegacyStatusIcons(f)
	f.install()
	old := paReadAll(f, legacyDsts)
	paRemoveLegacyStatusIcons(f)
	receipt := filepath.Join(realpath(f.home), receiptPath)
	paFailCopy(t, "receipt write failure", func(src, dst string) bool {
		return dst == receipt && filepath.Base(src) == "new-receipt.json"
	})
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "receipt write failure")
	if got := paReadAll(f, legacyDsts); !paEqualMaps(got, old) {
		t.Fatalf("失敗後的單色圖 = %v", got)
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_kde_icon_refresh_only_targets_installing_users_session
func TestKdeIconRefreshOnlyTargetsInstallingUsersSession(t *testing.T) {
	f := newFixture(t)
	homeDir = func() (string, error) { return f.home, nil }
	f.env["DBUS_SESSION_BUS_ADDRESS"] = "unix:path=/private-test-bus"
	lookPath = func(name string) (string, error) { return "/usr/bin/busctl", nil }
	var calls []paCall
	var runErr error
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		calls = append(calls, paCall{timeout, name, args})
		if runErr != nil {
			return result{Code: -1}, runErr
		}
		return result{Code: 0}, nil
	}
	if refreshKDEIcons(filepath.Join(f.home, "other-user")) {
		t.Fatal("別的 --home 不該通知目前的工作階段")
	}
	f.env["DBUS_SESSION_BUS_ADDRESS"] = ""
	if refreshKDEIcons(f.home) {
		t.Fatal("沒有工作階段匯流排時不該通知")
	}
	f.env["DBUS_SESSION_BUS_ADDRESS"] = "unix:path=/private-test-bus"
	if len(calls) != 0 {
		t.Fatalf("不該執行外部程式：%v", calls)
	}
	if !refreshKDEIcons(f.home) {
		t.Fatal("應該通知 KDE")
	}
	if len(calls) != 1 || calls[0].argv() != "busctl --user emit /KIconLoader org.kde.KIconLoader iconChanged i 0" || calls[0].timeout != 3*time.Second {
		t.Fatalf("呼叫 = %+v", calls)
	}
	calls = nil
	lookPath = func(name string) (string, error) {
		if name == "dbus-send" {
			return "/usr/bin/dbus-send", nil
		}
		return "", errNoProgram
	}
	if !refreshKDEIcons(f.home) {
		t.Fatal("應該以 dbus-send 通知 KDE")
	}
	if len(calls) == 0 || calls[len(calls)-1].argv() != "dbus-send --session --type=signal /KIconLoader org.kde.KIconLoader.iconChanged int32:0" {
		t.Fatalf("呼叫 = %+v", calls)
	}
	lookPath = func(name string) (string, error) { return "/usr/bin/busctl", nil }
	runErr = errors.New("busctl 逾時") // Python：subprocess.TimeoutExpired('busctl', 3)
	if refreshKDEIcons(f.home) {
		t.Fatal("逾時應回傳 false")
	}
}

// 對應 test_release.py 的 test_icon_refresh_notifies_kde_only_when_icons_change
//
// Python 把 refresh_kde_icons 換成 mock；這裡讓真的 refreshKDEIcons 能通知（目前使用者、有工作階段匯流排、有 busctl），
// 以假 run 收到的 busctl emit 次數判斷它有沒有被呼叫。
func TestIconRefreshNotifiesKdeOnlyWhenIconsChange(t *testing.T) {
	f := newFixture(t)
	homeDir = func() (string, error) { return f.home, nil }
	f.env["DBUS_SESSION_BUS_ADDRESS"] = "unix:path=/private-test-bus"
	lookPath = func(name string) (string, error) {
		if name == "busctl" {
			return "/usr/bin/busctl", nil
		}
		return "", errNoProgram
	}
	var notified []paCall
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		notified = append(notified, paCall{timeout, name, args})
		return result{Code: 0}, nil
	}
	if refreshIconTheme(f.home, iconFiles(f.home)) {
		t.Fatal("圖示沒變卻刷新了")
	}
	if len(notified) != 0 {
		t.Fatalf("不該通知 KDE：%+v", notified)
	}
	before := iconFiles(f.home)
	icon := f.path(statusIcons[0].dst)
	must(t, os.MkdirAll(filepath.Dir(icon), 0o755))
	must(t, os.WriteFile(icon, []byte("<svg/>"), 0o644))
	if !refreshIconTheme(f.home, before) {
		t.Fatal("圖示變了卻沒刷新")
	}
	if len(notified) != 1 || notified[0].argv() != "busctl --user emit /KIconLoader org.kde.KIconLoader iconChanged i 0" {
		t.Fatalf("應通知 KDE 一次：%+v", notified)
	}
}

// 對應 test_release.py 的 test_after_install_runs_the_installed_updater_only_for_a_direct_install
func TestAfterInstallRunsTheInstalledUpdaterOnlyForADirectInstall(t *testing.T) {
	// #276：直接執行安裝工具不經過 0c-update 的 afterInstall，排程與選單項目要由這裡請 0c-update 建立。
	f := newFixture(t)
	updater := f.path(lookup(payload, "bin/0c-update"))
	var calls []paCall
	var runErr error
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		calls = append(calls, paCall{timeout, name, args})
		if runErr != nil {
			return result{Code: -1}, runErr
		}
		return result{Code: 0}, nil
	}
	homeDir = func() (string, error) { return f.home, nil } // f.env 沒有 ZC_UPDATER、ZC_MANAGED_RELOAD、ZC_NO_SCHEDULE
	if afterInstall(f.home) {
		t.Fatal("還沒裝好 0c-update 就不呼叫")
	}
	must(t, os.MkdirAll(filepath.Dir(updater), 0o755))
	must(t, os.WriteFile(updater, []byte("updater"), 0o644))
	if !afterInstall(f.home) {
		t.Fatal("應呼叫 0c-update after-install")
	}
	if len(calls) != 1 || calls[0].name != updater || strings.Join(calls[0].args, " ") != "after-install" || calls[0].timeout != 60*time.Second {
		t.Fatalf("呼叫 = %+v", calls)
	}
	calls = nil
	for _, key := range []string{"ZC_UPDATER", "ZC_MANAGED_RELOAD", "ZC_NO_SCHEDULE"} {
		f.env[key] = "1"
		if afterInstall(f.home) {
			t.Fatalf("%s=1：由 0c-update 接著處理，或測試環境", key)
		}
		delete(f.env, key)
	}
	if afterInstall(filepath.Join(f.home, "other-user")) {
		t.Fatal("裝到別的 --home 不碰目前使用者的排程與選單")
	}
	if len(calls) != 0 {
		t.Fatalf("不該執行外部程式：%+v", calls)
	}
	runErr = errors.New("0c-update 逾時") // Python：subprocess.TimeoutExpired('0c-update', 30)
	if afterInstall(f.home) {
		t.Fatal("失敗不影響安裝，回傳 false")
	}
}

// 對應 test_release.py 的 test_direct_install_creates_the_menu_entry_before_refreshing_icons
//
// 設定程式的圖示由同一個動作寫入；要在通知桌面重讀圖示之前，KDE 的啟動器才會顯示它，不是空白圖示。
// Python 把 after_install 與 refresh_kde_icons 換成 mock；這裡改由假 run 觀察：0c-update after-install 寫入選單圖示，
// refreshKDEIcons 的通知是 busctl emit。
func TestDirectInstallCreatesTheMenuEntryBeforeRefreshingIcons(t *testing.T) {
	f := newFixture(t)
	icon := f.path(desktopIcon)
	f.release.Channel = "internal-preview"
	f.saveRelease()
	paCLI(f, "busctl")
	homeDir = func() (string, error) { return f.home, nil }
	f.env["DBUS_SESSION_BUS_ADDRESS"] = "unix:path=/private-test-bus"
	var entries, notified []paCall
	run = func(timeout time.Duration, name string, args ...string) (result, error) {
		c := paCall{timeout, name, args}
		switch {
		case len(args) == 1 && args[0] == "after-install":
			entries = append(entries, c)
			if name != filepath.Join(f.home, lookup(payload, "bin/0c-update")) {
				t.Errorf("after-install 的 0c-update = %s", name)
			}
			must(t, os.MkdirAll(filepath.Dir(icon), 0o755))
			must(t, os.WriteFile(icon, []byte("png"), 0o644))
		case c.argv() == "busctl --user emit /KIconLoader org.kde.KIconLoader iconChanged i 0":
			notified = append(notified, c)
		}
		return result{Code: 0}, nil
	}
	if code := Command([]string{"install", "--bundle", f.bundle, "--home", f.home}, f.bundle, "0c-update bundle", &f.out, &f.errOut); code != 0 {
		t.Fatalf("install 結束碼 %d：%s", code, f.errOut.String())
	}
	if len(entries) != 1 {
		t.Fatalf("after-install 應呼叫一次：%+v", entries)
	}
	if len(notified) != 1 {
		t.Fatalf("應通知 KDE 重讀圖示一次：%+v", notified)
	}
}

// 對應 test_release.py 的 test_status_icons_upgrade_downgrade_rollback_and_uninstall
func TestStatusIconsUpgradeDowngradeRollbackAndUninstall(t *testing.T) {
	f := newFixture(t)
	preference := f.path(".config/fcitx5/conf/classicui.conf")
	must(t, os.MkdirAll(filepath.Dir(preference), 0o755))
	must(t, os.WriteFile(preference, []byte("PreferTextIcon=True\n"), 0o644))
	// 圖示出現以前的收據仍可使用。
	f.install()
	paAddStatusIcons(f)
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	backup := f.install()
	if got := readFile(t, preference); got != "PreferTextIcon=False\n" {
		t.Fatalf("偏好 = %q", got)
	}
	targets := paDsts(statusIcons)
	expected := paReadAll(f, targets)
	f.rollback(backup)
	if got := readFile(t, preference); got != "PreferTextIcon=True\n" {
		t.Fatalf("回復後偏好 = %q", got)
	}
	for _, p := range targets {
		if f.exists(p) {
			t.Fatalf("回復後圖示還在：%s", p)
		}
	}
	f.install()
	for _, p := range statusIcons {
		f.drop(p.src)
	}
	if _, err := Verify(f.bundle); err != nil {
		t.Fatal(err)
	}
	backup = f.install()
	for _, p := range targets {
		if f.exists(p) {
			t.Fatalf("降版後圖示還在：%s", p)
		}
	}
	f.rollback(backup)
	if got := paReadAll(f, targets); !paEqualMaps(got, expected) {
		t.Fatalf("回復降版後的圖示 = %v", got)
	}
	f.uninstall()
	for _, p := range targets {
		if f.exists(p) {
			t.Fatalf("移除後圖示還在：%s", p)
		}
	}
	if got := readFile(t, preference); got != "PreferTextIcon=False\n" {
		t.Fatalf("移除後偏好 = %q", got)
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_icon_preference_created_and_removed_on_rollback
func TestIconPreferenceCreatedAndRemovedOnRollback(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	preference := f.path(classicUI)
	backup := f.install()
	if got := readFile(t, preference); got != "PreferTextIcon=False\n" {
		t.Fatalf("偏好 = %q", got)
	}
	if _, ok := paReceiptFiles(f)[classicUI]; ok {
		t.Fatal("偏好設定不該在收據裡")
	}
	f.rollback(backup)
	if exists(preference) {
		t.Fatal("回復後應移除安裝時建立的偏好設定")
	}
}

// 對應 test_release.py 的 test_both_panel_preferences_are_transactional
func TestBothPanelPreferencesAreTransactional(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	for _, relative := range uiConfigs {
		f.write(relative, "# local\nPreferTextIcon=True\n")
	}
	backup := f.install()
	for _, relative := range uiConfigs {
		if got := f.read(relative); got != "# local\nPreferTextIcon=False\n" {
			t.Fatalf("%s = %q", relative, got)
		}
	}
	f.rollback(backup)
	for _, relative := range uiConfigs {
		if got := f.read(relative); got != "# local\nPreferTextIcon=True\n" {
			t.Fatalf("回復後 %s = %q", relative, got)
		}
	}
}

// 對應 test_release.py 的 test_second_panel_failure_restores_first_panel_and_programs
func TestSecondPanelFailureRestoresFirstPanelAndPrograms(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	for _, relative := range uiConfigs {
		f.write(relative, "PreferTextIcon=True\n")
	}
	second := filepath.Join(realpath(f.home), uiConfigs[1])
	paFailCopy(t, "second panel disk failure", func(src, dst string) bool { return dst == second })
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "second panel")
	for _, relative := range uiConfigs {
		if got := f.read(relative); got != "PreferTextIcon=True\n" {
			t.Fatalf("失敗後 %s = %q", relative, got)
		}
	}
	if f.exists(receiptPath) {
		t.Fatal("不該寫入收據")
	}
	for _, p := range paDsts(statusIcons) {
		if f.exists(p) {
			t.Fatalf("失敗後圖示還在：%s", p)
		}
	}
}

// 對應 test_release.py 的 test_icon_preference_preserves_sections_and_comments
func TestIconPreferencePreservesSectionsAndComments(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	preference := f.path(classicUI)
	must(t, os.MkdirAll(filepath.Dir(preference), 0o755))
	original := "# theme\r\nTheme=Yaru-dark\r\n# PreferTextIcon=True\r\n[Font]\r\nPreferTextIcon=True\r\n"
	must(t, os.WriteFile(preference, []byte(original), 0o644))
	backup := f.install()
	want := strings.Replace(original, "[Font]", "PreferTextIcon=False\r\n[Font]", -1)
	if got := readFile(t, preference); got != want {
		t.Fatalf("偏好 = %q，預期 %q", got, want)
	}
	f.rollback(backup)
	if got := readFile(t, preference); got != original {
		t.Fatalf("回復後偏好 = %q", got)
	}
}

// 對應 test_release.py 的 test_icon_rollback_preserves_later_theme_or_preference_changes
func TestIconRollbackPreservesLaterThemeOrPreferenceChanges(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	preference := f.path(classicUI)
	must(t, os.MkdirAll(filepath.Dir(preference), 0o755))
	for _, c := range []struct{ changed, expected string }{
		{"Theme=New\nPreferTextIcon=False\n", "Theme=New\nPreferTextIcon=True\n"},
		{"Theme=New\nPreferTextIcon=True\n", "Theme=New\nPreferTextIcon=True\n"},
	} {
		must(t, os.WriteFile(preference, []byte("Theme=Old\nPreferTextIcon=True\n"), 0o644))
		backup := f.install()
		must(t, os.WriteFile(preference, []byte(c.changed), 0o644))
		f.rollback(backup)
		if got := readFile(t, preference); got != c.expected {
			t.Errorf("改成 %q 後回復 = %q，預期 %q", c.changed, got, c.expected)
		}
	}
}

// 對應 test_release.py 的 test_icon_preference_failure_restores_programs_and_original_config
func TestIconPreferenceFailureRestoresProgramsAndOriginalConfig(t *testing.T) {
	f := newFixture(t)
	f.install()
	paAddStatusIcons(f)
	preference := f.path(classicUI)
	must(t, os.MkdirAll(filepath.Dir(preference), 0o755))
	original := "Theme=Original\nPreferTextIcon=True\n"
	must(t, os.WriteFile(preference, []byte(original), 0o644))
	receipt := filepath.Join(realpath(f.home), receiptPath)
	paFailCopy(t, "disk full after preference", func(src, dst string) bool {
		return dst == receipt && filepath.Base(src) == "new-receipt.json"
	})
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "disk full")
	if got := readFile(t, preference); got != original {
		t.Fatalf("失敗後偏好 = %q", got)
	}
	for _, p := range paDsts(statusIcons) {
		if f.exists(p) {
			t.Fatalf("失敗後圖示還在：%s", p)
		}
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_icon_preference_symlink_rejected_before_install
func TestIconPreferenceSymlinkRejectedBeforeInstall(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	preference := f.path(classicUI)
	must(t, os.MkdirAll(filepath.Dir(preference), 0o755))
	external := filepath.Join(f.root, "external.conf")
	must(t, os.WriteFile(external, []byte("PreferTextIcon=True\n"), 0o644))
	must(t, os.Symlink(external, preference))
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "符號連結")
	if got := readFile(t, external); got != "PreferTextIcon=True\n" {
		t.Fatalf("外部檔案 = %q", got)
	}
	if f.exists(receiptPath) {
		t.Fatal("不該寫入收據")
	}
}

// 對應 test_release.py 的 test_status_icons_partial_or_tampered_bundle_rejected
func TestStatusIconsPartialOrTamperedBundleRejected(t *testing.T) {
	f := newFixture(t)
	paAddStatusIcons(f)
	name := statusIcons[0].src
	must(t, os.WriteFile(filepath.Join(f.bundle, name), []byte("tampered"), 0o644))
	_, err := Verify(f.bundle)
	assertErr(t, err, "雜湊")
	f.drop(name)
	_, err = Verify(f.bundle)
	assertErr(t, err, "狀態圖示")
}
