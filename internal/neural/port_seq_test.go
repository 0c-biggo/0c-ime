//go:build nativecheck

package neural

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

func portJSON(t *testing.T, x any) string {
	t.Helper()
	b, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func compareSequence(t *testing.T, raw []byte, m Manifest, body string, w *Worker) {
	t.Helper()
	v, err := parseVocab(raw)
	if err != nil {
		t.Fatal(err)
	}
	var r rerank.Request
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if r.DigitBefore {
		r.Context = DigitContext
	}
	var replies, want bytes.Buffer
	in, err := prepareSeq(v, newSeqPolicy(m), r)
	var fields map[string]json.RawMessage
	if e := json.Unmarshal([]byte(body), &fields); e != nil {
		t.Fatal(e)
	}
	if err != nil || bytes.Equal(fields["tone_known"], []byte("null")) {
		want.WriteString("fallback")
	} else {
		packed := in.pack()
		want.Write(packed)
		scores := make([]float32, in.R)
		b, err := w.proc.call(opScore, packed, w.timeout)
		if err != nil {
			t.Fatal(err)
		}
		if err := binary.Read(bytes.NewReader(b[4:]), binary.LittleEndian, scores); err != nil {
			t.Fatal(err)
		}
		binary.Write(&replies, binary.LittleEndian, scores)
		folded, err := in.fold(scores)
		if err != nil {
			want.WriteString("fallback")
		} else {
			binary.Write(&want, binary.LittleEndian, folded)
			want.WriteByte(byte(rerank.Choose(r.Candidates, folded, 2, 1)))
			directWorker(t, w.manifest.header, raw, want.Bytes()[len(packed):], "seq", portJSON(t, m), body)
		}
	}
	neuraltest.Check(t, raw, replies.Bytes(), want.Bytes(), "seq", portJSON(t, m), body)
}

func TestPortSequencePackage(t *testing.T) {
	worker, dir := os.Getenv("ZUIN_TEST_NEURAL_WORKER"), os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
	if worker == "" || dir == "" {
		t.Skip("未指定選字套件")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	threads := DefaultThreads()
	t.Setenv("ZC_TEST_THREADS", fmt.Sprint(threads))
	w, err := Open(Config{Worker: worker, Package: dir, DictionarySHA256: m.DictionarySHA256, Threads: threads, Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, r := range []rerank.Request{
		request(),
		{Context: "今天", Reading: zhuyin.ParseReading("ㄊㄚ ㄇㄚ"), Candidates: hyps("他嗎", "他媽", "他馬")},
		{Mode: rerank.ModeText, Context: "是這樣", Reading: zhuyin.ParseReading("ㄇㄚ"), Candidates: hyps("嗎", "媽", "馬")},
	} {
		r.AllowPartial = m.AllowPartial
		compareSequence(t, raw, m, portJSON(t, r), w)
	}
}
