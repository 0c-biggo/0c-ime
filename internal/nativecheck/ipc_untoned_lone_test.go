//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// loneWords 是 #360 的測試詞庫：詞頻與句首配對照 0.2.13 資料包的實際數字。語料以非漢字切成片段，
// 句首配對其實是「片段開頭」，接在阿拉伯數字後面的字（號、億）在那裡特別多，跟字本身常不常用是兩回事。
func loneWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r     string
		uni, bos float64
		prw      float64
	}{
		{"好", "ㄏㄠˇ", 8.229e-4, 3.540e-4, 1}, {"好", "ㄏㄠˋ", 8.229e-4, 3.540e-4, 0.0657},
		{"號", "ㄏㄠˋ", 1.877e-4, 6.310e-4, 1}, {"號", "ㄏㄠˊ", 1.877e-4, 6.310e-4, 0.0212},
		{"豪", "ㄏㄠˊ", 6.758e-5, 3.508e-5, 1}, {"浩", "ㄏㄠˋ", 2.597e-5, 5.765e-6, 1},
		{"一", "ㄧ", 4.196e-3, 4.090e-4, 1}, {"一", "ㄧˊ", 4.196e-3, 4.090e-4, 0.5}, {"一", "ㄧˋ", 4.196e-3, 4.090e-4, 0.5},
		{"以", "ㄧˇ", 2.382e-3, 1.501e-3, 1}, {"億", "ㄧˋ", 3.071e-4, 1.125e-3, 1}, {"已", "ㄧˇ", 1.218e-3, 5.461e-4, 1},
		{"是", "ㄕˋ", 8.586e-3, 2.489e-3, 1}, {"時", "ㄕˊ", 1.578e-3, 7.836e-4, 1}, {"使", "ㄕˇ", 4.711e-4, 2.850e-4, 1},
		{"我", "ㄨㄛˇ", 5.418e-3, 1.735e-3, 1}, {"沃", "ㄨㄛˋ", 1.370e-5, 4.357e-5, 1}, {"窩", "ㄨㄛ", 1.615e-5, 1.968e-5, 1},
		{"幾", "ㄐㄧˇ", 4.0e-4, 3.0e-4, 1}, {"你", "ㄋㄧˇ", 3.0e-3, 2.0e-3, 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, e.uni)
		sys.SetBi(lm.BOS, e.w, e.bos)
	}
	sys.SetBi("幾", "號", 0.05)
	sys.SetBi("幾", "好", 1e-4)
	sys.SetBi("你", "好", 0.05)
	sys.SetBi("你", "號", 1e-5)
	// 緊湊格式要求所有詞對左右兩側都有 unigram。
	sys.SetUni(lm.BOS, lm.Unseen)
	return lex, sys
}

// 排除候選最後一項的原樣注音。
func loneCandidates(t *testing.T, s *sessionBox, text string) []string {
	t.Helper()
	s.bare(text)
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) < 2 {
		t.Fatalf("%s：↓ 應開候選：%+v", text, snap)
	}
	out := itemTexts(snap)
	return out[:len(out)-1]
}

// 三條路徑使用相同的資料包。預覽直接呼叫手機介面；開候選、直接提交分別從未學習的輸入框開始。
func checkLoneSyllable(t *testing.T, words sessionWords, text string, want []string) {
	t.Helper()
	s := openBox(t, words, ipcToneOptional)
	if got := loneCandidates(t, s, text); !slices.Equal(got, want) || s.last.Text() != want[0] {
		t.Errorf("%s 的候選 %v、組字條 %q，應為 %v、%q", text, got, s.last.Text(), want, want[0])
	}
	if list := previewPending(t, s.engine.data, 4, bareKeys(text)); len(list) == 0 || list[0] != want[0] {
		t.Errorf("%s 的預覽候選 %v，第一個應為 %q", text, list, want[0])
	}
	other := &sessionBox{engine: s.engine, id: s.engine.open(proto.ModeZhuyin)}
	other.bare(text)
	if snap := other.key(proto.KeyEnter); snap.Commit != want[0] {
		t.Errorf("%s 送出 %q，應為 %q", text, snap.Commit, want[0])
	}
}

// 單獨一個不打聲調的音節：候選照字的常用程度排，不看句首配對（#360）。
func TestLoneUntonedSyllableRanksByFrequency(t *testing.T) {
	for _, c := range []struct {
		typed string
		want  []string
	}{
		{"ㄏㄠ", []string{"好", "號", "豪", "浩"}},
		{"ㄧ", []string{"一", "以", "已", "億"}},
		{"ㄕ", []string{"是", "時", "使"}},
		{"ㄨㄛ", []string{"我", "窩", "沃"}},
	} {
		t.Run(c.typed, func(t *testing.T) { checkLoneSyllable(t, loneWords, c.typed, c.want) })
	}
}

// 打了聲調的行為不變：照舊由句首的語言模型排（ㄏㄠˋ 號在好前面、ㄧˋ 億在一前面）。
func TestLoneTonedSyllableKeepsSentenceStartOrder(t *testing.T) {
	for _, c := range []struct {
		typed string
		want  []string
	}{
		{"ㄏㄠˋ", []string{"號", "好", "浩"}},
		{"ㄏㄠˇ", []string{"好"}},
		{"ㄧˋ", []string{"億", "一"}},
		{"ㄧˇ", []string{"以", "已"}},
		{"ㄧ ", []string{"一"}}, // 空白是一聲
	} {
		for _, toneless := range []bool{true, false} {
			s := openBox(t, loneWords, toneOption(toneless))
			if got := loneCandidates(t, s, c.typed); !slices.Equal(got, c.want) {
				t.Errorf("%s（聲調選填 %v）的候選 %v，應為 %v", c.typed, toneless, got, c.want)
			}
		}
	}
}

// 有前後文時照舊由語言模型決定：幾＋ㄏㄠ 是號、你＋ㄏㄠ 是好，候選也照前文排。
func TestUntonedSyllableWithNeighboursUsesLanguageModel(t *testing.T) {
	for _, c := range []struct{ typed, want, first string }{
		{"ㄐㄧㄏㄠ", "幾號", "號"},
		{"ㄋㄧㄏㄠ", "你好", "好"},
	} {
		s := openBox(t, loneWords, ipcToneOptional)
		s.bare(c.typed)
		if snap := s.key(proto.KeyEnter); snap.Commit != c.want {
			t.Errorf("%s 送出 %q，應為 %q", c.typed, snap.Commit, c.want)
		}
		s = openBox(t, loneWords, ipcToneOptional)
		s.bare(c.typed)
		s.key(proto.KeyRight) // 完成最後一個音節，游標在句尾
		snap := s.send(proto.Request{Type: proto.Candidates, Length: 1})
		if snap.Candidates == nil || len(snap.Candidates.Items) == 0 || snap.Candidates.Items[0].Text != c.first {
			t.Errorf("%s 最後一個字的候選 %+v，第一個應為 %q", c.typed, snap.Candidates, c.first)
		}
	}
}

// 前一句的末詞經外殼確認後是前文：單獨一個音節也照語言模型（幾｜ㄏㄠ 是號）。
func TestLoneUntonedSyllableAfterConfirmedContextUsesLanguageModel(t *testing.T) {
	data := sessionData(t, loneWords)
	var manifest map[string]any
	if err := json.Unmarshal(dataRead(t, data, "manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["format"] = 2
	manifest["runtime"] = map[string]any{"version": 1, "document_context_weight": 1}
	dataJSON(t, data, manifest)
	e := connectEngine(t, startIPC(t, data, ipcToneOptional|ipcNoErrorHint))
	s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	s.bare("ㄐㄧˇ")
	snap := s.key(proto.KeyEnter)
	if snap.Commit != "幾" || snap.ContextID == 0 {
		t.Fatalf("送出 %q、前文代號 %d", snap.Commit, snap.ContextID)
	}
	s.send(proto.Request{Type: proto.Context, On: true, ContextID: snap.ContextID})
	if got := loneCandidates(t, s, "ㄏㄠ"); got[0] != "號" {
		t.Fatalf("前文是「幾」時 ㄏㄠ 的候選 %v，第一個應為號", got)
	}
}

// 游標前是阿拉伯數字（#337）也是前文：句首配對正好是接在數字後面的字，照舊（3｜ㄏㄠ 是號）。
func TestLoneUntonedSyllableAfterDigitKeepsSentenceStartOrder(t *testing.T) {
	s := openBox(t, loneWords, ipcToneOptional)
	s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
	typeDigitThenZhuyin(t, s, "3")
	if got := loneCandidates(t, s, "ㄏㄠ"); got[0] != "號" {
		t.Fatalf("數字後面 ㄏㄠ 的候選 %v，第一個應為號", got)
	}
}

// 標點把組字切成幾段，各段從句首算；只有一個不打聲調音節的那一段同樣照字的常用程度。
func TestLoneUntonedSyllableAfterPunctuation(t *testing.T) {
	s := openBox(t, loneWords, ipcToneOptional)
	s.bare("ㄋㄧㄏㄠ")
	s.key("<") // ，
	s.bare("ㄏㄠ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好，好" {
		t.Fatalf("送出 %q", snap.Commit)
	}
}

// 選過的字照舊記得：單獨打 ㄏㄠ 選了號，下次單獨打 ㄏㄠ 就是號（個人的句首紀錄不受影響）。
func TestLoneUntonedSyllableKeepsPersonalChoice(t *testing.T) {
	s := openBox(t, loneWords, ipcToneOptional)
	s.bare("ㄏㄠ")
	s.key(proto.KeyDown)
	pickText(t, s, "號")
	if snap := s.key(proto.KeyEnter); snap.Commit != "號" {
		t.Fatalf("選號後送出 %q", snap.Commit)
	}
	if got := loneCandidates(t, s, "ㄏㄠ"); got[0] != "號" {
		t.Fatalf("選過號之後 ㄏㄠ 的候選 %v，第一個應為號", got)
	}
}

// 簡拼（手機）：單獨一個聲母或介音沒打聲調時同樣照字的常用程度；打了聲調的簡拼照舊。
func TestLoneAbbreviatedSyllableRanksByFrequency(t *testing.T) {
	s := openBox(t, loneWords, ipcToneOptional|ipcAbbreviation)
	if got := loneCandidates(t, s, "ㄏ"); len(got) < 2 || !slices.Equal(got[:2], []string{"好", "號"}) {
		t.Errorf("ㄏ 的候選 %v，應由好、號開頭", got)
	}
	s = openBox(t, loneWords, ipcToneOptional|ipcAbbreviation)
	if got := loneCandidates(t, s, "ㄧ"); got[0] != "一" {
		t.Errorf("ㄧ 的候選 %v，第一個應為一", got)
	}
	s = openBox(t, loneWords, ipcToneOptional|ipcAbbreviation)
	if got := loneCandidates(t, s, "ㄏˋ"); len(got) < 2 || !slices.Equal(got[:2], []string{"號", "好"}) {
		t.Errorf("ㄏˋ 的候選 %v，應由號、好開頭", got)
	}
}

// 漢語拼音（#324）沒打聲調的音節同樣：hao 是好，hao4 照舊是號。
func TestLonePinyinSyllableRanksByFrequency(t *testing.T) {
	for _, c := range []struct{ keys, want string }{{"hao", "好"}, {"hao4", "號"}, {"yi", "一"}, {"yi4", "億"}} {
		const pinyinLayout = 3 << 6
		s := openBox(t, loneWords, ipcToneOptional|pinyinLayout)
		s.typeKeys(c.keys)
		snap := s.key(proto.KeyDown)
		if snap.Candidates == nil || len(snap.Candidates.Items) == 0 || snap.Candidates.Items[0].Text != c.want {
			t.Errorf("%s 的候選 %+v，第一個應為 %q", c.keys, snap.Candidates, c.want)
		}
	}
}

// 注音九宮格（按聲調鍵完成、聲調未指定）的單獨一個音節同樣照字的常用程度。
func TestLoneNineKeySyllableRanksByFrequency(t *testing.T) {
	s := openBox(t, loneWords, ipcToneOptional)
	for _, g := range []string{"ㄏㄒㄠㄩ", "ㄏㄒㄠㄩ", "ˊˇˋ˙"} {
		s.send(proto.Request{Type: proto.Symbol, Group: g})
	}
	snap := s.send(proto.Request{Type: proto.Candidates})
	if snap.Candidates == nil || len(snap.Candidates.Items) < 2 || !slices.Equal(itemTexts(snap)[:2], []string{"好", "號"}) {
		t.Fatalf("九宮格 ㄏㄠ 的候選 %+v，應由好、號開頭", snap.Candidates)
	}
}
