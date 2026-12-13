//go:build linux

package linuxinstall

// 安裝工具核心行為的測試：逐一對應 0.2.18 以前 scripts/test_release.py 的 ReleaseTests（英文資料包、first_install、verify、
// 安裝更新移除、失敗回復、目標符號連結、經目錄連結安裝（#250）、private_group、只留新備份（#179）、回復保留配對資料）。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pbEnglishFiles 是 package_release.ENGLISH_FILES。
var pbEnglishFiles = []string{"words.bin", "bigram.bin", "manifest.json", "NOTICE.txt"}

// pbSkipAsRoot 是 Python 的 skip_as_root。
func pbSkipAsRoot(t *testing.T) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root 不接受目錄連結")
	}
}

// pbWrite 寫入檔案（不動 release.json），對應 Python 的 path.write_text。
func pbWrite(t *testing.T, path, content string) {
	t.Helper()
	must(t, os.WriteFile(path, []byte(content), 0o644))
}

// pbMkdir 是 Path.mkdir(mode=...)（受 umask 影響）。
func pbMkdir(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	must(t, os.Mkdir(path, mode))
}

// pbChmod 是 Path.chmod：直接用數字權限，0o1777 的黏著位也照樣設定。
func pbChmod(t *testing.T, path string, mode uint32) {
	t.Helper()
	must(t, syscall.Chmod(path, mode))
}

// pbSymlink 是 link.symlink_to(target)。
func pbSymlink(t *testing.T, link, target string) {
	t.Helper()
	must(t, os.Symlink(target, link))
}

func pbIsSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// pbLinkDotdirs 對應 link_dotdirs：~/.local、~/.config 是指到另一顆磁碟的目錄連結（#250）；回傳連結指到的磁碟目錄。
func pbLinkDotdirs(f *fixture, names ...string) string {
	t := f.t
	t.Helper()
	disk := filepath.Join(f.root, "disk")
	if err := os.Mkdir(disk, 0o777); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	pbChmod(t, disk, 0o755)
	if len(names) == 0 {
		names = []string{".local", ".config"}
	}
	for _, name := range names {
		link := filepath.Join(f.home, name)
		real := filepath.Join(disk, name)
		if _, err := os.Stat(link); err == nil {
			must(t, os.Rename(link, real))
		} else {
			must(t, os.Mkdir(real, 0o777))
		}
		pbChmod(t, real, 0o755)
		pbSymlink(t, link, real)
	}
	return disk
}

// pbAssertLinkRejected 對應 assert_link_rejected。
func pbAssertLinkRejected(f *fixture, relative, reason string) {
	f.t.Helper()
	_, err := destination(f.home, relative)
	assertErr(f.t, err, "符號連結.*"+reason)
}

// pbShip 對應 test_english_pair_file_is_optional_but_never_alone 的 ship：release.json 只列出指定的英文檔。
func pbShip(f *fixture, names ...string) {
	f.t.Helper()
	for k := range f.release.Files {
		if strings.HasPrefix(k, "data/english/") {
			delete(f.release.Files, k)
		}
	}
	for _, name := range names {
		d, err := digest(filepath.Join(f.bundle, "data/english", name))
		must(f.t, err)
		f.release.Files["data/english/"+name] = d
	}
	f.saveRelease()
}

func pbNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	must(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// 對應 test_release.py 的 test_english_install_downgrade_rollback_and_uninstall_keep_user_data
func TestEnglishInstallDowngradeRollbackAndUninstallKeepUserData(t *testing.T) {
	f := newFixture(t)
	// packager.copy_english 編出格式 2 的英文資料包；安裝工具只看檔案，這裡直接放四個檔並更新 release.json。
	english := filepath.Join(f.bundle, "data/english")
	for _, name := range pbEnglishFiles {
		f.put("data/english/"+name, "english "+name)
	}
	if _, err := Verify(f.bundle); err != nil {
		t.Fatalf("verify：%v", err)
	}
	f.install()
	installed := f.path(".local/share/zuin/data/english")
	expected := map[string]string{}
	for _, name := range pbEnglishFiles {
		expected[name] = readFile(t, filepath.Join(installed, name))
	}
	if expected["words.bin"] != readFile(t, filepath.Join(english, "words.bin")) {
		t.Fatalf("words.bin 與套件不同")
	}
	// A package without optional English files must remove the previous pack,
	// and rollback must restore all of it with the existing transaction.
	must(t, os.RemoveAll(english))
	f.rehash()
	backup := f.install()
	if names := pbNames(t, installed); len(names) != 0 {
		t.Fatalf("降版後仍有英文資料包：%v", names)
	}
	f.rollback(backup)
	for name, content := range expected {
		if got := readFile(t, filepath.Join(installed, name)); got != content {
			t.Fatalf("回復後 %s = %q，預期 %q", name, got, content)
		}
	}
	f.uninstall()
	if !exists(filepath.Join(installed, "words.bin")) {
		t.Fatalf("移除後英文資料包不見了")
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_partial_english_pack_rejected_before_install
func TestPartialEnglishPackRejectedBeforeInstall(t *testing.T) {
	f := newFixture(t)
	name := "data/english/words.bin"
	path := filepath.Join(f.bundle, name)
	must(t, os.Mkdir(filepath.Dir(path), 0o777))
	pbWrite(t, path, "partial")
	d, err := digest(path)
	must(t, err)
	f.release.Files[name] = d
	f.saveRelease()
	_, err = Verify(f.bundle)
	assertErr(t, err, "英文資料包")
}

// 對應 test_release.py 的 test_english_pair_file_is_optional_but_never_alone
func TestEnglishPairFileIsOptionalButNeverAlone(t *testing.T) {
	// 三個檔全有或全無；bigram.bin（格式 2，#358）可有可無，但不能單獨出現。
	f := newFixture(t)
	english := filepath.Join(f.bundle, "data/english")
	must(t, os.Mkdir(english, 0o777))
	for _, name := range []string{"words.bin", "manifest.json", "NOTICE.txt", "bigram.bin"} {
		pbWrite(t, filepath.Join(english, name), name)
	}
	pbShip(f, "words.bin", "manifest.json", "NOTICE.txt")
	if _, err := Verify(f.bundle); err != nil {
		t.Fatalf("verify（三個檔）：%v", err)
	}
	pbShip(f, "words.bin", "manifest.json", "NOTICE.txt", "bigram.bin")
	if _, err := Verify(f.bundle); err != nil {
		t.Fatalf("verify（四個檔）：%v", err)
	}
	for _, names := range [][]string{{"bigram.bin"}, {"words.bin", "bigram.bin"}, {"words.bin", "manifest.json", "bigram.bin"}} {
		pbShip(f, names...)
		_, err := Verify(f.bundle)
		assertErr(t, err, "英文資料包")
	}
}

// 對應 test_release.py 的 test_first_install_allowed_in_running_desktop_only_without_earlier_install
func TestFirstInstallAllowedInRunningDesktopOnlyWithoutEarlierInstall(t *testing.T) {
	home := t.TempDir()
	if !firstInstall(home) {
		t.Fatalf("空的家目錄不算首次安裝")
	}
	must(t, os.MkdirAll(filepath.Join(home, ".local/lib/fcitx5"), 0o777))
	pbWrite(t, filepath.Join(home, ".local/lib/fcitx5/libzuin.so"), "old")
	if firstInstall(home) {
		t.Fatalf("有 libzuin.so 仍算首次安裝")
	}
}

// 對應 test_release.py 的 test_verify_rejects_tampering_missing_files_and_traversal
func TestVerifyRejectsTamperingMissingFilesAndTraversal(t *testing.T) {
	f := newFixture(t)
	if _, err := Verify(f.bundle); err != nil {
		t.Fatalf("verify：%v", err)
	}
	binary := filepath.Join(f.bundle, "bin/0c-server")
	pbWrite(t, binary, "tampered")
	_, err := Verify(f.bundle)
	assertErr(t, err, "雜湊")
	must(t, os.Remove(binary))
	_, err = Verify(f.bundle)
	assertErr(t, err, "一般檔案")
	f.release.Files = map[string]string{"../escape": "0"}
	f.saveRelease()
	if _, err = Verify(f.bundle); err == nil {
		t.Fatalf("套件外的路徑通過驗證")
	}
}

// 對應 test_release.py 的 test_install_update_and_uninstall_keep_learning_and_dictionary
func TestInstallUpdateAndUninstallKeepLearningAndDictionary(t *testing.T) {
	f := newFixture(t)
	f.install()
	server := f.path(".local/bin/0c-server")
	old := readFile(t, server)
	pbWrite(t, filepath.Join(f.bundle, "bin/0c-server"), "updated engine")
	backup := f.install()
	if got := readFile(t, filepath.Join(backup, ".local/bin/0c-server")); got != old {
		t.Fatalf("備份裡的 0c-server = %q，預期 %q", got, old)
	}
	if got := readFile(t, server); got != "updated engine" {
		t.Fatalf("0c-server = %q", got)
	}
	local := ".local/share/fcitx5/inputmethod/zuin.conf"
	pbWrite(t, f.path(local), "user customization")
	retained := f.uninstall()
	if exists(server) {
		t.Fatalf("移除後 0c-server 還在")
	}
	found := false
	for _, r := range retained {
		if r == local {
			found = true
		}
	}
	if !found {
		t.Fatalf("保留清單 %v 沒有 %s", retained, local)
	}
	if got := f.read(local); got != "user customization" {
		t.Fatalf("%s = %q", local, got)
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
	if !f.exists(".local/share/zuin/data/manifest.json") {
		t.Fatalf("移除後字典不見了")
	}
}

// 對應 test_release.py 的 test_failed_update_rolls_back_without_changing_learning
func TestFailedUpdateRollsBackWithoutChangingLearning(t *testing.T) {
	f := newFixture(t)
	f.install()
	before := f.snapshot()
	count := 0
	failingCopy(t, func(src, dst string) bool {
		count++
		return count == 3
	})
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "disk full")
	// Python 只核對先前就有的檔案內容不變（不管多出的檔案）。
	after := f.snapshot()
	for path, content := range before {
		if got, ok := after[path]; !ok || got != content {
			t.Fatalf("%s 在失敗的更新後變了：%q → %q（存在：%v）", path, content, got, ok)
		}
	}
}

// 對應 test_release.py 的 test_target_symlink_is_rejected_before_writes
func TestTargetSymlinkIsRejectedBeforeWrites(t *testing.T) {
	pbSkipAsRoot(t)
	// 連結屬於自己也不行：檔案會「安裝」到解開的套件裡，套件目錄一清掉安裝就沒了。
	f := newFixture(t)
	pbChmod(t, f.bundle, 0o755)
	pbChmod(t, filepath.Join(f.bundle, "bin"), 0o755)
	pbSymlink(t, f.path(".local/bin"), filepath.Join(f.bundle, "bin"))
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "符號連結.*套件目錄")
	if f.exists(".local/share/zuin/backups") {
		t.Fatalf("拒絕前已建立備份目錄")
	}
	if got := readFile(t, filepath.Join(f.bundle, "bin/0c-server")); got != "new bin/0c-server" {
		t.Fatalf("套件的 0c-server = %q", got)
	}
}

// 對應 test_release.py 的 test_install_update_rollback_and_uninstall_through_linked_dotdirs
func TestInstallUpdateRollbackAndUninstallThroughLinkedDotdirs(t *testing.T) {
	pbSkipAsRoot(t)
	// #250：一行安裝與自動更新都卡在「安裝目標不接受符號連結」。檔案要真的落在連結指向的磁碟上。
	f := newFixture(t)
	disk := pbLinkDotdirs(f)
	must(t, os.Mkdir(filepath.Join(f.bundle, "neural"), 0o777))
	pbWrite(t, filepath.Join(f.bundle, "neural/model.onnx"), "first model")
	first := f.install()
	if !pbIsSymlink(f.path(".local")) {
		t.Fatalf("~/.local 不再是連結")
	}
	if got := readFile(t, filepath.Join(disk, ".local/bin/0c-server")); got != "new bin/0c-server" {
		t.Fatalf("磁碟上的 0c-server = %q", got)
	}
	if got := readFile(t, filepath.Join(disk, ".local/share/zuin/neural/model.onnx")); got != "first model" {
		t.Fatalf("磁碟上的模型 = %q", got)
	}
	// addon 的 Library 走家目錄的路徑：連結換了掛載點也不必重裝。
	conf := readFile(t, filepath.Join(disk, ".local/share/fcitx5/addon/0c.conf"))
	want := fmt.Sprintf("Library=%s/.local/lib/fcitx5/lib0c\n", realpath(f.home))
	if !strings.Contains(conf, want) {
		t.Fatalf("addon 設定 %q 沒有 %q", conf, want)
	}

	pbWrite(t, filepath.Join(f.bundle, "bin/0c-server"), "next engine")
	pbWrite(t, filepath.Join(f.bundle, "neural/model.onnx"), "next model")
	second := f.install()
	if got := readFile(t, filepath.Join(second, ".local/bin/0c-server")); got != "new bin/0c-server" {
		t.Fatalf("備份裡的 0c-server = %q", got)
	}
	if got := readFile(t, filepath.Join(second, neuralDir, "model.onnx")); got != "first model" {
		t.Fatalf("備份裡的模型 = %q", got)
	}
	if got := pruneBackups(realpath(f.home), second); !reflect.DeepEqual(got, []string{first}) {
		t.Fatalf("pruneBackups = %v，預期 [%s]", got, first)
	}

	// 收據記的是家目錄的路徑；回復時兩種寫法都認（以 HOME 指向實際路徑繞過去裝的也會記實際路徑）。
	realBackup := filepath.Join(disk, ".local/share/zuin/backups", filepath.Base(second))
	f.rollback(realBackup)
	if got := readFile(t, filepath.Join(disk, ".local/bin/0c-server")); got != "new bin/0c-server" {
		t.Fatalf("回復後 0c-server = %q", got)
	}
	if got := readFile(t, filepath.Join(disk, ".local/share/zuin/neural/model.onnx")); got != "first model" {
		t.Fatalf("回復後模型 = %q", got)
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}

	backup := f.install()
	kept, err := Rollback(f.home, backup, true)
	if err != nil {
		t.Fatalf("rollback --restore-user：%v", err)
	}
	if got := readFile(t, filepath.Join(kept, savedUser)); got != "private learning" {
		t.Fatalf("另存的個人詞庫 = %q", got)
	}
	f.install()
	f.uninstall()
	if exists(filepath.Join(disk, ".local/bin/0c-server")) {
		t.Fatalf("移除後磁碟上的 0c-server 還在")
	}
	if !pbIsSymlink(f.path(".local")) {
		t.Fatalf("移除後 ~/.local 不再是連結")
	}
}

// 對應 test_release.py 的 test_relative_chained_and_nested_directory_links_are_accepted
func TestRelativeChainedAndNestedDirectoryLinksAreAccepted(t *testing.T) {
	pbSkipAsRoot(t)
	// dotfiles 常見的寫法：相對連結、連結再接連結、只連 ~/.local/share 或整個個人資料目錄。
	f := newFixture(t)
	disk := pbLinkDotdirs(f, ".local")
	d := func(p string) string { return filepath.Join(disk, p) }
	pbSymlink(t, f.path(".config"), "../disk/config-chain")
	pbSymlink(t, d("config-chain"), "config-real")
	pbMkdir(t, d("config-real"), 0o755)
	pbMkdir(t, d("share-real"), 0o755)
	must(t, os.Rename(d(".local/share"), d("share-real/share")))
	pbSymlink(t, d(".local/share"), d("share-real/share"))
	pbChmod(t, d("share-real/share"), 0o755)
	must(t, os.Rename(d("share-real/share/zuin"), d("share-real/moved-zuin")))
	pbChmod(t, d("share-real/moved-zuin"), 0o755)
	pbSymlink(t, d("share-real/share/zuin"), d("share-real/moved-zuin"))
	f.install()
	if !isFile(d("share-real/moved-zuin/install-receipt.json")) {
		t.Fatalf("收據沒有寫到連結指向的目錄")
	}
	got, err := destination(f.home, ".config/fcitx5/conf/classicui.conf")
	if err != nil {
		t.Fatalf("destination：%v", err)
	}
	if want := f.path(".config/fcitx5/conf/classicui.conf"); got != want {
		t.Fatalf("destination = %q，預期 %q", got, want)
	}
}

// 對應 test_release.py 的 test_linked_target_inside_home_and_sticky_parent_are_accepted
func TestLinkedTargetInsideHomeAndStickyParentAreAccepted(t *testing.T) {
	pbSkipAsRoot(t)
	f := newFixture(t)
	pbMkdir(t, f.path("data"), 0o755)
	pbMkdir(t, f.path("data/config"), 0o755)
	pbSymlink(t, f.path(".config"), f.path("data/config"))
	if _, err := destination(f.home, ".config/fcitx5/profile"); err != nil {
		t.Fatalf("家目錄裡的連結被拒絕：%v", err)
	}
	shared := filepath.Join(f.root, "tmp-like")
	must(t, os.Mkdir(shared, 0o777))
	pbChmod(t, shared, 0o1777)
	pbMkdir(t, filepath.Join(shared, "mine"), 0o755)
	pbSymlink(t, f.path(".cache"), filepath.Join(shared, "mine"))
	if _, err := destination(f.home, ".cache/x"); err != nil {
		t.Fatalf("黏著位上層的連結被拒絕：%v", err)
	}
}

// 對應 test_release.py 的 test_end_file_links_stay_rejected_under_linked_directories
func TestEndFileLinksStayRejectedUnderLinkedDirectories(t *testing.T) {
	f := newFixture(t)
	disk := pbLinkDotdirs(f)
	elsewhere := filepath.Join(f.root, "elsewhere")
	pbWrite(t, elsewhere, "not ours")
	library := filepath.Join(disk, ".local/lib/fcitx5")
	must(t, os.MkdirAll(library, 0o777))
	pbSymlink(t, filepath.Join(library, "lib0c.so"), elsewhere)
	_, err := Install(f.bundle, f.home, f.release)
	assertErr(t, err, "符號連結")
	if got := readFile(t, elsewhere); got != "not ours" {
		t.Fatalf("連結指向的檔案被改成 %q", got)
	}
	if f.exists(".local/share/zuin/backups") {
		t.Fatalf("拒絕前已建立備份目錄")
	}
	pbSymlink(t, f.path(neuralDir), f.root)
	_, err = treeDestination(f.home, neuralDir)
	assertErr(t, err, "符號連結")
}

// 對應 test_release.py 的 test_links_inside_the_installers_own_directory_stay_rejected
func TestLinksInsideTheInstallersOwnDirectoryStayRejected(t *testing.T) {
	// 更新與回復靠同一個檔案系統上的改名，清理舊備份會刪內容（#179）；連到別處就不成立。
	f := newFixture(t)
	real := filepath.Join(f.root, "external")
	pbMkdir(t, real, 0o755)
	zuin := f.path(".local/share/zuin")
	for _, name := range []string{"backups", "neural", "data", "bin", "update"} {
		target := filepath.Join(zuin, name)
		pbSymlink(t, target, real)
		_, err := destination(f.home, ".local/share/zuin/"+name+"/file")
		assertErr(t, err, "符號連結.*安裝工具自己的目錄")
		must(t, os.Remove(target))
	}
}

// 對應 test_release.py 的 test_rollback_refuses_a_linked_backup_directory_under_linked_dotdirs
func TestRollbackRefusesALinkedBackupDirectoryUnderLinkedDotdirs(t *testing.T) {
	pbSkipAsRoot(t)
	f := newFixture(t)
	disk := pbLinkDotdirs(f)
	f.install()
	backup := f.install()
	backups := filepath.Join(disk, ".local/share/zuin/backups")
	must(t, os.Rename(backups, filepath.Join(disk, "moved-backups")))
	pbSymlink(t, backups, filepath.Join(disk, "moved-backups"))
	_, err := Rollback(f.home, backup, false)
	assertErr(t, err, "符號連結")
	_, err = RestoreUserStore(f.home, backup)
	assertErr(t, err, "符號連結")
}

// 對應 test_release.py 的 test_rollback_saved_files_do_not_follow_links_inside_the_backup
func TestRollbackSavedFilesDoNotFollowLinksInsideTheBackup(t *testing.T) {
	pbSkipAsRoot(t)
	f := newFixture(t)
	disk := pbLinkDotdirs(f)
	f.install()
	backup := f.install()
	saved := filepath.Join(disk, ".local/share/zuin/backups", filepath.Base(backup), ".local/bin")
	moved := filepath.Join(disk, "saved-bin")
	pbMkdir(t, moved, 0o755)
	entries, err := os.ReadDir(saved)
	must(t, err)
	for _, e := range entries {
		must(t, os.Rename(filepath.Join(saved, e.Name()), filepath.Join(moved, e.Name())))
	}
	must(t, os.Remove(saved))
	pbSymlink(t, saved, moved)
	_, err = Rollback(f.home, backup, false)
	assertErr(t, err, "符號連結")
}

// pbPrivateGroup 讓 privateGroup 的結果固定（Python 以 patch.object(installer, "private_group", return_value=...) 替換）：
// mine 為 true 時帳號資料寫成 gid 是只有目前使用者的私人群組；false 時帳號資料讀不到（一律不是私人群組）。
func pbPrivateGroup(t *testing.T, mine bool, gid uint32) func() {
	t.Helper()
	savedPasswd, savedGroup, savedGetent := passwdFile, groupFile, getentRow
	restore := func() { passwdFile, groupFile, getentRow = savedPasswd, savedGroup, savedGetent }
	t.Cleanup(restore)
	getentRow = func(string, uint32) []string { return nil }
	dir := t.TempDir()
	passwdFile, groupFile = filepath.Join(dir, "passwd"), filepath.Join(dir, "group")
	if mine {
		pbWrite(t, passwdFile, fmt.Sprintf("pbme:x:%d:%d::/home/pbme:/bin/sh\n", os.Getuid(), gid))
		pbWrite(t, groupFile, fmt.Sprintf("pbme:x:%d:\n", gid))
	}
	return restore
}

func pbGid(t *testing.T, path string) uint32 {
	t.Helper()
	var st syscall.Stat_t
	must(t, syscall.Stat(path, &st))
	return st.Gid
}

// 對應 test_release.py 的 test_directory_links_others_can_redirect_are_rejected
func TestDirectoryLinksOthersCanRedirectAreRejected(t *testing.T) {
	pbSkipAsRoot(t)
	f := newFixture(t)
	disk := pbLinkDotdirs(f, ".local")
	link := f.path(".config")
	target := filepath.Join(disk, "config")
	pbMkdir(t, target, 0o755)
	pbSymlink(t, link, target)
	relative := ".config/fcitx5/profile"
	if _, err := destination(f.home, relative); err != nil {
		t.Fatalf("自己的目錄連結被拒絕：%v", err)
	}

	// 指向的目錄 world／group 可寫
	restore := pbPrivateGroup(t, false, 0)
	for _, mode := range []uint32{0o777, 0o775, 0o757, 0o1777} {
		pbChmod(t, target, mode)
		pbAssertLinkRejected(f, relative, "chmod go-w")
	}
	restore()
	// 群組只有自己一個人（Debian、Ubuntu 預設 umask 002）：群組可寫不算別人可寫，其他人可寫照舊拒絕
	restore = pbPrivateGroup(t, true, pbGid(t, target))
	pbChmod(t, target, 0o775)
	if _, err := destination(f.home, relative); err != nil {
		t.Fatalf("私人群組可寫被拒絕：%v", err)
	}
	pbChmod(t, target, 0o777)
	pbAssertLinkRejected(f, relative, "chmod go-w")
	restore()
	pbChmod(t, target, 0o755)

	// 指向的目錄的上層別人可寫：可以把目錄整個換掉。黏著位（/tmp）不能。
	restore = pbPrivateGroup(t, false, 0)
	pbChmod(t, disk, 0o775)
	pbAssertLinkRejected(f, relative, "chmod go-w")
	restore()
	pbChmod(t, disk, 0o777)
	pbAssertLinkRejected(f, relative, "chmod go-w")
	pbChmod(t, disk, 0o1777)
	if _, err := destination(f.home, relative); err != nil {
		t.Fatalf("黏著位上層被拒絕：%v", err)
	}
	pbChmod(t, disk, 0o755)

	// 連結本身不屬於目前使用者
	realUID := os.Getuid()
	savedUID := getuid
	getuid = func() int { return realUID + 1 }
	pbAssertLinkRejected(f, relative, "其他使用者")
	getuid = savedUID

	// 指向別人的目錄（系統目錄屬於 root）
	must(t, os.Remove(link))
	pbSymlink(t, link, "/usr/share")
	pbAssertLinkRejected(f, relative, "其他使用者")

	// 中途的連結屬於別人：對方隨時能改指向。
	hop := filepath.Join(disk, "hop")
	pbSymlink(t, hop, target)
	must(t, os.Remove(link))
	pbSymlink(t, link, hop)
	if _, err := destination(f.home, relative); err != nil {
		t.Fatalf("自己的中途連結被拒絕：%v", err)
	}
	realLstat := lstat
	lstat = func(path string, st *syscall.Stat_t) error {
		err := realLstat(path, st)
		if path == hop {
			st.Uid = uint32(realUID + 1)
		}
		return err
	}
	pbAssertLinkRejected(f, relative, "其他使用者")
	lstat = realLstat
	must(t, os.Remove(hop))

	// 指向的東西不存在（例如磁碟沒掛上）、不是目錄、連結成環
	must(t, os.Remove(link))
	pbSymlink(t, link, filepath.Join(f.root, "not-mounted"))
	pbAssertLinkRejected(f, relative, "不存在")
	must(t, os.Remove(link))
	pbWrite(t, filepath.Join(disk, "file"), "x")
	pbSymlink(t, link, filepath.Join(disk, "file"))
	pbAssertLinkRejected(f, relative, "不是目錄")
	must(t, os.Remove(link))
	pbSymlink(t, link, link)
	pbAssertLinkRejected(f, relative, "太多層")
}

// 對應 test_release.py 的 test_private_group_has_only_this_user
func TestPrivateGroupHasOnlyThisUser(t *testing.T) {
	savedPasswd, savedGroup, savedGetent := passwdFile, groupFile, getentRow
	t.Cleanup(func() { passwdFile, groupFile, getentRow = savedPasswd, savedGroup, savedGetent })
	getentRow = func(string, uint32) []string { return nil }
	dir := t.TempDir()
	passwdFile, groupFile = filepath.Join(dir, "passwd"), filepath.Join(dir, "group")
	pbWrite(t, passwdFile, "me:x:1000:1000::/home/me:/bin/sh\nbob:x:1001:1001::/home/bob:/bin/sh\ncarol:x:1002:2000::/home/carol:/bin/sh\n")
	pbWrite(t, groupFile, "me:x:1000:\nbob:x:1001:\nshared:x:2000:me\npair:x:2001:me,bob\nsolo:x:2002:me\nempty:x:2003:\n")
	for _, c := range []struct {
		gid  uint32
		want bool
		why  string
	}{
		{1000, true, "私人群組"},
		{2002, true, "只有自己一個成員"},
		{1001, false, "別人的私人群組"},
		{2000, false, "還有人以它為主要群組"},
		{2001, false, "還有別的成員"},
		{2003, false, "沒有成員的群組：自己也不在裡面"},
		{3000, false, "查不到的群組"},
	} {
		if got := privateGroup(c.gid, 1000); got != c.want {
			t.Errorf("privateGroup(%d, 1000) = %v，預期 %v（%s）", c.gid, got, c.want, c.why)
		}
	}
}

// 帳號與群組不在 /etc（LDAP、SSSD）時經 getent 查，跟 0.2.18 的 pwd／grp（NSS）一樣判斷。
func TestPrivateGroupFallsBackToNSS(t *testing.T) {
	savedPasswd, savedGroup, savedGetent := passwdFile, groupFile, getentRow
	t.Cleanup(func() { passwdFile, groupFile, getentRow = savedPasswd, savedGroup, savedGetent })
	dir := t.TempDir()
	passwdFile, groupFile = filepath.Join(dir, "passwd"), filepath.Join(dir, "group")
	pbWrite(t, passwdFile, "root:x:0:0::/root:/bin/sh\nbob:x:1001:5001::/home/bob:/bin/sh\n")
	pbWrite(t, groupFile, "root:x:0:\n")
	nss := map[string]string{
		"passwd 5000": "ldapme:*:5000:5000::/home/ldapme:/bin/bash",
		"group 5000":  "ldapme:*:5000:",
		"group 5001":  "team:*:5001:ldapme",
		"group 5002":  "solo:*:5002:ldapme",
		"group 5003":  "pair:*:5003:ldapme,alice",
	}
	getentRow = func(db string, id uint32) []string {
		if row, ok := nss[fmt.Sprintf("%s %d", db, id)]; ok {
			return strings.Split(row, ":")
		}
		return nil
	}
	for _, c := range []struct {
		gid  uint32
		want bool
		why  string
	}{
		{5000, true, "LDAP 上的私人群組"},
		{5002, true, "LDAP 群組只有自己"},
		{5003, false, "LDAP 群組還有別人"},
		{5001, false, "本機有人以它為主要群組"},
		{6000, false, "哪裡都查不到"},
	} {
		if got := privateGroup(c.gid, 5000); got != c.want {
			t.Errorf("privateGroup(%d, 5000) = %v，預期 %v（%s）", c.gid, got, c.want, c.why)
		}
	}
	if privateGroup(5000, 7000) {
		t.Error("查不到自己的帳號時不能當成私人群組")
	}
}

// 對應 test_release.py 的 test_root_never_follows_directory_links
func TestRootNeverFollowsDirectoryLinks(t *testing.T) {
	// 以 root 執行時不放寬：安裝器本來就拒絕 root，這裡也不留後路。
	f := newFixture(t)
	pbLinkDotdirs(f)
	saved := getuid
	t.Cleanup(func() { getuid = saved })
	getuid = func() int { return 0 }
	_, err := destination(f.home, ".local/bin/0c-server")
	assertErr(t, err, "符號連結.*root")
}

// 對應 test_release.py 的 test_loaded_shell_is_found_through_linked_dotdirs
func TestLoadedShellIsFoundThroughLinkedDotdirs(t *testing.T) {
	pbSkipAsRoot(t)
	// /proc/PID/maps 記的是解開連結後的路徑；比對家目錄的路徑會誤報「還沒載入」。
	f := newFixture(t)
	disk := pbLinkDotdirs(f)
	library := filepath.Join(disk, ".local/lib/fcitx5/lib0c.so")
	must(t, os.MkdirAll(filepath.Dir(library), 0o777))
	pbWrite(t, library, "shell")
	// Python 把 user_processes 換成只回傳這個行程；這裡在假的 /proc 放一個 fcitx5 行程。
	proc := filepath.Join(procRoot, "1234")
	must(t, os.MkdirAll(proc, 0o777))
	pbWrite(t, filepath.Join(proc, "stat"), "1234 (fcitx5) S 1 1234 1234 0 -1\n")
	pbWrite(t, filepath.Join(proc, "comm"), "fcitx5\n")
	pbWrite(t, filepath.Join(proc, "maps"), fmt.Sprintf("7f0000-7f1000 r-xp 00000000 08:01 42   %s\n", library))
	loaded, _ := reportFcitxAddon(f.home, 3*time.Second)
	if !loaded {
		t.Fatalf("經連結安裝的外殼沒被認出已載入")
	}
	if got := f.out.String(); got != "Fcitx5 已載入靈犀注音外殼。\n" {
		t.Fatalf("訊息 = %q", got)
	}
}

// 對應 test_release.py 的 test_install_keeps_only_the_new_backup
func TestInstallKeepsOnlyTheNewBackup(t *testing.T) {
	// #179：每份安裝備份都含整個舊神經模型，以前從不刪。安裝成功後只留收據記錄的這一份，回復照常。
	f := newFixture(t)
	backups := f.path(backupsDir)
	first := f.install()
	f.install()
	must(t, os.MkdirAll(filepath.Join(backups, "0c-install-old_old1", "neural"), 0o777))
	pbWrite(t, filepath.Join(backups, "0c-install-old_old1", "neural/model.onnx"), "old model")
	for _, name := range []string{"upgrade-20261011-025419-t7yd75aw", "manual-dev39-20261003", "0c-user-abcd1234", "0c-install-notours"} {
		must(t, os.Mkdir(filepath.Join(backups, name), 0o777))
	}
	pbWrite(t, filepath.Join(backups, "user.json.pre-hint"), "hand-made copy")
	elsewhere := filepath.Join(f.root, "elsewhere")
	must(t, os.Mkdir(elsewhere, 0o777))
	pbWrite(t, filepath.Join(elsewhere, "keep"), "not ours")
	pbSymlink(t, filepath.Join(backups, "0c-install-linked01"), elsewhere)
	f.put("bin/0c-server", "next engine")
	f.release.Channel = "internal-preview"
	f.saveRelease()

	// Python 的 patch：getuid → 1000、ZC_MANAGED_RELOAD=1、略過 runtime_check、require_desktop_stopped（假 /proc 沒有行程）、
	// clear_session_addon_dirs（目前使用者的家目錄不是 f.home，什麼都不做）、settings_dependencies（ZC_MANAGED_RELOAD=1 時不呼叫）。
	// first_install 換成 True 只是跳過 require_desktop_stopped，假 /proc 沒有行程時結果相同。
	getuid = func() int { return 1000 }
	f.env["ZC_MANAGED_RELOAD"] = "1"
	stubRuntimeCheck(f)
	var out, errOut strings.Builder
	if code := Command([]string{"install", "--bundle", f.bundle, "--home", f.home}, "", "", &out, &errOut); code != 0 {
		t.Fatalf("install 結束碼 %d：%s%s", code, out.String(), errOut.String())
	}
	var receipt struct {
		Backup string `json:"backup"`
	}
	must(t, json.Unmarshal([]byte(f.read(receiptPath)), &receipt))
	backup := receipt.Backup
	want := []string{filepath.Base(backup), "upgrade-20261011-025419-t7yd75aw", "manual-dev39-20261003", "0c-user-abcd1234",
		"0c-install-notours", "user.json.pre-hint", "0c-install-linked01"}
	sort.Strings(want)
	if got := pbNames(t, backups); !reflect.DeepEqual(got, want) {
		t.Fatalf("備份目錄 = %v，預期 %v", got, want)
	}
	if exists(first) {
		t.Fatalf("舊備份 %s 沒刪", first)
	}
	if got := readFile(t, filepath.Join(elsewhere, "keep")); got != "not ours" {
		t.Fatalf("連結指向的檔案 = %q", got)
	}
	f.rollback(backup)
	if got := f.read(".local/bin/0c-server"); got != "new bin/0c-server" {
		t.Fatalf("回復後 0c-server = %q", got)
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}

// 對應 test_release.py 的 test_backup_pruning_refuses_a_linked_backup_directory
func TestBackupPruningRefusesALinkedBackupDirectory(t *testing.T) {
	f := newFixture(t)
	real := filepath.Join(f.root, "external")
	must(t, os.MkdirAll(filepath.Join(real, "0c-install-abcdefgh"), 0o777))
	backups := f.path(backupsDir)
	pbSymlink(t, backups, real)
	if got := pruneBackups(f.home, filepath.Join(backups, "0c-install-new12345")); len(got) != 0 {
		t.Fatalf("pruneBackups = %v，預期 []", got)
	}
	if !exists(filepath.Join(real, "0c-install-abcdefgh")) {
		t.Fatalf("連結指向的備份被刪了")
	}
}

// 對應 test_release.py 的 test_rollback_restores_paired_data_and_keeps_learning
func TestRollbackRestoresPairedDataAndKeepsLearning(t *testing.T) {
	f := newFixture(t)
	first := f.install()
	before := map[string]string{}
	for _, p := range payload {
		before[p.dst] = f.read(p.dst)
	}
	pbWrite(t, filepath.Join(f.bundle, "data/lm.bin"), "next dictionary")
	pbWrite(t, filepath.Join(f.bundle, "bin/0c-server"), "next engine")
	f.release.Version = "0.2.0"
	second := f.install()
	f.rollback(second)
	for target, content := range before {
		if got := f.read(target); got != content {
			t.Fatalf("回復後 %s = %q，預期 %q", target, got, content)
		}
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
	f.rollback(first)
	if f.exists(receiptPath) {
		t.Fatalf("回復到首次安裝前，收據還在")
	}
	if got := readFile(t, f.user); got != "private learning" {
		t.Fatalf("個人詞庫 = %q", got)
	}
}
