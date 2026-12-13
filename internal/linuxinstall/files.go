//go:build linux

package linuxinstall

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func digestBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// regular 確認 path 是一般檔案（不是連結）。
func regular(path string) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("需要一般檔案：%s", path)
	}
	return path, nil
}

// copyFile 是 shutil.copy2：內容、權限與修改時間。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	if err = os.Chmod(dst, fi.Mode().Perm()|fi.Mode()&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky)); err != nil {
		return err
	}
	return os.Chtimes(dst, fi.ModTime(), fi.ModTime())
}

// copyMode 是 shutil.copymode。
func copyMode(src, dst string) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}
	return os.Chmod(dst, fi.Mode().Perm())
}

// atomicCopy 把 src 複製到 dst 旁的暫存檔、寫入磁碟後改名取代 dst：讀的人（執行中的 Fcitx5、引擎）只會看到舊檔或完整的新檔，
// 已載入舊檔的行程照舊用舊的 inode。測試以 failAtomicCopy 注入失敗。
var atomicCopy = func(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".")
	if err != nil {
		return err
	}
	tmp := f.Name()
	f.Close()
	defer os.Remove(tmp)
	if err = copyFile(src, tmp); err != nil {
		return err
	}
	if f, err = os.Open(tmp); err == nil {
		err = f.Sync()
		f.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

const tempChars = "abcdefghijklmnopqrstuvwxyz0123456789_"

// mkdtemp 是 tempfile.mkdtemp：權限 0700、名稱 prefix 加 8 個 [a-z0-9_] 字元（舊版清理備份認得這個格式）。
func mkdtemp(dir, prefix string) (string, error) {
	for range 100 {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		for i := range b {
			b[i] = tempChars[int(b[i])%len(tempChars)]
		}
		name := filepath.Join(dir, prefix+string(b[:]))
		err := os.Mkdir(name, 0o700)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("無法在 %s 建立暫存目錄", dir)
}

// pathLess 依 Python pathlib 的排序：逐層比較路徑元件（不是整串字串）。treeDigest 的順序要與舊版 install.py 相同。
func pathLess(a, b string) bool {
	pa, pb := strings.Split(a, "/"), strings.Split(b, "/")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return len(pa) < len(pb)
}

// treeDigest 是整個目錄的指紋：每個目錄與檔案（含執行權限）依序算一行，與舊版 install.py 的 tree_digest 逐位元組相同，
// 新舊兩版建立的備份才能互相核對。目錄裡不接受符號連結。
func treeDigest(root string) (string, error) {
	var names []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(names, func(i, j int) bool { return pathLess(names[i], names[j]) })
	h := sha256.New()
	for _, rel := range names {
		p := filepath.Join(root, rel)
		fi, err := os.Lstat(p)
		if err != nil {
			return "", err
		}
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			return "", fmt.Errorf("目錄不接受符號連結：%s", p)
		case fi.IsDir():
			fmt.Fprintf(h, "D %s\n", rel)
		default:
			d, err := digest(p)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(h, "F %s %s %s\n", rel, strconv.FormatInt(int64(fi.Mode().Perm()&0o111), 8), d)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// copyTree 是 shutil.copytree：目錄與檔案的權限、檔案的修改時間照抄。dst 不能已存在。
// 目錄的權限跟 copytree 一樣在裡面的項目都複製完才套用，唯讀目錄（例如 0500）也複製得進去。
func copyTree(src, dst string) error {
	type dirMode struct {
		path string
		mode fs.FileMode
	}
	var dirs []dirMode
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case fi.IsDir():
			dirs = append(dirs, dirMode{target, fi.Mode().Perm()})
			return os.Mkdir(target, 0o700)
		default:
			return copyFile(p, target)
		}
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		if e := os.Chmod(dirs[i].path, dirs[i].mode); e != nil && err == nil {
			err = e
		}
	}
	return err
}

// removeTree 是 shutil.rmtree；唯讀的子目錄先加上寫入權限再刪。
func removeTree(p string) error {
	err := os.RemoveAll(p)
	if err == nil {
		return nil
	}
	filepath.WalkDir(p, func(q string, d fs.DirEntry, e error) error {
		if e == nil && d.IsDir() {
			os.Chmod(q, 0o700)
		}
		return nil
	})
	return os.RemoveAll(p)
}
