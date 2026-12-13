//go:build linux

package linuxinstall

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type linkStep struct {
	path string
	info syscall.Stat_t
}

// linkSteps 逐層解開目錄連結 link，依序回傳經過的每一層（含中途的連結）；最後一層是實際的目錄。
// lstat 可在測試中替換（一般使用者做不出屬於別人的連結）。
var lstat = syscall.Lstat

func linkSteps(link string) ([]linkStep, error) {
	current := realpath(filepath.Dir(link))
	pending := []string{filepath.Base(link)}
	var steps []linkStep
	hops := 0
	for len(pending) > 0 {
		part := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if part == ".." {
			current = filepath.Dir(current)
			continue
		}
		step := filepath.Join(current, part)
		var st syscall.Stat_t
		if err := lstat(step, &st); err != nil {
			return nil, fmt.Errorf("%s 指向的 %s 不存在或讀不到（%v）；磁碟沒掛上時請先掛上", link, step, err)
		}
		steps = append(steps, linkStep{step, st})
		if st.Mode&syscall.S_IFMT != syscall.S_IFLNK {
			current = step
			continue
		}
		hops++
		if hops > 40 {
			return nil, fmt.Errorf("%s 經過的連結太多層", link)
		}
		target, err := os.Readlink(step)
		if err != nil {
			return nil, err
		}
		if filepath.IsAbs(target) {
			current = "/"
		}
		var parts []string
		for _, p := range strings.Split(target, "/") {
			if p != "" && p != "." {
				parts = append(parts, p)
			}
		}
		for i := len(parts) - 1; i >= 0; i-- {
			pending = append(pending, parts[i])
		}
	}
	return steps, nil
}

// passwdFile、groupFile：privateGroup 讀的帳號資料；測試換成暫存檔。
var passwdFile, groupFile = "/etc/passwd", "/etc/group"

func readColonFile(path string) [][]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var rows [][]string
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64*1024), 1<<20)
	for s.Scan() {
		line := s.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		rows = append(rows, strings.Split(line, ":"))
	}
	return rows
}

// privateGroup：這個群組只有 uid 一個人。Debian、Ubuntu 預設的使用者私人群組：登入後 umask 是 002，新目錄都是 775，
// 群組可寫不代表別人可寫（Debian 的 OpenSSH 對 ~/.ssh 也是這樣認定，user-group-modes.patch）。
// 查不到帳號或群組時當成不是私人群組（拒絕）。
func privateGroup(gid, uid uint32) bool {
	me := ""
	members := map[string]bool{}
	for _, f := range readColonFile(passwdFile) {
		if len(f) < 4 {
			continue
		}
		if f[2] == strconv.FormatUint(uint64(uid), 10) && me == "" {
			me = f[0]
		}
		if f[3] == strconv.FormatUint(uint64(gid), 10) {
			members[f[0]] = true
		}
	}
	found := false
	for _, f := range readColonFile(groupFile) {
		if len(f) < 4 || f[2] != strconv.FormatUint(uint64(gid), 10) {
			continue
		}
		found = true
		for _, m := range strings.Split(f[3], ",") {
			if m = strings.TrimSpace(m); m != "" {
				members[m] = true
			}
		}
		break
	}
	// 帳號或群組不在 /etc（LDAP、SSSD 等）：照 0.2.18（pwd.getpwuid、grp.getgrgid 經 NSS）改問 getent。
	// 跟 Python 的 pwd.getpwall 一樣，主要群組是這個 gid 的其他帳號只列得出本機檔案裡的。
	if me == "" {
		if f := getentRow("passwd", uid); len(f) >= 4 {
			me = f[0]
			if f[3] == strconv.FormatUint(uint64(gid), 10) {
				members[me] = true
			}
		}
	}
	if !found {
		if f := getentRow("group", gid); len(f) >= 4 {
			found = true
			for _, m := range strings.Split(f[3], ",") {
				if m = strings.TrimSpace(m); m != "" {
					members[m] = true
				}
			}
		}
	}
	if me == "" || !found {
		return false
	}
	return len(members) == 1 && members[me]
}

// getentRow：`getent <database> <id>` 的那一列（經 NSS）；查不到或沒有 getent 時是 nil。測試換掉。
var getentRow = func(database string, id uint32) []string {
	out, err := exec.Command("getent", database, strconv.FormatUint(uint64(id), 10)).Output()
	if err != nil {
		return nil
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if line == "" {
		return nil
	}
	return strings.Split(line, ":")
}

// getuid 是目前使用者；測試換掉以模擬 root。
var getuid = os.Getuid

// checkDirectoryLink：家目錄底下的目錄連結（例如 ~/.local → /mnt/md0/me/.local，#250）只接受別人動不了的：
//
//   - 連結本身與它指向的目錄都屬於目前使用者，指向的目錄別人不可寫；
//   - 從根目錄走到那裡經過的每一層都屬於目前使用者或 root；別人可寫的上層只接受有黏著位的（/tmp），
//     否則對方可以把整個目錄換掉，下一次更新就把程式裝到對方準備的地方、Fcitx5 也會載入那裡的外殼。
//
// 「別人可寫」是其他人可寫，或群組可寫而群組裡還有別人（privateGroup）。家目錄與它的上層不檢查：安裝本來就信任它們，
// 要檢查的是連結多帶進來的路徑。root 一律不接受。
func checkDirectoryLink(home, link string) error {
	uid := getuid()
	if uid == 0 {
		return fmt.Errorf("以 root 執行時不跟隨連結：%s", link)
	}
	steps, err := linkSteps(link)
	if err != nil {
		return err
	}
	realHome := realpath(home)
	trusted := map[string]bool{realHome: true}
	for _, p := range parents(realHome) {
		trusted[p] = true
	}
	last := len(steps) - 1
	for i, s := range steps {
		if trusted[s.path] && i != last {
			continue
		}
		own := i == 0 || i == last // 連結本身與實際的目錄不接受 root 擁有：/usr/share 不是使用者的目錄
		if int(s.info.Uid) != uid && (own || s.info.Uid != 0) {
			return fmt.Errorf("%s 經過的 %s 屬於其他使用者", link, s.path)
		}
		mode := s.info.Mode
		if mode&syscall.S_IFMT == syscall.S_IFLNK {
			continue
		}
		if mode&syscall.S_IFMT != syscall.S_IFDIR {
			return fmt.Errorf("%s 指向的 %s 不是目錄", link, s.path)
		}
		writable := mode&0o002 != 0 || (mode&0o020 != 0 && !privateGroup(s.info.Gid, uint32(uid)))
		if writable && (i == last || mode&syscall.S_ISVTX == 0) {
			return fmt.Errorf("%s 經過的 %s 群組或其他人可寫；請執行 chmod go-w %s 後重試", link, s.path, shellQuote(s.path))
		}
	}
	return nil
}

// shellQuote 是 shlex.quote。
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("@%+=:,./-_", c)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// checkTargetLinks：path 本身不能是連結（連結的檔案或目錄換新時會變成一般檔案，或寫到連結指向的別處）；
// 上層的目錄連結照 checkDirectoryLink 判斷。follow=false（備份裡的檔案）一律拒絕。
func checkTargetLinks(home, path string, follow bool) error {
	if isSymlink(path) {
		return fmt.Errorf("安裝目標不接受符號連結：%s", path)
	}
	for _, part := range parents(path) {
		if part == home {
			break
		}
		if !isSymlink(part) {
			continue
		}
		relative, err := filepath.Rel(home, part)
		if err != nil {
			relative = part
		}
		if !follow || strings.HasPrefix(relative, managedDir+"/") {
			return fmt.Errorf("安裝目標不接受符號連結：%s（安裝工具自己的目錄）", part)
		}
		if err := checkDirectoryLink(home, part); err != nil {
			return fmt.Errorf("安裝目標不接受這個符號連結：%v", err)
		}
	}
	return nil
}

// destination 是家目錄裡要寫入的檔案路徑；連結與非一般檔案在動手前就拒絕。
func destination(home, relative string, follow ...bool) (string, error) {
	f := len(follow) == 0 || follow[0]
	path := filepath.Join(home, relative)
	if err := checkTargetLinks(home, path, f); err != nil {
		return "", err
	}
	if fi, err := os.Stat(path); err == nil && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("安裝目標不是一般檔案：%s", path)
	}
	return path, nil
}

func treeDestination(home, relative string) (string, error) {
	path := filepath.Join(home, relative)
	if err := checkTargetLinks(home, path, true); err != nil {
		return "", err
	}
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		return "", fmt.Errorf("安裝目標不是目錄：%s", path)
	}
	return path, nil
}

// backupsPath 是這個使用者的套件備份目錄（解開上層連結後的實際路徑）；它本身或個人資料目錄裡的連結一律拒絕。
func backupsPath(home string) (string, error) {
	p, err := treeDestination(home, backupsDir)
	if err != nil {
		return "", err
	}
	return realpath(p), nil
}
