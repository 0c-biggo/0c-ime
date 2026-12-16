package session

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/rerank"
)

// recordingScorer 記下每個請求的 JSON（送給評分器的位元組），分數偏好 prefer 開頭的候選。
func recordingScorer(log *[]string, prefer string) rankFunc {
	return func(r rerank.Request) ([]float64, error) {
		b, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		*log = append(*log, string(b))
		scores := make([]float64, len(r.Candidates))
		for i, c := range r.Candidates {
			if prefer != "" && strings.HasPrefix(c.Text, prefer) {
				scores[i] = 1
			}
		}
		return scores, nil
	}
}

// 沒宣告時九宮格段落的請求跟以前逐位元組相同（讀音評分，讀音是統計首選的拼法），評分器換不了拼法。
// 期望值是 9e44d091（加這個功能之前）同一個測試送出的位元組。
func TestNineSpellingTextOffIsUnchanged(t *testing.T) {
	var log []string
	s := nineSession()
	s.Opt.PrefixAware = false
	s.Rerank = rerank.Options{UnknownTones: true, Weight: 100, Scorer: recordingScorer(&log, "米")}
	press(s, 7, 2, 0, 8, 8, 0)
	if got := s.Handle(proto.Request{Type: proto.Commit}).Commit; got != "你好" {
		t.Fatalf("commit %q", got)
	}
	want := []string{nineOffRequest}
	if !slices.Equal(log, want) {
		t.Fatalf("requests\n got %q\nwant %q", log, want)
	}
}

const nineOffRequest = `{"revision":6,"reading":["ㄋㄧ","ㄏㄠ"],"candidates":[{"text":"你好","log_score":-7.418580902748127,"segments":[{"Word":"你好","Start":0,"End":2,"Partial":false,"Correction":false,"Matched":""}]},{"text":"泥好","log_score":-13.004580341747944,"segments":[{"Word":"泥","Start":0,"End":1,"Partial":false,"Correction":false,"Matched":""},{"Word":"好","Start":1,"End":2,"Partial":false,"Correction":false,"Matched":""}]},{"text":"米好","log_score":-13.227723893062155,"segments":[{"Word":"米","Start":0,"End":1,"Partial":false,"Correction":false,"Matched":""},{"Word":"好","Start":1,"End":2,"Partial":false,"Correction":false,"Matched":""}]},{"text":"買好","log_score":-13.515405965513935,"segments":[{"Word":"買","Start":0,"End":1,"Partial":false,"Correction":false,"Matched":""},{"Word":"好","Start":1,"End":2,"Partial":false,"Correction":false,"Matched":""}]},{"text":"咪好","log_score":-13.920871073622099,"segments":[{"Word":"咪","Start":0,"End":1,"Partial":false,"Correction":false,"Matched":""},{"Word":"好","Start":1,"End":2,"Partial":false,"Correction":false,"Matched":""}]},{"text":"妮好","log_score":-14.614018254182046,"segments":[{"Word":"妮","Start":0,"End":1,"Partial":false,"Correction":false,"Matched":""},{"Word":"好","Start":1,"End":2,"Partial":false,"Correction":false,"Matched":""}]},{"text":"奶好","log_score":-14.614018254182046,"segments":[{"Word":"奶","Start":0,"End":1,"Partial":false,"Correction":false,"Matched":""},{"Word":"好","Start":1,"End":2,"Partial":false,"Correction":false,"Matched":""}]}],"tone_known":[false,false]}`
