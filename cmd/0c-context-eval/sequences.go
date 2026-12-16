package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/eval"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

type sequenceCase struct {
	ID         string `json:"id"`
	NoLearning bool   `json:"no_learning"`
	Steps      []struct {
		Reading string `json:"reading"`
		Select  *struct {
			At   int    `json:"at"`
			Text string `json:"text"`
		} `json:"select"`
		Request *proto.Request `json:"request"`
		Want    string         `json:"want"`
	} `json:"steps"`
}

func runSequences(server, data, path string) (err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cases []sequenceCase
	if err = json.Unmarshal(b, &cases); err != nil {
		return err
	}
	input, err := nativeinput.OpenEvaluator(server, data)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	provenance := eval.NativeProvenance(data, input.ServerPath())
	failures := 0
	for _, c := range cases {
		// 舊版 engine.New 使用固定預設權重，不採用資料包的前文權重。
		if err := input.Fresh(0.1); err != nil {
			return err
		}
		do := input.Do
		var steps []map[string]any
		pass := true
		for i, step := range c.Steps {
			ys := zhuyin.ParseReading(step.Reading)
			for _, y := range ys {
				if !y.Legal() {
					return fmt.Errorf("%s step %d 非法讀音 %s", c.ID, i, y)
				}
			}
			snap := input.Type(ys)
			if selection := step.Select; selection != nil {
				do(proto.Request{Type: proto.Cursor, To: selection.At})
				snap = do(proto.Request{Type: proto.Candidates, Length: len([]rune(selection.Text))})
				found := false
				for snap.Candidates != nil {
					cl := snap.Candidates
					for _, v := range cl.Items {
						if v.Text == selection.Text {
							snap = do(proto.Request{Type: proto.Select, Index: v.ID})
							found = true
							break
						}
					}
					if found || cl.Page+1 >= cl.Pages {
						break
					}
					snap = do(proto.Request{Type: proto.Page, Index: cl.Page + 1})
				}
				if err := input.Err(); err != nil {
					return err
				}
				if !found {
					return fmt.Errorf("%s step %d 找不到候選 %s", c.ID, i, selection.Text)
				}
				// 這是語意重播，不把 cursor API 或跳頁當作一個真實按鍵。
				snap = do(proto.Request{Type: proto.Cursor, To: 1 << 30})
			}
			if step.Request != nil {
				snap = do(*step.Request)
			}
			if err := input.Err(); err != nil {
				return err
			}
			got := snap.Text()
			if snap.Commit != "" {
				got = snap.Commit
			}
			ok := step.Want == "" || got == step.Want
			pass = pass && ok
			steps = append(steps, map[string]any{"step": i, "shown": got, "want": step.Want, "checked": step.Want != "", "pass": ok})
		}
		total, err := input.Total()
		if err != nil {
			return err
		}
		if c.NoLearning && total != 0 {
			pass = false
		}
		if !pass {
			failures++
		}
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"id": c.ID, "runtime": provenance, "personal_loaded": false, "semantic_selection": true, "steps": steps, "learned_weight": total, "pass": pass}); err != nil {
			return err
		}
	}
	if failures > 0 {
		return fmt.Errorf("%d 個更正操作案例未通過", failures)
	}
	return nil
}
