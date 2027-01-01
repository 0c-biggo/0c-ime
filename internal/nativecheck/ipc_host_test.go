//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/filelock"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/settings"
)

// 跑實際的常駐服務。每個程序有獨立的家目錄、寫入者鎖與新舊端點。
type ipcHost struct {
	*testing.T
	cmd                               *exec.Cmd
	root, data, user, current, legacy string
	done                              chan struct{}
	log                               bytes.Buffer
	err                               error
	c                                 net.Conn
}

func hostDir(t *testing.T) string {
	t.Helper()
	return ipcRoot(t)
}

func runHost(t *testing.T, bin, root, data string, extra ...string) *ipcHost {
	t.Helper()
	h := newHost(t, root, data)
	return h.start(bin, append(h.args(), extra...)...)
}

func newHost(t *testing.T, root, data string) *ipcHost {
	return &ipcHost{T: t, root: root, data: data, done: make(chan struct{}), user: filepath.Join(root, product.LinuxData, "user.json"), current: ipcName(root, "0c"), legacy: ipcName(root, "zuin")}
}

func (h *ipcHost) args() []string {
	return []string{"-user", h.user, "-data", h.data, "-socket", h.current, "-legacy-socket", h.legacy}
}

func (h *ipcHost) start(bin string, args ...string) *ipcHost {
	h.launch(bin, args...)
	h.connect()
	return h
}

func (h *ipcHost) launch(bin string, args ...string) {
	t, root := h.T, h.root
	t.Helper()
	if bin == nativeHost(t) && runtime.GOOS != "windows" {
		h.cmd = driver(t, "0c-server", args...)
	} else {
		h.cmd = exec.Command(bin, args...)
	}
	h.cmd.Stderr = &h.log
	prepareHost(h.cmd)
	h.cmd.Env = append(os.Environ(), "HOME="+root, "XDG_RUNTIME_DIR="+root, "LOCALAPPDATA="+root)
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { h.err = h.cmd.Wait(); close(h.done) }()
	t.Cleanup(func() {
		if h.c != nil {
			h.c.Close()
		}
		select {
		case <-h.done:
		default:
			h.cmd.Process.Kill()
			<-h.done
		}
	})
}

func (h *ipcHost) connect() {
	t := h.T
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		select {
		case <-h.done:
			t.Fatalf("服務提前結束 %v %s", h.err, h.log.String())
		case <-time.After(10 * time.Millisecond):
		}
		if c, err := ipcDial(cmp.Or(h.legacy, h.current)); err == nil {
			h.c = c
			return
		}
	}
	t.Fatal("未能連上服務")
}

// defaultLegacy 是沒有指定 -legacy-socket 時的舊連線。靈犀字根沒有舊名稱，不開這個端點。
func defaultLegacy(root string) string {
	if product.Zigen {
		return ""
	}
	return filepath.Join(root, "zuin/zuin.sock")
}

func (h *ipcHost) endpoints() []string {
	if h.legacy == "" {
		return []string{h.current}
	}
	return []string{h.current, h.legacy}
}

func (h *ipcHost) wait() {
	h.Helper()
	select {
	case <-h.done:
		if h.err != nil {
			h.Fatalf("服務結束 %v %s", h.err, h.log.String())
		}
	case <-time.After(10 * time.Second):
		h.Fatal("服務未結束")
	}
	for _, path := range h.endpoints() {
		(&ipcProbe{T: h.T}).endpoint(path, false)
	}
}

func (h *ipcHost) op(op string) ipc.Reply {
	h.Helper()
	return exchange(h.T, h.c, ipc.Envelope{Op: op})
}

func (h *ipcHost) keys(id uint64, keys ...string) *proto.Snapshot {
	h.Helper()
	var r *proto.Snapshot
	for _, k := range keys {
		r = exchange(h.T, h.c, ipc.Envelope{Op: "handle", Session: id, Req: &proto.Request{Type: proto.Key, Key: k}}).Snapshot
		if r == nil {
			h.Fatalf("按鍵 %q 沒有快照", k)
		}
	}
	return r
}

func nativeHost(t *testing.T) string {
	if runtime.GOOS == "windows" {
		return nativeBinary(t, "0c-server.exe")
	}
	return nativeBinary(t, "0c-server")
}

func hostSettings(t *testing.T, root string, raw []byte) string {
	t.Helper()
	path := settings.Path(filepath.Join(root, product.LinuxData, "user.json"))
	if raw != nil {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func profileData(t *testing.T, id string) []byte {
	t.Helper()
	s := settings.Default()
	if id == "custom" {
		if err := s.ProfileAction("copy", "microsoft", "我的設定 𠀀"); err != nil {
			t.Fatal(err)
		}
		for _, pair := range [][2]string{{"style-page-size", "9"}, {"candidate-layout", "horizontal"}, {"style-candidate-enter", "commit"}, {"selection-keys", "asdfghjkl;"}} {
			if err := s.Set(pair[0], pair[1]); err != nil {
				t.Fatal(err)
			}
		}
	} else if err := s.ProfileAction("select", id, ""); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if id == "custom" {
		// 複製時會隨機配發 ID。固定測試輸入，連同由 ID 算出的指紋一起比對。
		raw = bytes.ReplaceAll(raw, []byte(s.Profiles().Active), []byte("custom-943033f70fa5b62d55c10241"))
	}
	return raw
}

func TestIPCHostLifecycle(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	check := func(args ...string) {
		t.Helper()
		cmd := driver(t, "0c-server", args...)
		cmd.Env = append(os.Environ(), "HOME="+root, "XDG_RUNTIME_DIR="+root, "LOCALAPPDATA="+root)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		timer := time.AfterFunc(10*time.Second, func() { cmd.Process.Kill() })
		defer timer.Stop()
		if err := cmd.Wait(); err != nil {
			t.Fatal(args, err)
		}
	}
	check("-h")
	check("--help")
	check("-check-data", "-data", data)
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatal("檢查資料包不應建立個人檔案或端點", files, err)
	}
	h := &ipcHost{T: t, root: root, done: make(chan struct{}),
		current: filepath.Join(root, product.LinuxRuntime), legacy: defaultLegacy(root)}
	args := []string{"-data=" + data, "-idle-exit=500ms"}
	if runtime.GOOS == "windows" {
		// 預設名稱含登入者 SID，測試不接觸桌面正在使用的管道。
		h.current, h.legacy = ipcName(root, "0c"), ipcName(root, "zuin")
		args = append(args, "-socket", h.current, "-legacy-socket", h.legacy)
	}
	h.start(nativeHost(t), args...)
	if _, err := os.Lstat(filepath.Join(root, "zuin")); product.Zigen && !os.IsNotExist(err) {
		t.Fatal("靈犀字根不應建立靈犀注音的連線目錄", err)
	}
	// 只連得上其中一個端點時，新啟動的程序也應讓位。
	for _, path := range h.endpoints() {
		check("-socket", path, "-data", filepath.Join(root, "absent"))
	}
	select {
	case <-h.done:
		t.Fatalf("仍有連線卻結束 %v %s", h.err, h.log.String())
	case <-time.After(650 * time.Millisecond):
	}
	h.op("health")
	h.c.Close()
	h.wait()
}

func TestIPCHostSettings(t *testing.T) {
	data, _ := dataFixture(t)
	cBin := nativeHost(t)
	sha := func(bin string) string {
		b, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(b))
	}
	cSHA := sha(cBin)
	// 共用欄位與重複的逐鍵快照只留一份，來源為已與 C 核對的 Go 回覆。
	var golden struct {
		Common   map[string]any
		Profiles map[string]struct {
			Info, Darwin, Windows map[string]any
			Keys                  string
		}
		Keys map[string][]json.RawMessage
	}
	if err := json.Unmarshal(dataRead(t, "testdata", "ipc_settings.json"), &golden); err != nil {
		t.Fatal(err)
	}
	if version := os.Getenv("NATIVE_VERSION"); version != "" {
		golden.Common["version"] = version
	}
	golden.Common["executable_sha256"] = cSHA
	cases := map[string][]byte{
		"missing": nil, "legacy": []byte("{}"), "empty": []byte{}, "damaged": []byte("{"), "array": []byte("[]"),
		"old":        []byte(`{"left_shift":true,"start_mode":"english","shift_tap_ms":500,"mode_memory":"shared","candidate_size":"large","caps_lock_english":true,"caps_lock_off_on_zhuyin":true,"mode_switch_hint":false,"simplified_hotkey":true}`),
		"options":    []byte(`{"selection":"statistical","toggle_key":"left","shift_tap_ms":600,"candidate_rows":"6","candidate_size":"extra-large","mixed_input":true,"english_autocomplete":true,"personal_learning":false,"ctrl_punctuation":false,"cjk_latin_space":true,"cjk_digit_space":true,"document_context":false,"fuzzy":{"z-zh":"off","c-ch":"auto","s-sh":"select","en-eng":"auto"}}`),
		"effective":  []byte(`{"toggle_key":"none","start_mode":"english","shift_symbol_halfwidth":true,"all_symbols_halfwidth":true,"ctrl_punctuation":false,"toneless":true,"fuzzy":"unknown","cjk_digit_space":true}`),
		"wrongTypes": []byte(`{"toggle_key":"future","left_shift":true,"shift_tap_ms":420,"keyboard_layout":"hsu","ctrl_punctuation":"on","emoji_equals_first":null,"candidate_rows":4,"candidate_size":3,"fuzzy":{"z-zh":3,"c-ch":"future","s-sh":null,"en-eng":""}}`),
		"newer":      []byte(`{"schema":99,"selection":"statistical","keyboard_layout":"xiaohe","toneless":true,"unknown":{"version":8}}`),
	}
	for _, id := range []string{"0c", "microsoft", "chewing", "macos", "mcbopomofo", "custom"} {
		cases[id] = profileData(t, id)
	}
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"flatOverride", func(m map[string]any) { m["emoji_shortcut"] = "equals"; m["mixed_input"] = true }},
		{"futureRules", func(m map[string]any) { m["input_profile"].(map[string]any)["future"] = true }},
		{"incompatible", func(m map[string]any) { m["keyboard_layout"] = "eten" }},
		{"noActive", func(m map[string]any) { m["input_profile"].(map[string]any)["active"] = "not-found" }},
		{"badVersion", func(m map[string]any) {
			for _, item := range m["input_profile"].(map[string]any)["items"].([]any) {
				item.(map[string]any)["rules"].(map[string]any)["version"] = float64(2)
			}
		}},
	} {
		var m map[string]any
		if err := json.Unmarshal(cases["microsoft"], &m); err != nil {
			t.Fatal(err)
		}
		tc.change(m)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		cases[tc.name] = b
	}
	if len(golden.Profiles) != len(cases) {
		t.Fatal("設定案例數與固定資料不符")
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			// 還沒有設定檔時，靈犀注音選「0c」輸入習慣；靈犀字根沒有輸入習慣，和空設定檔一樣用 legacy。
			recorded := name
			if product.Zigen && name == "missing" {
				recorded = "legacy"
			}
			profile, ok := golden.Profiles[recorded]
			if !ok {
				t.Fatalf("缺少設定案例 %s", name)
			}
			info := maps.Clone(golden.Common)
			maps.Copy(info, profile.Info)
			switch runtime.GOOS {
			case "darwin":
				maps.Copy(info, profile.Darwin)
			case "windows":
				maps.Copy(info, profile.Windows)
			}
			root := hostDir(t)
			path := hostSettings(t, root, raw)
			h := runHost(t, cBin, root, data)
			var count int
			compare := func(env ipc.Envelope, want map[string]any) {
				t.Helper()
				raw := frame(t, h.c, env)
				got := comparableFrame(t, raw)
				if actual, ok := got["info"].(map[string]any); ok {
					for _, key := range []string{"go", "vcs.modified", "vcs.revision"} {
						delete(actual, key)
					}
				}
				if info, ok := want["info"].(map[string]any); ok && product.Zigen {
					info = maps.Clone(info) // 子測試共用同一份預期值
					want["info"] = info
					actual, _ := got["info"].(map[string]any)
					zigenInfo(t, info, actual)
				}
				if !reflect.DeepEqual(want, got) {
					expected, _ := json.Marshal(want)
					t.Fatalf("第 %d 筆 %s %+v\n預期 %s\nC %s", count, env.Op, env.Req, expected, raw)
				}
				count++
			}
			compare(ipc.Envelope{Op: "health"}, map[string]any{"ok": true, "info": info})
			opened := maps.Clone(info)
			for _, key := range []string{"personal_reset", "composing", "sessions", "settings_deferred_apply", "connections", "draining"} {
				delete(opened, key)
			}
			compare(ipc.Envelope{Op: "open"}, map[string]any{"ok": true, "info": opened, "session": json.Number("1")})
			snapshots := golden.Keys[profile.Keys]
			if platform, ok := golden.Keys[runtime.GOOS+"-"+recorded]; ok {
				snapshots = platform
			}
			keys := []string{"j", "i", "3", "Down", "Right", "Tab", "Escape", "Enter", "ShiftSpace", "A", "Enter", ""}
			if len(snapshots) != len(keys) {
				t.Fatalf("按鍵組 %s 的快照數不符", profile.Keys)
			}
			for i, key := range keys {
				req := proto.Request{Type: proto.Key, Key: key}
				if key == "" {
					req.Type = proto.Cancel
				}
				compare(ipc.Envelope{Op: "handle", Session: 1, Req: &req}, map[string]any{"ok": true, "snapshot": comparableFrame(t, snapshots[i])})
			}
			info["draining"], info["sessions"] = "true", "1"
			compare(ipc.Envelope{Op: "drain"}, map[string]any{"ok": true, "info": info})
			h.wait()
			if out, err := os.ReadFile(path); raw == nil && !os.IsNotExist(err) || raw != nil && (err != nil || !bytes.Equal(raw, out)) {
				t.Fatal("讀取改動了設定", err)
			}
			t.Logf("各比對 %d 個訊框", count)
		})
	}
}

func TestIPCHostPending(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"keyboard_layout":"hsu"}`))
	h := runHost(t, nativeHost(t), root, data)
	id := h.op("open").Session
	for _, tc := range []struct{ keys, back string }{{"je", "ㄓ"}, {"cke", "ㄕㄤ"}, {"gen", "ㄍㄧ"}, {"ji", "ㄓ"}} {
		h.keys(id, strings.Split(tc.keys, "")...)
		if r := h.keys(id, "3"); len(r.Preedit) != len([]rune(r.Text())) {
			t.Fatalf("字面注音應逐字佔格 %+v", r)
		}
		if r := h.keys(id, "Backspace", "Backspace"); r.Text() != tc.back {
			t.Fatalf("%q 加數字再退兩格得到 %q，應為 %q", tc.keys, r.Text(), tc.back)
		}
		h.keys(id, "Escape")
	}
	h.op("drain")
	h.wait()
}

func TestIPCHostSelectedLiteral(t *testing.T) {
	data, _ := dataFixture(t)
	h := runHost(t, nativeHost(t), hostDir(t), data)
	id := h.op("open").Session
	if r := h.keys(id, "u", "Down", "Enter", "j"); r.Text() != "ㄧㄨ" || len(r.Preedit) != 2 || r.Preedit[0].Unfinished || !r.Preedit[1].Unfinished {
		t.Fatalf("已手選的字面注音被下一鍵改寫 %+v", r)
	}
	if r := h.keys(id, "Enter"); r.Commit != "ㄧㄨ" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
}

func TestIPCHostReload(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	bin := nativeHost(t)
	hostSettings(t, root, profileData(t, "microsoft"))
	h := runHost(t, bin, root, data)
	open := h.op("open")
	if open.Info["input_profile"] != "microsoft" || h.keys(open.Session, "j").Text() != "ㄨ" {
		t.Fatal(open)
	}
	hostSettings(t, root, profileData(t, "chewing"))
	c, err := ipcDial(h.current)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if r := exchange(t, c, ipc.Envelope{Op: "apply_settings"}); !r.OK || r.Info["draining"] != "true" || r.Info["input_profile"] != "microsoft" {
		t.Fatal(r)
	}
	if r := h.keys(open.Session, "i", "3", "Enter"); r.Commit != "我" {
		t.Fatal(r)
	}
	h.wait()
	if !ipcLearned(t, h.user) {
		t.Fatal("交接未存檔")
	}
	next := runHost(t, bin, root, data)
	after := next.op("open")
	if after.Info["input_profile"] != "chewing" || after.Info["input_profile_fingerprint"] == open.Info["input_profile_fingerprint"] {
		t.Fatal(after)
	}
	if r := next.keys(after.Session, "j", "i", "3", "Down"); r.Candidates == nil || r.Candidates.Columns != 10 {
		t.Fatal(r)
	}
	next.keys(after.Session, "Escape", "Enter")
	if runtime.GOOS == "windows" {
		next.op("drain")
	} else if err := next.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	next.wait()
	if !ipcLearned(t, next.user) {
		t.Fatal("結束時未存檔")
	}
}

func TestIPCHostPaths(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux 設定路徑")
	}
	data, _ := dataFixture(t)
	for _, name := range []string{"legacy", "new", "damaged", "unreadable", "dangling"} {
		t.Run(name, func(t *testing.T) {
			root := hostDir(t)
			old := filepath.Join(root, ".local/share/zuin")
			if err := os.MkdirAll(old, 0700); err != nil {
				t.Fatal(err)
			}
			original := profileData(t, "mcbopomofo")
			dataWrite(t, old, "settings.json", original)
			dst := hostSettings(t, root, nil)
			if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
				t.Fatal(err)
			}
			want := "legacy"
			switch name {
			case "legacy":
				// 靈犀字根從一開始就有自己的目錄，不讀靈犀注音的設定。
				if !product.Zigen {
					want = "mcbopomofo"
				}
			case "new":
				hostSettings(t, root, profileData(t, "microsoft"))
				want = "microsoft"
			case "damaged":
				hostSettings(t, root, []byte("{"))
			case "unreadable":
				if err := os.Mkdir(dst, 0700); err != nil {
					t.Fatal(err)
				}
			case "dangling":
				if err := os.Symlink("missing", dst); err != nil {
					t.Fatal(err)
				}
			}
			h := runHost(t, nativeHost(t), root, data)
			if info := h.op("health").Info; info["input_profile"] != want {
				t.Fatal(info)
			}
			if name == "legacy" {
				if _, err := os.Stat(dst); !os.IsNotExist(err) {
					t.Fatal("讀取時建立了新設定")
				}
			}
			switchSimplified(t, h, h.op("open").Session, true, name == "legacy" || name == "new")
			if name == "legacy" || name == "new" {
				if s, err := settings.Load(dst); err != nil || s.ActiveProfile().ID != want || !s.OutputSimplified {
					t.Fatal("新路徑未寫入或樣式改變", err)
				}
				if _, err := os.Stat(dst); err != nil {
					t.Fatal(err)
				}
			}
			h.op("drain")
			h.wait()
			if !bytes.Equal(dataRead(t, old, "settings.json"), original) {
				t.Fatal("舊設定被改寫")
			}
		})
	}
}

func switchSimplified(t *testing.T, h *ipcHost, id uint64, on, save bool) {
	t.Helper()
	req := proto.Request{Type: proto.OutputSimplified, On: on}
	r := exchange(t, h.c, ipc.Envelope{Op: "handle", Session: id, Req: &req})
	if !r.OK || r.Snapshot == nil || !r.Snapshot.Handled || len(r.Snapshot.Notices) != 1 || strings.Contains(r.Snapshot.Notices[0], "沒有存起來") == save {
		t.Fatalf("繁簡切換 %v %+v", save, r.Snapshot)
	}
	if info := h.op("health").Info; info["output_simplified"] != fmt.Sprint(on) {
		t.Fatal(info)
	}
}

// 每次真正切換都要寫入設定，另一個輸入框以及之後開啟的輸入框都使用同一個值。
func TestIPCHostSimplifiedAcrossSessions(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	path := hostSettings(t, root, nil)
	h := runHost(t, nativeHost(t), root, data)
	a, b := h.op("open"), h.op("open")
	if a.Info["output_simplified"] != "false" || b.Info["output_simplified"] != "false" {
		t.Fatal("預設應送出繁體")
	}
	for i, id := range []uint64{a.Session, b.Session, a.Session} {
		on := i != 1
		switchSimplified(t, h, id, on, true)
		report, err := settings.Read(path)
		if err != nil || report.Settings.OutputSimplified != on {
			t.Fatalf("第 %d 次切換後設定應為 %v，讀取結果 %+v %v", i+1, on, report, err)
		}
		if info := h.op("open").Info; info["output_simplified"] != fmt.Sprint(on) {
			t.Fatalf("第 %d 次切換後新輸入框的設定有誤 %+v", i+1, info)
		}
	}
	h.op("drain")
	h.wait()
}

func TestIPCHostSimplified(t *testing.T) {
	data, _ := dataFixture(t)
	bin := nativeHost(t)
	for _, tc := range []struct {
		name    string
		initial []byte
		save    bool
	}{
		{"fresh", nil, true},
		{"legacy", []byte(`{"selection":"statistical","candidate_layout":"grid","future":123456789012345678901234567890,"nested":{"unknown":[42,true]}}`), true},
		{"custom", profileData(t, "custom"), true},
		{"damaged", []byte("{"), false},
		{"newer", []byte(`{"schema":3,"unknown":true}`), false},
		{"largeSchema", []byte(`{"schema":18446744073709551615}`), false},
		{"ambiguous", []byte(`{"schema":2,"schema":3}`), false},
		{"unsupported", []byte(`{"input_profile":{"active":"0c","items":[]}}`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := hostDir(t)
			path := hostSettings(t, root, tc.initial)
			h := runHost(t, bin, root, data)
			first := h.op("open")
			switchSimplified(t, h, first.Session, false, tc.save)
			if tc.initial == nil {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("未變更卻寫入設定")
				}
			}
			switchSimplified(t, h, first.Session, true, tc.save)
			stored, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.save {
				report, err := settings.Read(path)
				if err != nil || report.ReadOnly || !report.Settings.OutputSimplified ||
					report.Settings.ProfileFingerprint() != first.Info["input_profile_fingerprint"] {
					t.Fatalf("讀回設定 %v %s", err, stored)
				}
				if tc.name == "legacy" && (!bytes.Contains(stored, []byte("123456789012345678901234567890")) || !bytes.Contains(stored, []byte("unknown"))) {
					t.Fatal("未知欄位變更", string(stored))
				}
				before, err := os.Stat(path)
				if err != nil || runtime.GOOS != "windows" && before.Mode().Perm() != 0600 {
					t.Fatal(before, err)
				}
				switchSimplified(t, h, first.Session, true, true)
				if st, err := os.Stat(path); err != nil || !os.SameFile(before, st) {
					t.Fatal("相同設定重寫檔案")
				}
			} else if !bytes.Equal(stored, tc.initial) {
				t.Fatal("覆寫受保護的設定檔")
			}
			h.op("drain")
			h.wait()
			next := runHost(t, bin, root, data)
			if info := next.op("health").Info; info["output_simplified"] != fmt.Sprint(tc.save) || info["input_profile_fingerprint"] != first.Info["input_profile_fingerprint"] {
				t.Fatal(info)
			}
			next.op("drain")
			next.wait()
		})
	}
}

func TestIPCHostSettingsLock(t *testing.T) {
	data, _ := dataFixture(t)
	root := hostDir(t)
	h := runHost(t, nativeHost(t), root, data)
	id := h.op("open").Session
	base := filepath.Dir(h.user)
	path := settings.Path(h.user)
	unlock, err := filelock.Acquire(base, settings.WriteLock)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	switchSimplified(t, h, id, true, false)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("取得鎖前就寫入")
	}
	hostSettings(t, root, profileData(t, "microsoft"))
	unlock()
	lock := filepath.Join(base, "update", settings.WriteLock)
	if err := os.WriteFile(lock, []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	switchSimplified(t, h, id, true, true)
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatal("未回收設定鎖")
	}
	if s, err := settings.Load(path); err != nil || !s.OutputSimplified || s.ActiveProfile().ID != "microsoft" {
		t.Fatal("未保留其他寫入者的變更", err)
	}
	h.op("drain")
	h.wait()
}

// #474：在其他平台設過六排，Linux 沿用同一份橫排設定，Tab 展開後仍照每頁個數。
// custom 是以微軟風格設定橫排、每頁 9 個、Tab 展開多排。
func TestIPCHostCandidateRowsByPlatform(t *testing.T) {
	root := hostDir(t)
	var profile map[string]any
	if err := json.Unmarshal(profileData(t, "custom"), &profile); err != nil {
		t.Fatal(err)
	}
	profile["candidate_rows"] = "6"
	raw, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	hostSettings(t, root, raw)
	h := runHost(t, nativeHost(t), root, sessionData(t, rowWords))
	open := h.op("open")
	rows, count := "6", 30
	if runtime.GOOS == "linux" {
		rows, count = "2", 9
	}
	if got := open.Info["candidate_rows"]; got != rows {
		t.Errorf("引擎回報 %s 排，應為 %s 排", got, rows)
	}
	if c := h.keys(open.Session, "g", "4", proto.KeyDown).Candidates; c == nil || c.Columns != 9 || len(c.Items) != 9 {
		t.Fatalf("橫排應顯示 9 個候選：%+v", c)
	}
	if c := h.keys(open.Session, proto.KeyTab).Candidates; c == nil || c.Columns != 5 || len(c.Items) != count {
		t.Errorf("按 Tab 後應顯示 %d 個候選：%+v", count, c)
	}
	h.keys(open.Session, proto.KeyEscape, proto.KeyEnter)
	h.op("drain")
	h.wait()
}
