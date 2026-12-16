//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func numberCorpus() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, x := range []struct {
		w, r string
		p    float64
	}{
		{"棟", "ㄉㄨㄥˋ", .001}, {"凍", "ㄉㄨㄥˋ", .001},
		{"比", "ㄅㄧˇ", .01}, {"筆", "ㄅㄧˇ", .001},
		{"巷", "ㄒㄧㄤˋ", .001}, {"項", "ㄒㄧㄤˋ", .01},
		{"共", "ㄍㄨㄥˋ", .01}, {"路", "ㄌㄨˋ", .01}, {"第", "ㄉㄧˋ", .001}, {"地", "ㄉㄧˋ", .01},
		{"街", "ㄐㄧㄝ", .01}, {"中", "ㄓㄨㄥ", .01}, {"中路", "ㄓㄨㄥ ㄌㄨˋ", .1},
		{"號", "ㄏㄠˋ", .01}, {"豪", "ㄏㄠˋ", .02},
		{"份", "ㄈㄣˋ", .001}, {"分", "ㄈㄣ", .001},
	} {
		lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
		sys.SetUni(x.w, x.p)
	}
	lex.Add(lexicon.Entry{Surface: "分", Reading: zhuyin.ParseReading("ㄈㄣˋ"), PRW: .1})
	for _, x := range []struct {
		k, w string
		p    float64
	}{
		{"1", "棟", .02}, {"1", "比", .08}, {"1", "筆", .02}, {"A", "筆", .06},
		{"-", "第", .08}, {"1", "項", .1}, {"1", "巷", .01}, {"3", "巷", .07}, {"3", "項", .03},
		{"路", "巷", .3}, {"街", "巷", .3}, {"第", "項", .3}, {"共", "項", .3},
		{"3", "號", .08}, {"3", "豪", .04},
		{"1", "分", .2}, {"1", "份", .01},
	} {
		key := "<#" + x.k + ">"
		sys.SetUni(key, 1e-12)
		sys.SetBi(key, x.w, x.p)
	}
	// 棟有位數統計、沒有結尾統計。凍兩者都沒有，單看位數的兩成反而會輸給凍。
	sys.SetUni("一", .01)
	sys.SetBi("一", "棟", .18)
	sys.SetBi("一", "凍", .09)
	// 讓中文數詞明顯偏向筆，若把單字結尾的規則套到比分，3比2 就會選錯。
	sys.SetUni("兩", .01)
	sys.SetBi("兩", "筆", .9)
	return lex, sys
}

func TestArabicNumberCorpusContext(t *testing.T) {
	for _, tc := range []struct{ keys, want, first string }{
		{"3 2j/4", "3 棟", "棟"},
		{"31u3", "3筆", "筆"}, {"3 1u3", "3 筆", "筆"},
		{"216vu;4", "216巷", "巷"}, {"216 vu;4", "216 巷", "巷"},
		{"ej/4 3 vu;4", "共 3 項", "項"}, {"ej/4216vu;4", "共216項", "項"},
		{"2u4 2 vu;4", "第 2 項", "項"}, {"2u4216vu;4", "第216項", "項"},
		{"xj43vu;4", "路3巷", "巷"}, {"5j/ xj4 3 vu;4", "中路 3 巷", "巷"},
		{"ru, 3vu;4", "街3巷", "巷"},
		{"3 zp4", "3 份", "份"}, // 未標音的「分」不應擠掉同音的「份」
		{"A216 vu;4", "A216 項", "項"}, {"vu;4", "項", "項"},
	} {
		t.Run(tc.keys, func(t *testing.T) {
			s := openBox(t, numberCorpus, ipcMixedInput)
			if got := s.typeKeys(tc.keys).Text(); got != tc.want {
				t.Fatalf("顯示 %q，要 %q", got, tc.want)
			}
			menu := s.key(proto.KeyDown).Candidates
			if menu == nil || len(menu.Items) == 0 || menu.Items[0].Text != tc.first {
				t.Fatalf("候選：%+v", menu)
			}
			s.key(proto.KeyEscape)
			if got := s.key(proto.KeyEnter).Commit; got != tc.want {
				t.Fatalf("送出 %q，要 %q", got, tc.want)
			}
		})
	}
}

func TestArabicNumberOnlyNeuralContext(t *testing.T) {
	// 假評分器把「豪」排前。只有數字的前文較弱，加入文字後保留完整重排權重。
	for _, tc := range []struct{ keys, want string }{{"111cl4", "111號"}, {"xj4111cl4", "路111豪"}} {
		s := modelBox(t, numberCorpus, ipcMixedInput, rankModel{TextMode: true, TextWeight: 2, Bonus: map[string]float64{"豪": 1.5}})
		if got := s.typeKeys(tc.keys).Text(); got != tc.want {
			t.Errorf("%s 顯示 %q，要 %q", tc.keys, got, tc.want)
		}
	}
}

func TestNumberEndingChangesWithPendingDigit(t *testing.T) {
	for _, neural := range []bool{false, true} {
		for _, c := range []struct{ keys, word, score string }{{"31u3", "3筆", "3比2"}, {"3 1u3 ", "3 筆 ", "3 比 2"}} {
			var s *sessionBox
			if neural {
				s = modelBox(t, numberCorpus, ipcMixedInput, rankModel{TextMode: true, TextWeight: 2})
				s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
			} else {
				s = openBox(t, numberCorpus, ipcMixedInput)
			}
			if got := s.typeKeys(c.keys).Text(); got != c.word {
				t.Errorf("單字 %q，要 %q", got, c.word)
			}
			if neural && lastRank(s).context != "3" {
				t.Errorf("模型前文 %q", lastRank(s).context)
			}
			if got := s.key("2").Text(); got != c.score {
				t.Errorf("加數字 %q，要 %q", got, c.score)
			}
			if got := s.key("Backspace").Text(); got != c.word {
				t.Errorf("刪數字 %q，要 %q", got, c.word)
			}
			s.key("2")
			if got := s.key(proto.KeyEnter).Commit; got != c.score {
				t.Errorf("送出 %q，要 %q", got, c.score)
			}
		}
	}
}
