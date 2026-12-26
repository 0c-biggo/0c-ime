//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/binfmt"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 自編的碼表。同碼的字依碼表順序：字頻低的「妤」排在「好」前面。
// ab 有五個字，abv 沒有寫成碼；cd 有兩個字，cdv 另外寫成「界」，要用碼表的。
var tableRows = []string{
	"a 日", "ab 明", "ab 朋", "ab 妤", "ab 謝", "ab 她", "cd 妤", "cd 好", "cdv 界", "cde 她", ", ，", "a, 、",
	"xyz 世界", "[a 你", "abcd 他",
}

type tableSpec struct {
	keys, selection string
	names           map[string]string
	rows            []string
	longest         int
}

func defaultTable() tableSpec {
	return tableSpec{keys: ",[abcdefghijklmnopqrstuvwxyz", selection: "1234567890", rows: tableRows, longest: 4,
		names: map[string]string{"a": "Ａ", "b": "B火"}}
}

func (s tableSpec) write(t *testing.T, user, kind string) {
	t.Helper()
	rank := map[string]int{}
	var entries []lexicon.Entry
	for _, row := range s.rows {
		code, word, _ := strings.Cut(row, " ")
		var reading []zhuyin.Syllable
		for _, k := range code {
			reading = append(reading, zhuyin.Syllable(k))
		}
		entries = append(entries, lexicon.Entry{Surface: word, Reading: reading, PRW: 1 / float64(1+rank[code])})
		rank[code]++
	}
	lex, err := lexicon.Build(entries)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := json.Marshal(map[string]any{"kind": kind, "keys": s.keys, "names": s.names, "selection_keys": s.selection, "longest": s.longest})
	if err != nil {
		t.Fatal(err)
	}
	w := binfmt.NewWriter("ZCTABLE\x00", 1)
	w.Bytes8(meta)
	w.Bytes8(lex.Encode())
	dir := filepath.Join(filepath.Dir(user), "tables")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, kind+".bin"), w.Finish(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func tableEngine(t *testing.T, preset string, flags int) (*engineIPC, string) {
	t.Helper()
	data := quickPack(t, quickWords())
	user := filepath.Join(t.TempDir(), "user.json")
	p, ok := inputstyle.Get(preset)
	if !ok {
		t.Fatalf("沒有操作習慣 %s", preset)
	}
	return connectEngine(t, startStyledIPC(t, data, flags, user, p, styleBits(p.Behavior, flags))), user
}

func tableSession(t *testing.T, kind, preset string, flags int, spec tableSpec) *sessionBox {
	t.Helper()
	e, user := tableEngine(t, preset, flags)
	spec.write(t, user, kind)
	return &sessionBox{engine: e, id: e.openKind(kind).Session}
}

func TestTableFollowsFileOrder(t *testing.T) {
	for _, preset := range quickPresets {
		for _, kind := range []string{"lingmi", "table"} {
			for _, flags := range []int{0, ipcHsuLayout, ipcXiaoheLayout | ipcToneOptional, ipcMixedInput | ipcNineSegment | ipcAutocomplete, ipcSharedMode} {
				s := tableSession(t, kind, preset, flags, defaultTable())
				// 沒有字根名稱的顯示大寫字母。
				if snap := s.typeKeys("cd"); snap.Text() != "CD" || snap.Commit != "" || !slices.Equal(itemTexts(snap), []string{"妤", "好"}) {
					t.Fatalf("%s %s：組字 %q、候選 %q", preset, kind, snap.Text(), itemTexts(snap))
				}
				s.wantCommit(" ", "妤")
				s.typeKeys("cd")
				s.wantCommit("2", "好")
				if snap := s.typeKeys("ab"); snap.Text() != "ＡB火" {
					t.Fatalf("字根名稱 %q", snap.Text())
				}
				// 有字時後面不接猜測。
				if got := itemTexts(s.last); !slices.Equal(got, []string{"明", "朋", "妤", "謝", "她"}) {
					t.Fatalf("ab 的候選 %q", got)
				}
				s.wantCommit("KP4", "謝")
				// 一個碼可以是好幾個字。
				s.typeKeys("xyz")
				s.wantCommit(proto.KeyEnter, "世界")
			}
		}
	}
}

func TestTablePunctuationRoots(t *testing.T) {
	for _, preset := range quickPresets {
		for _, flags := range []int{0, ipcAllHalf | ipcShiftHalf} {
			s := tableSession(t, "lingmi", preset, flags, defaultTable())
			// 逗號、方括號在碼表裡是字根，不先送前一個字，也不受標點寬度影響。
			s.typeKeys(",")
			s.wantCommit(" ", "，")
			s.typeKeys("a,")
			s.wantCommit(" ", "、")
			s.typeKeys("[a")
			s.wantCommit(" ", "你")
			info := s.engine.openKind("lingmi").Info["idle_keys"]
			for _, k := range ",[az" {
				if !strings.ContainsRune(info, k) {
					t.Errorf("%s：沒在打字時不收 %q：%q", preset, k, info)
				}
			}
		}
	}
	// 不是字根的字母不收，交給應用程式。
	spec := defaultTable()
	spec.keys = ",[abcdvexyz"
	s := tableSession(t, "table", "0c", 0, spec)
	if info := s.engine.openKind("table").Info["idle_keys"]; strings.ContainsRune(info, 'q') || !strings.ContainsRune(info, 'x') {
		t.Errorf("沒在打字時收的鍵 %q", info)
	}
	if snap := s.key("q"); snap.Handled || snap.Commit != "" {
		t.Errorf("不是字根的字母：%+v", snap)
	}
}

func TestLingmiLetterSelection(t *testing.T) {
	s := tableSession(t, "lingmi", "0c", 0, defaultTable())
	for i, want := range []string{"朋", "妤", "謝", "她"} {
		if snap := s.typeKeys("ab" + string("vrsf"[i])); !slices.Equal(itemTexts(snap), []string{want}) {
			t.Fatalf("第 %d 個字的候選 %q", i+2, itemTexts(snap))
		}
		s.wantCommit(" ", want)
	}
	// 官方的選字碼有八個，選到第九個字。
	many := defaultTable()
	for _, w := range strings.Split("甲乙丙丁戊己庚辛壬癸", "") {
		many.rows = append(slices.Clone(many.rows), "zz "+w)
	}
	m := tableSession(t, "lingmi", "0c", 0, many)
	for i, want := range strings.Split("乙丙丁戊己庚辛壬", "") {
		m.typeKeys("zz" + string("vrsfwlcb"[i]))
		m.wantCommit(" ", want)
	}
	// 碼表有寫的用碼表的，不是「好」。
	s.typeKeys("cdv")
	s.wantCommit(" ", "界")
	// 只有兩個字，第三個字沒有。
	s.typeKeys("cdr")
	if snap := s.last; snap.Candidates != nil {
		t.Errorf("沒有第三個字卻列出 %q", itemTexts(snap))
	}
	s.press("Escape")
	// 碼已經打滿時也能選。
	spec := defaultTable()
	spec.rows = append(slices.Clone(spec.rows), "abcd 她")
	s = tableSession(t, "lingmi", "0c", 0, spec)
	s.typeKeys("abcdv")
	s.wantCommit(" ", "她")
	s.typeKeys("abcdv")
	if snap := s.key("v"); !snap.Bell || snap.Text() != "ＡB火CDV" || !slices.Equal(itemTexts(snap), []string{"她"}) {
		t.Errorf("打滿之後 %+v", snap)
	}
	// 自訂碼表沒有這種選字法。
	s = tableSession(t, "table", "0c", 0, defaultTable())
	s.typeKeys("abv")
	if snap := s.last; snap.Candidates != nil {
		t.Errorf("自訂碼表列出 %q", itemTexts(snap))
	}
}

func TestTableFullCodeRefusesMoreRoots(t *testing.T) {
	s := tableSession(t, "table", "0c", 0, defaultTable())
	s.typeKeys("abcd")
	if snap := s.key("a"); !snap.Bell || snap.Text() != "ＡB火CD" || !slices.Equal(itemTexts(snap), []string{"他"}) || snap.Commit != "" {
		t.Errorf("第五碼 %+v", snap)
	}
	s.wantCommit(" ", "他")
	// 沒有字時按空白才猜，依字頻排，標出正確的碼。
	if snap := s.typeKeys("abd"); snap.Candidates != nil || snap.Bell {
		t.Errorf("還沒按空白就有候選 %+v", snap)
	}
	snap := s.key(" ")
	if got := itemTexts(snap); snap.Commit != "" || len(got) == 0 || got[0] != "他" || snap.Candidates.Items[0].Note != "猜測 ＡB火CD" {
		t.Errorf("猜測 %+v", snap.Candidates)
	}
	s.wantCommit(" ", "他")
	s.typeKeys("qqqq")
	if snap := s.key(" "); !snap.Bell || snap.Text() != "QQQQ" {
		t.Errorf("猜不到時 %+v", snap)
	}
	// 還能退格改碼；不改就接著打，從新的碼開始，不接在錯的碼後面。
	if snap := s.key(proto.KeyBackspace); snap.Text() != "QQQ" {
		t.Errorf("退格後 %q", snap.Text())
	}
	if snap := s.key("q"); snap.Text() != "QQQQ" {
		t.Errorf("退格後再打 %q", snap.Text())
	}
	for _, code := range []string{"qqqq", "abd"} { // 猜不到、猜得到
		s.press("Escape")
		s.typeKeys(code)
		s.key(" ")
		if snap := s.typeKeys("cd"); snap.Text() != "CD" || snap.Commit != "" {
			t.Errorf("%s 沒有字，接著打 cd 後組字 %q、送出 %q", code, snap.Text(), snap.Commit)
		}
		s.wantCommit(" ", "妤")
	}
}

// 選字鍵照碼表，可以不是 1 開頭，也可以同時是字根。
// 猜得到漢字就不列符號；整張碼表都不是漢字時照樣猜。
func TestTableGuessesHanFirst(t *testing.T) {
	kana := defaultTable()
	kana.rows, kana.longest = []string{"ka か", "ki き", "ku く"}, 2
	for _, c := range []struct {
		spec tableSpec
		code string
		want []string
	}{{defaultTable(), "ax", []string{"她", "妤", "日", "明", "朋", "謝"}}, {kana, "kx", []string{"か", "き", "く"}}} {
		s := tableSession(t, "table", "0c", 0, c.spec)
		s.typeKeys(c.code)
		got := itemTexts(s.key(" "))
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("%s 的猜測 %q，應為 %q", c.code, got, c.want)
		}
	}
}

func TestTableSelectionKeys(t *testing.T) {
	spec := defaultTable()
	spec.selection = "0123456789"
	s := tableSession(t, "table", "0c", 0, spec)
	if keys := s.engine.openKind("table").Info["selection_keys"]; keys != spec.selection {
		t.Errorf("回報的選字鍵 %q", keys)
	}
	if snap := s.typeKeys("ab"); snap.Candidates.Items[0].Key != "0" {
		t.Errorf("候選標籤 %q", snap.Candidates.Items[0].Key)
	}
	s.wantCommit("0", "明")
	s.typeKeys("ab")
	s.wantCommit("KP1", "朋")

	spec = defaultTable()
	spec.selection = "asdf"
	s = tableSession(t, "table", "0c", 0, spec)
	// ab 後面接 a、s、d、f 都沒有碼，當選字鍵；每頁四個。
	if snap := s.typeKeys("ab"); !slices.Equal(itemTexts(snap), []string{"明", "朋", "妤", "謝"}) {
		t.Fatalf("候選 %q", itemTexts(snap))
	}
	s.wantCommit("s", "朋")
	s.typeKeys("ab")
	s.press("PageDown")
	s.wantCommit("a", "她")
	// a 後面接 b 還有碼，cd 後面接 e 也是字根。
	s.typeKeys("cde")
	s.wantCommit(" ", "她")
	s.typeKeys("cd")
	s.wantCommit("s", "好")
}

// 沒有碼表、檔案壞掉都開不起來；匯入之後不必重新啟動引擎。
func TestTableMissingOrBroken(t *testing.T) {
	e, user := tableEngine(t, "0c", 0)
	refuse := func(why string) {
		t.Helper()
		if r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpOpen, Kind: "lingmi"}); r.OK || r.Error == "" {
			t.Errorf("%s卻開啟了：%+v", why, r)
		}
	}
	refuse("沒有碼表")
	path := filepath.Join(filepath.Dir(user), "tables", "lingmi.bin")
	defaultTable().write(t, user, "lingmi")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 7, len(raw) / 2, len(raw) - 1} {
		if err := os.WriteFile(path, raw[:n], 0o600); err != nil {
			t.Fatal(err)
		}
		refuse("檔案不完整")
	}
	flipped := slices.Clone(raw)
	flipped[len(raw)/3] ^= 1
	if err := os.WriteFile(path, flipped, 0o600); err != nil {
		t.Fatal(err)
	}
	refuse("內容被改過")
	for name, edit := range map[string]func(*tableSpec){
		"沒有字根鍵": func(s *tableSpec) { s.keys = "" }, "字根鍵重複": func(s *tableSpec) { s.keys = "abca" }, "大寫字根": func(s *tableSpec) { s.keys = "A" },
		"沒有選字鍵": func(s *tableSpec) { s.selection = "" }, "選字鍵太多": func(s *tableSpec) { s.selection = "1234567890-" },
		"最長碼數不符": func(s *tableSpec) { s.longest = 3 },
	} {
		spec := defaultTable()
		edit(&spec)
		spec.write(t, user, "lingmi")
		refuse(name)
	}
	defaultTable().write(t, user, "lingmi")
	s := &sessionBox{engine: e, id: e.openKind("lingmi").Session}
	s.typeKeys("cd")
	s.wantCommit(" ", "妤")
	// 自訂碼表另有一份，注音與倉頡照常。
	if r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpOpen, Kind: "table"}); r.OK {
		t.Errorf("沒有自訂碼表卻開啟了")
	}
	c := &sessionBox{engine: e, id: e.openKind("cangjie").Session}
	c.typeKeys("vnd")
	c.wantCommit(" ", "好")
	z := &sessionBox{engine: e, id: e.openKind("zhuyin").Session}
	z.typeKeys("su3cl3")
	z.wantText("你好")
}

func TestTableSurvivesRandomKeys(t *testing.T) {
	keys := append(strings.Fields("1 2 0 9 KP1 KP+ Left Right Home End Down Up PageDown PageUp Backspace Delete Escape Enter Tab BackTab ShiftLeft ShiftRight ShiftDelete ShiftBackspace ShiftSpace , [ . A ` = ?"), " ", " ", " ")
	for i, preset := range quickPresets {
		for _, kind := range []string{"lingmi", "table"} {
			spec := defaultTable()
			if i%2 == 1 {
				spec.selection = "asdfv"
			}
			spec.rows = append(slices.Clone(spec.rows), "qqqqqqqqqq "+strings.Repeat("世", 32), "qq "+strings.Repeat("界", 32))
			spec.longest = 10
			s := tableSession(t, kind, preset, ipcAutocomplete, spec)
			r := rand.New(rand.NewPCG(3, uint64(i)))
			for range 3000 {
				switch x := r.IntN(100); {
				case x < 60:
					s.key(string("abcdvrsfqqqqxyz,["[r.IntN(17)]))
				case x < 95:
					s.key(keys[r.IntN(len(keys))])
				case x < 96:
					s.send(proto.Request{Type: proto.Candidates})
				case x < 97:
					s.send(proto.Request{Type: proto.Select, Index: r.IntN(5)})
				case x < 98:
					s.send(proto.Request{Type: proto.Cursor, To: r.IntN(3)})
				case x < 99:
					s.send(proto.Request{Type: proto.Commit})
				default:
					s.send(proto.Request{Type: proto.Toggle})
				}
			}
			s.send(proto.Request{Type: proto.Cancel})
			s.send(proto.Request{Type: proto.Mode})
			s.typeKeys("qqqqqqqqqq")
			s.wantCommit(" ", strings.Repeat("世", 32))
		}
	}
}
