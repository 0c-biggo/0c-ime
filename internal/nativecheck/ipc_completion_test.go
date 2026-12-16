//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #142：系統詞庫收 16 與 15 個音節的網路梗，超過一般詞的解碼上限 8。旋風照教育部辭典讀 ㄒㄩㄢˋ ㄈㄥ。
const (
	systemLong         = "新阿姆斯特朗旋風噴射阿姆斯特朗砲"
	systemLongReading  = "ㄒㄧㄣ " + systemShortReading
	systemShort        = "阿姆斯特朗旋風噴射阿姆斯特朗砲"
	systemShortReading = "ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ ㄒㄩㄢˋ ㄈㄥ ㄆㄣ ㄕㄜˋ ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ ㄆㄠˋ"
)

// longWordEngine 的系統詞庫有長詞與它的每個字、常見的短詞與同音字。機率取自重建的資料包：長詞沒有語料詞頻，
// 在平滑後的最低值 1.6e-8；新 4e-4、阿 3.9e-4、阿姆斯特朗 1.7e-6。withLong 為假時是沒有長詞的對照組：照字拼湊會打出常用的「炮」。
func longWordEngine(t *testing.T, withLong bool) *engineIPC {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	add := func(w, r string, p float64) {
		entries = append(entries, lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: 1})
		sys.SetUni(w, p)
	}
	syls := zhuyin.ParseReading(systemLongReading)
	for i, r := range []rune(systemLong) {
		add(string(r), string(syls[i]), 1e-4)
	}
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"新", "ㄒㄧㄣ", 4e-4}, {"心", "ㄒㄧㄣ", 1e-4}, {"欣", "ㄒㄧㄣ", 1.4e-5}, {"啊", "ㄚ", 2e-4}, {"母", "ㄇㄨˇ", 1e-3},
		{"炮", "ㄆㄠˋ", 1e-3}, {"泡", "ㄆㄠˋ", 1e-3}, {"是", "ㄕˋ", 1e-2}, {"大", "ㄉㄚˋ", 1e-2}, {"大炮", "ㄉㄚˋ ㄆㄠˋ", 1e-5},
		{"阿姆斯特朗", "ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ", 1.7e-6}, {"阿姆斯特丹", "ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄉㄢ", 4.4e-6}, {"丹", "ㄉㄢ", 1e-4},
		{"旋風", "ㄒㄩㄢˋ ㄈㄥ", 1e-5}, {"噴射", "ㄆㄣ ㄕㄜˋ", 1e-5}, {"阿", "ㄚ", 3.9e-4},
	} {
		add(e.w, e.r, e.p)
	}
	if withLong {
		add(systemLong, systemLongReading, 1.6e-8)
		add(systemShort, systemShortReading, 1.6e-8)
	}
	sys.SetBi("新", "阿", 2.1e-3) // 「新阿」解成「新｜阿」，和資料包相同（#143 的跨分段補全要測得到）
	data, _ := engineTestPack(t, entries, sys)
	return connectEngine(t, startIPC(t, data, 0))
}

func TestSystemLongWord(t *testing.T) {
	before := longWordEngine(t, false)
	if got := before.typeReading(before.open(proto.ModeZhuyin), systemLongReading).Text(); got == systemLong {
		t.Fatal("沒有長詞時不該剛好打得出來，測試沒有意義")
	}
	e := longWordEngine(t, true)
	for _, c := range []struct{ reading, want string }{
		{systemLongReading, systemLong}, // 整個詞，不是「新」加不帶新的詞
		{systemShortReading, systemShort},
		{"ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ", "阿姆斯特朗"},
		{"ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄉㄢ", "阿姆斯特丹"},
		{"ㄒㄧㄣ ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ", "新阿姆斯特朗"},
		{systemLongReading + " ㄕˋ ㄉㄚˋ ㄆㄠˋ", systemLong + "是大炮"}, // 長詞後面照常接
		{"ㄕˋ " + systemShortReading, "是" + systemShort},         // 長詞前面照常接
	} {
		id := e.open(proto.ModeZhuyin)
		if got := e.typeReading(id, c.reading).Text(); got != c.want {
			t.Errorf("%s：%q，want %q", c.reading, got, c.want)
		}
		if snap := e.key(id, proto.KeyEnter); snap.Commit != c.want {
			t.Errorf("%s 提交：%q，want %q", c.reading, snap.Commit, c.want)
		}
	}
}

// 打到「新阿姆斯特朗」「阿姆斯特朗旋」就提示長詞，按 Tab 收下：長詞（1.6e-8）勝過「新｜阿姆斯特朗」
// （4e-4 × 1.7e-6），解碼尾端成為長詞的前綴。只打「阿姆斯特朗」不提示長詞，「新阿」也不提示。
func TestSystemLongWordTab(t *testing.T) {
	e := longWordEngine(t, true)
	for _, r := range []string{"ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ", "ㄒㄧㄣ ㄚ"} {
		if snap := e.typeReading(e.open(proto.ModeZhuyin), r); snap.Suggestion != "" {
			t.Errorf("%s 不該提示長詞：%q", r, snap.Suggestion)
		}
	}
	for _, c := range []struct{ reading, want string }{
		{"ㄒㄧㄣ ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ", systemLong},
		{"ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ ㄒㄩㄢˋ", systemShort},
	} {
		id := e.open(proto.ModeZhuyin)
		if snap := e.typeReading(id, c.reading); snap.SuggestedText() != c.want {
			t.Errorf("%s 的提示：%q＋%q", c.reading, snap.Text(), snap.Suggestion)
		}
		snap := e.key(id, proto.KeyTab)
		if snap.Text() != c.want {
			t.Errorf("%s＋Tab：%q（建議 %q）", c.reading, snap.Text(), snap.Suggestion)
			continue
		}
		if snap = e.key(id, proto.KeyEnter); snap.Commit != c.want {
			t.Errorf("%s＋Tab 提交：%q", c.reading, snap.Commit)
		}
	}
}

// #143：系統詞庫的長成語。機率取自資料包（data-142）：成語與「不散的筵席」沒有語料詞頻，在平滑後的最低值；
// 一般詞有系統 bigram。
const (
	idiom          = "天下沒有不散的筵席"
	idiomReading   = "ㄊㄧㄢ ㄒㄧㄚˋ ㄇㄟˊ ㄧㄡˇ ㄅㄨˋ ㄙㄢˋ ㄉㄜ˙ ㄧㄢˊ ㄒㄧˊ"
	idiomTyped     = "ㄊㄧㄢ ㄒㄧㄚˋ ㄇㄟˊ ㄧㄡˇ ㄅㄨˋ"
	idiomRest      = "散的筵席"
	idiomTail      = "不散的筵席"
	idiomOther     = "沒有不透風的牆"
	idiomOtherRead = "ㄇㄟˊ ㄧㄡˇ ㄅㄨˋ ㄊㄡˋ ㄈㄥ ㄉㄜ˙ ㄑㄧㄤˊ"
)

func idiomEngine(t *testing.T, learned bool) *engineIPC {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	add := func(w, r string, p float64) {
		entries = append(entries, lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: 1})
		sys.SetUni(w, p)
	}
	syls := zhuyin.ParseReading(idiomReading)
	for i, r := range []rune(idiom) {
		add(string(r), string(syls[i]), 1e-4)
	}
	other := zhuyin.ParseReading(idiomOtherRead)
	for i, r := range []rune(idiomOther) {
		add(string(r), string(other[i]), 1e-4)
	}
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"天下", "ㄊㄧㄢ ㄒㄧㄚˋ", 3.4e-5}, {"沒有", "ㄇㄟˊ ㄧㄡˇ", 7e-4}, {"不", "ㄅㄨˋ", 1e-3}, {"天下沒有", "ㄊㄧㄢ ㄒㄧㄚˋ ㄇㄟˊ ㄧㄡˇ", 1.4e-7},
		{"不散", "ㄅㄨˋ ㄙㄢˋ", 3e-7}, {"筵席", "ㄧㄢˊ ㄒㄧˊ", 1.4e-7}, {"透風", "ㄊㄡˋ ㄈㄥ", 1e-6}, {"的", "ㄉㄜ˙", 1.7e-2},
		{"不同", "ㄅㄨˋ ㄊㄨㄥˊ", 3e-4}, {"不會", "ㄅㄨˋ ㄏㄨㄟˋ", 5e-4}, {"不是", "ㄅㄨˋ ㄕˋ", 1e-3},
		{idiom, idiomReading, 1.6e-8}, {idiomTail, "ㄅㄨˋ ㄙㄢˋ ㄉㄜ˙ ㄧㄢˊ ㄒㄧˊ", 1.6e-8}, {idiomOther, idiomOtherRead, 1.6e-8},
	} {
		add(e.w, e.r, e.p)
	}
	sys.SetBi("天下", "沒有", 1.3e-3)
	sys.SetBi("沒有", "不", 1.7e-3)
	sys.SetBi("沒有", idiomTail, 1.7e-6)
	data, lex := engineTestPack(t, entries, sys)
	dir := t.TempDir()
	if learned {
		learnIdiomSplit(t, dir, data, lex)
	}
	return connectEngine(t, startUserIPC(t, data, 0, filepath.Join(dir, "user.json")))
}

// 與原 Go 測試的 Learn 一致，前兩段為自動選字，只有末段手選。
// 整句直接選末五字會以整個成語作為前文，無法重現「沒有｜不散的筵席」。
func learnIdiomSplit(t *testing.T, dir, data string, lex *lexicon.Compact) {
	t.Helper()
	indices := map[string]int{}
	i := 0
	lex.All(func(e lexicon.Entry) { indices[e.Surface] = i; i++ })
	var path []int
	for _, word := range []string{"天下", "沒有", idiomTail} {
		idx, ok := indices[word]
		if !ok {
			t.Fatal("詞庫缺少", word)
		}
		path = append(path, idx)
	}
	cmd := fmt.Sprintf("L\t0:%d,0:%d,1:%d\t", path[0], path[1], path[2])
	lines := decodeLines(t, []string{"--data", data}, []string{"T\t1700000000\t", cmd, "w\t\t"})
	got := lines[3]
	want := dataRead(t, "testdata/replay", "idiom_split.json")
	if !compareValue(fixedStore(t, string(want)), fixedStore(t, got)) {
		t.Fatalf("手選切法存檔不符 %s", got)
	}
	dataWrite(t, dir, "user.json", []byte(got))
}

// 打「天下沒有不」要提示「散的筵席」，按 Tab 收下。學到「沒有｜不散的筵席」之後解碼成「天下｜沒有｜不」，
// 最後一段只剩「不」，以前就不再提示（#143）。
func TestCrossSegmentIdiomCompletion(t *testing.T) {
	for _, learned := range []bool{false, true} {
		e := idiomEngine(t, learned)
		id := e.open(proto.ModeZhuyin)
		snap := e.typeReading(id, idiomTyped)
		// 重現條件：沒學過時尾端整段是成語的開頭；學過切法後切成「天下｜沒有｜不」，否則測不到跨分段。
		if split := len(snap.Preedit) > 1; split != learned {
			t.Fatalf("學過切法=%v：組字 %+v", learned, snap.Preedit)
		}
		if snap.Suggestion != idiomRest || snap.SuggestedText() != idiom {
			t.Errorf("學過切法=%v：%q 的提示 %q（%q）", learned, snap.Text(), snap.Suggestion, snap.SuggestedText())
			continue
		}
		snap = e.key(id, proto.KeyTab)
		if snap.Text() != idiom {
			t.Errorf("學過切法=%v：Tab 之後 %q", learned, snap.Text())
			continue
		}
		if snap = e.key(id, proto.KeyEnter); snap.Commit != idiom {
			t.Errorf("學過切法=%v：提交 %q", learned, snap.Commit)
		}
	}
}

// 同一個原因的反例：「沒有不」之後多半是「不同」「不會」，不提示「沒有不透風的牆」；學過切法也一樣。
func TestCrossSegmentNoEagerIdiom(t *testing.T) {
	for _, learned := range []bool{false, true} {
		e := idiomEngine(t, learned)
		if snap := e.typeReading(e.open(proto.ModeZhuyin), "ㄇㄟˊ ㄧㄡˇ ㄅㄨˋ"); snap.Suggestion != "" {
			t.Errorf("學過切法=%v：沒有不 不該提示：%q", learned, snap.SuggestedText())
		}
	}
}
