//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// #191 發版前 code review：工作階段只給使用者名稱，SID 由名稱查回；查回的必須是 token 上的那個 SID，比對才成立。
func TestAccountSIDFromNameMatchesToken(t *testing.T) {
	process, err := processUser()
	if err != nil {
		t.Fatal(err)
	}
	if want, err := processUserSID(); err != nil || !strings.EqualFold(process.sid, want) {
		t.Fatalf("processUser 的 SID %q，token 是 %q（%v）", process.sid, want, err)
	}
	sid, name := process.sid, process.name
	if name == "" {
		t.Fatal("查不到這個程序的帳號名稱")
	}
	if got := accountSID(name); !strings.EqualFold(got, sid) {
		t.Fatalf("accountSID(%q) = %q，token 是 %q", name, got, sid)
	}
	if got := accountSID(`no-such-user-0c-191`); got != "" {
		t.Fatalf("不存在的帳號應查不到，得到 %q", got)
	}
	if !ownsDesktop(account{sid: sid}, account{sid: accountSID(name), name: name}, nil, true) {
		t.Fatal("同一位使用者要判成工作階段的使用者")
	}
}

// #191 第三輪 code review：工作階段使用者的 SID 取自桌面 shell 的擁有者（WTSEnumerateProcessesEx），不靠名稱。
// 查到的這個程序的 SID 要是 token 上的；有桌面 shell 時查得到它的擁有者，沒有（SSH、session 0）時為空，退回以名稱查。
func TestSessionProcessSIDMatchesToken(t *testing.T) {
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		t.Fatal(err)
	}
	process, err := processUser()
	if err != nil {
		t.Fatal(err)
	}
	if got := sessionProcessSID(session, uint32(os.Getpid())); !strings.EqualFold(got, process.sid) {
		t.Fatalf("sessionProcessSID = %q，token 是 %q", got, process.sid)
	}
	if got := sessionProcessSID(session+1, uint32(os.Getpid())); got != "" {
		t.Fatalf("別的工作階段裡沒有這個程序，得到 %q", got)
	}
	shell := shellUserSID(session)
	if windows.GetShellWindow() == 0 {
		if shell != "" {
			t.Fatalf("沒有桌面 shell 卻查到 %q", shell)
		}
		t.Log("沒有桌面 shell（SSH、session 0）：不驗 shell 擁有者")
		return
	}
	if shell == "" {
		t.Fatal("有桌面 shell 卻查不到它的擁有者")
	}
	t.Logf("桌面 shell 的擁有者 %s，這個程序 %s", shell, process.sid)
}

// #433：讀這個帳號真正的語言清單（只讀）。
func TestEnabledTipsReadsTheAccountList(t *testing.T) {
	enabled, err := (windowsTips{}).enabled()
	if err != nil {
		t.Fatal(err)
	}
	t.Log("清單裡的靈犀：", enabled)
	if ok, err := (windowsTips{}).registered("{00000000-0000-0000-0000-000000000000}"); err != nil || ok {
		t.Fatalf("沒有註冊的 profile：%v %v", ok, err)
	}
}

func testProfileKeys(t *testing.T) (string, func(string, ...string) registry.Key) {
	t.Helper()
	path := fmt.Sprintf(`Software\0c-test-%d`, os.Getpid())
	write := func(sub string, names ...string) registry.Key {
		t.Helper()
		key, _, err := registry.CreateKey(registry.CURRENT_USER, path+sub, registry.ALL_ACCESS)
		if err != nil {
			t.Fatal(err)
		}
		for i, name := range names {
			if err := key.SetDWordValue(name, uint32(i+1)); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { key.Close(); registry.DeleteKey(registry.CURRENT_USER, path+sub) })
		return key
	}
	return path, write
}

// Windows 11 的 Languages 可以是 zh-TW，但 Get-WinUserLanguageList 與 InstallLayoutOrTip 用的是 zh-Hant-TW。
// 即使短名稱的子機碼也有資料，Windows 也只看完整名稱。香港、澳門相同。
func TestTraditionalChineseKeyboardKeys(t *testing.T) {
	const added = "{11111111-0000-0000-0000-00000000000A}"
	const stale = "{22222222-0000-0000-0000-00000000000B}"
	for tag, key := range map[string]string{"zh-TW": "zh-Hant-TW", "zh-hk": "zh-Hant-HK", "ZH-MO": "zh-Hant-MO"} {
		t.Run(tag, func(t *testing.T) {
			path, write := testProfileKeys(t)
			root := write("")
			if err := root.SetStringsValue("Languages", []string{"en-US", tag}); err != nil {
				t.Fatal(err)
			}
			write(`\en-US`, "0409:00000409")
			write(`\`+tag, inputTip(stale), microsoftBopomofo)
			write(`\`+key, inputTip(added))
			if got, err := enabledIn(registry.CURRENT_USER, path); err != nil || len(got) != 1 || !got[added] {
				t.Errorf("應該只讀取 %s 的輸入法，得到 %v %v", key, got, err)
			}
			if alone, err := aloneIn(registry.CURRENT_USER, path, map[string]bool{added: true}); err != nil || !alone {
				t.Errorf("%s 的最後一個鍵盤沒有受到保護：%v %v", key, alone, err)
			}
		})
	}
}

// 語言清單的格式：只算列在 Languages 的語言，別的輸入法不算；沒有清單時回報錯誤，不當成都沒加入。
func TestEnabledInUserProfile(t *testing.T) {
	path, write := testProfileKeys(t)
	if _, err := enabledIn(registry.CURRENT_USER, path); err == nil {
		t.Fatal("沒有清單時要回報錯誤")
	}
	root := write("")
	if _, err := enabledIn(registry.CURRENT_USER, path); err == nil {
		t.Fatal("沒有 Languages 時要回報錯誤")
	}
	if err := root.SetStringsValue("Languages", []string{"en-US", "zh-Hant-TW"}); err != nil {
		t.Fatal(err)
	}
	const added, lower, elsewhere = "{11111111-0000-0000-0000-00000000000A}", "{22222222-0000-0000-0000-00000000000B}", "{33333333-0000-0000-0000-00000000000C}"
	write(`\zh-Hant-TW`, "CachedLanguageName", "0404:{B115690A-EA02-48D5-A231-E3578D2FDF80}{B2F9C502-1742-11D4-9790-0080C882687E}",
		inputTip(added), strings.ToLower(inputTip(lower)))
	write(`\ja`, inputTip(elsewhere)) // 不在 Languages 裡
	got, err := enabledIn(registry.CURRENT_USER, path)
	if err != nil || len(got) != 2 || !got[added] || !got[lower] {
		t.Fatalf("得到 %v %v", got, err)
	}
	own := map[string]bool{added: true, lower: true}
	if alone, err := aloneIn(registry.CURRENT_USER, path, own); err != nil || alone {
		t.Fatalf("還有微軟注音，不算只剩靈犀：%v %v", alone, err)
	}
	write(`\en-US`, "0409:00000409", inputTip(added)) // 別的語言有鍵盤，不影響中文只剩靈犀
	key, err := registry.OpenKey(registry.CURRENT_USER, path+`\zh-Hant-TW`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	if err := key.DeleteValue(microsoftBopomofo); err != nil {
		t.Fatal(err)
	}
	if alone, err := aloneIn(registry.CURRENT_USER, path, own); err != nil || !alone {
		t.Fatalf("中文只剩靈犀，拿掉會連語言一起消失：%v %v", alone, err)
	}
	if alone, err := aloneIn(registry.CURRENT_USER, path, map[string]bool{added: true}); err != nil || alone {
		t.Fatalf("只拿掉一種，另一種還在：%v %v", alone, err)
	}

	// 預設輸入法：指向靈犀的清掉，別家的與沒設定的不動。
	const override = "InputMethodOverride"
	for _, x := range []struct {
		value, tip string
		keep       bool
	}{
		{microsoftBopomofo, inputTip(""), true},
		{strings.ToLower(inputTip(added)), inputTip(lower), true},
		{strings.ToLower(inputTip(added)), inputTip(added), false},
		{strings.ToLower(inputTip(added)), inputTip(""), false},
	} {
		if err := root.SetStringValue(override, x.value); err != nil {
			t.Fatal(err)
		}
		if err := forgetDefaultIn(registry.CURRENT_USER, path, x.tip); err != nil {
			t.Fatal(err)
		}
		if _, _, err := root.GetStringValue(override); (err == nil) != x.keep {
			t.Fatalf("%s：應保留 %v，得到 %v", x.value, x.keep, err)
		}
	}
	if err := forgetDefaultIn(registry.CURRENT_USER, path, inputTip("")); err != nil {
		t.Fatalf("沒有設定預設輸入法時不算錯：%v", err)
	}
}
