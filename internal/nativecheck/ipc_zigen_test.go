//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/zigen"
)

// 同碼的字超過一頁，用來測翻頁。
var quickPage = []rune("甲乙丙丁戊己庚辛壬癸子丑")

var quickPresets = []string{"0c", "microsoft", "chewing", "mcbopomofo", "macos"}

// 速成：每個字取倉頡碼的第一碼和最後一碼。「好」與「她」同為 vd，單看字頻「她」在前。
func quickSession(t *testing.T) *sessionBox {
	t.Helper()
	return quickSessionWith(t, "0c", 0, quickWords())
}

func quickWords() map[string]float64 {
	return map[string]float64{
		"你": 8e-3, "好": 2e-3, "她": 5e-3, "他": 9e-3, "世": 1e-3, "界": 1e-3, "日": 2e-3, "曰": 1e-5, "明": 1e-3,
		"你好": 2e-3, "世界": 1e-3, "明日": 1e-3,
	}
}

func quickSessionWith(t *testing.T, preset string, flags int, probs map[string]float64) *sessionBox {
	t.Helper()
	data := quickPack(t, probs)
	user := filepath.Join(t.TempDir(), "user.json")
	p, ok := inputstyle.Get(preset)
	if !ok {
		t.Fatalf("沒有操作習慣 %s", preset)
	}
	e := connectEngine(t, startStyledIPC(t, data, flags, user, p, styleBits(p.Behavior, flags)))
	return &sessionBox{engine: e, id: e.openKind("quick").Session}
}

// 注音與速成共用語言模型，各有詞庫。
func quickPack(t *testing.T, probs map[string]float64) string {
	t.Helper()
	codes := map[rune][]string{
		'你': {"of"}, '好': {"vd"}, '她': {"vd"}, '世': {"pt"}, '界': {"wl"}, '日': {"a"}, '曰': {"a"}, '明': {"ab"}, '他': {"od"},
		'我': {"hi"}, '得': {"hi"}, '很': {"hv"},
	}
	for i, c := range quickPage {
		codes[c] = []string{"zz"}
		if _, ok := probs[string(c)]; !ok {
			probs[string(c)] = 1e-4 / float64(i+1)
		}
	}
	plain := []lexicon.Entry{
		{Surface: "你", Reading: zhuyin.ParseReading("ㄋㄧˇ"), PRW: 1}, {Surface: "好", Reading: zhuyin.ParseReading("ㄏㄠˇ"), PRW: 1},
		{Surface: "你好", Reading: zhuyin.ParseReading("ㄋㄧˇ ㄏㄠˇ"), PRW: 1},
	}
	var words []lexicon.Entry
	sys := lm.NewMem()
	for w, p := range probs {
		if left, right, ok := strings.Cut(w, " "); ok { // 「前詞 後詞」是詞對的機率
			sys.SetBi(left, right, p)
			continue
		}
		words = append(words, lexicon.Entry{Surface: w})
		sys.SetUni(w, p)
	}
	lex, err := lexicon.Build(plain)
	if err != nil {
		t.Fatal(err)
	}
	quick, err := lexicon.Build(zigen.Entries(words, codes))
	if err != nil {
		t.Fatal(err)
	}
	model, err := lm.BuildCompact(sys.Entries())
	if err != nil {
		t.Fatal(err)
	}
	data, manifest := writeFixture(t, lex, model)
	dataJSON(t, data, manifest)
	if err := zigen.Write(filepath.Join(data, zigen.Dir), map[string]*lexicon.Compact{"quick.bin": quick, "cangjie.bin": cangjieLexicon(t, probs)}); err != nil {
		t.Fatal(err)
	}
	return data
}

// 改寫字根子包的清單。
func editRoots(t *testing.T, data string, edit func(files map[string]any)) {
	t.Helper()
	dir := filepath.Join(data, zigen.Dir)
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	edit(manifest["files"].(map[string]any))
	dataJSON(t, dir, manifest)
}

func (e *engineIPC) openKind(kind string) ipc.Reply {
	e.Helper()
	r := exchange(e.T, e.conn, ipc.Envelope{Op: ipc.OpOpen, Kind: kind})
	if !r.OK || r.Session == 0 || r.Info["input_kind"] != kind {
		e.Fatalf("開啟 %s 收到 %+v", kind, r)
	}
	e.ids[r.Session] = true
	return r
}

func (s *sessionBox) wantText(want string) {
	s.engine.Helper()
	if got := s.last.Text(); got != want {
		s.engine.Fatalf("組字 %q，應為 %q", got, want)
	}
}

// 「我」「得」同碼。「得很好」比「我很好」常見，但「得」很少在句首，不能把「我很好」改成「得很好」。
func TestQuickSentenceStart(t *testing.T) {
	probs := quickWords()
	for w, p := range map[string]float64{
		"<s>": 1e-8, "我": 5e-3, "得": 8e-4, "很": 1.6e-3, "很好": 9e-5, "<s> 我": 1.7e-3, "<s> 得": 6e-5, "得 很好": 8e-3, "我 很好": 3e-4,
	} {
		probs[w] = p
	}
	s := quickSessionWith(t, "0c", 0, probs)
	s.typeKeys("hihvvd")
	s.wantText("我很好")
}

func TestQuickPicksWordsFromWholeSentence(t *testing.T) {
	s := quickSession(t)
	for _, c := range []struct{ k, want string }{
		{"o", "人"}, {"f", "你"}, {"v", "你女"}, {"d", "你好"}, {"p", "你好心"}, {"t", "你好世"}, {"w", "你好世田"}, {"l", "你好世界"},
	} {
		if snap := s.key(c.k); !snap.Handled || snap.Text() != c.want {
			t.Fatalf("按 %q 後組字 %q，應為 %q", c.k, snap.Text(), c.want)
		}
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "你好世界" || s.composing() {
		t.Fatalf("Enter 送出 %q", snap.Commit)
	}
	// 單獨打 vd 時沒有前文，取常用的「她」。
	if s.typeKeys("vd").Text() != "她" {
		t.Fatalf("vd 組字 %q", s.last.Text())
	}
}

func TestQuickCandidatesKeepFixedOrder(t *testing.T) {
	for _, keys := range []string{"vd", "ofvd"} {
		s := quickSession(t)
		if snap := s.typeKeys(keys); !slices.Equal(itemTexts(snap), []string{"她", "好"}) {
			t.Errorf("%s 的候選 %q", keys, itemTexts(snap))
		}
	}
}

// 自動列出的候選還沒在選字：反白組字區裡的那個字，不是第一項；不在這一頁就不反白。按 ↓ 選字時照常。
func TestQuickHighlightsTheWordInTheText(t *testing.T) {
	s := quickSession(t)
	listed := func(keys, want string) {
		t.Helper()
		c := s.typeKeys(keys).Candidates
		if c == nil || !c.AutoListed || c.StepKeys || c.Title != "" {
			t.Fatalf("%s 的候選 %+v", keys, c)
		}
		got := ""
		if c.Highlight >= 0 {
			got = c.Items[c.Highlight].Text
		}
		if got != want {
			t.Errorf("%s 組字 %q、反白 %q，應為 %q", keys, s.last.Text(), got, want)
		}
	}
	listed("ofvd", "好") // 你好；候選第一項是「她」
	if c := s.key(proto.KeyDown).Candidates; c == nil || c.AutoListed || c.Highlight < 0 || c.Title == "" {
		t.Errorf("按 ↓ 後 %+v", c)
	}
	s.key(proto.KeyEscape)
	s.key(proto.KeyEnter)
	listed("vd", "她")
	s.key(proto.KeyEnter)
	listed("zz", "甲")
	listed(" ", "") // 第二頁沒有「甲」
}

// 字頻要算進詞裡的字：「曰」單獨成詞的機率較高，「日」因為「明日」仍排在前面。
func TestQuickOrderCountsCharactersInsideWords(t *testing.T) {
	s := quickSessionWith(t, "0c", 0, map[string]float64{"日": 1e-4, "曰": 5e-4, "明日": 1e-3})
	if got := itemTexts(s.typeKeys("a ")); !slices.Equal(got, []string{"日", "曰"}) {
		t.Errorf("a 的候選 %q", got)
	}
}

func TestQuickDigitPicksAndSticks(t *testing.T) {
	s := quickSession(t)
	s.typeKeys("ofvd1")
	s.wantText("你她")
	s.typeKeys("ptwl")
	s.wantText("你她世界")
	if snap := s.key(proto.KeyEnter); snap.Commit != "你她世界" {
		t.Fatalf("送出 %q", snap.Commit)
	}
}

func TestQuickGoBackAndChange(t *testing.T) {
	s := quickSession(t)
	s.typeKeys("ofvdptwl")
	s.press("Left", "Left", "Left", "Down")
	if !slices.Contains(itemTexts(s.last), "她") {
		t.Fatalf("候選 %q", itemTexts(s.last))
	}
	s.key(string(rune('1' + slices.Index(itemTexts(s.last), "她"))))
	s.wantText("你她世界")
	// 從句子中間插入，選字後仍停在剛打的字後面。
	s.press("Home")
	s.typeKeys("od")
	s.wantText("他你她世界")
	s.typeKeys("1ab")
	s.wantText("他明你她世界")
	s.press("End")
	s.typeKeys("a ")
	s.wantText("他明你她世界日")
}

func TestQuickSingleRootAndUnknownCode(t *testing.T) {
	s := quickSession(t)
	s.typeKeys("a ")
	s.wantText("日")
	if got := itemTexts(s.last); !slices.Equal(got, []string{"日", "曰"}) {
		t.Errorf("a 的候選 %q", got)
	}
	s.key(proto.KeyEnter)
	s.typeKeys("aba")
	if snap := s.key(proto.KeyEnter); snap.Commit != "明日" {
		t.Errorf("最後一碼按 Enter 送出 %q", snap.Commit)
	}
	// 沒有字的碼：響鈴，留著第一碼。
	s.typeKeys("of")
	if snap := s.typeKeys("vv"); !snap.Bell || snap.Text() != "你女" {
		t.Errorf("vv 響鈴 %v、組字 %q", snap.Bell, snap.Text())
	}
	s.key("d")
	s.wantText("你好")
	s.typeKeys("v")
	s.key(proto.KeyBackspace)
	s.wantText("你好")
	s.key(proto.KeyBackspace)
	s.wantText("你")
	s.key(",")
	s.wantText("你，")
}

func TestQuickLearnsNothing(t *testing.T) {
	s := quickSession(t)
	for range 5 {
		s.typeKeys("vd2")
		s.key(proto.KeyEnter)
	}
	s.typeKeys("vd")
	s.wantText("她")
}

// 操作習慣與注音專屬選項都不能改變速成的收字、選字和改字。
func TestQuickInEveryStyle(t *testing.T) {
	for _, preset := range quickPresets {
		for _, flags := range []int{
			0, ipcHsuLayout, ipcXiaoheLayout | ipcToneOptional, ipcMixedInput | ipcToneOptional | ipcNineSegment | ipcCoexist,
			ipcAutocomplete | ipcSharedMode,
		} {
			t.Run(fmt.Sprint(preset, flags), func(t *testing.T) {
				s := quickSessionWith(t, preset, flags, quickWords())
				s.typeKeys("ofvdptwl")
				s.wantText("你好世界")
				if snap := s.key(proto.KeyEnter); snap.Commit != "你好世界" {
					t.Fatalf("Enter 送出 %q", snap.Commit)
				}
				for _, pick := range []string{"1", "KP1"} {
					s.typeKeys("ofvd")
					s.key(pick)
					s.wantText("你她")
					s.typeKeys("ptwl")
					s.wantText("你她世界")
					s.send(proto.Request{Type: proto.Cancel})
				}
				// 回到「好」改成「她」。游標前或後取字依操作習慣而定。
				s.typeKeys("ofvdptwl")
				s.press("Home", "Right")
				if p, _ := inputstyle.Get(preset); p.Behavior.CandidateCursor == "before" {
					s.press("Right")
				}
				s.send(proto.Request{Type: proto.Candidates, Length: 1})
				i := slices.Index(itemTexts(s.last), "她")
				if i < 0 {
					t.Fatalf("候選 %q", itemTexts(s.last))
				}
				s.send(proto.Request{Type: proto.Select, Index: i})
				s.wantText("你她世界")
			})
		}
	}
}

// 自訂詞以注音儲存。速成的 Shift＋方向鍵只移動游標，不標示、不提示補聲調。
func TestQuickDoesNotMarkWords(t *testing.T) {
	s := quickSession(t)
	s.typeKeys("ofvd")
	if snap := s.press("ShiftLeft", "ShiftLeft"); hasMarked(snap) || len(snap.Notices) > 0 {
		t.Errorf("不該標示：%+v", snap)
	}
	s.typeKeys("ab")
	s.wantText("明你好")
}

// 固定種子亂按，確認沒有不合理的狀態。資料錯誤或當掉時連線會中斷。
func TestQuickSurvivesRandomKeys(t *testing.T) {
	keys := strings.Fields("1 2 9 KP1 KP+ Left Right Home End Down Up PageDown PageUp Backspace Delete Escape Enter Tab BackTab ShiftLeft ShiftRight ShiftDelete ShiftBackspace ShiftSpace , A ` = ?")
	keys = append(keys, " ")
	for i, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := quickSessionWith(t, preset, ipcAutocomplete, quickWords())
			r := rand.New(rand.NewPCG(1, uint64(i)))
			for range 3000 {
				switch x := r.IntN(100); {
				case x < 55:
					s.key(string("ofvdptwlab"[r.IntN(10)]))
				case x < 96:
					s.key(keys[r.IntN(len(keys))])
				case x < 97:
					s.send(proto.Request{Type: proto.Candidates})
				case x < 98:
					s.send(proto.Request{Type: proto.Select, Index: r.IntN(3)})
				case x < 99:
					s.send(proto.Request{Type: proto.Commit})
				default:
					s.send(proto.Request{Type: proto.Toggle})
				}
			}
			s.send(proto.Request{Type: proto.Cancel})
			if s.composing() {
				t.Error("取消後仍在組字")
			}
			s.send(proto.Request{Type: proto.Mode})
			s.typeKeys("ofvd")
			s.wantText("你好")
		})
	}
}

// 不只一頁時空白翻頁，只有一頁時照操作習慣處理。
func TestQuickSpaceTurnsPages(t *testing.T) {
	for _, preset := range quickPresets {
		t.Run(preset, func(t *testing.T) {
			s := quickSessionWith(t, preset, 0, quickWords())
			first := s.typeKeys("zz").Candidates
			if first == nil || first.Pages != 2 {
				t.Fatalf("候選 %+v", first)
			}
			second := s.key(" ").Candidates
			if second == nil || second.Page != 1 || s.last.Text() != "甲" {
				t.Fatalf("翻頁後 %+v、組字 %q", second, s.last.Text())
			}
			want := second.Items[0].Text
			s.key("1")
			s.wantText(want)
			s.typeKeys("zz  ")
			if c := s.last.Candidates; c == nil || c.Page != 0 {
				t.Errorf("最後一頁再按空白應回到第一頁：%+v", c)
			}
		})
	}
}

// 同一個引擎的輸入框各有種類，交錯打字互不影響。
func TestQuickAndZhuyinBoxesTogether(t *testing.T) {
	data := quickPack(t, quickWords())
	user := filepath.Join(t.TempDir(), "user.json")
	e := connectEngine(t, startUserIPC(t, data, ipcSharedMode|ipcMixedInput, user))
	plain := e.call(e.conn, ipc.OpOpen)
	if _, ok := plain.Info["input_kind"]; ok || !plain.OK {
		t.Fatalf("沒有指定種類時的回覆不該改變：%+v", plain)
	}
	e.ids[plain.Session] = true
	open := e.openKind("quick")
	for key, want := range map[string]string{"keyboard_layout": "pinyin", "vocab_keys": "false", "personal_learning": "false", "mixed_input": "false"} {
		if open.Info[key] != want {
			t.Errorf("速成的 %s=%q，應為 %q", key, open.Info[key], want)
		}
	}
	for _, c := range "abcxyz," {
		if !strings.ContainsRune(open.Info["idle_keys"], c) {
			t.Errorf("外殼沒有攔下速成的 %q", c)
		}
	}
	again := e.openKind("zhuyin")
	delete(again.Info, "input_kind")
	if !maps.Equal(again.Info, plain.Info) {
		t.Errorf("開過速成後注音的設定變了：%v\n%v", again.Info, plain.Info)
	}
	z, q := &sessionBox{engine: e, id: plain.Session}, &sessionBox{engine: e, id: open.Session}
	zhuyin, quick := "su3cl3", "ofvdpt"
	for i := range zhuyin {
		z.key(zhuyin[i : i+1])
		q.key(quick[i : i+1])
	}
	z.wantText("你好")
	q.wantText("你好世")
	if snap := q.key(proto.KeyEnter); snap.Commit != "你好世" {
		t.Errorf("速成送出 %q", snap.Commit)
	}
	z.wantText("你好")
	// 中英模式是整個輸入法共用的，切換後兩種輸入框都跟著改。
	z.send(proto.Request{Type: proto.Cancel})
	z.send(proto.Request{Type: proto.Toggle})
	q.key("o")
	if q.last.Mode != proto.ModeEnglish {
		t.Errorf("共用模式沒有套到速成：%+v", q.last)
	}
}

// 速成送字不能讓引擎重寫個人檔。注音照常學習、存檔。
func TestQuickLeavesUserFileAlone(t *testing.T) {
	for _, kind := range []string{"quick", "zhuyin"} {
		data := quickPack(t, quickWords())
		user := filepath.Join(t.TempDir(), "user.json")
		p := startUserIPC(t, data, 0, user)
		conn := p.dial(p.current)
		id := exchange(t, conn, ipc.Envelope{Op: ipc.OpOpen, Kind: kind}).Session
		keys := map[string]string{"quick": "ofvd\n", "zhuyin": "su3cl3\n"}[kind]
		if snap := p.typeAt(conn, id, keys); snap.Commit != "你好" {
			t.Fatalf("%s 送出 %q", kind, snap.Commit)
		}
		if r := p.call(conn, ipc.OpDrain); !r.OK {
			t.Fatal(r)
		}
		p.wait()
		_, err := os.Stat(user)
		if wrote := err == nil; wrote != (kind == "zhuyin") {
			t.Errorf("%s 結束後有沒有個人檔：%v", kind, wrote)
		}
	}
}

// 速成資料缺少或損壞時只有速成不能用，注音和同一條連線都不受影響。
func TestQuickUnavailableKeepsZhuyin(t *testing.T) {
	for _, name := range []string{"沒有子包", "空目錄", "缺清單", "缺檔", "損壞", "放成注音詞庫"} {
		t.Run(name, func(t *testing.T) {
			data := quickPack(t, quickWords())
			dir := filepath.Join(data, zigen.Dir)
			path := filepath.Join(dir, "quick.bin")
			switch name {
			case "沒有子包", "空目錄":
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				if name == "空目錄" {
					if err := os.Mkdir(dir, 0o755); err != nil {
						t.Fatal(err)
					}
				}
			case "缺清單":
				editRoots(t, data, func(files map[string]any) { delete(files, "quick.bin") })
			case "缺檔":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "損壞":
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				raw[len(raw)/2] ^= 1
				dataWrite(t, dir, "quick.bin", raw)
			default:
				raw, err := os.ReadFile(filepath.Join(data, "lexicon.bin"))
				if err != nil {
					t.Fatal(err)
				}
				dataWrite(t, dir, "quick.bin", raw)
				editRoots(t, data, func(files map[string]any) { files["quick.bin"] = map[string]string{"sha256": englishpack.Sum(raw)} })
			}
			e := connectEngine(t, startIPC(t, data, 0))
			for _, kind := range []string{"quick", "quick", "dayi"} {
				if r := exchange(t, e.conn, ipc.Envelope{Op: ipc.OpOpen, Kind: kind}); r.OK || r.Error == "" || r.Session != 0 {
					t.Errorf("開啟 %s 應失敗：%+v", kind, r)
				}
			}
			s := &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
			s.typeKeys("su3cl3")
			s.wantText("你好")
		})
	}
}
