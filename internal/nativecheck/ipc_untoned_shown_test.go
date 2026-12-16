//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// tonedLoneWords 是 #379 的測試詞庫（預設模式，打聲調）。單字詞裡「億」在句首比「一」高（句首配對其實是
// 語料的片段開頭，接在阿拉伯數字後面的字特別多），但以「一」開頭、讀 ㄧˋ 的詞（一起、一些）加起來比「億」多：
// 組字條看尾端前綴的總量，顯示「一」；候選只比剛好一個字的詞，第一個是「億」。
func tonedLoneWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r     string
		uni, bos float64
	}{
		{"億", "ㄧˋ", 3.071e-4, 1.125e-3}, {"一", "ㄧˋ", 2.0e-4, 4.090e-4}, {"易", "ㄧˋ", 1.0e-4, 5.0e-5}, {"亦", "ㄧˋ", 8.0e-5, 4.0e-5},
		{"一起", "ㄧˋ ㄑㄧˇ", 1.0e-3, 1.0e-3}, {"一些", "ㄧˋ ㄒㄧㄝ", 1.0e-3, 1.0e-3},
		{"起", "ㄑㄧˇ", 3e-4, 1e-4}, {"些", "ㄒㄧㄝ", 2e-4, 1e-5},
		{"我", "ㄨㄛˇ", 5.418e-3, 1.735e-3}, {"的", "ㄉㄜ˙", 4e-2, 1e-4}, {"大", "ㄉㄚˋ", 1.5e-3, 1e-3}, {"地", "ㄉㄧˋ", 1e-3, 5e-4},
		{"大家", "ㄉㄚˋ ㄐㄧㄚ", 2e-3, 2e-3}, {"家", "ㄐㄧㄚ", 5e-4, 1e-4},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.uni)
		sys.SetBi(lm.BOS, e.w, e.bos)
	}
	sys.SetBi("我", "億", 1e-2) // 句中由前後文決定：「我」後面的 ㄧˋ 是「億」（測試用的數字）
	sys.SetBi("我", "一", 1e-4)
	sys.SetUni(lm.BOS, lm.Unseen)
	return lex, sys
}

// 打了聲調的單一音節：組字條的字要是候選的第一個（#379）。修正前 ㄧˋ 的組字條是「一」、候選第一個是「億」，
// 按 ↓ 再按 Enter 會把畫面上的「一」換成「億」。
func TestLoneTonedCandidatesStartWithTheShownCharacter(t *testing.T) {
	s := openBox(t, tonedLoneWords, 0)
	snap := s.bare("ㄧˋ")
	if snap.Text() != "一" {
		t.Fatalf("組字條 %q，測試的前提是顯示一", snap.Text())
	}
	snap = s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	got := itemTexts(snap)
	if want := []string{"一", "億", "易", "亦"}; !slices.Equal(got[:len(got)-1], want) {
		t.Fatalf("候選 %v，應為 %v：組字條上的一排第一個，其餘照原順序", got, want)
	}
	// ↓ 之後直接 Enter：送出的還是畫面上的字。
	if snap = s.key(proto.KeyEnter); snap.Commit == "" {
		snap = s.key(proto.KeyEnter) // 第一次 Enter 收下反白的候選，第二次送出
	}
	if snap.Commit != "一" {
		t.Fatalf("↓、Enter 送出 %q，應為一", snap.Commit)
	}
	// 從候選選「億」照常可以換掉。
	s = openBox(t, tonedLoneWords, 0)
	s.bare("ㄧˋ")
	s.key(proto.KeyDown)
	pickText(t, s, "億")
	if snap = s.key(proto.KeyEnter); snap.Commit != "億" {
		t.Fatalf("選億後送出 %q", snap.Commit)
	}
	// 開了「不打聲調也能選字」、照樣打聲調：同一個結果。
	s = openBox(t, tonedLoneWords, ipcToneOptional)
	if got := loneCandidates(t, s, "ㄧˋ"); !slices.Equal(got, []string{"一", "億", "易", "亦"}) {
		t.Errorf("開不打聲調、打了聲調的 ㄧˋ 候選 %v", got)
	}
}

// 有其他音節時，候選應維持解碼器的原始順序。用同一份資料包直接查 C 解碼器作對照。
func TestShownFirstOnlyAppliesToALoneSyllable(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		at         int
	}{{"句尾", "ㄨㄛˇㄧˋ", 1}, {"句首", "ㄧˋㄨㄛˇ", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			s := openBox(t, tonedLoneWords, 0)
			shown := s.bare(tc.text).Text()
			if tc.at == 0 {
				s.send(proto.Request{Type: proto.Cursor, To: 0})
			}
			snap := s.send(proto.Request{Type: proto.Candidates, Length: 1})
			if snap.Candidates == nil || len(snap.Candidates.Items) < 2 {
				t.Fatalf("應開候選：%+v", snap.Preedit)
			}
			got := itemTexts(snap)
			cmd := fmt.Sprintf("C8,%d,%d\t%s\t%s", tc.at, tc.at+1, lm.BOS, bareKeys(tc.text))
			reply := decodeLines(t, []string{"--data", s.engine.data}, []string{cmd})[1]
			var want []string
			for _, field := range strings.Split(reply, "\t")[1:] {
				parts := strings.SplitN(field, ":", 4)
				if len(parts) != 4 {
					t.Fatalf("解碼器候選格式錯誤 %q", field)
				}
				want = append(want, parts[3])
			}
			if !slices.Equal(got[:len(got)-1], want) {
				t.Errorf("組字條 %q 的候選 %v，應照解碼器的順序 %v", shown, got, want)
			}
		})
	}
}

// 只打聲母的簡拼，即使打了聲調仍維持原本順序。
func TestShownFirstLeavesInitialOnlyAlone(t *testing.T) {
	const flags = ipcToneOptional | ipcAbbreviation
	s := openBox(t, tonedLoneWords, flags)
	s.bare("ㄉㄚˋㄐㄧㄚ ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "大家" {
		t.Fatalf("送出 %q，應為大家", snap.Commit)
	}
	before := loneCandidates(t, openBox(t, tonedLoneWords, flags), "ㄉˋ")
	if got := loneCandidates(t, s, "ㄉˋ"); !slices.Equal(got, before) {
		t.Errorf("學過大家之後 ㄉˋ 的候選 %v，應照舊 %v", got, before)
	}
}

// variantReadingWords 是 #381 的測試詞庫，照 0.2.16 資料包的樣子：「突然」「突破」收了 ㄊㄨˊ 與 ㄊㄨ 兩個讀音
// （權重各半），單字的「突」只有 ㄊㄨˊ；讀 ㄊㄨ 的單字是「禿」「凸」。
func variantReadingWords() (*lexicon.Mem, *lm.Mem) {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
		prw  float64
	}{
		{"突", "ㄊㄨˊ", 2.5e-5, 1}, {"禿", "ㄊㄨ", 1.0e-6, 1}, {"凸", "ㄊㄨ", 2.0e-7, 1}, {"圖", "ㄊㄨˊ", 3.0e-4, 1},
		{"突然", "ㄊㄨˊ ㄖㄢˊ", 1.4e-4, 0.5}, {"突然", "ㄊㄨ ㄖㄢˊ", 1.4e-4, 0.5},
		{"突破", "ㄊㄨˊ ㄆㄛˋ", 1.2e-4, 0.5}, {"突破", "ㄊㄨ ㄆㄛˋ", 1.2e-4, 0.5},
		{"然", "ㄖㄢˊ", 1e-4, 1}, {"破", "ㄆㄛˋ", 1e-4, 1}, {"我", "ㄨㄛˇ", 5.4e-3, 1},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, e.uni)
	}
	return lex, sys
}

// 單獨一個音節：組字條顯示的字只在詞裡才有這個讀音時，候選裡也要找得到它（#381）。修正前單打 ㄊㄨ 的組字條是「突」
// （突然的開頭）、Enter 送出「突」，候選卻只有「禿」「凸」。
func TestLoneSyllableCandidatesIncludeTheShownCharacter(t *testing.T) {
	s := openBox(t, variantReadingWords, 0)
	snap := s.bare("ㄊㄨ ")
	if snap.Text() != "突" {
		t.Fatalf("組字條 %q，測試的前提是顯示突（突然的開頭）", snap.Text())
	}
	snap = s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 {
		t.Fatalf("↓ 應開候選：%+v", snap.Preedit)
	}
	items := snap.Candidates.Items
	if got := itemTexts(snap); !slices.Equal(got[:len(got)-1], []string{"突", "禿", "凸"}) {
		t.Fatalf("候選 %v，應為突、禿、凸：組字條上的字排第一個，其餘照原順序", got)
	}
	if items[0].Note != "近音 ㄊㄨˊ" || items[1].Note != "" {
		t.Errorf("突的附註 %q 應為詞庫的讀音「近音 ㄊㄨˊ」，禿的附註 %q 應為空", items[0].Note, items[1].Note)
	}
	// ↓ 之後直接 Enter：送出的還是畫面上的字。
	if snap = s.key(proto.KeyEnter); snap.Commit == "" {
		snap = s.key(proto.KeyEnter) // 第一次 Enter 收下反白的候選，第二次送出
	}
	if snap.Commit != "突" {
		t.Fatalf("↓、Enter 送出 %q，應為突", snap.Commit)
	}
	// 選過之後再打：照舊顯示突，候選第一個也是突。
	if snap = s.bare("ㄊㄨ "); snap.Text() != "突" {
		t.Errorf("選過突之後 ㄊㄨ 顯示 %q", snap.Text())
	}
	snap = s.key(proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatal("再打一次應可開候選")
	}
	if got := itemTexts(snap); len(got) == 0 || got[0] != "突" || slices.Contains(got[1:], "突") {
		t.Errorf("選過突之後 ㄊㄨ 的候選 %v，突應該只出現一次、排第一個", got)
	}
	// 從候選選「禿」照常可以換掉。
	s = openBox(t, variantReadingWords, 0)
	s.bare("ㄊㄨ ")
	s.key(proto.KeyDown)
	pickText(t, s, "禿")
	if snap = s.key(proto.KeyEnter); snap.Commit != "禿" {
		t.Fatalf("選禿後送出 %q", snap.Commit)
	}
	// 開了「不打聲調也能選字」、照樣打聲調：同一個結果。
	s = openBox(t, variantReadingWords, ipcToneOptional)
	if got := loneCandidates(t, s, "ㄊㄨ "); !slices.Equal(got, []string{"突", "禿", "凸"}) {
		t.Errorf("開不打聲調、打了聲調的 ㄊㄨ 候選 %v", got)
	}
}

// #381：只跨聲調查普通單字。手選後要能繼續組字，否則只有標示正確，鎖定的讀音仍找不到詞條。
func TestShownReachableUsesBestOrdinaryTone(t *testing.T) {
	for _, ordinary := range []bool{true, false} {
		s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
			base, sys := variantReadingWords()
			lex := lexicon.NewMem()
			base.All(func(e lexicon.Entry) {
				if e.Surface != "突" {
					lex.Add(e)
				}
			})
			add := func(reading string, weight float64, correction bool) {
				lex.Add(lexicon.Entry{Surface: "突", Reading: zhuyin.ParseReading(reading), PRW: weight, Correction: correction})
			}
			add("ㄊㄨˋ", 1, true)
			add("ㄊㄨㄛ", 1, false)
			if ordinary {
				add("ㄊㄨˊ", .3, false)
				add("ㄊㄨˇ", .7, false)
			}
			return lex, sys
		}, 0)
		if got := s.bare("ㄊㄨ ").Text(); got != "突" {
			t.Fatalf("前提為顯示突，得到 %q", got)
		}
		snap := s.key(proto.KeyDown)
		if snap.Candidates == nil || len(snap.Candidates.Items) == 0 {
			t.Fatal("↓ 應開候選")
		}
		if !ordinary {
			if got := itemTexts(snap); slices.Contains(got, "突") {
				t.Fatalf("只有修正讀音或不同音節時不能補入突：%v", got)
			}
			continue
		}
		if item := snap.Candidates.Items[0]; item.Text != "突" || item.Note != "近音 ㄊㄨˇ" {
			t.Fatalf("應取一般單字中權重最高的讀音：%+v", item)
		}
		if snap = pickText(t, s, "突"); len(snap.Preedit) != 1 || snap.Preedit[0].Style != proto.StyleLocked {
			t.Fatalf("手選後應鎖定突：%+v", snap.Preedit)
		}
		s.bare("ㄨㄛˇ")
		if got := s.key(proto.KeyEnter).Commit; got != "突我" {
			t.Fatalf("鎖定後續打送出 %q", got)
		}
	}
}

// 兩個以上的音節不套用；組字條的字本來就在候選裡時，清單不動。
func TestShownReachableLeavesOtherListsAlone(t *testing.T) {
	// 兩個音節：ㄊㄨ ㄖㄢˊ 是「突然」，第一個字的單字候選照舊只有讀 ㄊㄨ 的字。
	s := openBox(t, variantReadingWords, 0)
	if snap := s.bare("ㄊㄨ ㄖㄢˊ"); snap.Text() != "突然" {
		t.Fatalf("ㄊㄨ ㄖㄢˊ 顯示 %q，應為突然", snap.Text())
	}
	s.send(proto.Request{Type: proto.Cursor, To: 0})
	snap := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 {
		t.Fatalf("應開候選：%+v", snap.Preedit)
	}
	if got := itemTexts(snap); !slices.Equal(got[:len(got)-1], []string{"禿", "凸"}) {
		t.Errorf("兩個音節時第一個字的候選 %v，應照舊是禿、凸", got)
	}
	// 組字條的字在候選裡：ㄊㄨˊ 顯示「圖」，候選照原樣、沒有附註。
	s = openBox(t, variantReadingWords, 0)
	if snap = s.bare("ㄊㄨˊ"); snap.Text() != "圖" {
		t.Fatalf("ㄊㄨˊ 顯示 %q，應為圖", snap.Text())
	}
	snap = s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 {
		t.Fatal("ㄊㄨˊ 應可開候選")
	}
	if got := itemTexts(snap); !slices.Equal(got[:len(got)-1], []string{"圖", "突"}) || snap.Candidates.Items[0].Note != "" {
		t.Errorf("ㄊㄨˊ 的候選 %v（附註 %q），應為圖、突，沒有附註", got, snap.Candidates.Items[0].Note)
	}
	// 不打聲調的單一音節：各個聲調的字本來就都在候選裡，不會多出一筆。
	s = openBox(t, variantReadingWords, ipcToneOptional)
	s.bare("ㄊㄨ")
	snap = s.key(proto.KeyDown)
	if snap.Candidates == nil {
		t.Fatal("ㄊㄨ 應可開候選")
	}
	got := itemTexts(snap)
	if n := len(got) - 1; n != 4 || snap.Text() != got[0] {
		t.Errorf("不打聲調的 ㄊㄨ：組字條 %q、候選 %v，第一個應是組字條上的字，四個字各出現一次", snap.Text(), got)
	}
}
