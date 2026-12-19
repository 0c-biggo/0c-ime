package neuraltest

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
)

func Digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// PackageCases 逐筆建立選字或補標點套件，回呼前已套用該組故障條件。
func PackageCases(t *testing.T, punct bool, check func(t *testing.T, dir, dict, want string)) {
	t.Helper()
	kind := 0
	if punct {
		kind = 1
	}
	labels := []string{"", "，", "。", "？", "！", "、", "；"}
	dir := t.TempDir()
	write := func(t *testing.T, name string, b []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	dict := []byte(`{"format":2}`)
	dictionary := write(t, "dictionary.json", dict)
	source := Digest([]byte("model"))
	digest := Digest(dict)
	cases := []string{
		"ok", "badSource", "vocab", "shape", "badKind", "offset", "version", "v3", "truncated", "appended",
		"data", "missing", "contract", "threshold", "empty", "hash55", "hash56", "hash63", "hash64",
		"hash16383", "hash16384", "hash16385",
	}
	if kind == 0 {
		cases = append(cases, "v1", "policy", "policyV1", "dictionary", "wrongManifest", "tone", "partial", "missingBases", "multiChar")
	}
	for _, test := range cases {
		t.Run(fmt.Sprintf("%d/%s", kind, test), func(t *testing.T) {
			v := map[string]any{"dictionary_sha256": digest, "characters": []string{"一", "好", "𠀀"}, "bases": []string{"ㄧ", "ㄏㄠ"}}
			if test == "shape" {
				v["characters"] = []string{}
			}
			if test == "multiChar" {
				v["characters"] = []string{"好嗎"}
			}
			if test == "missingBases" {
				delete(v, "bases")
			}
			if test == "tone" {
				v["bases"] = []string{"ㄏㄠˇ"}
			}
			if test == "dictionary" {
				v["dictionary_sha256"] = source
			}
			raw := packageJSON(t, v)
			files := map[string]string{"model.onnx": source, "vocab.json": Digest(raw)}
			if test == "vocab" {
				files["vocab.json"] = source
			}
			if test == "badSource" {
				files["model.onnx"] = Digest(raw)
			}
			write(t, "vocab.json", raw)

			m := map[string]any{"files": files}
			want := "fallback\n"
			valid := test == "ok" || test == "v3" || test == "v1" || strings.HasPrefix(test, "hash")
			if kind == 0 {
				m["schema"] = "zuin-sequence-runtime-v2"
				m["tone_policy"] = map[string]any{"schema": "zuin-tone-mask-v1", "unknown_tone_id": 0}
				m["dictionary_sha256"] = digest
				m["context_policy"] = "confirmed_left_64"
				m["weight"], m["margin"], m["allow_partial"] = 2, 0.25, true
				m["neutral_expand_penalty"], m["neutral_tolerant_last"] = 4, []string{"ㄇㄚ"}
				if test == "wrongManifest" {
					m["dictionary_sha256"] = source
				}
				if test == "partial" {
					m["allow_partial"] = 1
				}
				if test == "v1" || test == "policyV1" {
					m["schema"] = "zuin-sequence-runtime-v1"
				}
				if test == "policy" || test == "v1" {
					delete(m, "tone_policy")
				}
				if test == "contract" {
					m["context_policy"] = "unknown"
				}
				if test == "threshold" {
					m["margin"] = -1
				}
				if valid {
					want = "select 2 0.25 1 1\n"
				}
			} else {
				m["schema"], m["labels"], m["input"] = "zuin-punct-runtime-v1", labels, "bidirectional"
				m["threshold"], m["window"], m["stride"] = .63, 128, 64
				if test == "contract" {
					m["labels"] = labels[1:]
				}
				if test == "threshold" {
					m["threshold"] = 1
				}
				if valid {
					want = "punct 128 64 0.63\n"
				}
			}
			write(t, "manifest.json", packageJSON(t, m))
			size := 17
			if test == "empty" {
				size = 0
			}
			if strings.HasPrefix(test, "hash") {
				if _, err := fmt.Sscanf(test, "hash%d", &size); err != nil {
					t.Fatal(err)
				}
			}
			model := qsel.Stub(kind, source, bytes.Repeat([]byte{0xa5}, size))
			switch test {
			case "badKind":
				model[20] ^= 1
			case "offset":
				binary.LittleEndian.PutUint64(model[24:], ^uint64(0))
			case "version":
				model[8] += 2 // v4：未知版本，應退回
			case "v3":
				model[8] = 3 // v3（精簡檔）：合法
			case "truncated":
				model = model[:103]
			case "appended":
				model = append(model, 1)
			case "data":
				model[len(model)-1] ^= 1
			}
			path := write(t, bundle.ModelFile, model)
			if test == "missing" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			check(t, dir, dictionary, want)
		})
	}
}

func packageJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
