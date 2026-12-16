//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"reflect"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 即時切換只需「計畫」與兩個單字。送出測試另含多音字和片語。
func planEngine(t *testing.T, flags int) *engineIPC {
	t.Helper()
	sys := lm.NewMem()
	var words []lexicon.Entry
	for _, e := range []struct{ w, r string }{{"計畫", "ㄐㄧˋ ㄏㄨㄚˋ"}, {"計", "ㄐㄧˋ"}, {"畫", "ㄏㄨㄚˋ"}} {
		words = append(words, lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, 1e-3)
	}
	data, _ := engineTestPack(t, words, sys)
	return connectEngine(t, startIPC(t, data, flags))
}

func TestOutputSimplifiedSwitchesEverySessionLive(t *testing.T) {
	e := planEngine(t, 0)
	a, b := e.open(proto.ModeZhuyin), e.open(proto.ModeZhuyin)
	if s := e.typeKeys(b, "ru4cj84"); s.Text() != "計畫" || s.OutputSimplified {
		t.Fatalf("切換前 %+v", s)
	}
	toggle := func(id uint64, on bool) {
		t.Helper()
		s := e.do(id, proto.Request{Type: proto.OutputSimplified, On: on})
		want, note := "false", "已切換為輸出繁體字"
		if on {
			want, note = "true", "已切換為輸出簡體字"
		}
		if !s.Handled || s.OutputSimplified != on || !slices.Equal(s.Notices, []string{note}) || e.info()["output_simplified"] != want {
			t.Fatalf("切換後 %+v", s)
		}
	}
	commit := func(id uint64, want string, on bool) {
		t.Helper()
		if s := e.do(id, proto.Request{Type: proto.Commit}); s.Commit != want || s.OutputSimplified != on {
			t.Fatalf("應送出 %q，收到 %+v", want, s)
		}
	}
	toggle(a, true)
	commit(b, "计划", true)
	c := e.open(proto.ModeZhuyin)
	e.typeKeys(c, "ru4cj84")
	commit(c, "计划", true)
	e.typeKeys(a, "ru4cj84")
	toggle(c, false)
	commit(a, "計畫", false)
	toggle(a, true)
}

func TestOutputSimplifiedKeepsComposition(t *testing.T) {
	e := planEngine(t, 0)
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "ru4cj84")
	before := e.key(id, proto.KeyDown)
	after := e.do(id, proto.Request{Type: proto.OutputSimplified, On: true})
	if !after.OutputSimplified || after.Commit != "" || after.Text() != before.Text() || after.Cursor != before.Cursor || before.Candidates == nil || len(before.Candidates.Items) == 0 || !reflect.DeepEqual(before.Candidates, after.Candidates) {
		t.Fatalf("切換前後的組字與候選不同 %v → %v", before, after)
	}
	e.key(id, proto.KeyEscape)
	if got := e.key(id, proto.KeyEnter).Commit; got != "计划" {
		t.Fatalf("送出 %q", got)
	}
}

func TestOutputSimplifiedWithoutHostSupportIsUnhandled(t *testing.T) {
	e := planEngine(t, ipcNoSimplifiedSwitch)
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "ru4")
	req := proto.Request{Type: proto.OutputSimplified, On: true}
	s := e.do(id, req)
	info := e.info()
	if s.Handled || s.OutputSimplified || len(s.Notices) != 0 || s.Text() != "計" || info["output_simplified_live"] != "false" || info["output_simplified"] != "false" {
		t.Fatalf("%+v %v", s, info)
	}
	if r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpHandle, Session: 99, Req: &req}); r.OK {
		t.Fatal("不存在的輸入框應回錯誤")
	}
}

func TestOutputSimplifiedReportsSaveFailure(t *testing.T) {
	e := planEngine(t, ipcFailSimplifiedSave)
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "ru4cj84")
	s := e.do(id, proto.Request{Type: proto.OutputSimplified, On: true})
	if !s.Handled || !s.OutputSimplified || e.info()["output_simplified"] != "true" || !slices.Equal(s.Notices, []string{"已切換為輸出簡體字（設定沒有存起來，輸入法重新啟動後會回到原本的設定）"}) {
		t.Fatalf("寫檔失敗 %+v", s)
	}
	if got := e.key(id, proto.KeyEnter).Commit; got != "计划" {
		t.Fatalf("此次仍應送出簡體，收到 %q", got)
	}
}

// 共用中英模式（#115）時也一樣：切換不是模式請求，不影響共用的模式。
func TestOutputSimplifiedInSharedMode(t *testing.T) {
	e := planEngine(t, ipcSharedMode)
	a, b := e.open(proto.ModeZhuyin), e.open(proto.ModeZhuyin)
	e.do(a, proto.Request{Type: proto.Toggle})
	snap := e.do(b, proto.Request{Type: proto.OutputSimplified, On: true})
	if !snap.OutputSimplified {
		t.Fatal(snap)
	}
	if snap := e.do(b, proto.Request{Type: proto.Key, Key: "a"}); snap.Mode != proto.ModeEnglish {
		t.Fatalf("共用的模式沒跟上：%s", snap.Mode)
	}
}

// 切換不經 Session.Handle 的一般流程、不算這個輸入框的操作：按 Shift 暫存的未打完注音，切換之後再按 Shift 照樣放回。
func TestOutputSimplifiedKeepsShiftRestore(t *testing.T) {
	e := planEngine(t, 0)
	id := e.open(proto.ModeZhuyin)
	e.typeKeys(id, "ru4cj8") // 計 + 未打完的 ㄏㄨㄚ
	if snap := e.do(id, proto.Request{Type: proto.Toggle}); snap.Text() != "計" {
		t.Fatalf("切到英文：%q", snap.Text())
	}
	if snap := e.do(id, proto.Request{Type: proto.OutputSimplified, On: true}); !snap.OutputSimplified || snap.Mode != proto.ModeEnglish {
		t.Fatalf("切換：%+v", snap)
	}
	if snap := e.do(id, proto.Request{Type: proto.Toggle, Restore: true}); snap.Text() != "計ㄏㄨㄚ" {
		t.Fatalf("切換之後再按 Shift：%q", snap.Text())
	}
	if got := e.typeKeys(id, "4"); got.Text() != "計畫" {
		t.Fatalf("放回的注音可以接著打：%q", got.Text())
	}
}

func simplifiedBox(t *testing.T) (*engineIPC, uint64) {
	t.Helper()
	var words []lexicon.Entry
	sys := lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"計畫", "ㄐㄧˋ ㄏㄨㄚˋ", 1e-3}, {"計", "ㄐㄧˋ", 1e-4}, {"畫", "ㄏㄨㄚˋ", 1e-4},
		{"顯著", "ㄒㄧㄢˇ ㄓㄨˋ", 1e-3}, {"顯著", "ㄒㄧㄢˇ ㄓㄜ˙", 1e-3}, {"顯", "ㄒㄧㄢˇ", 1e-5},
		{"土著", "ㄊㄨˇ ㄓㄨˋ", 1e-3}, {"原著", "ㄩㄢˊ ㄓㄨˋ", 1e-3}, {"看著", "ㄎㄢˋ ㄓㄜ˙", 1e-3},
		{"著", "ㄓㄨˋ", 1e-5}, {"著", "ㄓㄜ˙", 1e-5},
		{"乾安", "ㄑㄧㄢˊ ㄢ", 1e-3}, {"乾淨", "ㄍㄢ ㄐㄧㄥˋ", 1e-3}, {"下沈", "ㄒㄧㄚˋ ㄔㄣˊ", 1e-3},
		{"明瞭", "ㄇㄧㄥˊ ㄌㄧㄠˇ", 1e-3}, {"瞭望", "ㄌㄧㄠˋ ㄨㄤˋ", 1e-3},
		{"我", "ㄨㄛˇ", 1e-2}, {"們", "ㄇㄣ˙", 1e-3}, {"我們", "ㄨㄛˇ ㄇㄣ˙", 1e-2},
		{"臺灣", "ㄊㄞˊ ㄨㄢ", 1e-3}, {"台", "ㄊㄞˊ", 1e-4}, {"灣", "ㄨㄢ", 1e-4},
		// 單字：打第一個音時要有字可以顯示
		{"土", "ㄊㄨˇ", 1e-6}, {"原", "ㄩㄢˊ", 1e-6}, {"看", "ㄎㄢˋ", 1e-6}, {"乾", "ㄑㄧㄢˊ", 1e-6}, {"乾", "ㄍㄢ", 1e-6},
		{"安", "ㄢ", 1e-6}, {"淨", "ㄐㄧㄥˋ", 1e-6}, {"下", "ㄒㄧㄚˋ", 1e-6}, {"沈", "ㄔㄣˊ", 1e-6}, {"明", "ㄇㄧㄥˊ", 1e-6},
		{"瞭", "ㄌㄧㄠˋ", 1e-6}, {"瞭", "ㄌㄧㄠˇ", 1e-6}, {"望", "ㄨㄤˋ", 1e-6}, {"大", "ㄉㄚˋ", 1e-6}, {"學", "ㄒㄩㄝˊ", 1e-6},
	} {
		words = append(words, lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}

	data, _ := engineTestPack(t, words, sys)
	e := connectEngine(t, startIPC(t, data, 0))
	id := e.open(proto.ModeZhuyin)
	if s := e.do(id, proto.Request{Type: proto.OutputSimplified, On: true}); !s.OutputSimplified {
		t.Fatal(s)
	}
	return e, id
}

// 讀音決定寫法的字：「著」讀 ㄓㄨˋ 留「著」（OpenCC 只看字會把「土著」「原著」轉成「土着」「原着」），
// 「乾」讀 ㄑㄧㄢˊ 留「乾」，「沈」讀 ㄔㄣˊ 是「沉」，「瞭」依讀音是「了」或「瞭」；其餘照 OpenCC。
func TestSimplifiedOutputUsesTheTypedReading(t *testing.T) {
	plain := newReplay(t)
	for _, tc := range []struct {
		reading, traditional, want, opencc string
	}{
		{"ㄊㄨˇ ㄓㄨˋ", "土著", "土著", "土着"},
		{"ㄩㄢˊ ㄓㄨˋ", "原著", "原著", "原着"},
		{"ㄒㄧㄢˇ ㄓㄨˋ", "顯著", "显著", "显著"},
		{"ㄒㄧㄢˇ ㄓㄜ˙", "顯著", "显著", "显著"}, // 不是「显着」
		{"ㄎㄢˋ ㄓㄜ˙", "看著", "看着", "看着"},
		{"ㄑㄧㄢˊ ㄢ", "乾安", "乾安", "干安"},
		{"ㄍㄢ ㄐㄧㄥˋ", "乾淨", "干净", "干净"},
		{"ㄒㄧㄚˋ ㄔㄣˊ", "下沈", "下沉", "下沈"},
		{"ㄇㄧㄥˊ ㄌㄧㄠˇ", "明瞭", "明了", "明了"},
		{"ㄌㄧㄠˋ ㄨㄤˋ", "瞭望", "瞭望", "瞭望"},
	} {
		e, id := simplifiedBox(t)
		if snap := e.typeReading(id, tc.reading); snap.Text() != tc.traditional {
			t.Fatalf("%s 測試前提：組字 %q", tc.reading, snap.Text())
		}
		plain.add("tw2s\t\t"+tc.traditional, tc.opencc)
		if got := e.key(id, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%s（%s）送出 %q，預期 %q", tc.traditional, tc.reading, got, tc.want)
		}
	}
	plain.run()
}

// 英文、數字、全形標點、注音符號不在字典裡，照原樣送出。
func TestSimplifiedOutputKeepsNonChinese(t *testing.T) {
	e, id := simplifiedBox(t)
	e.typeReading(id, "ㄐㄧˋ ㄏㄨㄚˋ")
	e.key(id, "<") // 全形逗號
	e.do(id, proto.Request{Type: proto.Mode, On: true})
	for _, k := range "OK 123" {
		e.key(id, string(k))
	}
	if snap := e.do(id, proto.Request{Type: proto.Mode, On: false}); snap.Text() != "計畫，OK 123" {
		t.Fatalf("測試前提：%q", snap.Text())
	}
	if got := e.key(id, proto.KeyEnter).Commit; got != "计划，OK 123" {
		t.Fatalf("送出 %q", got)
	}
	// 未打完的注音照原樣。
	e.typeReading(id, "ㄨㄛˇ")
	e.key(id, "w") // ㄊ（標準排列 w）
	if got := e.key(id, proto.KeyEnter).Commit; got != "我ㄊ" {
		t.Fatalf("送出 %q", got)
	}
}

// 我的詞彙與我的片語也跟著轉；Emoji 不變。
func TestSimplifiedOutputConvertsVocabAndPhrases(t *testing.T) {
	e, id := simplifiedBox(t)
	if r := e.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: []vocab.Entry{{Text: "臺灣大學", Readings: []string{"ㄊㄞˊ ㄨㄢ ㄉㄚˋ ㄒㄩㄝˊ"}}}}); !r.OK {
		t.Fatal(r)
	}
	if snap := e.typeReading(id, "ㄊㄞˊ ㄨㄢ ㄉㄚˋ ㄒㄩㄝˊ"); snap.Text() != "臺灣大學" {
		t.Fatalf("測試前提：%q", snap.Text())
	}
	if got := e.key(id, proto.KeyEnter).Commit; got != "台湾大学" {
		t.Fatalf("我的詞彙送出 %q", got)
	}
	e.advance(e.conn)
	if st := e.savedLearning(); st.Uni["臺灣大學"] == 0 {
		t.Fatalf("我的詞彙照樣以繁體學習：%v", st.Uni)
	}

	if r := e.vocab(proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: []string{"謝謝您的來信", "第一行\n請參考附件"}}); !r.OK {
		t.Fatal(r)
	}
	e.key(id, "=")
	snap := e.key(id, proto.KeyBackTab)
	if snap.Candidates == nil || snap.Candidates.Kind != "phrases" || len(snap.Candidates.Items) < 2 || snap.Candidates.Items[0].Text != "謝謝您的來信" {
		t.Fatalf("片語清單照樣是繁體：%+v", snap.Candidates)
	}
	if got := e.key(id, "1").Commit; got != "谢谢您的来信" {
		t.Fatalf("沒有組字時選片語直接送出 %q", got)
	}
	e.typeReading(id, "ㄨㄛˇ")
	e.key(id, "=") // 上次選片語：開在我的片語
	if got := e.key(id, "2").Commit; got != "我第一行\n请参考附件" {
		t.Fatalf("含換行的片語連同組字送出 %q", got)
	}

	e.key(id, "=")
	snap = e.key(id, proto.KeyTab) // 片語 → Emoji
	if snap.Candidates == nil || snap.Candidates.Kind != "emoji" || len(snap.Candidates.Items) < 2 {
		t.Fatalf("%+v", snap.Candidates)
	}
	emoji := snap.Candidates.Items[1].Text
	if got := e.key(id, "2").Commit; got != emoji {
		t.Fatalf("Emoji 送出 %q，預期 %q", got, emoji)
	}
}
