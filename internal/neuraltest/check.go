package neuraltest

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Check 用與執行中模型相同的小端序交換張量，逐位元組核對各窗口與提交結果。
func Check(t *testing.T, vocab []byte, replies, want []byte, args ...string) {
	t.Helper()
	got := Run(t, vocab, replies, args...)
	if !bytes.Equal(got, want) {
		i := 0
		for i < min(len(got), len(want)) && got[i] == want[i] {
			i++
		}
		t.Fatalf("byte %d, C(%d) %q, want(%d) %q", i, len(got), got[i:min(i+48, len(got))], len(want), want[i:min(i+48, len(want))])
	}
}

// Run 以指定的字表和二進位回覆執行一次 C 宿主測試。
func Run(t *testing.T, vocab, replies []byte, args ...string) []byte {
	t.Helper()
	var input bytes.Buffer
	binary.Write(&input, binary.LittleEndian, uint32(len(vocab)))
	input.Write(vocab)
	input.Write(replies)
	bin := filepath.Join(os.Getenv("ZC_NATIVE_BIN"), "neural")
	if runner := os.Getenv("ZC_NATIVE_EXEC"); runner != "" {
		args = append([]string{bin}, args...)
		bin = runner
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = &input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	got, err := cmd.Output()
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("%v %s", err, stderr.Bytes())
	}
	return got
}
