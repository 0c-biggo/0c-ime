//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// 小詞庫涵蓋 256 個量化值、精確及前綴路徑、補全、候選視窗和個人學習。
// 詞條位置只對應這份測試詞典。
func TestDecode(t *testing.T) {
	t.Run("toy", func(t *testing.T) {
		checkDecoder(t, "decode", 11566, modelFiles(t, t.TempDir()))
	})
}

func checkDecoder(t *testing.T, name string, count int, args []string) {
	t.Helper()
	var trace struct {
		Header string
		Steps  [][2]string
	}
	if err := loadRecorded(name, &trace); err != nil {
		t.Fatal(err)
	}
	if len(trace.Steps) != count {
		t.Fatalf("解碼測資筆數 %d", len(trace.Steps))
	}

	commands := make([]string, len(trace.Steps))
	for i, step := range trace.Steps {
		commands[i] = step[0]
	}
	lines := decodeLines(t, args, commands)
	if lines[0] != trace.Header {
		t.Fatalf("詞與詞對數 %q，預期 %q", lines[0], trace.Header)
	}
	for i, step := range trace.Steps {
		if !decodeEqual(step[0], lines[i+1], step[1]) {
			t.Fatalf("第 %d 筆 %q，預期 %q，收到 %q", i+1, step[0], step[1], lines[i+1])
		}
	}
}

// 只放寬分數尾數。詞對在 amd64 連最後一位都要相同，避免影響同分排序。
func scoreEqual(got string, want float64, exact bool) bool {
	x, err := strconv.ParseFloat(got, 64)
	return err == nil && (x == want || !exact && !math.IsInf(want, 0) && math.Abs(x-want) <= 1e-9*math.Abs(want))
}

func decodeEqual(command, got, want string) bool {
	if got == want {
		return true
	}
	g, w := strings.Split(got, "\t"), strings.Split(want, "\t")
	if len(g) != len(w) {
		return false
	}
	for i, s := range w {
		if g[i] == s {
			continue
		}
		value := g[i]
		exact := false
		switch command[0] {
		case 'C':
			if i == 0 {
				return false
			}
			a, entry, ok := strings.Cut(value, ":")
			b, expected, _ := strings.Cut(s, ":")
			if !ok || entry != expected {
				return false
			}
			value, s = a, b
		case '?':
			if i > 1 {
				return false
			}
			exact = i == 1 && runtime.GOARCH == "amd64"
		case 'U': // 六個使用量欄位都是浮點數。
		case 'P', 'D', 'H', '0', '1', '8':
			if i != 0 {
				return false
			}
		default:
			return false
		}
		x, err := strconv.ParseFloat(s, 64)
		if err != nil || !scoreEqual(value, x, exact) {
			return false
		}
	}
	return true
}

func TestLattice(t *testing.T) { checkRecorded(t, "queries", 94) }
func TestNBest(t *testing.T)   { checkRecorded(t, "queries", 204) }
func TestEnglish(t *testing.T) { checkRecorded(t, "queries", 1219) }

func TestDamagedLM(t *testing.T) {
	_, m := testModel(t)
	good := m.Encode()
	path := filepath.Join(t.TempDir(), "lm.bin")
	reject := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		out, err := driver(t, "decode", path).CombinedOutput()
		if err != nil || string(out) != "invalid\n" {
			t.Fatalf("%v: %s", err, out)
		}
	}
	reject(nil)
	reject(good[:len(good)-1])
	le := binary.LittleEndian
	mutate := func(off int, value uint32) {
		t.Helper()
		b := bytes.Clone(good)
		le.PutUint32(b[off:], value)
		le.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
		reject(b)
	}
	at := 12
	for i, width := range []int{1, 4, 4, 4, 1, 1} {
		mutate(at, math.MaxUint32)
		n := int(le.Uint32(good[at:]))
		at += 4
		switch i {
		case 0, 4:
			mutate(at, math.MaxUint32)
		case 1, 3:
			mutate(at+4, math.MaxUint32)
		case 2:
			mutate(at, 0)
			mutate(at, 0x7fc00000)
		}
		at += n * width
	}
}
