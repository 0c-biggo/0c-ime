//go:build nativecheck

package neural

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/punct"
	"github.com/0c-biggo/0c-ime/internal/neuraltest"
)

func directWorker(t *testing.T, h qselHeader, raw, want []byte, args ...string) {
	t.Helper()
	hashes, err := hex.DecodeString(h.dataSHA + h.srcSHA)
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
	if h.kind == kindPunct {
		dir = os.Getenv("ZUIN_TEST_PUNCT_PACKAGE")
	}
	neuraltest.Check(t, raw, hashes, want, append([]string{"worker", os.Getenv("ZUIN_TEST_NEURAL_WORKER"), filepath.Join(dir, ModelFile)}, args...)...)
}

func punctPort(t *testing.T, raw []byte, m punctManifest, text string, w *PunctWorker) string {
	t.Helper()
	v, err := parseVocab(raw)
	if err != nil {
		t.Fatal(err)
	}
	chars := []rune(text)
	allowed := eligibleBoundaries(chars)
	var input, want bytes.Buffer
	expected := text
	if len(chars) > 1 && len(chars) <= punctMaxText && slices.Contains(allowed[:len(chars)-1], true) {
		for _, start := range punctWindows(len(chars), m.Window, m.Stride) {
			window := chars[start:min(start+m.Window, len(chars))]
			ids := []int64{tokenBOS, tokenTask}
			for _, ch := range window {
				ids = append(ids, v.char(ch))
			}
			var body bytes.Buffer
			binary.Write(&body, binary.LittleEndian, uint32(len(ids)))
			binary.Write(&body, binary.LittleEndian, ids)
			want.Write(body.Bytes())
			input.WriteByte(1)
			reply, err := w.proc.call(opPunct, body.Bytes(), w.cfg.Timeout)
			if err != nil {
				t.Fatal(err)
			}
			input.Write(reply[8:])
		}
		edits, err := w.Punctuate(text)
		if err != nil {
			t.Fatal(err)
		}
		expected, _ = punct.Apply(text, edits)
	}
	want.WriteString(expected)
	args := []string{"punct", fmt.Sprint(m.Window), fmt.Sprint(m.Stride), fmt.Sprint(m.Threshold), text}
	neuraltest.Check(t, raw, input.Bytes(), want.Bytes(), args...)
	directWorker(t, m.header, raw, []byte(expected), args...)
	return expected
}

func TestPortPunctuationPackage(t *testing.T) {
	worker, dir := os.Getenv("ZUIN_TEST_NEURAL_WORKER"), os.Getenv("ZUIN_TEST_PUNCT_PACKAGE")
	if worker == "" || dir == "" {
		t.Skip("未指定補標點套件")
	}
	threads := DefaultThreads()
	t.Setenv("ZC_TEST_THREADS", fmt.Sprint(threads))
	w, err := OpenPunct(PunctConfig{Worker: worker, Package: dir, Threads: threads, Timeout: 500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	raw, err := os.ReadFile(filepath.Join(dir, "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	long := []rune(strings.Repeat("今天天氣真好我們一起去公園散步好不好如果你沒有時間我們也可以改天再約", 8))
	texts := []string{"我今天去台北明天回高雄你想一起來嗎", "這是網址https://example.org/台灣你好，後面還有中文", string(long[:129]), string(long[:256])}
	var want strings.Builder
	for _, text := range texts {
		fmt.Fprintln(&want, punctPort(t, raw, w.manifest, text, w))
	}
	neuraltest.Check(t, nil, nil, []byte(want.String()), append([]string{"package-punct", dir, worker}, texts...)...)
}
