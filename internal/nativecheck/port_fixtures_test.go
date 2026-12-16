//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

// 直接以 models 的 Python 測資為準，按 worker 協定排列各張量。
// 字表、投影位置與遮罩都不經 Go 的 prepareSeq。
func TestPortSequenceFixtures(t *testing.T) {
	var fixtures struct {
		Format   string
		Settings map[string]any `json:"package_settings"`
		Cases    []struct {
			Name, Package string
			Request       json.RawMessage
			Expected      struct {
				Error    string
				Branches int
				Inputs   map[string]neuraltest.FixtureTensor
			}
		}
	}
	if err := json.Unmarshal(neuraltest.PrepareFixtures(t), &fixtures); err != nil {
		t.Fatal(err)
	}
	if fixtures.Format != "zuin-sequence-prepare-fixtures-v1" || len(fixtures.Cases) == 0 {
		t.Fatal("模型測資格式或數量錯誤")
	}
	vocab := dataRead(t, "../../models/upstream/select", "vocab.json")
	for _, c := range fixtures.Cases {
		t.Run(c.Name, func(t *testing.T) {
			policy := maps.Clone(fixtures.Settings)
			switch c.Package {
			case "v1":
				policy["schema"] = "zuin-sequence-runtime-v1"
				delete(policy, "tone_policy")
			case "v2":
			default:
				t.Fatal("未知模型格式", c.Package)
			}
			settings, err := json.Marshal(policy)
			if err != nil {
				t.Fatal(err)
			}
			var req bytes.Buffer
			if err := json.Compact(&req, c.Request); err != nil {
				t.Fatal(err)
			}
			args := []string{"seq", string(settings), req.String()}
			if c.Expected.Error != "" {
				neuraltest.Check(t, vocab, nil, []byte("fallback"), args...)
				return
			}
			var q struct {
				Candidates []struct {
					LogScore float64 `json:"log_score"`
				}
			}
			if err := json.Unmarshal(c.Request, &q); err != nil {
				t.Fatal(err)
			}
			count := len(q.Candidates)
			if count < 2 || c.Expected.Branches < 1 {
				t.Fatal("缺少分支或候選")
			}
			rows := count * c.Expected.Branches
			var want, replies bytes.Buffer
			writeTensors(t, &want, c.Expected.Inputs, rows)
			// 分數逐列遞增，差距刻意大過統計分數範圍。每個候選取最後一個分支，
			// 最後一個候選應勝出，便能同時檢查分支合併與候選順序。
			lo, hi := q.Candidates[0].LogScore, q.Candidates[0].LogScore
			for _, h := range q.Candidates {
				lo = min(lo, h.LogScore)
				hi = max(hi, h.LogScore)
			}
			for i := range rows {
				score := float32(i+1-rows) * float32(hi-lo+1)
				binary.Write(&replies, binary.LittleEndian, score)
				if i >= rows-count {
					binary.Write(&want, binary.LittleEndian, float64(score))
				}
			}
			want.WriteByte(byte(count - 1))
			neuraltest.Check(t, vocab, replies.Bytes(), want.Bytes(), args...)
		})
	}
}

func writeTensors(t *testing.T, buf *bytes.Buffer, inputs map[string]neuraltest.FixtureTensor, rows int) {
	t.Helper()
	if len(inputs) != 9 {
		t.Fatalf("預期 9 個輸入張量，收到 %d", len(inputs))
	}
	shape := func(name string, rank int) int {
		s := inputs[name].Shape
		if len(s) != rank || s[rank-1] <= 0 {
			t.Fatalf("%s 維度 %v", name, s)
		}
		return s[rank-1]
	}
	length, proj, width := shape("ids", 2), shape("proj_pos", 1), shape("target_ids", 2)
	binary.Write(buf, binary.LittleEndian, []int64{int64(length), int64(proj), int64(rows), int64(width)})
	write := func(name string, dim ...int) {
		x := inputs[name]
		var v []int64
		n := 1
		for _, size := range dim {
			n *= size
		}
		if x.Dtype != "int64" || !slices.Equal(x.Shape, dim) || json.Unmarshal(x.Data, &v) != nil ||
			len(v) != n {
			t.Fatalf("%s 張量格式錯誤", name)
		}
		binary.Write(buf, binary.LittleEndian, v)
	}
	for _, name := range []string{"ids", "bases", "tones", "types", "positions"} {
		write(name, 1, length)
	}
	write("proj_pos", proj)
	write("target_node", rows, width)
	write("target_ids", rows, width)
	mask := inputs["mask"]
	var bits string
	if mask.Dtype != "bool" || mask.Encoding != "packbits-big-rowmajor-base64" || !slices.Equal(mask.Shape, []int{1, 1, length, length}) || json.Unmarshal(mask.Data, &bits) != nil {
		t.Fatal("遮罩格式錯誤")
	}
	raw, err := base64.StdEncoding.DecodeString(bits)
	if err != nil || len(raw) != (length*length+7)/8 {
		t.Fatal("遮罩長度錯誤", err)
	}
	for i := range length * length {
		buf.WriteByte((raw[i/8] >> (7 - i%8)) & 1)
	}
}
