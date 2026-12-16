//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func rankedSession(t *testing.T, dict *english.Dictionary, mode bool) *touchProbe {
	t.Helper()
	return rankedProbe(t, sessionData(t, sessiontest.Basic), dict, mode)
}

// 直接載入格式 2 的二進位詞典，可獨立調整語料詞及常見寫法。
func rankedProbe(t *testing.T, dir string, dict *english.Dictionary, mode bool) *touchProbe {
	t.Helper()
	dataWrite(t, dir, "ranked.bin", dict.Encode())
	const setup = "s\t0\t3"
	s := openDataProbe(t, dir, setup)
	if s.query("words\t"+filepath.Join(dir, "ranked.bin")+"\t") != "1" {
		t.Fatal("載入英文詞頻字典失敗")
	}
	s.restart(setup)
	if mode {
		s.send(proto.Request{Type: proto.Mode, On: true})
	}
	return s
}
func rankedDictionary(t *testing.T, entries ...english.Entry) *english.Dictionary {
	t.Helper()
	d, err := english.NewRanked(entries)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// 語料新加、三個字母以內的詞（tv）在混打不算英文：T恤（Tvm4）照舊是 T恤，不變成 Tv預；同樣的詞不是
// 語料新詞（在 ESDB、technical.tsv）時照認。英文模式的補字仍看得到它們。
func TestMixedIgnoresShortCorpusWords(t *testing.T) {
	run := func(corpusOnly bool) (*touchProbe, string) {
		lex, sys, _ := sessiontest.TokenBoundary()
		for _, e := range []struct {
			w, r string
			p    float64
		}{{"恤", "ㄒㄩˋ", 2e-5}, {"預", "ㄩˋ", 3e-4}} {
			lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
			sys.SetUni(e.w, e.p)
		}
		entries := []english.Entry{
			{Text: "gq", Display: "GQ", Weight: 70, CorpusOnly: corpusOnly}, {Text: "tv", Display: "TV", Weight: 75, CorpusOnly: corpusOnly},
			{Text: "tvbs", Display: "TVBS", Weight: 60, CorpusOnly: true},
		}
		for _, w := range []string{"hello", "air", "okay", "http", "the", "model", "paypal", "jolts", "mac"} {
			entries = append(entries, english.Entry{Text: w, Weight: 65})
		}
		dir := mixedData(t, lex, sys, nil)
		s := rankedProbe(t, dir, rankedDictionary(t, entries...), false)
		got := s.query("query\t1,0,3\ttv")
		fields := strings.Split(got, "|")
		if len(fields) != 3 || strings.HasPrefix(fields[0], "1,") == corpusOnly || (corpusOnly && len(strings.Fields(fields[1])) != 1) {
			t.Fatalf("混打中的 tv 查詢 %q", got)
		}
		s.typeKeys("Tvm4")
		return s, s.key(proto.KeyEnter).Commit
	}
	if _, got := run(true); got != "T恤" {
		t.Fatalf("語料短詞：%q", got)
	}
	if _, got := run(false); got != "Tv預" {
		t.Fatalf("審查過的詞照認：%q", got)
	}
	s, _ := run(true)

	s.send(proto.Request{Type: proto.Mode, On: true})
	if snap := s.typeKeys("tv"); snap.Candidates == nil || snap.Candidates.Items[0].Text != "TV" {
		t.Fatalf("英文模式用完整字典：%+v", snap.Candidates)
	}
}

// 打完整個字按 Tab 改成常見寫法（iphone → iPhone、monday → Monday）；已經是常見寫法、或沒有常見寫法的字
// 不給建議。混打與英文模式補字都一樣。
func TestTabGivesTheCommonSpellingOfAWholeWord(t *testing.T) {
	dict := func() *english.Dictionary {
		return rankedDictionary(t,
			english.Entry{Text: "iphone", Display: "iPhone", Weight: 86}, english.Entry{Text: "iphones", Weight: 60},
			english.Entry{Text: "monday", Display: "Monday", Weight: 70}, english.Entry{Text: "hello", Weight: 74},
			english.Entry{Text: "help", Weight: 80}, english.Entry{Text: "helpful", Weight: 60})
	}
	for _, tc := range []struct{ keys, want string }{
		{"iphone", "iPhone"}, {"monday", "Monday"}, {"Monday", "Monday"}, {"iph", "iPhone"}, {"help", "helpful"},
	} {
		s := rankedSession(t, dict(), false)
		s.typeKeys(tc.keys)
		if snap := s.key(proto.KeyTab); snap.Text() != tc.want {
			t.Errorf("混打 %s＋Tab：%q，要 %q", tc.keys, snap.Text(), tc.want)
		}
	}
	for _, keys := range []string{"iPhone", "hello"} {
		s := rankedSession(t, dict(), false)
		s.typeKeys(keys)
		if s.last.Suggestion != "" {
			t.Errorf("混打 %s 不該有建議：%q", keys, s.last.Suggestion)
		}
	}
	for _, tc := range []struct{ keys, want string }{{"iphone", "iPhone"}, {"monday", "Monday"}} {
		s := rankedSession(t, dict(), true)
		snap := s.typeKeys(tc.keys)
		if snap.Candidates == nil || snap.Candidates.Items[0].Text != tc.want {
			t.Fatalf("英文模式 %s：%+v", tc.keys, snap.Candidates)
		}
		if snap := s.key(proto.KeyTab); snap.Text() != tc.want {
			t.Errorf("英文模式 %s＋Tab：%q", tc.keys, snap.Text())
		}
	}
	s := rankedSession(t, dict(), true)
	if snap := s.typeKeys("iPhone"); snap.Candidates != nil {
		for _, it := range snap.Candidates.Items {
			if it.Text == "iPhone" {
				t.Fatalf("和打的一樣不是建議：%+v", snap.Candidates)
			}
		}
	}
}

func TestEnglishAutocompleteCandidateRequestsStayEnglish(t *testing.T) {
	s := autocompleteSession(t, 0)
	s.typeKeys("hel")
	s.send(proto.Request{Type: proto.Close})
	snap := s.send(proto.Request{Type: proto.Candidates})
	if snap.Candidates == nil || snap.Candidates.Items[0].Text != "hello" || snap.Candidates.Items[0].Key != "" || snap.Mode != proto.ModeEnglish {
		t.Fatal(snap)
	}
	snap = s.send(proto.Request{Type: proto.Forget, Word: "hello"})
	if snap.Candidates != nil && (snap.Candidates.Items[0].Key != "" || snap.Mode != proto.ModeEnglish) {
		t.Fatal("Forget opened mixed interpretation", snap)
	}
	s.send(proto.Request{Type: proto.Close})
	snap = s.send(proto.Request{Type: proto.Backspace})
	if snap.Text() != "he" || snap.Candidates == nil {
		t.Fatal(snap)
	}
}

// 總檢：有中文組字時，外殼送得出來的每一個鍵核心都回 handled，Windows 的 composing_wants 與 TestKeyDown 才一致
// （#106）；四個外殼都把這種組字當一般組字（english_pending 是 false）。
func TestEnglishInCompositionNeverDeclinesAKey(t *testing.T) {
	keys := []string{
		proto.KeyEnter, proto.KeyEscape, proto.KeyBackspace, proto.KeyDelete, proto.KeyTab, proto.KeyBackTab,
		proto.KeyLeft, proto.KeyRight, proto.KeyUp, proto.KeyDown, proto.KeyPageUp, proto.KeyPageDown,
		proto.KeyHome, proto.KeyEnd, proto.KeyShiftLeft, proto.KeyShiftRight, proto.KeyShiftDelete, proto.KeyShiftBackspace,
	}
	for r := rune(0x20); r <= 0x7e; r++ {
		keys = append(keys, string(r))
		if r > 0x20 {
			keys = append(keys, proto.KeypadPrefix+string(r))
		}
	}
	data := sentenceData(t, []english.Word{{Text: "program", Weight: 100}, {Text: "progress", Weight: 80}, {Text: "project", Weight: 60}, {Text: "hello", Weight: 100}, {Text: "help", Weight: 50}})
	states := map[string]func(*touchProbe){
		"中文組字":     func(s *touchProbe) {},
		"英文字有候選":   func(s *touchProbe) { s.typeKeys("progr") },
		"一個字母":     func(s *touchProbe) { s.typeKeys("p") },
		"Esc 關掉候選": func(s *touchProbe) { s.typeKeys("progr"); s.key(proto.KeyEscape) },
		"接受了建議":    func(s *touchProbe) { s.typeKeys("progr"); s.key(proto.KeyTab) },
		"組字中間":     func(s *touchProbe) { s.key(proto.KeyLeft); s.typeKeys("hel") },
		"中文候選開著":   func(s *touchProbe) { s.typeKeys("progr"); s.key(proto.KeyEscape); s.key(proto.KeyDown) },
	}
	for name, prepare := range states {
		for _, preview := range []bool{false, true} {
			setup := "s\t0\t1"
			if preview {
				setup = "s\t0\t131073"
			} // 開啟組字加詞
			s := openDataProbe(t, data, setup)
			for _, k := range keys {
				s.restart(setup)
				s.typeKeys("ji3vu;3")
				if v := s.send(proto.Request{Type: proto.Toggle}); v.Text() != "我想" || v.Mode != proto.ModeEnglish {
					t.Fatal(v)
				}
				prepare(s)
				before := s.last
				snap := s.key(k)
				if !snap.Handled || snap.EnglishPending {
					t.Fatalf("%s（preview=%v）按 %q 交給了程式：前 %+v 後 %+v", name, preview, k, before, snap)
				}
			}
		}
	}
}

func (s *touchProbe) restart(setup string) {
	s.Helper()
	if s.query("R\t\t") != "0" || s.query(setup) != "0" || s.query("observe\tquiet\t") != "0" {
		s.Fatal("重設組字失敗")
	}
}

func englishProbe(t *testing.T, mixed bool) *touchProbe {
	t.Helper()
	lex, sys := sessiontest.Basic()
	flags := "s\t0\t1"
	if mixed {
		flags = "s\t0\t3"
	}
	s := openDataProbe(t, mixedData(t, lex, sys, autocompleteWords()), flags)
	s.send(proto.Request{Type: proto.Mode, On: true})
	return s
}
func TestEnglishAutocompleteURLsIdentifiersAndBoundedInput(t *testing.T) {
	for _, raw := range []string{"https://hello.world/test", "hel_name123", "name@example.com", "123hello", strings.Repeat("a", 120)} {
		s := englishProbe(t, false)
		var app strings.Builder
		for _, k := range raw + " " {
			snap := s.key(string(k))
			app.WriteString(snap.Commit)
			if !snap.Handled {
				app.WriteRune(k)
			}
			if s.state("blocked") == "1" && snap.Candidates != nil {
				t.Fatal(snap)
			}
		}
		if app.String() != raw+" " {
			t.Fatalf("%q -> %q", raw, app.String())
		}
		if snap := s.typeKeys("hel"); snap.Candidates == nil {
			t.Fatal("whitespace did not clear token suppression")
		}
	}
}

func TestEnglishAutocompleteAssistedCharactersSurviveMaterialization(t *testing.T) {
	s := englishProbe(t, true)
	s.typeKeys("hel")
	s.key(proto.KeyTab)
	s.typeKeys("sx")
	s.send(proto.Request{Type: proto.Backspace})
	s.send(proto.Request{Type: proto.Cursor, To: 6})
	if got := s.state("origins"); got != "aaaaat" {
		t.Fatalf("補字和實際按鍵來源 %q", got)
	}
	records := func() englishRecords {
		var st englishRecords
		if err := json.Unmarshal([]byte(s.query("w\t\t")), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if end := s.key(proto.KeyEnter); end.Commit != "hellos" || len(records().English) != 0 {
		t.Fatalf("materialized completion confirmed: %+v %+v", end, records().English)
	}
	// 撤銷接受會還原實際按鍵，之後自行輸入的字仍能正常累積確認。
	s.typeKeys("hel")
	s.key(proto.KeyTab)
	s.key(proto.KeyBackspace)
	s.key("m")
	s.key(" ")
	if e := records().English["helm"]; e.Confirmed != 1 {
		t.Fatalf("undo should restore independently typed origins: %+v", e)
	}
}
