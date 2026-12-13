//go:build linux

package linuxinstall

// 與舊版 install.py 相同的文字處理：設定檔改寫後的位元組要和 Python 版一樣，
// 備份裡的雜湊（transaction.json）才能讓新舊兩版的工具互相核對。

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// pySpace 是 Python str.isspace() 的空白：unicode.IsSpace 再加上 \x1c–\x1f。
func pySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

func pyStrip(s string) string  { return strings.TrimFunc(s, pySpace) }
func pyLstrip(s string) string { return strings.TrimLeftFunc(s, pySpace) }

// pyLineBreak 回報 s[i:] 開頭的換行長度（\r\n 為 2），不是換行時為 0。與 Python str.splitlines() 認得的換行相同。
func pyLineBreak(s string, i int) int {
	switch c := s[i]; c {
	case '\r':
		if i+1 < len(s) && s[i+1] == '\n' {
			return 2
		}
		return 1
	case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e:
		return 1
	}
	if strings.HasPrefix(s[i:], "\u0085") || strings.HasPrefix(s[i:], " ") || strings.HasPrefix(s[i:], " ") {
		if s[i] == 0xc2 {
			return 2
		}
		return 3
	}
	return 0
}

// splitLines 是 Python 的 str.splitlines(keepends)。
func splitLines(s string, keepends bool) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		n := pyLineBreak(s, i)
		if n == 0 {
			i++
			continue
		}
		if keepends {
			out = append(out, s[start:i+n])
		} else {
			out = append(out, s[start:i])
		}
		i += n
		start = i
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// splitFields 是 Python 的 str.split(None, maxsplit)：最後一欄保留其中與結尾的空白。
func splitFields(s string, maxsplit int) []string {
	var out []string
	i := 0
	for len(out) < maxsplit {
		for i < len(s) && pySpace(rune(s[i])) {
			i++
		}
		if i >= len(s) {
			return out
		}
		j := i
		for j < len(s) && !pySpace(rune(s[j])) {
			j++
		}
		out = append(out, s[i:j])
		i = j
	}
	for i < len(s) && pySpace(rune(s[i])) {
		i++
	}
	if i < len(s) {
		out = append(out, s[i:])
	}
	return out
}

// partition 是 Python 的 str.partition。
func partition(s, sep string) (string, string, string) {
	before, after, ok := strings.Cut(s, sep)
	if !ok {
		return s, "", ""
	}
	return before, sep, after
}

// realpath 是 Python 的 os.path.realpath（Path.resolve()）：不存在的部分照字面接上。
func realpath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	dir, base := filepath.Dir(abs), filepath.Base(abs)
	if dir == abs {
		return abs
	}
	if fi, err := os.Lstat(abs); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		// 斷掉的連結：照它指向的路徑接下去。
		if target, err := os.Readlink(abs); err == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(realpath(dir), target)
			}
			return filepath.Clean(target)
		}
	}
	return filepath.Join(realpath(dir), base)
}

// isRelativeTo 是 Path.is_relative_to：p 等於 base 或在它底下（逐層比較，不是字串前綴）。
func isRelativeTo(p, base string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}

// parents 是 Path.parents：由近到遠的每一層上層目錄。
func parents(p string) []string {
	var out []string
	for {
		d := filepath.Dir(p)
		if d == p {
			return out
		}
		out = append(out, d)
		p = d
	}
}

func isSymlink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
