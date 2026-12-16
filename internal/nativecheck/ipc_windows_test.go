//go:build (nativecheck || nativegolden) && windows

package nativecheck

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/0c-biggo/0c-ime/internal/settings"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func prepareHost(cmd *exec.Cmd) {
	// CTRL_BREAK_EVENT 只能送給這次測試啟動的程序群組。
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

// 以舊服務的 SDDL 實際建立 Go 端點，兩邊讀取系統套用後的 ACL 和完整性標籤。
func TestIPCPipeAccess(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := dataFixture(t)
	p := startIPC(t, data, 0)
	path := ipcName(p.root, "reference")
	sddl := "D:P(A;;GA;;;" + u.Uid + ")(A;;GRGW;;;S-1-15-2-1)(A;;GRGW;;;S-1-15-2-2)S:(ML;;NW;;;LW)"
	ln, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: sddl})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	defer func() { ln.Close(); <-done }()
	go func() {
		defer close(done)
		c, err := ln.Accept()
		if err == nil {
			defer c.Close()
			c.Read(make([]byte, 1))
		}
	}()
	security := func(path string) string {
		t.Helper()
		c := p.dial(path)
		defer c.Close()
		handle := windows.Handle(c.(interface{ Fd() uintptr }).Fd())
		sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.LABEL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return sd.String()
	}
	want := security(path)
	if !strings.Contains(want, u.Uid) || !strings.Contains(want, "S-1-15-2-2") {
		t.Fatal("未取得管道權限")
	}
	for _, path := range []string{p.current, p.legacy} {
		if got := security(path); got != want {
			t.Fatalf("權限不同 Go %s C %s", want, got)
		}
	}
	p.call(p.dial(p.current), "drain")
	p.wait()
}

// 一個慢速用戶端只送出半個標頭，其他連線仍可各自輸入，最後交接要能取消所有讀取。
func TestIPCPipeClients(t *testing.T) {
	data, _ := dataFixture(t)
	p := startIPC(t, data, 0)
	var clients []net.Conn
	for i := 0; i < 96; i++ {
		c := p.dial([]string{p.current, p.legacy}[i%2])
		clients = append(clients, c)
		if i == 0 {
			if _, err := c.Write([]byte{32, 0}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if got := p.call(c, "open").Session; got != uint64(i) {
			t.Fatalf("輸入框 %d 取得 %d", i, got)
		}
	}
	for i := len(clients) - 1; i > 0; i-- {
		if got := p.typeAt(clients[i], uint64(i), "ji3\n").Commit; got != "我" {
			t.Fatal(got)
		}
	}
	if h := p.call(clients[1], "health").Info; h["connections"] != "96" || h["sessions"] != "95" {
		t.Fatal(h)
	}
	p.call(clients[1], "drain")
	if got := p.wait(); got != "95 0 0" {
		t.Fatal(got)
	}
}

// 確認引擎未載入視窗模組。
// 實際登出時的控制事件仍須在桌面驗證。
func TestIPCHostConsole(t *testing.T) {
	data, _ := dataFixture(t)
	h := runHost(t, nativeHost(t), hostDir(t), data)
	h.op("health")
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE, uint32(h.cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snap)
	var entry windows.ModuleEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Module32First(snap, &entry); err == nil; err = windows.Module32Next(snap, &entry) {
		switch name := strings.ToLower(windows.UTF16ToString(entry.Module[:])); name {
		case "user32.dll", "gdi32.dll":
			t.Fatalf("引擎意外載入 %s", name)
		}
	}
	if err != windows.ERROR_NO_MORE_FILES {
		t.Fatal(err)
	}
	h.op("drain")
	h.wait()
}

func TestIPCHostControlEvent(t *testing.T) {
	data, _ := dataFixture(t)
	h := runHost(t, nativeHost(t), hostDir(t), data)
	if h.keys(h.op("open").Session, "j", "i", "3", "Enter").Commit != "我" {
		t.Fatal("未提交")
	}
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(h.cmd.Process.Pid)); err != nil {
		h.op("drain")
		h.wait()
		if err == windows.ERROR_INVALID_HANDLE {
			t.Skip("測試程序沒有主控台")
		}
		t.Fatal(err)
	}
	h.wait()
	if !ipcLearned(t, h.user) {
		t.Fatal("控制事件結束未存檔")
	}
}

// #206：只有舊的平面設定第一次啟動會把 right 換成 both。測試既有設定與首次啟動後自己改回 right。
func TestIPCWindowsShiftMigration(t *testing.T) {
	data, _ := dataFixture(t)
	bin := nativeHost(t)
	for _, tc := range []struct {
		name, input   string
		migrate, mark bool
	}{
		{"new", "", false, true},
		{"legacy", `{"toggle_key":"right","unknown":18446744073709551617,"left_shift":false}`, true, true},
		{"oldFlag", `{"left_shift":false}`, false, true},
		{"left", `{"toggle_key":"left"}`, false, true},
		{"future", `{"schema":99,"toggle_key":"right"}`, false, true},
		{"broken", `{"toggle_key":`, false, false},
		{"profile", string(profileData(t, "microsoft")), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := hostDir(t)
			var raw []byte
			if tc.input != "" {
				raw = []byte(tc.input)
			}
			path := hostSettings(t, root, raw)
			h := runHost(t, bin, root, data)
			r := h.op("health")
			h.op("drain")
			h.wait()
			marker, err := os.ReadFile(settings.BothShiftMarker(path))
			if tc.mark && (err != nil || string(marker) != "206\n") || !tc.mark && !os.IsNotExist(err) {
				t.Fatalf("%s marker=%q err=%v", bin, marker, err)
			}
			got, err := os.ReadFile(path)
			if tc.input == "" {
				if !os.IsNotExist(err) {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !tc.migrate {
				if string(got) != tc.input {
					t.Fatalf("%s changed %s", bin, got)
				}
				return
			}
			expected := `{"toggle_key":"both","unknown":18446744073709551617,"left_shift":true}`
			var out bytes.Buffer
			if err := json.Compact(&out, got); err != nil || out.String() != expected || r.Info["toggle_key"] != "both" {
				t.Fatalf("%s got %s (%v)", bin, got, err)
			}
			hostSettings(t, root, []byte(tc.input))
			again := runHost(t, bin, root, data)
			if got := again.op("health").Info["toggle_key"]; got != "right" {
				t.Fatalf("%s changed explicit right to %q", bin, got)
			}
			again.op("drain")
			again.wait()
		})
	}
}

// 一般建置即使遇到無效的同步控制檔，也不應讀取或刪除它。
func TestIPCWindowsNoSync(t *testing.T) {
	data, _ := dataFixture(t)
	h := newHost(t, hostDir(t), data)
	dir := filepath.Join(filepath.Dir(h.user), "e2e-sync")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	dataWrite(t, dir, "settings_loaded.json", []byte("invalid"))
	h.start(nativeHost(t), h.args()...)
	h.op("drain")
	h.wait()
	if b, err := os.ReadFile(filepath.Join(dir, "settings_loaded.json")); err != nil || string(b) != "invalid" {
		t.Fatalf("控制檔已改變 %q %v", b, err)
	}
}

func TestIPCWindowsUpdateSync(t *testing.T) {
	bin := os.Getenv("ZC_NATIVE_E2E_BIN")
	if bin == "" {
		t.Skip("另指定 --e2etest 套件的 0c-server.exe")
	}
	data, _ := dataFixture(t)
	t.Run("preserveEvidence", func(t *testing.T) {
		h := newHost(t, hostDir(t), data)
		dir := filepath.Join(filepath.Dir(h.user), "e2e-sync")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		const ready = "settings_loaded.repeat.ready.json"
		dataWrite(t, dir, ready, []byte("previous"))
		dataWrite(t, dir, "settings_loaded.json", []byte(`{"run":"repeat","timeout_ms":5000}`))
		dataWrite(t, dir, "settings_loaded.repeat.release", []byte("repeat"))
		h.launch(bin, h.args()...)
		select {
		case <-h.done:
			if h.err == nil || !strings.Contains(h.log.String(), "settings_loaded") {
				t.Fatalf("未拒絕重複的就緒紀錄 %v %s", h.err, h.log.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("重複的同步點未中止啟動")
		}
		if b, err := os.ReadFile(filepath.Join(dir, ready)); err != nil || string(b) != "previous" {
			t.Fatalf("舊的就緒紀錄已改變 %q %v", b, err)
		}
	})
	for _, timeout := range []bool{false, true} {
		name := "release"
		if timeout {
			name = "timeout"
		}
		t.Run(name, func(t *testing.T) {
			h := newHost(t, hostDir(t), data)
			dir := filepath.Join(filepath.Dir(h.user), "e2e-sync")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for _, point := range []string{"settings_loaded", "writer_ready", "writer_saved"} {
				config := `{"run":"fixture","timeout_ms":5000}`
				if timeout && point == "writer_saved" {
					config = `{"run":"fixture","timeout_ms":150}`
					dataWrite(t, dir, point+".fixture.release", []byte("wrong"))
				}
				dataWrite(t, dir, point+".json", []byte(config))
			}
			ready := func(point string) {
				t.Helper()
				var row struct {
					Run, Point string
					PID        int
					UTC        time.Time
				}
				for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					b, err := os.ReadFile(filepath.Join(dir, point+".fixture.ready.json"))
					if err == nil && json.Unmarshal(b, &row) == nil {
						break
					}
					select {
					case <-h.done:
						t.Fatalf("%s 前服務已結束 %v %s", point, h.err, h.log.String())
					default:
					}
					if time.Now().After(end) {
						t.Fatalf("%s 未就緒 %q %v", point, b, err)
					}
				}
				if row.Run != "fixture" || row.Point != point || row.PID != h.cmd.Process.Pid || row.UTC.IsZero() {
					t.Fatalf("%s 就緒紀錄不符 %+v", point, row)
				}
				if _, err := os.Stat(filepath.Join(dir, point+".json")); !os.IsNotExist(err) {
					t.Fatalf("%s 控制檔未消耗 %v", point, err)
				}
			}
			release := func(point string) { dataWrite(t, dir, point+".fixture.release", []byte("fixture")) }
			h.launch(bin, h.args()...)
			ready("settings_loaded")
			(&ipcProbe{T: t}).endpoint(h.current, false)
			release("settings_loaded")
			ready("writer_ready")
			(&ipcProbe{T: t}).endpoint(h.current, true)
			release("writer_ready")
			h.connect()
			if got, want := h.op("health").Info["version"], os.Getenv("ZC_NATIVE_E2E_VERSION"); want != "" && got != want {
				t.Fatalf("引擎版本 %q，預期 %q", got, want)
			}
			if h.keys(h.op("open").Session, "j", "i", "3", "Enter").Commit != "我" {
				t.Fatal("未提交")
			}
			h.op("drain")
			ready("writer_saved")
			if !ipcLearned(t, h.user) {
				t.Fatal("交接前未存檔")
			}
			if timeout {
				h.c.Close()
				h.connect()
				if h.op("open").Session == 0 {
					t.Fatal("交接失敗後未恢復服務")
				}
				h.op("drain")
			} else {
				release("writer_saved")
			}
			h.wait()
		})
	}
}
