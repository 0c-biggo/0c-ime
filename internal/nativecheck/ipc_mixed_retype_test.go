//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 中英混打時，聲調前再按同類注音（聲母、介音或韻母）就覆蓋前一個，不必按 Backspace。
func TestMixedRetypeSameSlotReplacesSymbol(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"uji3", "我"},   // 介音 ㄧ→ㄨ
		{"jki3", "我"},   // 韻母 ㄜ→ㄛ
		{"fvu;3", "想"},  // ㄑ→ㄒ
		{"fvmu;3", "想"}, // 同一音節連改聲母與介音
	} {
		s := mixedSession(t)
		s.typeKeys(tc.keys)
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("%q -> %q want %q", tc.keys, snap.Commit, tc.want)
		}
	}
}

// 覆蓋不能吃掉前面的英文，也不能改變一般英文的送出結果。
func TestMixedRetypeKeepsEnglish(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"helloji3", "hello我"},
		{"inji3", "in我"},
		{"script", "script"},
		{"DDR5", "DDR5"},
	} {
		s := mixedSession(t)
		s.typeKeys(tc.keys)
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("%q -> %q want %q", tc.keys, snap.Commit, tc.want)
		}
	}
}

func retypeData(t *testing.T) string {
	t.Helper()
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for word, reading := range map[string]string{
		"我": "ㄨㄛˇ", "想": "ㄒㄧㄤˇ", "科": "ㄎㄜ", "柯": "ㄎㄜ", "可": "ㄎㄜˇ",
		"女": "ㄋㄩˋ", "哏": "ㄏㄣ", "黑": "ㄏㄟ", "濘": "ㄋㄥˋ", "能": "ㄋㄥˊ", "俺": "ㄢˇ",
		"有": "ㄧㄡˇ", "又": "ㄧㄡˋ", "前": "ㄑㄧㄢˊ", "糗": "ㄑㄧㄡˇ",
		"綜": "ㄗㄨㄥ", "結": "ㄐㄧㄝˊ",
		"豆": "ㄉㄡˋ", "軸": "ㄓㄡˊ", "閃": "ㄕㄢˇ", "染": "ㄖㄢˇ", "嗨": "ㄏㄞ", "摳": "ㄎㄡ", "口": "ㄎㄡˇ", "扣": "ㄎㄡˋ", "咖": "ㄎㄚ",
		"你": "ㄋㄧˇ", "說": "ㄕㄨㄛ", "下": "ㄒㄧㄚˋ", "亞": "ㄧㄚˋ",
		"要": "ㄧㄠˋ", "翹": "ㄑㄧㄠˋ", "遠": "ㄩㄢˇ", "犬": "ㄑㄩㄢˇ",
		"的": "ㄉㄜ˙", "笑": "ㄒㄧㄠˋ", "印": "ㄧㄣˋ", "信": "ㄒㄧㄣˋ", "應": "ㄧㄥˋ", "性": "ㄒㄧㄥˋ",
		"起": "ㄑㄧˇ", "七": "ㄑㄧ", "起來": "ㄑㄧ˙ ㄌㄞ˙", "現": "ㄒㄧㄢˋ", "控": "ㄎㄨㄥˋ", "康": "ㄎㄤ", "切": "ㄑㄧㄝ",
		"我下": "ㄨㄛˇ ㄒㄧㄚˋ", "我的": "ㄨㄛˇ ㄉㄜ˙", "的笑容": "ㄉㄜ˙ ㄒㄧㄠˋ ㄖㄨㄥˊ",
		"東": "ㄉㄨㄥ", "西": "ㄒㄧ", "東西": "ㄉㄨㄥ ㄒㄧ",
		"威": "ㄨㄟ", "微": "ㄨㄟ", "窩": "ㄨㄛ", "渦": "ㄨㄛ",
	} {
		lex.Add(lexicon.Entry{Surface: word, Reading: zhuyin.ParseReading(reading), PRW: 1})
		sys.SetUni(word, 1e-3)
	}
	return mixedData(t, lex, sys, nil)
}

func TestMixedRetypeProtectsLiteralAndBoundary(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"sdk ", "sdk "}, {"sdk3 ", "sdk3 "}, {"sdk3", "sdk3"}, {"gcp ", "gcp "}, {"cio ", "cio "}, {"tsm4", "tsm4"},
		{"ji3sdk3", "我sdk3"}, {"ws/403", "ws/403"}, {"fju.3", "fj有"},
		// 大千的縮寫句點與路徑不因倚天混打而被自動改字。
		{"jul.4", "jul.4"}, {"jul.31", "jul.31"}, {"dfu/06", "dfu/06"},
		// 句點後又改按另一個韻母，沒有數字尾碼或縮寫句點。
		{"ru.,6", "結"}, {"yj./ ", "綜"},
		{"w2.4", "w2.4"}, {"w2.40", "w2.40"}, {"r5.6mm", "r5.6mm"}, {"ji3w2.4", "我w2.4"},
		{"g903", "g903"}, {"g903hero", "g903hero"}, {"g9030", "g9030"}, {"ji3g903", "我g903"}, {"b-03", "b-03"},
		{"c89 ", "c89 "}, {"cd. ", "cd. "}, {"sd8 ", "sd8 "}, {"cd.3", "cd.3"}, {"sd.4", "sd.4"},
	} {
		s := openMixed(t, retypeData)
		shown := s.typeKeys(tc.keys).Text()
		if commit := s.key(proto.KeyEnter).Commit; shown != tc.want || commit != tc.want {
			t.Errorf("%q 顯示 %q，送出 %q，預期 %q", tc.keys, shown, commit, tc.want)
		}
	}
}

func TestMixedRetypeCanChooseEitherReading(t *testing.T) {
	for _, tc := range []struct{ keys, pick string }{
		{"sdk", "柯"}, {"sdk", "科"}, {"sdk3", "可"}, {"sdk3", "s可"}, {"ws/4", "濘"},
		{"w2.4", "豆"}, {"g903", "閃"}, {"b-03", "染"}, {"c89", "嗨"}, {"cd.", "摳"}, {"cd.3", "口"},
	} {
		s := openMixed(t, retypeData)
		s.typeKeys(tc.keys)
		snap := s.key(proto.KeyDown)
		if snap.Candidates == nil {
			t.Fatalf("%q 沒有候選", tc.keys)
		}
		items := itemTexts(snap)
		i := slices.Index(items, tc.pick)
		if i < 1 || items[0] != tc.keys {
			t.Errorf("%q 候選 %q，應保留原文且可選 %q", tc.keys, items, tc.pick)
			continue
		}
		s.send(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[i].ID})
		if got := s.key(proto.KeyEnter).Commit; got != tc.pick {
			t.Errorf("%q 選擇後送出 %q", tc.keys, got)
		}
	}
}

func TestMixedRetypeCanRestoreOriginalKeys(t *testing.T) {
	for _, keys := range []string{"uji3", "jki3", "fvu;3", "fvmu;3", "fvmui;3"} {
		s := mixedSession(t)
		s.typeKeys(keys)
		snap := s.key(proto.KeyDown)
		if snap.Candidates == nil {
			t.Fatalf("%q 沒有候選", keys)
		}
		items := itemTexts(snap)
		if len(items) < 2 || items[1] != keys {
			t.Errorf("%q 第二項應為原按鍵，實際 %q", keys, items)
			continue
		}
		s.send(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[1].ID})
		if got := s.key(proto.KeyEnter).Commit; got != keys {
			t.Errorf("%q 還原後送出 %q", keys, got)
		}
	}
}

// 一聲在空白之前按 ↓，最後一鍵仍是韻母。選字後應能從第二項還原，不多加空白。
func TestMixedRetypeRestoreAfterManualFirstTone(t *testing.T) {
	for _, tc := range []struct{ keys, pick string }{{"jio", "威"}, {"jki", "窩"}, {"sdk", "科"}} {
		s := openMixed(t, retypeData)
		s.typeKeys(tc.keys)
		snap := s.key(proto.KeyDown)
		if snap.Candidates == nil {
			t.Fatalf("%q 沒有候選", tc.keys)
		}
		i := slices.Index(itemTexts(snap), tc.pick)
		if i < 0 {
			t.Fatalf("%q 沒有 %q", tc.keys, tc.pick)
		}
		s.send(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[i].ID})
		snap = s.key(proto.KeyDown)
		if snap.Candidates == nil {
			t.Fatalf("%q 選字後沒有候選", tc.keys)
		}
		items := itemTexts(snap)
		if len(items) < 2 || items[1] != tc.keys {
			t.Errorf("%q 第二項應為原按鍵，實際 %q", tc.keys, items)
			continue
		}
		s.send(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[1].ID})
		if got := s.key(proto.KeyEnter).Commit; got != tc.keys {
			t.Errorf("%q 還原後送出 %q", tc.keys, got)
		}
	}
}

// 同一組按鍵只有緊接未送出的中文才放寬。空白、英數與已成立的英文分界仍保留。
func TestMixedRetypeChineseContext(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"sju3", "sju3"}, {"ji3vu;3sju3", "我想你"}, {"ji3vu;3fgji ", "我想說"},
		{"ji3 sju3", "我 sju3"}, {"hello sju3", "hello sju3"}, {"123 sju3", "123 sju3"},
		{"cvu84", "cv亞"}, {"ji3cvu84", "我下"}, {"ji3vu;3cvu84", "我想cv亞"},
		{"ji32k7cvul4", "我的cv要"}, {"ji32k7cvup4", "我的cv印"}, {"ji3cvu/4", "我cv應"},
		{"ji3sdj/403", "我sdj/403"}, {"ji3cvu04", "我cvu04"},
		{"ji3dfu7.0", "我dfu7.0"}, {"ji3dfu3.0", "我dfu3.0"}, {"ji3dfu3.txt", "我dfu3.txt"}, {"ji3dfu3.txt ", "我dfu3.txt "},
		{"cd; ", "cd; "}, {"fju, ", "fju, "}, {"dfu, ", "dfu, "}, {"ji3dfu, ", "我dfu, "},
		{"ji3vju ", "我vju "}, {"2j/ vju ", "東西"},
		{"ji3fjul4", "我fj要"}, {"ji3fjm03", "我fj遠"}, {"ji3fju.3", "我fj有"},
		{"ji3vu;3sdk ", "我想sdk "}, {"ji3vu;3sdk3", "我想sdk3"}, {"ji3vu;3g903", "我想g903"},
		{"ji3vu;3w2.4", "我想w2.4"}, {"ji3vu;3ws/403", "我想ws/403"},
	} {
		s := openMixed(t, retypeData)
		shown := s.typeKeys(tc.keys).Text()
		if got := s.key(proto.KeyEnter).Commit; shown != tc.want || got != tc.want {
			t.Errorf("%q 顯示 %q，送出 %q，預期 %q", tc.keys, shown, got, tc.want)
		}
	}
}

func TestMixedRetypeContextRestoreKeepsPrefix(t *testing.T) {
	s := openMixed(t, retypeData)
	if got := s.typeKeys("ji3sju3").Text(); got != "我你" {
		t.Fatalf("組字 %q", got)
	}
	m := s.key(proto.KeyDown)
	if m.Candidates == nil {
		t.Fatal("沒有候選")
	}
	i := slices.Index(itemTexts(m), "sju3")
	if i < 0 {
		t.Fatalf("候選沒有原按鍵 %q", itemTexts(m))
	}
	s.send(proto.Request{Type: proto.Select, Index: m.Candidates.Items[i].ID})
	if got := s.key(proto.KeyEnter).Commit; got != "我sju3" {
		t.Errorf("還原後送出 %q", got)
	}
}

// 只有句點後的英數才撤銷先前的推測，明確選定的字必須保留。
func TestMixedRetypeFileExtensionKeepsManualChoice(t *testing.T) {
	for _, manual := range []bool{false, true} {
		s := openMixed(t, retypeData)
		if got := s.typeKeys("ji3dfu3").Text(); got != "我起" {
			t.Fatalf("改錯後 %q", got)
		}
		want := "我dfu3.txt"
		if manual {
			m := s.key(proto.KeyDown)
			if m.Candidates == nil {
				t.Fatal("沒有候選")
			}
			i := slices.Index(itemTexts(m), "起")
			if i < 0 {
				t.Fatalf("找不到起 %q", itemTexts(m))
			}
			s.send(proto.Request{Type: proto.Select, Index: m.Candidates.Items[i].ID})
			want = "我起.txt"
		}
		if got := s.typeKeys(".").Text(); got != "我起." {
			t.Fatalf("句點後 %q", got)
		}
		shown := s.typeKeys("txt").Text()
		if got := s.key(proto.KeyEnter).Commit; shown != want || got != want {
			t.Errorf("手選 %v，顯示 %q，送出 %q，預期 %q", manual, shown, got, want)
		}
	}
}
