package neural

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/0c-biggo/0c-ime/core/rerank"
)

// 選字模型的輸入（以前在 sequence_runtime.py 的 prepare 與 Runtime.score）：前綴樹一次評分全部候選——
// [BOS] 前文 [SEP] 讀音 [OUT] 只出現一次，候選共同開頭共用節點；每個節點只注意前綴與自己的祖先，位置編號同
// 單獨評分，因此分數等同逐候選評分。手機版在 APP mobile/neural/prepare.go；兩邊都以 models
// data/fixtures/sequence-prepare-v2 的黃金案例核對（prepare_test.go）。桌面的 text 模式只收單音節且必須有前文
// （手機另外收九宮格的多音節）。

// 與模型共用的 token id
const (
	tokenPad  = 0 // 也是每個讀音位置的 id
	tokenBOS  = 1
	tokenSEP  = 2
	tokenOUT  = 3
	tokenUNK  = 4
	tokenTask = 7 // 補標點的任務 token

	baseOffset   = 2 // bases[i] → i + 2
	charOffset   = 8 // characters[i] → i + 8
	targetOffset = 6 // 輸出層的 id ＝ 字的 id − 6

	maxSyllables = 32
)

var toneMarks = map[rune]int64{'ˊ': 2, 'ˇ': 3, 'ˋ': 4, '˙': 5}

// reject 是請求照統計引擎的原因（字串同以前的 worker）。
type reject string

func (r reject) Error() string { return string(r) }

const (
	rejectReading     reject = "invalid_reading"
	rejectBase        reject = "unknown_base"
	rejectToneKnown   reject = "invalid_tone_known"
	rejectUnknownTone reject = "unsupported_unknown_tone"
	rejectShape       reject = "unsupported_shape"
	rejectDuplicate   reject = "duplicate_candidates"
	rejectContext     reject = "invalid_context"
	rejectAlignment   reject = "candidate_alignment_or_score"
	rejectSegment     reject = "unsupported_segment"
	rejectIncomplete  reject = "incomplete_segments"
	rejectCharacter   reject = "unknown_character"
	rejectPolicy      reject = "candidate_policy_mismatch"
	rejectMode        reject = "unsupported_mode"
	rejectNonfinite   reject = "nonfinite_neural_score"
)

// vocab 是套件 vocab.json 的查表：音節基底與字。
type vocab struct {
	bases map[string]int64
	chars map[rune]int64
}

func parseVocab(b []byte) (vocab, error) {
	var v struct {
		Bases      []string `json:"bases"`
		Characters []string `json:"characters"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return vocab{}, err
	}
	if len(v.Characters) == 0 {
		return vocab{}, errors.New("vocab.json has no characters")
	}
	out := vocab{bases: make(map[string]int64, len(v.Bases)), chars: make(map[rune]int64, len(v.Characters))}
	for i, b := range v.Bases {
		out.bases[b] = int64(i + baseOffset)
	}
	for i, c := range v.Characters {
		// 以前的 worker 逐字（code point）查表，多個 code point 的項目永遠查不到；這裡同樣只收單一字元
		if r := []rune(c); len(r) == 1 {
			if _, dup := out.chars[r[0]]; !dup {
				out.chars[r[0]] = int64(i + charOffset)
			}
		}
	}
	return out, nil
}

// char 是前文的字：字表外為 UNK（同訓練）。
func (v vocab) char(r rune) int64 {
	if id, ok := v.chars[r]; ok {
		return id
	}
	return tokenUNK
}

// seqPolicy 是套件宣告、影響輸入的設定。
type seqPolicy struct {
	allowPartial, unknownTones, textMode, neutralExpand bool
	neutralTolerant, neutralBases                       map[string]bool
}

func newSeqPolicy(m Manifest) seqPolicy {
	p := seqPolicy{allowPartial: m.AllowPartial, unknownTones: m.Schema == rerank.SequenceSchemaV2,
		textMode: m.TextWeight > 0, neutralExpand: m.NeutralExpand > 0,
		neutralTolerant: map[string]bool{}, neutralBases: map[string]bool{}}
	for _, y := range m.NeutralTolerant {
		p.neutralTolerant[y] = true
		p.neutralBases[stripTone(y)] = true
	}
	return p
}

func stripTone(y string) string {
	if r := []rune(y); len(r) > 0 {
		if _, ok := toneMarks[r[len(r)-1]]; ok {
			return string(r[:len(r)-1])
		}
	}
	return y
}

// seqInputs 是一次請求的模型輸入。L 是序列長度、P 是要讀輸出分布的位置數、R 列（分支 × 候選）各 N 個字。
type seqInputs struct {
	L, P, R, N                          int
	branches, candidates                int
	ids, bases, tones, types, positions []int64 // [L]
	mask                                []bool  // [L,L]
	projPos                             []int64 // [P]
	targetNode, targetIDs               []int64 // [R,N]
}

// fold 把模型每列的分數併成每個候選一個：各分支取較大者（同以前的 worker）。
func (in *seqInputs) fold(raw []float32) ([]float64, error) {
	if len(raw) != in.R {
		return nil, errors.New("neural score count mismatch")
	}
	out := make([]float64, in.candidates)
	for i := range out {
		out[i] = math.Inf(-1)
	}
	for row, x := range raw {
		v := float64(x)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, rejectNonfinite
		}
		out[row%in.candidates] = max(out[row%in.candidates], v)
	}
	return out, nil
}

// pack 是 qsel_score_packed 的格式（小端）：int64 L、P、R、N；int64 ids、bases、tones、types、positions 各 L 個；
// int64 proj_pos[P]、target_node[R*N]、target_ids[R*N]；byte mask[L*L]（0 或 1）。
func (in *seqInputs) pack() []byte {
	words := 4 + 5*in.L + in.P + 2*in.R*in.N
	out := make([]byte, 8*words+in.L*in.L)
	at := 0
	put := func(xs ...int64) {
		for _, x := range xs {
			binary.LittleEndian.PutUint64(out[at:], uint64(x))
			at += 8
		}
	}
	put(int64(in.L), int64(in.P), int64(in.R), int64(in.N))
	for _, xs := range [][]int64{in.ids, in.bases, in.tones, in.types, in.positions, in.projPos, in.targetNode, in.targetIDs} {
		put(xs...)
	}
	for _, m := range in.mask {
		if m {
			out[at] = 1
		}
		at++
	}
	return out
}

type sound struct{ base, tone int64 }

func (v vocab) syllable(y string) (sound, error) {
	if y == "" {
		return sound{}, rejectReading
	}
	r := []rune(y)
	tone, marked := toneMarks[r[len(r)-1]]
	base := y
	if marked {
		base = string(r[:len(r)-1])
	} else {
		tone = 1
	}
	id, ok := v.bases[base]
	if !ok {
		return sound{}, rejectBase
	}
	return sound{id, tone}, nil
}

// prepareSeq 核對請求（同以前 worker 的 Runtime.score）並建出模型輸入。
func prepareSeq(v vocab, p seqPolicy, r rerank.Request) (*seqInputs, error) {
	if r.AllowPartial != p.allowPartial {
		return nil, rejectPolicy
	}
	if r.Mode != "" && (r.Mode != rerank.ModeText || !p.textMode) {
		return nil, rejectMode
	}
	textOnly := r.Mode == rerank.ModeText
	neutral := false
	if n := len(r.Reading); !textOnly && n > 0 {
		last := string(r.Reading[n-1])
		if p.neutralExpand {
			lr := []rune(last)
			neutral = len(lr) > 0 && lr[len(lr)-1] != '˙' && p.neutralBases[stripTone(last)]
		} else {
			neutral = p.neutralTolerant[last]
		}
	}
	n := len(r.Reading)
	known := r.ToneKnown
	if known == nil {
		known = slices.Repeat([]bool{true}, n)
	} else if len(known) != n {
		return nil, rejectToneKnown
	} else if !p.unknownTones && slices.Contains(known, false) {
		return nil, rejectUnknownTone
	}
	if textOnly && n != 1 || !textOnly && (n < 2 || n > maxSyllables) || len(r.Candidates) < 2 || len(r.Candidates) > rerank.MaxCandidates {
		return nil, rejectShape
	}
	seen := map[string]bool{}
	for _, c := range r.Candidates {
		if seen[c.Text] {
			return nil, rejectDuplicate
		}
		seen[c.Text] = true
	}
	if textOnly && r.Context == "" {
		return nil, rejectContext
	}
	encoded := make([][]int64, len(r.Candidates))
	for k, c := range r.Candidates {
		text := []rune(c.Text)
		if len(text) != n || math.IsNaN(c.LogScore) || math.IsInf(c.LogScore, 0) {
			return nil, rejectAlignment
		}
		end := 0
		for _, g := range c.Segments {
			if g.Start != end || !(end < g.End && g.End <= n) || g.Partial && !p.allowPartial || g.Correction || g.Word != string(text[end:g.End]) {
				return nil, rejectSegment
			}
			end = g.End
		}
		if end != n {
			return nil, rejectIncomplete
		}
		ids := make([]int64, n)
		for i, ch := range text {
			id, ok := v.chars[ch]
			if !ok {
				return nil, rejectCharacter
			}
			ids[i] = id
		}
		encoded[k] = ids
	}
	var sounds []sound
	if !textOnly {
		for i, y := range r.Reading {
			s, err := v.syllable(string(y))
			if err != nil {
				return nil, err
			}
			if !known[i] {
				s.tone = 0
			}
			sounds = append(sounds, s)
		}
	}
	// 讀音最後一個音節之前共用；最後一個音節（與 OUT）依變體分支，各自接一棵候選樹。
	var branches [][]sound
	if textOnly {
		branches = [][]sound{{{0, 0}}}
	} else {
		last := sounds[n-1]
		branches = [][]sound{{last, {0, 0}}}
		if neutral && known[n-1] && last.tone != 5 {
			branches = append(branches, []sound{{last.base, 5}, {0, 0}})
		}
	}
	in := &seqInputs{branches: len(branches), candidates: len(r.Candidates), N: n}
	ctx := []rune(r.Context)
	if len(ctx) > rerank.MaxContextRunes {
		ctx = ctx[len(ctx)-rerank.MaxContextRunes:]
	}
	in.ids = append(in.ids, tokenBOS)
	for _, ch := range ctx {
		in.ids = append(in.ids, v.char(ch))
	}
	in.ids = append(in.ids, tokenSEP)
	head := len(in.ids)
	in.bases = make([]int64, head)
	in.tones = make([]int64, head)
	in.types = make([]int64, head)
	var shared []sound
	if !textOnly {
		shared = sounds[:n-1]
	}
	for _, s := range shared {
		in.ids = append(in.ids, tokenPad)
		in.bases = append(in.bases, s.base)
		in.tones = append(in.tones, s.tone)
		in.types = append(in.types, 1)
	}
	S := len(in.ids)
	for i := range S {
		in.positions = append(in.positions, int64(i))
	}
	parent := map[int]int{}
	push := func(id, base, tone, kind, pos int64) int {
		in.ids = append(in.ids, id)
		in.bases = append(in.bases, base)
		in.tones = append(in.tones, tone)
		in.types = append(in.types, kind)
		in.positions = append(in.positions, pos)
		return len(in.ids) - 1
	}
	key := func(ids []int64) string {
		var b strings.Builder
		for _, x := range ids {
			b.WriteString(strconv.FormatInt(x, 10))
			b.WriteByte(',')
		}
		return b.String()
	}
	nodes := make([]map[string]int, len(branches))
	for bi, branch := range branches {
		prev := -1
		for k, s := range branch {
			id, kind := int64(tokenPad), int64(1)
			if k == len(branch)-1 {
				id, kind = tokenOUT, 0
			}
			at := push(id, s.base, s.tone, kind, int64(S+k))
			if prev >= 0 {
				parent[at] = prev
			}
			prev = at
		}
		P := S + len(branch) // OUT 之後第一個候選字的位置
		node := map[string]int{"": prev}
		for _, c := range encoded {
			for i := 1; i < n; i++ {
				k := key(c[:i])
				if _, ok := node[k]; ok {
					continue
				}
				at := push(c[i-1], 0, 0, 2, int64(P+i-1))
				parent[at] = node[key(c[:i-1])]
				node[k] = at
			}
		}
		nodes[bi] = node
	}
	L := len(in.ids)
	in.L = L
	in.mask = make([]bool, L*L)
	for q := range S {
		for k := 0; k <= q; k++ {
			in.mask[q*L+k] = true
		}
	}
	for q := S; q < L; q++ {
		for k := range S {
			in.mask[q*L+k] = true
		}
		for a, ok := q, true; ok; a, ok = parent[a] {
			in.mask[q*L+a] = true
		}
	}
	var proj []int
	for _, node := range nodes {
		for _, x := range node {
			if !slices.Contains(proj, x) {
				proj = append(proj, x)
			}
		}
	}
	slices.Sort(proj)
	index := make(map[int]int64, len(proj))
	for i, x := range proj {
		index[x] = int64(i)
		in.projPos = append(in.projPos, int64(x))
	}
	in.P = len(proj)
	for _, node := range nodes {
		for _, c := range encoded {
			for i := range n {
				in.targetNode = append(in.targetNode, index[node[key(c[:i])]])
				in.targetIDs = append(in.targetIDs, c[i]-targetOffset)
			}
		}
	}
	in.R = len(branches) * len(encoded)
	return in, nil
}
