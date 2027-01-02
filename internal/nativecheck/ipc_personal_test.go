//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const armstrong = "新阿姆斯特朗回旋加速噴氣式阿姆斯特朗砲"
const armstrongReading = "ㄒㄧㄣ ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ ㄏㄨㄟˊ ㄒㄩㄢˊ ㄐㄧㄚ ㄙㄨˋ ㄆㄣ ㄑㄧˋ ㄕˋ ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ ㄆㄠˋ"

// vocabEngine 的詞庫有每個字的單字，加上「世界」和幾個一般詞；單字拼湊的機率比自訂詞的下限低。
func vocabPack(t *testing.T, flags int) string {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	add := func(w, r string, p float64) {
		entries = append(entries, lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: 1})
		sys.SetUni(w, p)
	}
	syls := zhuyin.ParseReading(armstrongReading)
	for i, r := range []rune(armstrong) {
		add(string(r), string(syls[i]), 1e-4)
	}
	sys.SetUni("新", 1e-2) // 常用字
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"是", "ㄕˋ", 1e-2}, {"界", "ㄐㄧㄝˋ", 1e-4}, {"介", "ㄐㄧㄝˋ", 1e-4}, {"結", "ㄐㄧㄝˊ", 2e-5}, {"傑", "ㄐㄧㄝˊ", 4e-5}, {"世", "ㄕˋ", 4e-5},
		{"世界", "ㄕˋ ㄐㄧㄝˋ", 5e-4}, {"阿姆斯特朗", "ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ", 1e-6}, {"加速", "ㄐㄧㄚ ㄙㄨˋ", 1e-5},
		{"阿姆斯特丹", "ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄉㄢ", 1e-3}, {"丹", "ㄉㄢ", 1e-4},
		// 各字數的分布：自訂詞下限取第 90 百分位
		{"甲乙", "ㄐㄧㄚˇ ㄧˇ", 1e-6}, {"丙丁", "ㄅㄧㄥˇ ㄉㄧㄥ", 2e-6},
		// 真實資料包最長的系統詞是 9 字、機率在最低值：比它長的自訂詞下限很低，補全要靠親手加入的證據
		{"甲乙丙丁戊己庚辛壬", "ㄐㄧㄚˇ ㄧˇ ㄅㄧㄥˇ ㄉㄧㄥ ㄨˋ ㄐㄧˇ ㄍㄥ ㄒㄧㄣ ㄖㄣˊ", 5e-8},
	} {
		add(e.w, e.r, e.p)
	}
	if flags&ipcMixedInput != 0 {
		add("孬", "ㄋㄠ", 1e-5)
	}
	data, _ := engineTestPack(t, entries, sys)
	return data
}

func vocabEngine(t *testing.T, flags int, user string) *engineIPC {
	t.Helper()
	data := vocabPack(t, flags)
	dir := t.TempDir()
	if user != "" {
		dataWrite(t, dir, "user.json", []byte(user))
	}
	return connectEngine(t, startUserIPC(t, data, flags, filepath.Join(dir, "user.json")))
}

func (e *engineIPC) vocab(q proto.VocabRequest) *proto.VocabResponse {
	e.Helper()
	r := exchange(e.T, e.conn, ipc.Envelope{Op: ipc.OpVocab, Vocab: &q})
	if !r.OK || r.Vocab == nil {
		e.Fatalf("詞庫指令 %+v 失敗 %+v", q, r)
	}
	return r.Vocab
}

func (e *engineIPC) vocabSnapshot() *vocab.Set {
	e.Helper()
	v, err := vocab.Load(bytes.NewReader(dataRead(e.T, filepath.Dir(e.user), "vocab.json")))
	if err != nil {
		e.Fatal(err)
	}
	return v
}

type learningFile struct {
	Format                               int
	Total                                float64
	Uni, Bi                              map[string]float64
	Tombstones                           map[string]bool
	English, EvidenceByWord, Corrections map[string]json.RawMessage
}

func (e *engineIPC) savedLearning() learningFile {
	e.Helper()
	var st learningFile
	if err := json.Unmarshal(dataRead(e.T, filepath.Dir(e.user), "user.json"), &st); err != nil || st.Format != 8 {
		e.Fatalf("個人檔格式 %d，讀取錯誤 %v", st.Format, err)
	}
	return st
}

func TestVocabLongWordAndHomophones(t *testing.T) {
	e := vocabEngine(t, 0, "")
	if got := e.typeReading(e.open(proto.ModeZhuyin), armstrongReading).Text(); got == armstrong {
		t.Fatal("加入前不該剛好打得出來，測試沒有意義")
	}
	r := e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: armstrong, Readings: []string{armstrongReading}}, {Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}, {Text: "世介", Readings: []string{"ㄕˋ ㄐㄧㄝˋ"}}}})
	if !r.OK || !r.Changed || r.Count != vocabCount(3) || r.Stored != 3 || r.Batch == nil {
		t.Fatalf("%+v", r)
	}
	// 19 音節超過系統詞的解碼上限 8，仍然一次打得出來。
	if got := e.typeReading(e.open(proto.ModeZhuyin), armstrongReading).Text(); got != armstrong {
		t.Fatalf("長自訂詞：%q", got)
	}
	// 沒有強勢同音詞：自訂詞直接是首選。
	if got := e.typeReading(e.open(proto.ModeZhuyin), "ㄕˋ ㄐㄧㄝˊ").Text(); got != "世傑" {
		t.Fatalf("世傑：%q", got)
	}
	// 有常用同音詞：首選讓給「世界」，但自訂詞在候選第一頁。
	id := e.open(proto.ModeZhuyin)
	if got := e.typeReading(id, "ㄕˋ ㄐㄧㄝˋ").Text(); got != "世界" {
		t.Fatalf("常用同音詞照樣首選：%q", got)
	}
	snap := e.key(id, proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) < 2 || snap.Candidates.Items[1].Text != "世介" {
		t.Fatalf("自訂詞保證在第一頁：%+v", snap.Candidates)
	}
	ranks := e.vocab(proto.VocabRequest{Op: proto.VocabRank}).Ranks
	byWord := map[string]proto.Rank{}
	for _, r := range ranks {
		byWord[r.Text] = r
	}
	if !byWord[armstrong].First || !byWord["世傑"].First || byWord["世介"].First || byWord["世介"].Ahead != "世界" || byWord["世介"].Page != 1 {
		t.Fatalf("排名：%+v", ranks)
	}
}

// 自訂詞在同長度的候選裡排第一、組字卻解成別的拆法（加詞後又照預設提交了很多次「是傑」）：
// 排名要說贏過它的是解碼結果，不是空白。
func TestVocabRankAheadIsDecodedSplit(t *testing.T) {
	// 沿用原 Go 測試在未設定時鐘時存下的詞庫和個人計數。
	// 服務啟動後才手動加詞會額外建立一次「世傑」的選字更正。
	dir := t.TempDir()
	for _, name := range []string{"user.json", "vocab.json"} {
		dataWrite(t, dir, name, dataRead(t, "testdata/replay", "rank_"+name))
	}
	e := connectEngine(t, startUserIPC(t, vocabPack(t, 0), 0, filepath.Join(dir, "user.json")))
	if got := e.typeReading(e.open(proto.ModeZhuyin), "ㄕˋ ㄐㄧㄝˊ").Text(); got != "是傑" {
		t.Fatalf("前提：學過的拆法勝出：%q", got)
	}
	r := e.vocab(proto.VocabRequest{Op: proto.VocabRank, Texts: []string{"世傑"}}).Ranks
	if len(r) != 1 || r[0].First || r[0].Index != 1 || r[0].Ahead != "是傑" {
		t.Fatalf("%+v", r)
	}
}

func TestVocabRemoveUndoAndStatus(t *testing.T) {
	e := vocabEngine(t, 0, "")
	add := e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Source: vocab.SourceAssistant, Words: []vocab.Entry{{Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}})
	rm := e.vocab(proto.VocabRequest{Op: proto.VocabRemove, Texts: []string{"世傑"}})
	if !add.OK || add.Batch == nil || !rm.OK || rm.Batch == nil || rm.Count != 0 || rm.Stored != 0 {
		t.Fatalf("%+v", rm)
	}
	if got := e.typeReading(e.open(proto.ModeZhuyin), "ㄕˋ ㄐㄧㄝˊ").Text(); got == "世傑" {
		t.Fatal("刪除後立即生效")
	}
	if u := e.vocab(proto.VocabRequest{Op: proto.VocabUndo, Batch: rm.Batch.ID}); !u.OK || u.Count != vocabCount(1) || u.Stored != 1 {
		t.Fatalf("%+v", u)
	}
	bs := e.vocab(proto.VocabRequest{Op: proto.VocabBatches}).Batches
	if len(bs) != 3 || bs[0].Op != "undo" || bs[2].ID != add.Batch.ID || bs[2].Source != vocab.SourceAssistant || len(bs[2].Preview) == 0 || bs[2].Preview[0] != "世傑" {
		t.Fatalf("%+v", bs)
	}
	bad := e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "a c", Readings: []string{"ㄅ"}}}})
	if bad.OK || bad.Error == nil || bad.Error.Code != vocab.CodeInvalidWord || bad.Changed || bad.Count != vocabCount(1) || bad.Stored != 1 {
		t.Fatalf("%+v", bad)
	}
	if st := e.vocab(proto.VocabRequest{Op: proto.VocabStatus}); !st.OK || st.Limit != vocabLimit() || st.Version != 3 {
		t.Fatalf("%+v", st)
	}
	if l := e.vocab(proto.VocabRequest{Op: proto.VocabList, Query: "ㄕˋ"}); l.Total != 1 || len(l.Words) != 1 || l.Words[0].Text != "世傑" {
		t.Fatalf("依讀音前綴篩選：%+v", l)
	}
	if l := e.vocab(proto.VocabRequest{Op: proto.VocabList, Query: "傑"}); l.Total != 1 {
		t.Fatalf("依詞面篩選：%+v", l)
	}
}

// 學到的片語可以轉成自訂詞，之後不受衰減與清理影響。
func TestVocabKeepLearnedPhrase(t *testing.T) {
	e := vocabEngine(t, 0, `{"Format":8,"Phrases":{"世結":"ㄕˋ ㄐㄧㄝˊ"},"PhraseOrder":["世結"],"PhraseSeen":{"世結":3},
        "Readings":{"世界\tㄕˋ ㄐㄧㄝˋ":true,"世\tㄕˋ":true}}`)
	l := e.vocab(proto.VocabRequest{Op: proto.VocabLearned}).Learned
	if len(l) != 2 || l[0].Text != "世結" || l[0].Kind != "phrase" || l[0].Uses != 3 || l[0].Vocab || l[1].Text != "世界" || l[1].Kind != "reading" {
		t.Fatalf("%+v", l)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabKeep, Texts: []string{"不存在"}}); r.OK || r.Error == nil || r.Error.Code != vocab.CodeNotFound {
		t.Fatalf("%+v", r)
	}
	r := e.vocab(proto.VocabRequest{Op: proto.VocabKeep, Texts: []string{"世結"}})
	if !r.OK || r.Count != vocabCount(1) || r.Stored != 1 {
		t.Fatalf("%+v", r)
	}
	if w, _ := e.vocabSnapshot().Lookup("世結"); w.Source != vocab.SourceLearned {
		t.Fatalf("%+v", w)
	}
	if l := e.vocab(proto.VocabRequest{Op: proto.VocabLearned}).Learned; len(l) == 0 || !l[0].Vocab {
		t.Fatal("學到的清單要標出已經是自訂詞")
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabKeep, Texts: []string{"世界"}}); !r.OK {
		t.Fatalf("親手選過讀音的詞也能保留：%+v", r)
	}
	if w, _ := e.vocabSnapshot().Lookup("世界"); len(w.Readings) != 1 || w.Readings[0] != "ㄕˋ ㄐㄧㄝˋ" {
		t.Fatalf("%+v", w)
	}
}

// 親手加入先前忘記的詞：解除 tombstone，被動使用又可以學。
func TestVocabAddClearsTombstone(t *testing.T) {
	e := vocabEngine(t, 0, "")
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabForget, Texts: []string{"世傑"}}); !r.Changed || !e.savedLearning().Tombstones["世傑"] {
		t.Fatalf("未記住忘記的詞 %+v", r)
	}
	e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}})
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabForgotten}); !r.OK || r.ForgottenCount != 0 {
		t.Fatal("親手加入要解除 tombstone")
	}
}

func TestVocabPhrasesAndSnapshot(t *testing.T) {
	e := vocabEngine(t, 0, "")
	r := e.vocab(proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"——", "台北市"}})
	if !r.OK || len(r.Phrases) != 2 || !r.Changed {
		t.Fatalf("%+v", r)
	}
	snap := e.vocabSnapshot()
	e.vocab(proto.VocabRequest{Op: proto.VocabPhraseRemove, IDs: []uint64{1}})
	if len(snap.Phrases()) != 2 || len(e.vocab(proto.VocabRequest{Op: proto.VocabPhrases}).Phrases) != 1 {
		t.Fatal("快照與之後的修改無關")
	}
	if r := e.vocab(proto.VocabRequest{Op: "nope"}); r.OK || !strings.Contains(r.Error.Msg, "nope") {
		t.Fatalf("%+v", r)
	}
}

// 長自訂詞走 Tab 補全：打兩個音節起淡色顯示後半，按 Tab 收下；解碼把「新阿姆」切成「新｜阿姆…」時
// 尾端只看得到系統詞「阿姆斯特丹」，自訂詞要從「新」那一段找起。只打一個字不建議。
func TestVocabTabCompletion(t *testing.T) {
	e := vocabEngine(t, 0, "")
	syls := zhuyin.ParseReading(armstrongReading)
	before := e.typeReading(e.open(proto.ModeZhuyin), zhuyin.Key(syls[:3]))
	if strings.Contains(before.Suggestion, "回旋") {
		t.Fatalf("加入前不會補自訂詞：%q", before.Suggestion)
	}
	e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: armstrong, Readings: []string{armstrongReading}}}})
	if got := e.typeReading(e.open(proto.ModeZhuyin), zhuyin.Key(syls[:1])); got.Suggestion != "" {
		t.Fatalf("只打一個音節不建議：%q", got.Suggestion)
	}
	id := e.open(proto.ModeZhuyin)
	snap := e.typeReading(id, zhuyin.Key(syls[:3]))
	if snap.SuggestedText() != armstrong {
		t.Fatalf("補全：%q＋%q", snap.Text(), snap.Suggestion)
	}
	snap = e.key(id, proto.KeyTab)
	if snap.Text() != armstrong {
		t.Fatalf("Tab 收下：%q", snap.Text())
	}
	snap = e.key(id, proto.KeyEnter)
	if snap.Commit != armstrong {
		t.Fatalf("提交：%q", snap.Commit)
	}
}

// 讀音建議：整個詞在詞庫裡用它的讀音；單獨成段的破音字（曾）標出來讓使用者選，詞裡的不標；
// 查不到的字回報 Unknown。
func TestVocabAnnotate(t *testing.T) {
	var entries []lexicon.Entry
	sys := lm.NewMem()
	add := func(w, r string, prw, p float64) {
		entries = append(entries, lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: prw})
		sys.SetUni(w, p)
	}
	add("曾", "ㄘㄥˊ", 1, 1e-4)
	add("曾", "ㄗㄥ", 0.1, 1e-4)
	add("曾經", "ㄘㄥˊ ㄐㄧㄥ", 1, 3e-4)
	add("曾孫", "ㄗㄥ ㄙㄨㄣ", 1, 5e-5)
	add("小", "ㄒㄧㄠˇ", 1, 1e-3)
	add("明", "ㄇㄧㄥˊ", 1, 1e-3)
	add("明", "ㄇㄧㄥ˙", 0.1, 1e-3)
	add("明白", "ㄇㄧㄥ˙ ㄅㄞˊ", 1, 1e-4) // 輕聲變體不算破音
	add("小明", "ㄒㄧㄠˇ ㄇㄧㄥˊ", 1, 1e-5)
	data, _ := engineTestPack(t, entries, sys)
	e := connectEngine(t, startIPC(t, data, 0))
	r := e.vocab(proto.VocabRequest{Op: proto.VocabAnnotate, Texts: []string{"曾小明", "曾經", "曾小🙂", "明"}})
	if !r.OK || len(r.Annotations) != 4 {
		t.Fatalf("%+v", r)
	}
	a := r.Annotations[0]
	if len(a.Chars) != 3 || a.Reading != "ㄘㄥˊ ㄒㄧㄠˇ ㄇㄧㄥˊ" || !a.Chars[0].Ambiguous || a.Chars[1].Ambiguous || a.Chars[2].Ambiguous || strings.Join(a.Chars[0].Options, " ") != "ㄘㄥˊ ㄗㄥ" || a.Exists {
		t.Fatalf("曾小明：%+v", a)
	}
	if b := r.Annotations[1]; len(b.Chars) == 0 || b.Reading != "ㄘㄥˊ ㄐㄧㄥ" || b.Chars[0].Ambiguous || !b.Exists {
		t.Fatalf("詞裡的破音字由詞決定：%+v", b)
	}
	if c := r.Annotations[2]; len(c.Chars) == 0 || !c.Unknown || c.Reading != "" || c.Chars[0].Reading != "ㄘㄥˊ" {
		t.Fatalf("查不到的字：%+v", c)
	}
	if d := r.Annotations[3]; len(d.Chars) == 0 || d.Chars[0].Ambiguous {
		t.Fatalf("輕聲變體不算破音：%+v", d)
	}
}

// 改讀音時帶上看到的原讀音：別人剛改過就拒絕，不悄悄覆蓋（管理頁與 AI 助手同時編輯）。
func TestVocabReadingsConflict(t *testing.T) {
	e := vocabEngine(t, 0, "")
	e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "曾國城", Readings: []string{"ㄘㄥˊ ㄍㄨㄛˊ ㄔㄥˊ"}}}})
	seen := []string{"ㄘㄥˊ ㄍㄨㄛˊ ㄔㄥˊ"}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabReadings, Source: vocab.SourceAssistant, Text: "曾國城", Readings: []string{"ㄗㄥ ㄍㄨㄛˊ ㄔㄥˊ"}}); !r.OK {
		t.Fatalf("%+v", r)
	}
	r := e.vocab(proto.VocabRequest{Op: proto.VocabReadings, Text: "曾國城", Readings: []string{"ㄘㄥˊ ㄍㄨㄛˊ ㄔㄥˊ", "ㄗㄥ ㄍㄨㄛˊ ㄔㄥˊ"}, Expect: seen})
	if r.OK || r.Error == nil || r.Error.Code != vocab.CodeConflict {
		t.Fatalf("過期的修改要拒絕：%+v", r)
	}
	if w, _ := e.vocabSnapshot().Lookup("曾國城"); len(w.Readings) != 1 || w.Readings[0] != "ㄗㄥ ㄍㄨㄛˊ ㄔㄥˊ" {
		t.Fatalf("%+v", w)
	}
}

// #146：英文詞經指令新增、列出、刪除；新增後混打的新工作階段打 ls 照英文送出。
// 排名與標注音只對漢字有意義，英文詞略過；刪除英文詞不動自動學到的英文字。
func TestVocabEnglishWords(t *testing.T) {
	e := vocabEngine(t, ipcMixedInput, "")
	typeKeys := func(keys string) string {
		id := e.open(proto.ModeZhuyin)
		e.typeKeys(id, keys)
		return e.key(id, "Enter").Commit
	}
	if got := typeKeys("ls "); got != "孬" {
		t.Fatalf("測試前提：沒加英文詞時 ls␣ 是孬，實得 %q", got)
	}
	add := e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "ls"}, {Text: "kubectl"}, {Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}})
	if !add.OK || add.Count != vocabCount(3) || add.Stored != 3 || !add.Changed {
		t.Fatalf("%+v", add)
	}
	if got := typeKeys("ls "); got != "ls " {
		t.Fatalf("加入後 ls␣ 照英文送出，實得 %q", got)
	}
	if l := e.vocab(proto.VocabRequest{Op: proto.VocabList, Query: "kube"}); l.Total != 1 || len(l.Words) != 1 || !l.Words[0].English() || l.Words[0].Readings == nil {
		t.Fatalf("%+v", l)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabRank}); len(r.Ranks) != 1 || r.Ranks[0].Text != "世傑" {
		t.Fatalf("排名略過英文詞：%+v", r.Ranks)
	}
	if a := e.vocab(proto.VocabRequest{Op: proto.VocabAnnotate, Texts: []string{"ls", "世傑"}}); len(a.Annotations) != 2 || !a.Annotations[0].English || a.Annotations[0].Unknown || a.Annotations[1].English {
		t.Fatalf("%+v", a.Annotations)
	}
	// 用混打選回原按鍵，確認英文識別字真的已經在個人檔裡。
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "kubectl")
	e.key(id, "Down")
	e.key(id, "1")
	if got := e.key(id, "Enter").Commit; got != "kubectl" {
		t.Fatalf("選回原按鍵 %q", got)
	}
	e.advance(e.conn)
	if _, ok := e.savedLearning().English["kubectl"]; !ok {
		t.Fatal("測試前提：學到 kubectl")
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabRemove, Texts: []string{"ls", "kubectl"}}); !r.OK || r.Count != vocabCount(1) || r.Stored != 1 {
		t.Fatalf("%+v", r)
	}
	e.advance(e.conn)
	store := e.savedLearning()
	if _, ok := store.English["kubectl"]; !ok || store.Tombstones["kubectl"] {
		t.Fatal("刪除英文詞不能忘記學到的英文字")
	}
	if got := typeKeys("ls "); got != "孬" {
		t.Fatalf("刪除後回到原本的行為，實得 %q", got)
	}
}

// 同時保存英文的原寫法與小寫時只列一次，已關閉的紀錄也不計數。
func TestForgottenCount(t *testing.T) {
	want := strings.Fields("Git Hello Kubectl 不觀親 世 世世 世界 丼 丼們世 了 了了她 井他 他不 他很 他是 們很 們是 天 她 她丼 好 子 子不觀 很丼井 很好 我好丼 我我的 是 是很 氣界們 界 界了世 界天 界親 界觀 的丼 的子丼 的觀他 親 親她子 觀她 觀界")
	tombstones := map[string]bool{"git": true, "hello": true, "kubectl": true, "關掉的": false}
	for _, w := range want {
		tombstones[w] = true
	}
	raw, err := json.Marshal(map[string]any{"Format": 8, "Tombstones": tombstones})
	if err != nil {
		t.Fatal(err)
	}
	e := vocabEngine(t, 0, string(raw))
	r := e.vocab(proto.VocabRequest{Op: proto.VocabForgotten})
	if !r.OK || r.ForgottenCount != len(want) || !slices.Equal(r.Forgotten, want) {
		t.Fatalf("不再學清單與筆數不符 %+v", r)
	}
}

// 「靈犀學到的」頁（#182）：移除（不留 tombstone）、不再學（留 tombstone）、多筆、復原，以及「不再學的詞」的列出與恢復學習。
func TestVocabUnlearnForgetUndoAndForgotten(t *testing.T) {
	e := vocabEngine(t, 0, `{"Format":8,"Phrases":{"世結":"ㄕˋ ㄐㄧㄝˊ","世介":"ㄕˋ ㄐㄧㄝˊ"},"PhraseOrder":["世結","世介"],
     "PhraseSeen":{"世結":2,"世介":2},"Readings":{"世界\tㄕˋ ㄐㄧㄝˋ":true}}`)
	texts := func(ls []proto.Learned) (out []string) {
		for _, l := range ls {
			out = append(out, l.Text)
		}
		return out
	}
	r := e.vocab(proto.VocabRequest{Op: proto.VocabLearned})
	if got := texts(r.Learned); strings.Join(got, ",") != "世結,世介,世界" || r.ForgottenCount != 0 {
		t.Fatalf("%v %+v", got, r)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabUnlearn}); r.OK || r.Error == nil || r.Error.Code != vocab.CodeEmpty {
		t.Fatalf("沒有詞：%+v", r)
	}

	// 移除兩個：清單少了、沒有 tombstone、可以復原。
	r = e.vocab(proto.VocabRequest{Op: proto.VocabUnlearn, Texts: []string{"世結", "世界"}})
	if !r.OK || !r.Changed || r.Undo == 0 || len(e.savedLearning().Tombstones) != 0 || r.ForgottenCount != 0 {
		t.Fatalf("%+v %v", r, e.savedLearning().Tombstones)
	}
	if got := texts(e.vocab(proto.VocabRequest{Op: proto.VocabLearned}).Learned); strings.Join(got, ",") != "世介" {
		t.Fatalf("%v", got)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabLearnedUndo, Undo: r.Undo}); !r.OK || !r.Changed {
		t.Fatalf("%+v", r)
	}
	if got := texts(e.vocab(proto.VocabRequest{Op: proto.VocabLearned}).Learned); strings.Join(got, ",") != "世結,世介,世界" {
		t.Fatalf("復原後順序照舊：%v", got)
	}

	// 不再學：留 tombstone，「不再學的詞」看得到，恢復學習也能復原。
	r = e.vocab(proto.VocabRequest{Op: proto.VocabForget, Texts: []string{"世結", "世界"}})
	if st := e.savedLearning(); !r.OK || r.Undo == 0 || r.ForgottenCount != 2 || !st.Tombstones["世結"] || !st.Tombstones["世界"] {
		t.Fatalf("%+v", r)
	}
	f := e.vocab(proto.VocabRequest{Op: proto.VocabForgotten})
	if !f.OK || strings.Join(f.Forgotten, ",") != "世界,世結" || f.ForgottenCount != 2 {
		t.Fatalf("%+v", f)
	}
	forgetUndo := r.Undo
	r = e.vocab(proto.VocabRequest{Op: proto.VocabRelearn, Texts: []string{"世界", "不在清單"}})
	if !r.OK || r.Undo == 0 || r.ForgottenCount != 1 || e.savedLearning().Tombstones["世界"] {
		t.Fatalf("%+v", r)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabLearnedUndo, Undo: r.Undo}); !r.OK || r.ForgottenCount != 2 {
		t.Fatalf("復原恢復學習：%+v", r)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabLearnedUndo, Undo: forgetUndo}); !r.OK || r.ForgottenCount != 0 {
		t.Fatalf("復原不再學：%+v", r)
	}
	if got := texts(e.vocab(proto.VocabRequest{Op: proto.VocabLearned}).Learned); strings.Join(got, ",") != "世結,世介,世界" {
		t.Fatalf("%v", got)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabLearnedUndo, Undo: forgetUndo}); r.OK || r.Error == nil || r.Error.Code != vocab.CodeNotFound {
		t.Fatalf("同一次只能復原一次：%+v", r)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabRelearn, Texts: []string{"世結"}}); !r.OK || r.Changed || r.Undo != 0 {
		t.Fatalf("沒有可以恢復的：%+v", r)
	}
	for _, op := range []string{proto.VocabUnlearn, proto.VocabForget, proto.VocabRelearn, proto.VocabLearnedUndo} {
		if !proto.LearningOp(op) {
			t.Fatal(op)
		}
	}
	if proto.LearningOp(proto.VocabRemove) || proto.LearningOp(proto.VocabKeep) {
		t.Fatal("自訂詞的修改存的是 vocab.json")
	}
}

// 清除學習紀錄（#301）：學到的資料、「不再學」的詞與「靈犀學到的」頁的復原複本全部清掉，存檔就是空白的個人資料；
// 自訂詞彙留著；正在組字的輸入框畫面不動，那段送出時不學。
func TestResetPersonalClearsLearningKeepsVocab(t *testing.T) {
	e := vocabEngine(t, 0, `{"Format":8,"Phrases":{"世介":"ㄕˋ ㄐㄧㄝˋ"},"PhraseOrder":["世介"],"PhraseSeen":{"世介":2}}`)
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}}); !r.OK {
		t.Fatalf("%+v", r)
	}
	typing := e.open(proto.ModeZhuyin)
	e.typeReading(typing, "ㄕˋ ㄐㄧㄝˋ")
	e.key(typing, proto.KeyEnter)
	undo := e.vocab(proto.VocabRequest{Op: proto.VocabForget, Texts: []string{"世介"}})
	st := e.savedLearning()
	if len(st.Bi) == 0 || !st.Tombstones["世介"] || undo.Undo == 0 {
		t.Fatalf("前提：學到東西、有不再學的詞與復原複本 %v %v %+v", st.Total, st.Tombstones, undo)
	}
	composing := e.open(proto.ModeZhuyin)
	e.typeReading(composing, "ㄕˋ")

	if !e.call(e.conn, ipc.OpResetPersonal).OK {
		t.Fatal("清除學習紀錄失敗")
	}
	saved := dataRead(t, filepath.Dir(e.user), "user.json")
	if !compareValue(fixedStore(t, string(saved)), fixedStore(t, string(dataRead(t, "testdata/replay", "empty.json")))) {
		t.Fatalf("存檔應為空白個人檔 %s", saved)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabLearnedUndo, Undo: undo.Undo}); r.OK || r.Error == nil || r.Error.Code != vocab.CodeNotFound {
		t.Fatalf("清除後不能用復原把清掉的詞放回來：%+v", r)
	}
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabStatus}); r.Count != vocabCount(1) || r.Stored != 1 {
		t.Fatalf("自訂詞彙要留著：%+v", r)
	}
	if got := e.typeReading(e.open(proto.ModeZhuyin), "ㄕˋ ㄐㄧㄝˊ").Text(); got != "世傑" {
		t.Fatalf("自訂詞照常是首選：%q", got)
	}

	snap := e.key(composing, proto.KeyEnter)
	e.advance(e.conn)
	if st := e.savedLearning(); snap.Commit == "" || st.Total != 0 || len(st.Uni)+len(st.Bi)+len(st.EvidenceByWord) != 0 {
		t.Fatalf("清除前開始的組字照常送出但不學：%q %+v", snap.Commit, st)
	}
	e.typeReading(composing, "ㄕˋ ㄐㄧㄝˋ")
	e.key(composing, proto.KeyEnter)
	e.advance(e.conn)
	if st := e.savedLearning(); st.Total == 0 && len(st.Bi) == 0 {
		t.Fatal("之後打的字照常學")
	}
}

// 連續移除 21 個學到的讀音後，只能復原最近 20 次。
func TestVocabLearnedUndoLimit(t *testing.T) {
	// 移除單字會連帶清除含該字的詞，這裡每次只移除一筆。
	words := strings.Fields("世 界 介 是 結 傑 新 阿 姆 斯 特 朗 回 旋 加 速 噴 氣 式 砲 丹")
	readings := strings.Fields("ㄕˋ ㄐㄧㄝˋ ㄐㄧㄝˋ ㄕˋ ㄐㄧㄝˊ ㄐㄧㄝˊ ㄒㄧㄣ ㄚ ㄇㄨˇ ㄙ ㄊㄜˋ ㄌㄤˇ ㄏㄨㄟˊ ㄒㄩㄢˊ ㄐㄧㄚ ㄙㄨˋ ㄆㄣ ㄑㄧˋ ㄕˋ ㄆㄠˋ ㄉㄢ")
	learned := map[string]bool{}
	for i, w := range words {
		learned[w+"\t"+readings[i]] = true
	}
	seed, err := json.Marshal(map[string]any{"Format": 8, "Readings": learned})
	if err != nil {
		t.Fatal(err)
	}
	e := vocabEngine(t, 0, string(seed))
	var ids []uint64
	for _, w := range words {
		r := e.vocab(proto.VocabRequest{Op: proto.VocabUnlearn, Texts: []string{w}})
		if !r.OK || !r.Changed || r.Undo == 0 {
			t.Fatalf("移除 %q %+v", w, r)
		}
		ids = append(ids, r.Undo)
	}
	for i, undo := range ids {
		r := e.vocab(proto.VocabRequest{Op: proto.VocabLearnedUndo, Undo: undo})
		if i == 0 {
			if r.OK || r.Error == nil || r.Error.Code != vocab.CodeNotFound {
				t.Fatalf("最早的一筆應已失效 %+v", r)
			}
		} else if !r.OK || !r.Changed {
			t.Fatalf("無法復原第 %d 筆 %+v", i+1, r)
		}
	}
}
