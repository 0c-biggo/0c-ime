//go:build linux && zigen

package main

import (
	"encoding/xml"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/godbus/dbus/v5"
)

// 引擎開不了倉頡（舊引擎忽略 kind、開成注音；或資料包沒有詞庫、open 失敗）時按鍵一律放行、頂列寫「無法使用」，
// 不會用注音代打，也不必每個按鍵都再問；引擎換成支援的之後自己恢復。
func TestZigenKindUnavailable(t *testing.T) {
	for name, refuse := range map[string]struct {
		reply ipc.Reply
		want  []string
	}{
		"舊引擎":  {ipc.Reply{OK: true, Session: 7, Info: map[string]string{}}, []string{"open cangjie", "close"}},
		"缺少詞庫": {ipc.Reply{Error: "缺少倉頡詞庫"}, []string{"open cangjie"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, rec, sock := newTestEngine(t)
			svc := &service{signal: rec.emit, client: &client{socket: sock, server: "/bin/false"}, engines: map[dbus.ObjectPath]*engine{}}
			path, err := svc.createEngine("0c-cangjie")
			if err != nil {
				t.Fatal(err)
			}
			e := svc.engines[path]
			svc.focused = e
			ops, _ := kindServer(t, sock, refuse.reply)
			if e.processKey('a', 0, 0) || e.processKey('b', 0, 0) || e.processKey(keySpace, 0, maskShift) {
				t.Fatal("引擎開不了倉頡時按鍵應交還應用程式")
			}
			sig := rec.take()
			if p, ok := propertyUpdate(sig, propInputMode); !ok || variantText(t, p.Label) != "倉頡無法使用" || len(sig) != 1 {
				t.Fatalf("應該只更新一次頂列為「無法使用」：%+v", sig)
			}
			if got := ops(); !reflect.DeepEqual(got, refuse.want) {
				t.Fatalf("引擎收到 %q，應為 %q", got, refuse.want)
			}
			ops, _ = kindServer(t, sock, ipc.Reply{OK: true, Session: 8, Info: map[string]string{"input_kind": "cangjie"}})
			if !e.processKey('a', 0, 0) || e.preedit != "日" {
				t.Fatalf("引擎換成支援倉頡的之後應恢復：組字 %q", e.preedit)
			}
			if p, ok := propertyUpdate(rec.take(), propInputMode); !ok || variantText(t, p.Label) != "倉頡（右 Shift 切換英文）" {
				t.Fatalf("頂列應恢復：%+v %v", p, ok)
			}
			if got := ops(); !reflect.DeepEqual(got, []string{"open cangjie", "key a"}) {
				t.Fatalf("新引擎收到 %q", got)
			}
		})
	}
}

// 沒有碼表的靈米與自訂碼表：按鍵放行，頂列寫要去哪裡匯入；輸入框旁每次切過來說明一次，過一會兒收掉。
func TestZigenNoTable(t *testing.T) {
	old := noticeFor
	noticeFor = 50 * time.Millisecond
	defer func() { noticeFor = old }()
	for engineName, want := range map[string]string{
		"0c-dayi":   "靈犀大易沒有可用的碼表，請到「靈犀字根設定」下載",
		"0c-lingmi": "靈米沒有可用的碼表，請到「靈犀字根設定」匯入",
		"0c-table":  "靈犀自訂碼表沒有可用的碼表，請到「靈犀字根設定」匯入",
	} {
		t.Run(engineName, func(t *testing.T) {
			_, rec, sock := newTestEngine(t)
			svc := &service{signal: rec.emit, client: &client{socket: sock, server: "/bin/false"}, engines: map[dbus.ObjectPath]*engine{}}
			path, err := svc.createEngine(engineName)
			if err != nil {
				t.Fatal(err)
			}
			e := svc.engines[path]
			svc.focused = e
			kindServer(t, sock, ipc.Reply{Error: "沒有碼表"})
			notices := func() (shown []string) {
				for _, s := range rec.take() {
					if s.name == "UpdateAuxiliaryText" {
						text, _ := textOf(s.args[0].(dbus.Variant))
						shown = append(shown, text)
					} else if s.name == "CommitText" || s.name == "UpdateLookupTable" {
						t.Errorf("不該送出 %+v", s)
					}
				}
				return shown
			}
			press := func() {
				t.Helper()
				svc.mu.Lock()
				defer svc.mu.Unlock()
				if e.processKey('a', 0, 0) || e.processKey(keySpace, 0, 0) {
					t.Fatal("沒有碼表時按鍵應交還應用程式")
				}
			}
			press()
			if p := e.modeProperty(); p.symbol != "！" || p.label != want {
				t.Fatalf("頂列：%+v", p)
			}
			if got := notices(); !reflect.DeepEqual(got, []string{want}) {
				t.Fatalf("說明：%q", got)
			}
			time.Sleep(4 * noticeFor)
			press()
			svc.mu.Lock()
			if got := notices(); !reflect.DeepEqual(got, []string{""}) {
				t.Fatalf("說明應收掉而且不再出現：%q", got)
			}
			e.enable()
			svc.mu.Unlock()
			press()
			if got := notices(); !reflect.DeepEqual(got, []string{want}) {
				t.Fatalf("再切過來應再說明一次：%q", got)
			}
		})
	}
}

// 元件檔列出六種。IBus 自己的面板第一次啟動時會加入 rank 大於 0 的 engine；後來新增的四種不能跟著進去。
func TestZigenComponentEngines(t *testing.T) {
	var got struct {
		Engines []struct {
			Name     string `xml:"name"`
			LongName string `xml:"longname"`
			Symbol   string `xml:"symbol"`
			Icon     string `xml:"icon"`
			Rank     int    `xml:"rank"`
		} `xml:"engines>engine"`
	}
	if err := xml.Unmarshal([]byte(componentXML("/x/0c-zigen-ibus", "/i", "/x/0c-zigen-update")), &got); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range got.Engines {
		lines = append(lines, fmt.Sprint(e.Name, e.LongName, e.Symbol, e.Icon, e.Rank))
	}
	want := []string{"0c-cangjie靈犀倉頡倉/i/0c-zigen-cangjie.svg80", "0c-quick靈犀速成速/i/0c-zigen-quick.svg80",
		"0c-array靈犀行列列/i/0c-zigen-array.svg0", "0c-dayi靈犀大易易/i/0c-zigen-dayi.svg0",
		"0c-lingmi靈米米/i/0c-zigen-lingmi.svg0", "0c-table靈犀自訂碼表自/i/0c-zigen-table.svg0"}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("%q", lines)
	}
}

// 0c-update input-methods 的查詢與加入：只加指定的 engine，已有就不動；沒有桌面清單時看 IBus 自己的清單並印出說明。
func TestZigenSourceCommand(t *testing.T) {
	_, log := x11Desktop(t, "ubuntu:GNOME")
	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		if err := sourceCommand(args, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := run("sources"); got != "" {
		t.Errorf("還沒加入：%q", got)
	}
	for range 2 {
		if got := run("add-source", "0c-cangjie"); got != "" {
			t.Errorf("GNOME 不需要另外說明：%q", got)
		}
	}
	if got := sources(t, log, gnomeSources); got != "[('xkb', 'us'), ('ibus', '0c-cangjie')]" {
		t.Errorf("輸入來源 = %s", got)
	}
	if got := run("sources"); got != "0c-cangjie\n" {
		t.Errorf("sources = %q", got)
	}
	if err := sourceCommand([]string{"add-source", "chewing"}, os.Stdout); err == nil {
		t.Error("只加靈犀的 engine")
	}

	t.Setenv("XDG_CURRENT_DESKTOP", "MATE")
	os.WriteFile(log+"."+preloadSchema, []byte("['xkb:us::eng', '0c-quick']\n"), 0o644)
	if got := run("sources"); got != "0c-quick\n" {
		t.Errorf("IBus 偏好設定的清單 = %q", got)
	}
	if got := run("add-source", "0c-quick"); got != "" {
		t.Errorf("已在清單：%q", got)
	}
	if got := run("add-source", "0c-cangjie"); !strings.Contains(got, "靈犀倉頡") {
		t.Errorf("說明 = %q", got)
	}
}

// 移除只拿掉指定的 engine，順序與其他輸入來源不動，不留空清單；已經不在時不動。沒有桌面清單時改 IBus 自己的清單。
func TestZigenRemoveSource(t *testing.T) {
	_, log := x11Desktop(t, "ubuntu:GNOME")
	for _, c := range []struct{ desktop, schema, before, after string }{
		{"ubuntu:GNOME", gnomeSources, "[('xkb', 'us'), ('ibus', '0c-lingmi'), ('ibus', '0c-table'), ('ibus', '0c')]", "[('xkb', 'us'), ('ibus', '0c-table'), ('ibus', '0c')]"},
		{"ubuntu:GNOME", gnomeSources, "[('ibus', '0c-lingmi'), ('xkb', 'tw')]", "[('xkb', 'tw')]"},
		{"ubuntu:GNOME", gnomeSources, "[('ibus', '0c-lingmi')]", "[('xkb', 'us')]"},
		{"X-Cinnamon", cinnamonSources, "[('xkb', 'us'), ('ibus', '0c-lingmi')]", "[('xkb', 'us')]"},
		{"MATE", preloadSchema, "['xkb:tw::zho', '0c-quick', '0c-lingmi']", "['xkb:tw::zho', '0c-quick']"},
		{"MATE", preloadSchema, "['0c-lingmi']", "['xkb:us::eng']"},
	} {
		t.Setenv("XDG_CURRENT_DESKTOP", c.desktop)
		os.WriteFile(log+"."+c.schema, []byte(c.before+"\n"), 0o644)
		for range 2 {
			var out strings.Builder
			if err := sourceCommand([]string{"remove-source", "0c-lingmi"}, &out); err != nil || out.String() != "" {
				t.Fatal(err, out.String())
			}
			if got := sources(t, log, c.schema); got != c.after {
				t.Errorf("%s 的 %s 移除後 = %s，要 %s", c.desktop, c.before, got, c.after)
			}
		}
		if got := calls(t, log); strings.Count(got, "gsettings set") != 1 {
			t.Errorf("已經不在清單時不該再寫：\n%s", got)
		}
	}
	if err := sourceCommand([]string{"remove-source", "0c"}, os.Stdout); err == nil {
		t.Error("只移除自己的 engine")
	}
}

// 靈犀注音的引擎也在早期版本的位置聽；接過去的話，倉頡、速成會顯示「無法使用」。
func TestZigenConnectsOnlyToItsEngine(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if c := newClient(); c.legacy != "" || !strings.HasSuffix(c.socket, "/0c-zigen/0c-zigen.sock") {
		t.Errorf("引擎連線是 %q、%q", c.socket, c.legacy)
	}
}
