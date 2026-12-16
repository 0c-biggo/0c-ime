//go:build nativecheck && !nativegolden && (linux || darwin || windows)

package nativecheck

import (
	"strings"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// candidatePage 是計算 proto.Rank.Page 用的每頁候選數（直排的預設）。
const candidatePage = 9

// 僅計算自備詞庫回歸用到的標音、排名與建立排名案例的增刪操作。
func (ref *packReference) Vocab(req proto.VocabRequest) proto.VocabResponse {
	ref.mu.Lock()
	defer ref.mu.Unlock()
	m := ref.model
	if m.Vocab == nil {
		m.Vocab = vocab.New()
	}
	src := req.Source
	if src == "" {
		src = vocab.SourceManual
	}
	var resp proto.VocabResponse
	var err error
	switch req.Op {
	case proto.VocabAnnotate:
		resp.Annotations = ref.annotate(req.Texts)
	case proto.VocabRank:
		resp.Ranks = ref.ranks(req.Texts, req.Limit)
	case proto.VocabAdd:
		resp.Batch, err = m.VocabAdd(req.Words, src)
	case proto.VocabRemove:
		resp.Batch, err = m.VocabRemove(req.Texts, src)
	default:
		err = &vocab.Error{Code: "unknown_op", Item: -1, Msg: "未支援的資料包對照指令：" + req.Op}
	}
	resp.OK = err == nil
	if err != nil {
		if ve, ok := err.(*vocab.Error); ok {
			resp.Error = ve
		} else {
			resp.Error = &vocab.Error{Code: "error", Item: -1, Msg: err.Error()}
		}
	}
	resp.Changed = resp.Batch != nil
	v := m.Vocab
	resp.Version, resp.Count, resp.Limit, resp.Stored, resp.Notes = v.Version(), v.Len(), vocab.MaxWords, v.Stored(), v.Problems()
	return resp
}

func (ref *packReference) ranks(texts []string, limit int) []proto.Rank {
	m := ref.model
	var words []vocab.Word
	if len(texts) == 0 {
		words = m.Vocab.Words()
	} else {
		for _, t := range texts {
			if w, ok := m.Vocab.Lookup(strings.TrimSpace(t)); ok {
				words = append(words, w)
			}
		}
	}
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	var out []proto.Rank
	for _, w := range words {
		for _, rk := range w.Readings {
			if len(out) >= limit {
				return out
			}
			out = append(out, ref.rankOne(w.Text, rk))
		}
	}
	return out
}

func (ref *packReference) rankOne(word, rk string) proto.Rank {
	m := ref.model
	dec := &decode.Decoder{Lex: m.Source(), Score: m}
	syls := zhuyin.ParseReading(rk)
	lat := input.Exact{}.Expand(syls)
	r := proto.Rank{Text: word, Reading: rk, Learned: m.Store.Readings[word+"\t"+rk]}
	for _, g := range dec.Decode(lat, nil, false) {
		r.Output += g.Word
	}
	r.First = r.Output == word
	pinned := func(x string) bool { return m.VocabReading(x, syls) }
	for i, c := range dec.Candidates(lat, 0, len(syls), lm.BOS, pinned) {
		if c.Entry.Surface == word {
			r.Index, r.Page = i+1, i/candidatePage+1
			break
		}
		if r.Ahead == "" {
			r.Ahead = c.Entry.Surface
		}
	}
	switch {
	case r.First:
		r.Ahead = ""
	case r.Ahead == "" && r.Index > 0:
		// 同長度的候選裡它排第一，但組字解成別的拆法（例如學過的「士｜傑」）：贏過它的是解碼結果。
		// 否則 0c-update 印出「第 1 頁第 1 個，前面是「」」，使用者看不出為什麼不是首選。
		r.Ahead = r.Output
	}
	return r
}
