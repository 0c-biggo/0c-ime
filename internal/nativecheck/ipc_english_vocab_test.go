//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
)

// englishLayouts 是混打有開、沒開、開了沒作用的各種情況（#247）：許氏與倚天不支援混打，聲調選填和混打二選一。
// 英文模式補字與英文學習在這些情況都一樣。
var englishLayouts = []struct {
	name  string
	flags int
}{
	{"許氏", ipcHsuLayout},
	{"許氏開混打", ipcHsuLayout | ipcMixedInput},
	{"倚天", ipcEtenLayout},
	{"標準沒開混打", 0},
	{"標準開混打", ipcMixedInput},
	{"聲調選填", ipcToneOptional | ipcMixedInput},
}

func vocabAutocompleteSession(t *testing.T, flags int, words ...string) *sessionBox {
	t.Helper()
	s := autocompleteSession(t, flags)
	addEnglishVocab(t, s, words...)
	return s
}

func addEnglishVocab(t *testing.T, s *sessionBox, words ...string) {
	t.Helper()
	var entries []vocab.Entry
	for _, w := range words {
		entries = append(entries, vocab.Entry{Text: w})
	}
	if r := s.engine.vocab(proto.VocabRequest{Op: proto.VocabAdd, Words: entries}); !r.OK || !r.Changed {
		t.Fatalf("加入英文詞失敗 %+v", r)
	}
}

// #247（GitHub 0c-ime#39）：「我的詞」的英文詞參與英文模式補字，前綴不分大小寫、候選照詞條字面。
func TestEnglishAutocompleteVocabWords(t *testing.T) {
	for _, l := range englishLayouts {
		t.Run(l.name, func(t *testing.T) {
			s := vocabAutocompleteSession(t, l.flags, "pCloud", "Rclone", "git-lfs", "ipv6")
			for _, c := range []struct{ typed, want string }{
				{"pc", "pCloud"}, {"PC", "pCloud"}, {"pC", "pCloud"}, {"pcloud", "pCloud"}, {"rcl", "Rclone"},
				{"git", "git-lfs"}, {"ip", "ipv6"},
			} {
				snap := s.typeKeys(c.typed)
				if got := snapCandidates(snap); len(got) == 0 || got[0] != c.want || snap.Text() != c.typed {
					t.Errorf("%s：%q 候選 %q、畫面 %q，第一個要 %q", l.name, c.typed, got, snap.Text(), c.want)
					continue
				}
				if snap := s.key(proto.KeyTab); snap.Text() != c.want {
					t.Errorf("%s：%q Tab 後 %q", l.name, c.typed, snap.Text())
				}
				if snap := s.key(proto.KeyEnter); !snap.Handled || snap.Commit != c.want {
					t.Errorf("%s：%q 送出 %+v", l.name, c.typed, snap)
				}
			}
		})
	}
}

func TestEnglishAutocompleteVocabOrderAndDuplicates(t *testing.T) {
	for _, c := range []struct {
		words []string
		typed string
		want  []string
	}{
		{[]string{"helpdesk"}, "hel", []string{"helpdesk", "hello", "help"}}, // 排在字典前面
		{[]string{"Hello"}, "hel", []string{"Hello", "help"}},                // 和字典同字不重複，照詞條字面
		{[]string{"Hello"}, "hello", []string{"Hello"}},                      // 只差大小寫也是建議
		{[]string{"hello"}, "hello", nil},                                    // 和打的完全相同不算補字
		// 最多六個；留給拼字修正的位置照舊（help 是 hel 的修正）
		{[]string{"hela", "helb", "helc", "held", "hele", "helf", "helg"}, "hel", []string{"hela", "helb", "helc", "held", "hele", "help"}},
	} {
		s := vocabAutocompleteSession(t, 0, c.words...)
		if got := snapCandidates(s.typeKeys(c.typed)); !slices.Equal(got, c.want) {
			t.Errorf("%q 打 %q：%q，要 %q", c.words, c.typed, got, c.want)
		}
	}
}

// 使用者親手加的拼法和字典、學到的拼法一樣不提供修正：終端機打 recieve 按 Tab 不該被換掉。
func TestEnglishAutocompleteVocabSpellingIsProtected(t *testing.T) {
	s := englishModeBox(t, ipcAutocomplete, nil, "")
	addEnglishVocab(t, s, "recieve")
	if snap := s.typeKeys("recieve"); snap.Candidates != nil {
		t.Fatalf("加進「我的詞」的拼法被修正：%+v", snap.Candidates)
	}
	if snap := s.key(proto.KeyTab); snap.Handled || snap.Commit != "recieve" {
		t.Fatal(snap)
	}
}

// 接受「我的詞」的建議不算自行打字：不建立英文觀察。
func TestEnglishAutocompleteVocabAcceptDoesNotLearn(t *testing.T) {
	s := vocabAutocompleteSession(t, 0, "pCloud")
	s.typeKeys("pc")
	s.key(proto.KeyTab)
	s.key(proto.KeyEnter)
	if len(s.englishRecords().English) != 0 {
		t.Fatal(s.englishRecords().English)
	}
}

// 「我的詞」只進英文模式補字，不進混打共用的 englishPrefix：ji（ㄨㄛ）不因為有 jira 這個詞就從注音變成字面，
// 也不會多一個英文補全提示。
func TestEnglishVocabPrefixDoesNotChangeMixedReading(t *testing.T) {
	for _, words := range [][]string{nil, {"jira"}} {
		s := englishVocabSession(t, ipcMixedInput, words...)
		if snap := s.typeKeys("ji"); snap.Text() != "ㄨㄛ" || snap.Suggestion != "" {
			t.Errorf("%q：%+v", words, snap)
		}
	}
}

// typeEnglishWord 在英文模式打一個字、按空白接著打（句子裡的字），再按 Enter；單獨打一串就按 Enter 的不學（#328）。
func typeEnglishWord(s *sessionBox, word string) proto.Snapshot {
	s.typeKeys(word + " ")
	return s.key(proto.KeyEnter)
}

// #247：英文學習跟著「英文模式自動補字」走，混打沒開、排列不支援混打也學得到；門檻照舊（三次、跨兩天，每天最多兩次）。
func TestEnglishAutocompleteLearnsInEveryLayout(t *testing.T) {
	for _, l := range englishLayouts {
		t.Run(l.name, func(t *testing.T) {
			s := autocompleteSession(t, l.flags|ipcDailyClock)
			for range 3 {
				typeEnglishWord(s, "rclone")
			}
			if got := snapCandidates(s.typeKeys("rcl")); got != nil {
				t.Fatalf("還沒跨日就建議：%q", got)
			}
			s.key(proto.KeyEscape)
			s.key(proto.KeyEnter)
			// 觸發存檔並將時鐘移到隔天。
			if e := s.englishRecords().English["rclone"]; e.Confirmed != 2 || e.DayConfirmed != 2 {
				t.Fatalf("同一天最多確認兩次：%+v", e)
			}
			typeEnglishWord(s, "rclone")
			if got := snapCandidates(s.typeKeys("rcl")); !slices.Equal(got, []string{"rclone"}) {
				t.Fatalf("達到門檻後要建議：%q（%+v）", got, s.englishRecords().English["rclone"])
			}
			s.key(proto.KeyTab)
			before := s.englishRecords().English["rclone"].Confirmed
			s.key(proto.KeyEnter)
			if after := s.englishRecords().English["rclone"].Confirmed; after > before {
				t.Fatalf("接受建議不算自行打字：%v → %v", before, after)
			}
		})
	}
}

// 私人欄位、暫停學習時不學。
func TestEnglishAutocompleteProtectedStatesDoNotLearn(t *testing.T) {
	for _, l := range englishLayouts {
		t.Run(l.name, func(t *testing.T) {
			start := func() *sessionBox {
				return autocompleteSession(t, l.flags)
			}
			check := func(name string, s *sessionBox) {
				t.Helper()
				if len(s.englishRecords().English) != 0 {
					t.Errorf("%s學到英文：%+v", name, s.englishRecords().English)
				}
			}
			s := start()
			for _, k := range "rclone" {
				s.send(proto.Request{Type: proto.Key, Key: string(k), Private: true})
			}
			s.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter, Private: true})
			check("私人欄位", s)

			s = start()
			s.typeKeys("rclone")
			if snap := s.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter, Private: true}); snap.Commit != "rclone" {
				t.Errorf("打到一半進私人欄位：%+v", snap)
			}
			check("打到一半進私人欄位", s)

			s = start()
			s.send(proto.Request{Type: proto.Pause, On: true})
			typeEnglishWord(s, "rclone")
			check("暫停學習", s)

			s = start()
			s.typeKeys("rclone")
			if snap := s.send(proto.Request{Type: proto.Pause, On: true}); snap.Commit != "rclone" {
				t.Errorf("打到一半暫停：%+v", snap)
			}
			check("打到一半暫停", s)
		})
	}
}

// 英文補字關閉、混打也沒作用時不學：字母直接交給程式，引擎看不到。
func TestEnglishAutocompleteOffDoesNotLearn(t *testing.T) {
	for _, l := range englishLayouts {
		if l.name == "標準開混打" {
			continue // 混打開著本來就從混打學
		}
		t.Run(l.name, func(t *testing.T) {
			s := englishModeBox(t, l.flags, autocompleteWords(), "")
			for _, k := range "rclone" {
				if snap := s.key(string(k)); snap.Handled {
					t.Fatalf("字母要直接交給程式：%+v", snap)
				}
			}
			s.key(proto.KeyEnter)
			if len(s.englishRecords().English) != 0 {
				t.Fatal(s.englishRecords().English)
			}
		})
	}
}

// 這個開關只管英文模式：補字開著、混打沒開時，中文模式組字裡的大寫英文不學。
func TestEnglishAutocompleteDoesNotLearnFromChineseMode(t *testing.T) {
	s := autocompleteSession(t, 0)
	s.send(proto.Request{Type: proto.Mode, On: false})
	s.typeKeys("ji3Rclone")
	if end := s.key(proto.KeyEnter); end.Commit == "" || len(s.englishRecords().English) != 0 {
		t.Fatalf("%+v %+v", end, s.englishRecords().English)
	}
}

// 防誤學照舊（混打沒開）：接受補字或修正不算獨立確認，網址、路徑、含數字底線的片段不學前綴。
func TestEnglishAutocompleteWithoutMixedKeepsLearningFilters(t *testing.T) {
	s := autocompleteSession(t, ipcHsuLayout)
	s.typeKeys("hel")
	s.key(proto.KeyTab)
	s.typeKeys("sx")
	s.key(proto.KeyBackspace)
	s.key(proto.KeyEscape)
	if end := s.key(proto.KeyEnter); end.Commit != "hellos" || len(s.englishRecords().English) != 0 {
		t.Fatalf("接受補字後編輯：%+v %+v", end, s.englishRecords().English)
	}
	s = englishModeBox(t, ipcAutocomplete|ipcHsuLayout, nil, "")
	s.typeKeys("recieve")
	s.key(proto.KeyTab)
	if end := s.key(proto.KeyEnter); end.Commit != "receive" || len(s.englishRecords().English) != 0 {
		t.Fatalf("接受修正：%+v %+v", end, s.englishRecords().English)
	}
	for _, raw := range []string{"name@example.com", "my_name", "name123", "https://example.com", "file.txt", "folder/file", "name-value"} {
		s := autocompleteSession(t, ipcHsuLayout)
		for _, r := range raw + " " {
			s.key(string(r))
		}
		if len(s.englishRecords().English) != 0 {
			t.Errorf("%q 學到前綴：%+v", raw, s.englishRecords().English)
		}
	}
}
