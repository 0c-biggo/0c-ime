//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/inputstyle"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/userlock"
)

type ipcProbe struct {
	*testing.T
	want ipcExpected

	root, data, current, legacy, user string
	cmd                               *exec.Cmd
	output                            *bufio.Reader
	clock                             io.WriteCloser
	stderr                            bytes.Buffer
}

func startIPC(t *testing.T, data string, flags int) *ipcProbe {
	t.Helper()
	return startUserIPC(t, data, flags, filepath.Join(t.TempDir(), "user.json"))
}

func startUserIPC(t *testing.T, data string, flags int, user string) *ipcProbe {
	t.Helper()
	preset, bits := ipcStyle(flags)
	return startStyledIPC(t, data, flags, user, preset, bits)
}

func startStyledIPC(t *testing.T, data string, flags int, user string, preset inputstyle.Preset, bits int) *ipcProbe {
	t.Helper()
	root := ipcRoot(t)
	p := &ipcProbe{T: t, root: root, data: data, user: user, current: ipcName(root, "0c"), legacy: ipcName(root, "zuin")}
	args := []string{data, p.current, p.legacy, fmt.Sprint(flags), user}
	if preset.Rules.Version != 0 || preset.ID != "" {
		var raw []byte
		if preset.Rules.Version != 0 {
			var err error
			raw, err = json.Marshal(preset.Rules)
			if err != nil {
				t.Fatal(err)
			}
		}
		args = append(args, string(raw), fmt.Sprint(bits), preset.Behavior.SelectionKeys)
	}
	p.cmd = driver(t, "ipc", args...)
	p.cmd.Stderr = &p.stderr
	p.setupClock()
	rd, err := p.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p.output = bufio.NewReader(rd)
	if err = p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(60*time.Second, func() { p.cmd.Process.Kill() })
	t.Cleanup(func() {
		timer.Stop()
		if p.cmd.ProcessState == nil {
			p.cmd.Process.Kill()
			p.cmd.Wait()
		}
		if p.stderr.Len() > 0 {
			t.Error(p.stderr.String())
		}
	})
	if line, err := p.output.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("啟動 %q %v", line, err)
	}
	for _, path := range []string{p.current, p.legacy} {
		p.endpoint(path, true)
	}
	return p
}

func (p *ipcProbe) wait() string {
	p.Helper()
	line, err := p.output.ReadString('\n')
	if err != nil {
		p.Fatal(err)
	}
	if err = p.cmd.Wait(); err != nil {
		p.Fatal(err)
	}
	for _, path := range []string{p.current, p.legacy} {
		p.endpoint(path, false)
	}
	return strings.TrimSpace(line)
}

func (p *ipcProbe) dial(path string) net.Conn {
	p.Helper()
	c, err := ipcDial(path)
	if err != nil {
		p.Fatal(err)
	}
	p.Cleanup(func() { c.Close() })
	return c
}

func frame(t *testing.T, c net.Conn, env ipc.Envelope) json.RawMessage {
	t.Helper()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if err := ipc.WriteFrame(c, env); err != nil {
		t.Fatal(err)
	}
	var reply json.RawMessage
	if err := ipc.ReadFrame(c, &reply); err != nil {
		t.Fatalf("讀取 %+v %v", env, err)
	}
	return reply
}

func exchange(t *testing.T, c net.Conn, env ipc.Envelope) ipc.Reply {
	t.Helper()
	var r ipc.Reply
	if err := json.Unmarshal(frame(t, c, env), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// 對照 JSON 欄位是否出現，包含 false 和 0。解成結構再比對會漏掉必填欄位。
func comparableFrame(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var r map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&r); err != nil {
		t.Fatal(err)
	}
	delete(r, "engine_us")
	if info, ok := r["info"].(map[string]any); ok {
		delete(info, "pid")
		delete(info, "idle_seconds")
	}
	return r
}

// productFrame 在靈犀字根把固定回覆裡的詞庫數量與上限換成字根版的。
func (p *ipcProbe) productFrame(raw json.RawMessage) map[string]any {
	p.Helper()
	want := comparableFrame(p.T, raw)
	if v, ok := want["vocab"].(map[string]any); ok && product.Zigen {
		zigenVocab(p.T, v, filepath.Join(filepath.Dir(p.user), "vocab.json"))
	}
	return want
}

func (p *ipcProbe) compare(flags int) func(ipc.Envelope) ipc.Reply {
	return p.compareWith(flags, nil)
}

func (p *ipcProbe) compareWith(flags int, check func(ipc.Envelope, ipc.Reply)) func(ipc.Envelope) ipc.Reply {
	p.Helper()
	if p.data != "" && p.data == os.Getenv("ZC_NATIVE_DATA") {
		p.want = p.packExpected(flags)
	} else {
		p.want = p.recorded(flags)
	}
	conn := p.dial(p.current)
	var count int
	p.Cleanup(func() { p.Logf("比對 %d 個訊框", count) })
	return func(env ipc.Envelope) ipc.Reply {
		p.Helper()
		count++
		a, b := p.want.reply(env), frame(p.T, conn, env)
		want, got := p.productFrame(a), comparableFrame(p.T, b)
		if info, ok := want["info"].(map[string]any); ok && product.Zigen {
			actual, _ := got["info"].(map[string]any)
			zigenInfo(p.T, info, actual)
		}
		if !reflect.DeepEqual(want, got) {
			a, _ := json.Marshal(want)
			b, _ := json.Marshal(got)
			p.Fatalf("第 %d 筆 %+v %+v\nGo %s\nC  %s", count, env.Req, env.Vocab, a, b)
		}
		var reply ipc.Reply
		if err := json.Unmarshal(b, &reply); err != nil {
			p.Fatal(err)
		}
		if check != nil {
			check(env, reply)
		}
		return reply
	}
}

// 同一載入期間即使替換磁碟上的 manifest，外殼仍須看到記憶體中的版本與權重。
func TestIPCLoadedData(t *testing.T) {
	for _, weight := range []float64{0, 0.075, 0.00001, 0.12345678901234567, 1} {
		t.Run(fmt.Sprint(weight), func(t *testing.T) {
			dir, m := dataFixture(t)
			m["format"] = 2
			m["runtime"] = map[string]any{"version": 1, "document_context_weight": weight}
			dataJSON(t, dir, m)
			const flags = 262144 | 1024
			p := startIPC(t, dir, flags)
			run := p.compare(flags)
			h := run(ipc.Envelope{Op: "health"}).Info
			if h["document_context_weight"] != fmt.Sprint(weight) || h["english_pack"] != "prototype" || len(h["data_sha256"]) != 64 || h["personal_learning"] != "false" || h["candidate_layout"] != "grid" {
				t.Fatal(h)
			}
			dataWrite(t, dir, "manifest.json", []byte("{}"))
			for _, op := range []string{"open", "health"} {
				after := run(ipc.Envelope{Op: op}).Info
				if after["data_sha256"] != h["data_sha256"] || after["document_context_weight"] != h["document_context_weight"] {
					t.Fatal(after)
				}
			}
			run(ipc.Envelope{Op: "drain"})
			p.wait()
		})
	}
}

func TestIPCReplay(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, flags := range []int{1, 5, 9, 13, 17, 33, 65, 129, 193, 513} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			p := startIPC(t, dir, flags)
			run := p.compare(flags)
			for _, env := range []ipc.Envelope{{Op: "ping"}, {Op: "不存在"}, {Op: "open", Version: 1}, {Op: "health"}, {Op: "open"}, {Op: "open"}, {Op: "handle", Session: 1}, {Op: "handle", Session: 4}, {Op: "vocab"}} {
				run(env)
			}
			id := uint64(1)
			send := func(req proto.Request) ipc.Reply { return run(ipc.Envelope{Op: "handle", Session: id, Req: &req}) }
			key := func(k string) { send(proto.Request{Type: proto.Key, Key: k}) }
			keys := func(text string) {
				for _, k := range text {
					key(string(k))
				}
			}
			act := func(typ string) { send(proto.Request{Type: typ}) }
			on := func(typ string, b bool) { send(proto.Request{Type: typ, On: b}) }
			send(proto.Request{Type: proto.Context, ContextEnabled: true})
			send(proto.Request{Type: proto.Display, Columns: 3})
			if flags&32 != 0 {
				for _, k := range []int{7, 2, 0, 8, 8, 0} {
					send(proto.Request{Type: proto.Symbol, Group: groups[k]})
				}
				send(proto.Request{Type: proto.NineReading, To: 0, Word: "ㄋㄧ", Length: 2})
				act(proto.Commit)
			} else if flags>>6&7 == 3 {
				keys("ni3hao3")
				key("Down")
				key("Escape")
				act(proto.Commit)
			} else if flags>>6&7 != 0 {
				keys("aej")
				key("Backspace")
				act(proto.Toggle)
				send(proto.Request{Type: proto.Toggle, Restore: true})
				act(proto.Cancel)
			} else {
				keys("su3cl3")
				key("Left")
				key("j")
				key("Backspace")
				key("End")
				key("Down")
				key("Tab")
				key("Down")
				key("Enter")
				key("Enter")
				for _, seq := range []string{"ji3vu;3", "su3", "20", "hello", "j", "su3cl3", "ji3t ", "=", "su3cl3"} {
					keys(seq)
					act(proto.Toggle)
					send(proto.Request{Type: proto.Toggle, Restore: true})
					act(proto.Commit)
				}
				keys("su3cl3")
				send(proto.Request{Type: proto.Cursor, To: 1})
				send(proto.Request{Type: proto.Candidates, Length: 1})
				send(proto.Request{Type: proto.Page, Index: 0})
				send(proto.Request{Type: proto.Select, Index: 0})
				send(proto.Request{Type: proto.OutputSimplified, On: true})
				act(proto.Commit)
				key("=")
				key("Right")
				key("Enter")
				act(proto.Cancel)
				keys("su3cl3")
				key("ShiftLeft")
				key("ShiftLeft")
				key("Enter")
				act(proto.Cancel)
			}
			run(ipc.Envelope{Op: "health"})
			on(proto.CapsLock, true)
			key("A")
			id = 2
			act(proto.Toggle)
			act(proto.Toggle)
			id = 1
			key("B")
			on(proto.CapsLock, false)
			on(proto.Mode, true)
			keys("hell")
			key("Tab")
			key(" ")
			on(proto.Mode, false)
			send(proto.Request{Type: proto.Key, Key: "j", Private: true})
			act(proto.Cancel)
			on(proto.Pause, true)
			on(proto.Pause, false)
			send(proto.Request{Type: proto.Forget, Word: "你好"})
			send(proto.Request{Type: proto.Unlearn, Word: "你好"})
			act(proto.Predict)
			send(proto.Request{Type: proto.Select, Index: 0})
			for _, sid := range []uint64{1, 2} {
				run(ipc.Envelope{Op: "close", Session: sid})
			}
			run(ipc.Envelope{Op: "health"})
			run(ipc.Envelope{Op: "drain"})
			p.wait()
		})
	}
}

func TestIPCFrames(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 1)
	a, b := p.dial(p.current), p.dial(p.legacy)
	ask := func(c net.Conn, op string, id uint64, req *proto.Request) ipc.Reply {
		return exchange(t, c, ipc.Envelope{Op: op, Session: id, Req: req})
	}
	key := &proto.Request{Type: proto.Key, Key: "j"}
	if ask(a, "open", 0, nil).Session != 1 || ask(a, "open", 0, nil).Session != 2 || ask(b, "open", 0, nil).Session != 3 {
		t.Fatal("共用 ID")
	}
	if ask(b, "handle", 1, key).Error != "session 不存在或不屬於這個連線" || !ask(b, "close", 1, nil).OK {
		t.Fatal("跨連線存取")
	}
	if v := ask(a, "handle", 1, key).Snapshot; v == nil || v.Text() != "ㄨ" || !v.Preedit[0].Unfinished {
		t.Fatalf("組字 %+v", v)
	}
	var frames bytes.Buffer
	ipc.WriteFrame(&frames, ipc.Envelope{Op: "ping"})
	ipc.WriteFrame(&frames, ipc.Envelope{Op: "ping"})
	a.Write(frames.Next(2))
	if h := ask(b, "health", 0, nil).Info; h["sessions"] != "3" || h["composing"] != "1" || h["connections"] != "2" {
		t.Fatal(h)
	}
	a.Write(frames.Bytes())
	for range 2 {
		var r ipc.Reply
		if err := ipc.ReadFrame(a, &r); err != nil || !r.OK {
			t.Fatal(err, r)
		}
	}
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		h := ask(b, "health", 0, nil).Info
		if h["connections"] == "1" && h["sessions"] == "1" && h["composing"] == "0" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(h)
		}
		time.Sleep(time.Millisecond)
	}
	for _, raw := range []string{"", "{", `{"op":"open","session":-1}`, `{"op":"handle","req":{"on":1}}`, strings.Repeat("x", ipc.MaxFrame+1)} {
		c := p.dial(p.current)
		c.SetDeadline(time.Now().Add(3 * time.Second))
		var hdr [4]byte
		binary.LittleEndian.PutUint32(hdr[:], uint32(len(raw)))
		if _, err := c.Write(hdr[:]); err != nil {
			t.Fatal(err)
		}
		if len(raw) <= ipc.MaxFrame {
			c.Write([]byte(raw))
		}
		if _, err := c.Read(hdr[:]); !errors.Is(err, io.EOF) {
			t.Fatalf("應斷線 %v", err)
		}
		c.Close()
	}
	const ping = `{"op":"ping"}`
	var max bytes.Buffer
	if err := binary.Write(&max, binary.LittleEndian, uint32(ipc.MaxFrame)); err != nil {
		t.Fatal(err)
	}
	max.WriteString(ping)
	max.WriteString(strings.Repeat(" ", ipc.MaxFrame-len(ping)))
	if _, err := max.WriteTo(b); err != nil {
		t.Fatal(err)
	}
	var reply ipc.Reply
	if err := ipc.ReadFrame(b, &reply); err != nil || !reply.OK {
		t.Fatalf("上限內的訊框 %v %+v", err, reply)
	}
	if !ask(b, "ping", 0, nil).OK {
		t.Fatal("其他連線受影響")
	}
	ask(b, "handle", 3, key)
	if h := ask(b, "apply_settings", 0, nil).Info; h["draining"] != "true" || h["composing"] != "1" {
		t.Fatal(h)
	}
	for _, k := range []string{"i", "3", "Enter"} {
		snap := ask(b, "handle", 3, &proto.Request{Type: proto.Key, Key: k}).Snapshot
		if k == "Enter" && (snap == nil || snap.Commit != "我") {
			t.Fatalf("最後提交 %+v", snap)
		}
	}
	if got := p.wait(); got != "1 0 0" {
		t.Fatal(got)
	}
}

func TestIPCPack(t *testing.T) {
	dir := os.Getenv("ZC_NATIVE_DATA")
	if dir == "" {
		t.Skip("未指定完整資料包")
	}
	const flags = 13
	p := startIPC(t, dir, flags)
	run := p.compare(flags)
	id := run(ipc.Envelope{Op: "open"}).Session
	send := func(req proto.Request) *proto.Snapshot {
		return run(ipc.Envelope{Op: "handle", Session: id, Req: &req}).Snapshot
	}
	key := func(k string) { send(proto.Request{Type: proto.Key, Key: k}) }
	keys := func(text string) {
		for _, k := range text {
			key(string(k))
		}
	}
	act := func(typ string) *proto.Snapshot { return send(proto.Request{Type: typ}) }
	send(proto.Request{Type: proto.Context, ContextEnabled: true})
	for _, seq := range []string{"su3cl3", "hello", "20", "iphone", "1234", "3.14", "https://hello.world/file", "ji3vu;3", "su3hello world", "1i6", "co6", "ji3tk4", "a8 ", "j", "ji3v", "wu0", "f;6"} {
		keys(seq)
		key("Down")
		key("Right")
		key("PageDown")
		key("Escape")
		snap := act(proto.Commit)
		if snap.ContextID != 0 {
			send(proto.Request{Type: proto.Context, On: true, ContextID: snap.ContextID, ContextEnabled: true})
		}
	}
	for _, seq := range []string{"你好", "ㄋㄧˇㄏㄠˇ", "ㄨㄛˇ", "ㄊㄚ", "ㄕˋ"} {
		for _, sym := range seq {
			send(proto.Request{Type: proto.Symbol, Symbol: string(sym)})
		}
		act(proto.Commit)
	}
	for _, seq := range []string{"su3cl3", "ji3vu;3", "5j/ dj/ ", "u4"} {
		keys(seq)
		key("Down")
		key("2")
		key("Left")
		key("Right")
		key("Enter")
		act(proto.Cancel)
	}
	for _, k := range []string{"=", "Right", "Down", "Enter", "Escape"} {
		key(k)
	}
	act(proto.Cancel)
	run(ipc.Envelope{Op: "close", Session: id})
	run(ipc.Envelope{Op: "drain"})
	p.wait()
}

func (p *ipcProbe) call(c net.Conn, op string) ipc.Reply {
	p.Helper()
	return exchange(p.T, c, ipc.Envelope{Op: op})
}

func (p *ipcProbe) typeAt(c net.Conn, id uint64, text string) *proto.Snapshot {
	p.Helper()
	var v *proto.Snapshot
	for _, ch := range text {
		key := string(ch)
		if key == "\n" {
			key = "Enter"
		}
		v = exchange(p.T, c, ipc.Envelope{Op: "handle", Session: id, Req: &proto.Request{Type: proto.Key, Key: key}}).Snapshot
		if v == nil {
			p.Fatalf("按鍵 %q 沒有快照", key)
		}
	}
	return v
}

func (p *ipcProbe) checkStore(op string) {
	p.Helper()
	want := fixedStore(p.T, p.want.user())
	got := fixedStore(p.T, string(dataRead(p.T, filepath.Dir(p.user), "user.json")))
	for k, v := range want {
		if !compareValue(v, got[k]) {
			p.Errorf("%s 個人檔 %s 不符，預期 %.450v，收到 %.450v", op, k, v, got[k])
		}
		delete(got, k)
	}
	for k := range got {
		p.Errorf("%s 多出個人檔欄位 %s", op, k)
	}
}

func ipcLearned(t *testing.T, user string) bool {
	t.Helper()
	raw, err := os.ReadFile(user)
	if err != nil {
		t.Fatal(err)
	}
	var store struct {
		Total                                                   float64
		Uni, Bi, EvidenceByWord, EvidenceByContext, Corrections map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw, &store); err != nil {
		t.Fatal(err)
	}
	return store.Total != 0 || len(store.Uni)+len(store.Bi)+len(store.EvidenceByWord)+len(store.EvidenceByContext)+len(store.Corrections) != 0
}

func (p *ipcProbe) advance(c net.Conn) map[string]string {
	p.Helper()
	return p.advanceTicks(c, 1)
}

// 每次等服務收到時鐘訊號，再送下一次，避免連續的 SIGUSR1 合併。
func (p *ipcProbe) advanceTicks(c net.Conn, count int) map[string]string {
	p.Helper()
	for step := 1; step <= count; step++ {
		if err := p.tick(); err != nil {
			p.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			h := p.call(c, "health").Info
			if seconds, err := strconv.Atoi(h["idle_seconds"]); err == nil && seconds >= 31*step {
				break
			}
			if time.Now().After(deadline) {
				p.Fatal("時鐘沒有前進")
			}
			time.Sleep(time.Millisecond)
		}
	}
	return p.call(c, "health").Info
}

func TestIPCService(t *testing.T) {
	data, _ := dataFixture(t)
	dir := t.TempDir()
	user := filepath.Join(dir, "user.json")
	p := startUserIPC(t, data, 0, user)
	c := p.dial(p.current)
	if !userlock.Held(dir) {
		t.Fatal("未持寫入者鎖")
	}
	if out, err := driver(t, "ipc", data, p.legacy, p.current, "0", user).CombinedOutput(); err != nil || string(out) != "yield\n" {
		t.Fatalf("新舊端點競爭 %v %q", err, out)
	}
	a, b := p.call(c, "open").Session, p.call(c, "open").Session
	p.typeAt(c, a, "su3cl3")
	var v *proto.Snapshot
	for _, k := range []string{"ShiftLeft", "ShiftLeft", "Enter"} {
		v = exchange(t, c, ipc.Envelope{Op: "handle", Session: a, Req: &proto.Request{Type: proto.Key, Key: k}}).Snapshot
	}
	if !v.VocabChanged {
		t.Fatalf("組字加詞 %+v", v)
	}
	before := dataRead(t, dir, "vocab.json")
	words, err := vocab.Load(bytes.NewReader(before))
	if err != nil || words.Len() != 1 {
		t.Fatalf("詞庫 %v %s", err, before)
	}
	p.typeAt(c, a, "\n")
	if _, err := os.Stat(user); !os.IsNotExist(err) {
		t.Fatalf("尚未閒置，提前寫入 %v", err)
	}
	p.advance(c)
	if !ipcLearned(t, user) {
		t.Fatal("閒置時沒有存檔")
	}
	p.typeAt(c, a, "ji3")
	p.typeAt(c, b, "su3")
	dataWrite(t, dir, "user.json.tmp", []byte("legacy learning"))
	dataWrite(t, dir, "user.json.other.tmp", []byte("unchanged"))
	if r := p.call(c, "reset_personal"); !r.OK || ipcLearned(t, user) {
		t.Fatalf("清除後立即讀檔 %+v", r)
	}
	if _, err := os.Lstat(user + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("清除後仍有舊版學習暫存檔 %v", err)
	}
	if string(dataRead(t, dir, "user.json.other.tmp")) != "unchanged" {
		t.Fatal("清除時改動其他暫存檔")
	}
	if p.typeAt(c, a, "\n").Commit != "我" || p.typeAt(c, b, "\n").Commit != "你" {
		t.Fatal("清除不應影響正在組字的欄位")
	}
	if !p.call(c, "drain").OK {
		t.Fatal("交接")
	}
	p.wait()
	if userlock.Held(dir) || ipcLearned(t, user) || !bytes.Equal(before, dataRead(t, dir, "vocab.json")) {
		t.Fatal("清除後的資料或鎖狀態不符")
	}
	p = startUserIPC(t, data, 0, user)
	c = p.dial(p.legacy)
	id := p.call(c, "open").Session
	p.typeAt(c, id, "ji3\n")
	r := exchange(t, c, ipc.Envelope{Op: "handle", Session: id, Req: &proto.Request{Type: proto.Forget, Word: "你"}})
	if !r.OK || !ipcLearned(t, user) {
		t.Fatal("忘記後未立即排存檔")
	}
	if !p.call(c, "drain").OK || p.wait() != "2 1 0" {
		t.Fatal("存檔事件次數")
	}
}

func TestIPCDrainClock(t *testing.T) {
	data, _ := dataFixture(t)
	p := startIPC(t, data, 0)
	c := p.dial(p.current)
	id := p.call(c, "open").Session
	p.typeAt(c, id, "j")
	if !p.call(c, "drain").OK || p.advance(c)["draining"] != "false" {
		t.Fatal("有組字時一般交接逾時應恢復服務")
	}
	p.typeAt(c, id, "i")
	if !p.call(c, "apply_settings").OK || p.advance(c)["draining"] != "true" {
		t.Fatal("重載設定仍應等目前的組字")
	}
	if p.typeAt(c, id, "3\n").Commit != "我" {
		t.Fatal("同欄位組字遺失")
	}
	p.wait()
}

func TestIPCDrainRetry(t *testing.T) {
	data, _ := dataFixture(t)
	dir := t.TempDir()
	user := filepath.Join(dir, "user.json")
	p := startUserIPC(t, data, 0, user)
	c := p.dial(p.current)
	id := p.call(c, "open").Session
	p.typeAt(c, id, "ji3\n")
	dataWrite(t, dir, "user.json", []byte("external"))
	if !p.call(c, "drain").OK {
		t.Fatal("未回覆交接")
	}
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("舊連線 %v", err)
	}
	c = p.dial(p.legacy)
	if h := p.call(c, "health").Info; h["draining"] != "false" || h["sessions"] != "0" || !userlock.Held(dir) {
		t.Fatal(h)
	}
	if string(dataRead(t, dir, "user.json")) != "external" {
		t.Fatal("覆寫外部檔案")
	}
	if err := os.Remove(user); err != nil {
		t.Fatal(err)
	}
	if !p.call(c, "drain").OK {
		t.Fatal("重試交接")
	}
	p.wait()
	if !ipcLearned(t, user) {
		t.Fatal("存檔失敗後遺失學習")
	}
}

func TestIPCStoreProtection(t *testing.T) {
	data, _ := dataFixture(t)
	for _, scenario := range []string{"newer", "busy", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			user := filepath.Join(dir, "user.json")
			flags := 0
			switch scenario {
			case "busy":
				lock, err := userlock.TryLock(dir)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Release()
			case "newer":
				dataWrite(t, dir, "user.json", []byte(`{"Format":999}`))
				dataWrite(t, dir, "vocab.json", []byte(`{"format":999}`))
			case "disabled":
				flags = 1024
			}
			dataWrite(t, dir, "user.json.tmp", []byte("legacy learning"))
			p := startUserIPC(t, data, flags, user)
			c := p.dial(p.legacy)
			h := p.call(c, "health").Info
			if scenario == "busy" && (h["personal_lock"] != "busy" || h["vocab_state"] != "read_only_locked" || p.call(c, "reset_personal").OK) {
				t.Fatal(h)
			}
			if scenario == "newer" {
				if h["personal_store"] != "newer_format_not_loaded" || h["vocab_state"] != "newer_format_not_loaded" {
					t.Fatal(h)
				}
				if r := p.call(c, "reset_personal"); r.OK || r.Error != "個人資料由較新版本寫成，請更新到最新版再修改" {
					t.Fatalf("新版資料應拒絕清除，收到 %+v", r)
				}
				if p.call(c, "health").Info["personal_store"] != "newer_format_not_loaded" {
					t.Fatal("拒絕清除後狀態改變")
				}
			}
			if string(dataRead(t, dir, "user.json.tmp")) != "legacy learning" {
				t.Fatal("未清除個人資料卻改動舊版暫存檔")
			}
			if scenario != "disabled" {
				for _, op := range []string{"add", "forget"} {
					req := proto.VocabRequest{Op: op, Words: []vocab.Entry{{Text: "PC"}}, Texts: []string{"我"}}
					r := exchange(t, c, ipc.Envelope{Op: "vocab", Vocab: &req})
					if r.OK || r.Error == "" || r.Vocab != nil {
						t.Fatalf("受保護的詞庫接受修改 %+v", r)
					}
				}
			}
			if p.typeAt(c, p.call(c, "open").Session, "ji3\n").Commit != "我" {
				t.Fatal("應可照常輸入")
			}
			p.call(c, "drain")
			p.wait()
			if scenario == "newer" {
				if string(dataRead(t, dir, "user.json")) != `{"Format":999}` || string(dataRead(t, dir, "vocab.json")) != `{"format":999}` {
					t.Fatal("覆寫新版資料")
				}
			} else if _, err := os.Stat(user); !os.IsNotExist(err) {
				t.Fatalf("非預期存檔 %v", err)
			}
		})
	}
}

func TestIPCVocab(t *testing.T) {
	data, _ := dataFixture(t)
	for _, scenario := range []string{"empty", "mixed", "over"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			var raw []byte
			switch scenario {
			case "mixed":
				raw = []byte(`{"format":1,"version":18446744073709551615,"words":[
					{"word":"好棒","readings":["ㄏㄠˇ ㄅㄤˋ","ㄏㄠˋ ㄅㄤˋ"],"source":"manual","added":-1,"batch":123,"extra":true},
					{"word":"好","readings":["ㄅㄩ"]},{"word":"好","readings":["ㄏㄠˇ"]},{"word":"好"},
					{"word":"pCloud"},{"word":"PC","readings":null},{"word":"pc"},{"word":" a "},
					{"word":"a12345678901234567890123456789012"},{"word":"123"},{"word":"ok!"},
					{"word":"好好","readings":["ㄏㄠˇ"]},{"word":"五","readings":["ㄨ","ㄨˊ","ㄨˇ","ㄨˋ","ㄨ˙"]},
					{"word":"A","readings":["ㄚ"]},{"word":"好啊"},{"word":"🙂"},{"word":""}],
					"phrases":[{"id":4,"text":"第一行\n🫖","added":1300,"batch":4,"ignored":1},{"id":7,"text":"第二則"}]}`)
			case "over":
				words := []vocab.Word{{Text: "好", Readings: []string{"ㄏㄠˇ"}}}
				for i := 1; i < 10000; i++ {
					words = append(words, vocab.Word{Text: fmt.Sprintf("w%d", i)})
				}
				words = append(words, vocab.Word{Text: "w1"}, vocab.Word{Text: "unused"})
				var err error
				raw, err = json.Marshal(map[string]any{"words": words})
				if err != nil {
					t.Fatal(err)
				}
			}
			if raw != nil {
				dataWrite(t, dir, "vocab.json", raw)
			}
			p := startUserIPC(t, data, 1, filepath.Join(dir, "user.json"))
			run := p.compare(1)
			ask := func(req proto.VocabRequest) *proto.VocabResponse {
				t.Helper()
				r := run(ipc.Envelope{Op: "vocab", Vocab: &req})
				if !r.OK || r.Vocab == nil {
					t.Fatalf("查詢 %+v", r)
				}
				return r.Vocab
			}
			status := ask(proto.VocabRequest{Op: "status"})
			ask(proto.VocabRequest{Op: "phrases"})
			ask(proto.VocabRequest{Op: "不存在"})
			for _, q := range []string{"好", "ㄏㄠ", " ㄏㄠˇ　", "ㄏㄠˋ\t　ㄅㄤˋ", "p", "P", "不存在"} {
				ask(proto.VocabRequest{Op: "list", Query: q, Offset: -1})
			}
			ask(proto.VocabRequest{Op: "list", Offset: 1, Limit: 2})
			if scenario == "over" {
				last := ask(proto.VocabRequest{Op: "list", Offset: 9999, Limit: 1001})
				if status.Count != vocabCount(10000) || status.Stored != 10002 || status.Limit != vocabLimit() || len(status.Notes) != 2 || last.Total != 10000 || len(last.Words) != 1 || last.Words[0].Text != "w9999" {
					t.Fatalf("超量詞庫 %+v %+v", status, last)
				}
			}
			run(ipc.Envelope{Op: "drain"})
			p.wait()
			if raw != nil && !bytes.Equal(raw, dataRead(t, dir, "vocab.json")) {
				t.Fatal("查詢改動詞庫檔案")
			}
		})
	}
}

// 舊版 Go 暫存檔只有在個人檔寫回成功後才清除。遇到同名目錄時必須回報失敗。
func TestIPCResetLegacyTemp(t *testing.T) {
	data, _ := dataFixture(t)
	dir := t.TempDir()
	user := filepath.Join(dir, "user.json")
	p := startUserIPC(t, data, 0, user)
	c := p.dial(p.current)
	dataWrite(t, dir, "user.json.tmp", []byte("legacy learning"))
	dataWrite(t, dir, "user.json", []byte("external"))
	if r := p.call(c, "reset_personal"); r.OK || string(dataRead(t, dir, "user.json.tmp")) != "legacy learning" {
		t.Fatalf("寫入失敗時舊暫存檔應保留 %+v", r)
	}
	for _, name := range []string{user, user + ".tmp"} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(user+".tmp", 0700); err != nil {
		t.Fatal(err)
	}
	if r := p.call(c, "reset_personal"); r.OK || !strings.Contains(r.Error, "暫存檔") {
		t.Fatalf("未回報清除失敗 %+v", r)
	}
	if err := os.Remove(user + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if !p.call(c, "reset_personal").OK || !p.call(c, "drain").OK {
		t.Fatal("暫存檔不存在時應可清除並交接")
	}
	p.wait()
}
