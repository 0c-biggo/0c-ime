package tables

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/binfmt"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/robustio"
)

var importedAt = time.Date(2026, 12, 26, 18, 0, 0, 0, time.FixedZone("", 8*3600))

func encode(t *testing.T, kind, s string) []byte {
	t.Helper()
	table, err := Parse(kind, []byte(s))
	if err != nil {
		t.Fatal(err)
	}
	b, err := table.Encode(kind, SourceFile, "sample.cin", importedAt)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 寫出來的檔案照 docs/zigen-tables.md：引擎依這個格式讀。
func TestEncodeFormat(t *testing.T) {
	r := binfmt.NewReader(encode(t, KindTable, sample), "ZCTABLE\x00", 1)
	head, body := r.View(1), r.View(1)
	if err := r.Done(); err != nil {
		t.Fatal(err)
	}
	const want = `{"kind":"table","title":"測試碼表","keys":",abc","names":{",":"，","a":"甲","b":"乙","c":"丙"},"selection_keys":"0123456789",` +
		`"longest":3,"codes":5,"entries":6,"chars":5,"source":"file","file":"sample.cin","imported_at":"2026-12-26T18:00:00+08:00"}`
	if string(head) != want {
		t.Fatalf("有 %s\n要 %s", head, want)
	}
	lex, err := lexicon.Decode(body)
	if err != nil {
		t.Fatal(err)
	}
	// 每一鍵一個讀音，PRW 是 1/(1+順位)。
	prw := map[string]float64{}
	for _, e := range lex.Exact([]zhuyin.Syllable{"a", "b"}) {
		prw[e.Surface] = e.PRW
	}
	if !reflect.DeepEqual(prw, map[string]float64{"地": 1, "人": 0.5}) {
		t.Fatal(prw)
	}
	if !lex.HasPrefix([]zhuyin.Syllable{"a", "b"}) || lex.HasPrefix([]zhuyin.Syllable{"b"}) || lex.LongestWord() != 3 || lex.Len() != 6 {
		t.Fatal("查不到以前幾鍵開頭的碼")
	}
}

// 沒有宣告名稱的鍵不列、沒用到的鍵不收，沒有碼表名稱時用檔名；「<」「&」在 JSON 裡不改寫。
func TestEncodeFallbacks(t *testing.T) {
	r := binfmt.NewReader(encode(t, KindTable, "%keyname begin\na 甲\nq 手\n%keyname end\n"+chardef("a<&\" 天")), magic, version)
	var m meta
	head := r.View(1)
	if err := json.Unmarshal(head, &m); err != nil {
		t.Fatal(err)
	}
	if m.Title != "sample" || m.Keys != `"&12345<az` || len(m.Names) != 1 || !strings.Contains(string(head), `"\"&12345<az"`) {
		t.Fatalf("%+v\n%s", m, head)
	}
}

func TestSaveReadDelete(t *testing.T) {
	base := filepath.Join(t.TempDir(), "0c-zigen")
	if s := Read(base, KindLingmi); s != (Status{Kind: KindLingmi, State: StateNone}) {
		t.Fatalf("%+v", s)
	}
	if err := Delete(base, KindLingmi); err != nil {
		t.Fatal(err)
	}
	if err := Save(base, KindLingmi, encode(t, KindLingmi, sample)); err != nil {
		t.Fatal(err)
	}
	want := Status{Kind: KindLingmi, State: StateReady, Title: "測試碼表", File: "sample.cin", Chars: 5, Source: SourceFile, ImportedAt: "2026-12-26T18:00:00+08:00"}
	if s := Read(base, KindLingmi); s != want {
		t.Fatalf("%+v", s)
	}
	if info, err := os.Stat(Path(base, KindLingmi)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode(), err)
	}
	if s := Read(base, KindTable); s.State != StateNone {
		t.Fatalf("兩種各自一份：%+v", s)
	}
	if err := Delete(base, KindLingmi); err != nil || Read(base, KindLingmi).State != StateNone {
		t.Fatal(err)
	}
}

func TestReadBroken(t *testing.T) {
	good := encode(t, KindTable, sample)
	flipped := append([]byte(nil), good...)
	flipped[len(flipped)/2] ^= 0xff
	container := func(head string, lex []byte) []byte {
		w := binfmt.NewWriter(magic, version)
		w.String(head)
		w.Bytes8(lex)
		return w.Finish()
	}
	r := binfmt.NewReader(good, magic, version)
	head, lex := string(r.View(1)), r.View(1)
	for name, data := range map[string][]byte{
		"空檔": nil, "截斷": good[:len(good)-9], "內容變了": flipped, "別種的碼表": encode(t, KindLingmi, sample),
		"不是 JSON": container("{", lex), "詞庫壞掉": container(head, lex[:20]), "最長的碼不符": container(strings.Replace(head, `"longest":3`, `"longest":4`, 1), lex), "字根鍵重複": container(strings.Replace(head, `",abc"`, `",abca"`, 1), lex),
		"選字鍵不能用": container(strings.Replace(head, "0123456789", "0123456788", 1), lex), "沒有字根鍵": container(strings.Replace(head, `"keys":",abc"`, `"keys":""`, 1), lex),
	} {
		base := t.TempDir()
		if err := Save(base, KindTable, data); err != nil {
			t.Fatal(err)
		}
		if s := Read(base, KindTable); s.State != StateBroken || s.Detail != "碼表檔已經損壞，請重新匯入。" {
			t.Errorf("%s：%+v", name, s)
		}
	}
}

// 寫檔失敗時原有的碼表不動，也不留下暫存檔。
func TestSaveFailureKeepsTheOldTable(t *testing.T) {
	base := t.TempDir()
	if err := Save(base, KindTable, encode(t, KindTable, sample)); err != nil {
		t.Fatal(err)
	}
	before := Read(base, KindTable)
	for want, errno := range map[string]syscall.Errno{"寫不進碼表檔": robustio.SharingViolation, "磁碟空間不足": syscall.ENOSPC} {
		restore := robustio.SetForTest(func(o, n string) error { return &os.LinkError{Op: "rename", Old: o, New: n, Err: errno} }, nil)
		err := Save(base, KindTable, []byte("新的"))
		restore()
		if err == nil || !strings.HasPrefix(err.Error(), want) || !errors.Is(err, errno) {
			t.Fatal(err)
		}
		if s := Read(base, KindTable); s != before {
			t.Fatalf("%+v", s)
		}
		if files, _ := os.ReadDir(filepath.Dir(Path(base, KindTable))); len(files) != 1 {
			t.Fatalf("留下暫存檔：%v", files)
		}
	}
	// 引擎正在讀，等一下就好。
	calls := 0
	restore := robustio.SetForTest(func(o, n string) error {
		if calls++; calls < 3 {
			return &os.LinkError{Op: "rename", Old: o, New: n, Err: robustio.SharingViolation}
		}
		return os.Rename(o, n)
	}, nil)
	defer restore()
	if err := Save(base, KindTable, encode(t, KindTable, strings.Replace(sample, "測試碼表", "新碼表", 1))); err != nil || Read(base, KindTable).Title != "新碼表" {
		t.Fatal(err)
	}
}

func TestReadSource(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.cin")
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, MaxSource+1); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{dir: "這是資料夾，請選裡面的碼表檔。", filepath.Join(dir, "沒有.cin"): "找不到這個檔案。", big: "這個檔案超過 32 MB，不像是碼表檔。"} {
		if _, err := ReadSource(path); err == nil || err.Error() != want {
			t.Errorf("%s：%v", path, err)
		}
	}
	if _, err := ReadSource(filepath.Join(dir, "沒有.cin")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}
