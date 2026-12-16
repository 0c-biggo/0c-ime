//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 只供 testdata/ipc.c 使用。空字串保留被移除字元的索引。
const rankChars = "會回議憶意我井景1，想好你泥逆妮號豪先現西安在們門要恩嗯怨什甚麼蛇為時候是拾米買咪奶粉馬碼嗎嘛八巴搭耷媽抹發罰他塌臉斂上尚𠄞" +
	"這個法髮型禿突然位5 必壁檢剪風（）計畫土著吃真窩兒知識之後資爸飯送給她因嬴應該\u6000\u6001\u6002比筆3"
const rankBases = "ㄏㄨㄟ ㄧ ㄨㄛ ㄐㄧㄥ ㄒㄧㄤ ㄏㄠ ㄋㄧ ㄒㄧㄢ ㄒㄧ ㄢ ㄗㄞ ㄇㄣ ㄧㄠ ㄣ ㄩㄢ ㄕㄜ ㄇㄜ ㄨㄟ ㄕ ㄏㄡ ㄇㄧ ㄇㄞ ㄋㄞ ㄈㄣ ㄇㄚ ㄅㄚ ㄉㄚ ㄈㄚ ㄊㄚ ㄌㄧㄢ ㄕㄤ ㄨ ㄇ ㄏ " +
	"ㄓㄜ ㄍㄜ ㄒㄧㄥ ㄊㄨ ㄖㄢ ㄅㄧ ㄐㄧㄢ ㄈㄥ ㄐㄧ ㄏㄨㄚ ㄓㄨ ㄔ ㄓㄣ ㄦ ㄗ ㄓ ㄘ ㄈㄢ ㄙㄨㄥ ㄕㄨㄥ ㄍㄟ ㄧㄣ ㄧㄥ ㄍㄞ"

type rankModel struct {
	Bonus        map[string]float64 `json:"bonus"`
	Failure      string             `json:"failure"`
	TonedOnly    bool               `json:"tonedOnly"`
	AllowPartial bool               `json:"allowPartial"`
	TextMode     bool               `json:"textMode"`
	TextWeight   int                `json:"textWeight"`
	AnyLength    bool               `json:"anyLength"`
	HintGap      int                `json:"hintGap"`
	NoContext    bool               `json:"noContext"`
	Neutral      string             `json:"neutral"`
	Omit         string             `json:"-"`
	BeforeCursor bool               `json:"-"`
	FuzzySelect  int                `json:"-"`
	FuzzyAuto    int                `json:"-"`
	AutoPolicy   *fuzzy.AutoPolicy  `json:"autoPolicy"`
	PreferSecond bool               `json:"preferSecond"`
	NoScorer     bool               `json:"noScorer"`
	PunctAfter   int                `json:"punctAfter"`
	PunctFail    bool               `json:"punctFail"`
}

func modelBox(t *testing.T, words sessionWords, flags int, m rankModel) *sessionBox {
	t.Helper()
	return styledModelBox(t, words, flags, m, basicStyle())
}

func styledModelBox(t *testing.T, words sessionWords, flags int, m rankModel, p inputstyle.Preset) *sessionBox {
	t.Helper()
	vocab := struct {
		rankModel
		Characters []string `json:"characters"`
		Bases      []string `json:"bases"`
	}{m, strings.Split(rankChars, ""), strings.Fields(rankBases)}
	omit := strings.Fields(m.Omit)
	for _, table := range [][]string{vocab.Characters, vocab.Bases} {
		for i, entry := range table {
			if slices.Contains(omit, entry) {
				table[i] = ""
			}
		}
	}
	b, err := json.Marshal(vocab)
	if err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(t.TempDir(), "user.json")
	if err := os.WriteFile(user+".rank", b, 0o600); err != nil {
		t.Fatal(err)
	}
	if m.BeforeCursor {
		p.Behavior.CandidateCursor = "before"
	}
	const packedTrace = 1 << 23
	bits := styleBits(p.Behavior, flags) | ipcBoundaryScorer | packedTrace | m.FuzzySelect<<12 | m.FuzzyAuto<<16
	e := connectEngine(t, startStyledIPC(t, sessionData(t, words), flags|ipcNoErrorHint, user, p, bits))
	return &sessionBox{engine: e, id: e.open(proto.ModeZhuyin)}
}

// 對應 core/native/sequence.c 的 score_tree。文字評分不帶音節節點，
// 其餘請求保留第一個分支的基底和聲調，0 表示該音節沒打聲調。
type rankPacket struct {
	context string
	bases   []string
	tones   []int
	texts   []string
	raw     string
}

func rankPackets(s *sessionBox) []rankPacket {
	s.engine.Helper()
	b := []byte(scoreTrace(s))
	chars, bases := []rune(rankChars), strings.Fields(rankBases)
	const sep, charOffset, targetOffset, baseOffset = 2, 8, 6, 2
	var packets []rankPacket
	for len(b) > 0 {
		field := func(i int) int { return int(binary.LittleEndian.Uint64(b[8*i:])) }
		l, p, rows, n := field(0), field(1), field(2), field(3)
		size := 8*(4+5*l+p+2*rows*n) + l*l
		r := rankPacket{raw: string(b[:size])}
		i := 1
		for ; field(4+i) != sep; i++ {
			id := field(4 + i)
			if id < charOffset {
				r.context += "�"
			} else {
				r.context += string(chars[id-charOffset])
			}
		}
		i++
		if field(4+l+i) != 0 {
			for j := 0; j < n; j++ {
				r.bases = append(r.bases, bases[field(4+l+i+j)-baseOffset])
				r.tones = append(r.tones, field(4+2*l+i+j))
			}
		}
		at := 4 + 5*l + p + rows*n
		for row := 0; row < rows; row++ {
			var text strings.Builder
			for j := 0; j < n; j++ {
				text.WriteRune(chars[field(at)+targetOffset-charOffset])
				at++
			}
			r.texts = append(r.texts, text.String())
		}
		packets = append(packets, r)
		b = b[size:]
	}
	return packets
}

func lastRank(s *sessionBox) rankPacket {
	s.engine.Helper()
	packets := rankPackets(s)
	if len(packets) == 0 {
		s.engine.Fatal("沒有收到評分封包")
	}
	return packets[len(packets)-1]
}
