package neural

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 黃金案例在 models repo（data/fixtures/sequence-prepare-v2，以前的 Python worker 產生），不複製進來；
// ZUIN_NEURAL_FIXTURES 指定別的位置。
func prepareFixtures(t *testing.T) []byte {
	p := os.Getenv("ZUIN_NEURAL_FIXTURES")
	if p == "" {
		p = filepath.Join("..", "..", "..", "models", "data", "fixtures", "sequence-prepare-v2", "fixtures.json")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Skipf("models fixtures not available: %v", err)
	}
	return raw
}

type fixtureTensor struct {
	Dtype     string          `json:"dtype"`
	Shape     []int           `json:"shape"`
	Data      json.RawMessage `json:"data"`
	Encoding  string          `json:"encoding"`
	TrueCount int             `json:"true_count"`
}

func TestPrepareMatchesWorkerFixtures(t *testing.T) {
	var f struct {
		Format   string `json:"format"`
		Settings struct {
			Schema        string             `json:"schema"`
			TonePolicy    *rerank.TonePolicy `json:"tone_policy"`
			AllowPartial  bool               `json:"allow_partial"`
			TextWeight    float64            `json:"text_weight"`
			Neutral       []string           `json:"neutral_tolerant_last"`
			NeutralExpand float64            `json:"neutral_expand_penalty"`
		} `json:"package_settings"`
		Cases []struct {
			Name     string                     `json:"name"`
			Package  string                     `json:"package"`
			Request  map[string]json.RawMessage `json:"request"`
			Expected struct {
				Error    string                   `json:"error"`
				Branches int                      `json:"branches"`
				Inputs   map[string]fixtureTensor `json:"inputs"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(prepareFixtures(t), &f); err != nil {
		t.Fatal(err)
	}
	if f.Format != "zuin-sequence-prepare-fixtures-v1" || len(f.Cases) == 0 {
		t.Fatalf("unexpected fixtures %q with %d cases", f.Format, len(f.Cases))
	}
	vb, err := os.ReadFile(filepath.Join("..", "..", "models", "upstream", "select", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := parseVocab(vb)
	if err != nil {
		t.Fatal(err)
	}
	s := f.Settings
	m := Manifest{Schema: s.Schema, TonePolicy: s.TonePolicy, AllowPartial: s.AllowPartial, TextWeight: s.TextWeight,
		NeutralTolerant: s.Neutral, NeutralExpand: s.NeutralExpand}
	policies := map[string]seqPolicy{"v2": newSeqPolicy(m)}
	m.Schema, m.TonePolicy = rerank.SequenceSchemaV1, nil
	policies["v1"] = newSeqPolicy(m)
	if !policies["v2"].unknownTones || policies["v1"].unknownTones {
		t.Fatal("tone policy not read as the worker did")
	}
	for _, c := range f.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var req rerank.Request
			body, _ := json.Marshal(c.Request)
			if err := json.Unmarshal(body, &req); err != nil {
				t.Fatal(err)
			}
			var in *seqInputs
			if tk, ok := c.Request["tone_known"]; ok && bytes.Equal(tk, []byte("null")) {
				err = rejectToneKnown // 引擎不送 null（omitempty）；以前的 worker 明確拒絕
			} else {
				in, err = prepareSeq(v, policies[c.Package], req)
			}
			if c.Expected.Error != "" {
				if err == nil || err.Error() != c.Expected.Error {
					t.Fatalf("got %v, want rejection %s", err, c.Expected.Error)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if in.branches != c.Expected.Branches {
				t.Fatalf("branches %d, want %d", in.branches, c.Expected.Branches)
			}
			got := map[string][]int64{"ids": in.ids, "bases": in.bases, "tones": in.tones, "types": in.types, "positions": in.positions,
				"proj_pos": in.projPos, "target_node": in.targetNode, "target_ids": in.targetIDs}
			shapes := map[string][]int{"ids": {1, in.L}, "bases": {1, in.L}, "tones": {1, in.L}, "types": {1, in.L}, "positions": {1, in.L},
				"proj_pos": {in.P}, "target_node": {in.R, in.N}, "target_ids": {in.R, in.N}, "mask": {1, 1, in.L, in.L}}
			if len(c.Expected.Inputs) != len(shapes) {
				t.Fatalf("fixture has %d inputs", len(c.Expected.Inputs))
			}
			for name, want := range c.Expected.Inputs {
				if !slices.Equal(want.Shape, shapes[name]) {
					t.Fatalf("%s shape %v, want %v", name, shapes[name], want.Shape)
				}
				if name == "mask" {
					var packed string
					if err := json.Unmarshal(want.Data, &packed); err != nil {
						t.Fatal(err)
					}
					if want.Encoding != "packbits-big-rowmajor-base64" || base64.StdEncoding.EncodeToString(packBits(in.mask)) != packed {
						t.Fatalf("mask differs (true count want %d)", want.TrueCount)
					}
					continue
				}
				var data []int64
				if err := json.Unmarshal(want.Data, &data); err != nil || want.Dtype != "int64" {
					t.Fatalf("%s: %v %s", name, err, want.Dtype)
				}
				if !slices.Equal(got[name], data) {
					t.Fatalf("%s = %v, want %v", name, got[name], data)
				}
			}
		})
	}
}

func packBits(mask []bool) []byte {
	out := make([]byte, (len(mask)+7)/8)
	for i, m := range mask {
		if m {
			out[i/8] |= 0x80 >> (i % 8)
		}
	}
	return out
}

func TestPrepareDesktopTextModeIsSingleSyllable(t *testing.T) {
	v := vocab{bases: map[string]int64{"ㄉㄜ": 2}, chars: map[rune]int64{'的': 8, '得': 9, '地': 10, '德': 11}}
	p := seqPolicy{textMode: true}
	r := rerank.Request{Mode: rerank.ModeText, Context: "我", Reading: []zhuyin.Syllable{"ㄉㄜ˙", "ㄉㄜ˙"}}
	r.Candidates = hyps("的的", "得得")
	if _, err := prepareSeq(v, p, r); err != rejectShape {
		t.Fatalf("desktop text mode took two syllables: %v", err)
	}
	r.Reading, r.Candidates = r.Reading[:1], hyps("的", "得")
	if _, err := prepareSeq(v, p, r); err != nil {
		t.Fatal(err)
	}
	r.Context = ""
	if _, err := prepareSeq(v, p, r); err != rejectContext {
		t.Fatalf("text mode without context: %v", err)
	}
}

// hyps 是每個字一段的候選。
func hyps(texts ...string) []decode.Hypothesis {
	var out []decode.Hypothesis
	for _, t := range texts {
		h := decode.Hypothesis{Text: t}
		for i, r := range []rune(t) {
			h.Segments = append(h.Segments, decode.Seg{Start: i, End: i + 1, Word: string(r)})
		}
		out = append(out, h)
	}
	return out
}
