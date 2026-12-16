//go:build nativecheck || nativegolden

package nativecheck

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/userlock"
)

type writerProbe struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Scanner
	stderr bytes.Buffer
}

// 用管線讓測試停在已撞鎖、尚未載入個人檔的確切位置。
func claim(t *testing.T, path string, wait int, want string) *writerProbe {
	t.Helper()
	cmd := driver(t, "decode", modelFiles(t, t.TempDir())...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p := &writerProbe{t: t, cmd: cmd, in: in, out: bufio.NewScanner(out)}
	cmd.Stderr = &p.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timeout := time.AfterFunc(30*time.Second, func() { cmd.Process.Kill() })
	t.Cleanup(func() {
		defer timeout.Stop()
		in.Close()
		if cmd.ProcessState == nil {
			if err := cmd.Wait(); err != nil || p.stderr.Len() > 0 {
				t.Errorf("C 程序 %v %s", err, p.stderr.Bytes())
			}
		}
	})
	fmt.Fprintf(in, "claim\t%s\t%d\n", path, wait)
	if !p.out.Scan() {
		t.Fatal("缺少模型資訊", p.out.Err())
	}
	p.expect("", want)
	return p
}

func (p *writerProbe) expect(send, want string) {
	p.t.Helper()
	if send != "" {
		if _, err := fmt.Fprintln(p.in, send); err != nil {
			p.t.Fatal(err)
		}
	}
	if !p.out.Scan() || p.out.Text() != want {
		p.t.Fatalf("%q 回覆 %q，預期 %q，%v", send, p.out.Text(), want, p.out.Err())
	}
}

func (p *writerProbe) release() { p.t.Helper(); p.expect("release\t\t", "released") }

func writerPath(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "詞庫 '𠀀")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "user.json")
}

func checkPairs(t *testing.T, path string, words ...string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Format int
		Bi     map[string]float64
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s.Format != 8 || len(s.Bi) != len(words) {
		t.Fatalf("詞對 %v", s.Bi)
	}
	for _, word := range words {
		if s.Bi["風\t"+word] != 0.25 {
			t.Fatalf("缺少 %s 或重複學習 %v", word, s.Bi)
		}
	}
}

// Go → C → C → Go。接手者必須等舊程序存完，而且舊程序不需先結束。
func TestWriterHandoff(t *testing.T) {
	path := writerPath(t)
	dir := filepath.Dir(path)
	old, err := userlock.TryLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Release()
	next := claim(t, path, 5000, "waiting")
	if userlock.Owner(dir) != fmt.Sprint(os.Getpid()) {
		t.Fatal("等待者改寫了持有者")
	}
	saved := dataRead(t, "testdata/replay", "handoff.json")
	if err := os.WriteFile(path, saved, 0600); err != nil {
		t.Fatal(err)
	}
	if err := old.Release(); err != nil {
		t.Fatal(err)
	}
	next.expect("continue", "held")
	if !userlock.Held(dir) || userlock.Owner(dir) != fmt.Sprint(next.cmd.Process.Pid) {
		t.Fatal("Go 無法辨識 C 寫入者")
	}
	if l, err := userlock.TryLock(dir); !errors.Is(err, userlock.ErrBusy) {
		l.Release()
		t.Fatalf("Go 應等 C 放鎖 %v", err)
	}
	last := claim(t, path, 5000, "waiting")
	next.expect("flush\t聲\t", "0,0")
	next.release()
	last.expect("continue", "held")
	last.expect("flush\t雨\t", "0,0")
	last.release()
	if userlock.Held(dir) || userlock.Owner(dir) != fmt.Sprint(last.cmd.Process.Pid) {
		t.Fatal("放鎖後仍持有或鎖檔消失")
	}
	l, err := userlock.TryLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	checkPairs(t, path, "景", "聲", "雨")
}

func TestWriterContention(t *testing.T) {
	path := writerPath(t)
	first := claim(t, path, 0, "held")
	first.expect("flush\t景\t", "0,0")
	other := claim(t, writerPath(t), 0, "held")
	other.release()
	// 已有端點時優先讓位，即使等待上限為零。
	claim(t, path, 0, "waiting").expect("yield", "yield")
	busy := claim(t, path, 0, "waiting")
	busy.expect("continue", "busy")
	busy.expect("openvocab\t\t", "0")
	busy.expect("savevocab\t\t", "4")
	busy.expect("flush\t聲\t", "4,1")
	first.release()
	// 不能用放鎖前讀到的舊資料直接接手。
	busy.expect("flush\t\t", "4,1")
	busy.release()
	checkPairs(t, path, "景")
	claim(t, filepath.Join(path, "missing", "user.json"), 0, "unavailable")
}

func TestWriterExit(t *testing.T) {
	path := writerPath(t)
	p := claim(t, path, 0, "held")
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Wait(); err == nil {
		t.Fatal("未中止持有者")
	}
	if userlock.Held(filepath.Dir(path)) {
		t.Fatal("持有者中止後仍被占用")
	}
	claim(t, path, 5000, "held").release()
}

// 暫時無法取代，修復條件後重試。應保留上次完整檔、新學習和待存標記。
func TestWriterRetry(t *testing.T) {
	path := writerPath(t)
	p := claim(t, path, 0, "held")
	p.expect("flush\t景\t", "0,0")
	if runtime.GOOS == "windows" {
		// Go 開檔不允許 FILE_SHARE_DELETE，阻止 MoveFileExW 取代。
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		p.expect("flush\t聲\t", "4,1")
		checkPairs(t, path, "景")
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		p.expect("flush\t聲\t", "4,1")
		checkPairs(t, path+".old", "景")
		if err := os.Rename(path+".old", path); err != nil {
			t.Fatal(err)
		}
	}
	p.expect("flush\t\t", "0,0")
	p.release()
	checkPairs(t, path, "景", "聲")
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 2 {
		t.Fatalf("暫存檔未清理 %v %v", entries, err)
	}
}

func TestWriterVocab(t *testing.T) {
	// 新增中英文詞、重載、加入多行片語、再重載，最後也要核對磁碟上的結果。
	cases := recordedCases(t, "queries")
	if len(cases) != 1 || len(cases[0].Steps) != 11 || cases[0].Steps[9][0] != "savecustom\t\t" {
		t.Fatal("詞庫寫入測資不完整")
	}
	dir := cases[0].runInTempDir(t)
	checkCustomSave(t, 0, string(dataRead(t, dir, "vocab.json")), cases[0].Steps[9][1])
}

func TestWriterVocabGuard(t *testing.T) {
	path := writerPath(t)
	p := claim(t, path, 0, "held")
	vocab := filepath.Join(filepath.Dir(path), "vocab.json")
	p.expect("openvocab\t\t", "0")
	p.expect("savevocab\t\t", "0")
	if _, err := os.Stat(vocab); !os.IsNotExist(err) {
		t.Fatalf("空詞庫意外寫檔 %v", err)
	}
	for _, tc := range []struct{ data, status string }{
		{"{", "1"}, {`{"format":2}`, "2"},
	} {
		if err := os.WriteFile(vocab, []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		p.expect("openvocab\t\t", tc.status)
		p.expect("savevocab\t\t", "1")
		data, err := os.ReadFile(vocab)
		if err != nil || string(data) != tc.data {
			t.Fatalf("詞庫被覆寫 %s %v", data, err)
		}
	}
	p.expect("flush\t景\t", "0,0")
	p.release()
	checkPairs(t, path, "景")
}

func TestWriterChangedVocab(t *testing.T) {
	path := writerPath(t)
	p := claim(t, path, 0, "held")
	vocab := filepath.Join(filepath.Dir(path), "vocab.json")
	if err := os.WriteFile(vocab, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	p.expect("openvocab\t\t", "0")
	newer := []byte(`{"format":2}`)
	if err := os.WriteFile(vocab, newer, 0600); err != nil {
		t.Fatal(err)
	}
	p.expect("savevocab\t\t", "4")
	p.release()
	if b, err := os.ReadFile(vocab); err != nil || !bytes.Equal(b, newer) {
		t.Fatalf("外部更新未保留 %s %v", b, err)
	}
}

func TestWriterReservedPath(t *testing.T) {
	for _, name := range []string{userlock.FileName, "vocab.json"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
		claim(t, path, 0, "error")
		if b, err := os.ReadFile(path); err != nil || string(b) != "untouched" {
			t.Fatal("檔名衝突時改寫了原檔")
		}
	}
}
