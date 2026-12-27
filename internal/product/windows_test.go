package product

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const windowsShell = "../../platforms/windows/"

// rustHalf 是 Rust 檔裡這套產品會編進去的內容：拿掉標了另一套 cfg 的項目。
func rustHalf(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(windowsShell + name)
	if err != nil {
		t.Fatal(err)
	}
	other := `#[cfg(feature = "zigen")]`
	if Zigen {
		other = `#[cfg(not(feature = "zigen"))]`
	}
	var out []string
	skip, depth := false, 0
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if strings.TrimSpace(line) == other {
			skip = true
			continue
		}
		if !skip {
			out = append(out, line)
			continue
		}
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if end := strings.TrimSpace(line); depth == 0 && (strings.HasSuffix(end, ";") || strings.HasSuffix(end, "}")) {
			skip = false
		}
	}
	return strings.Join(out, "")
}

// Windows 外殼的名稱（common/src/product.rs）與識別碼（tsf 的 guids.rs、register.rs）要和 Go 的常數一致。
func TestWindowsHeaderMatchesGo(t *testing.T) {
	src, got := rustHalf(t, "common/src/product.rs"), map[string]string{}
	for _, m := range regexp.MustCompile(`pub const (\w+): (?:&str|PCWSTR) = (?:w!\()?(".*?")\)?;`).FindAllStringSubmatch(src, -1) {
		value, err := strconv.Unquote(m[2])
		if _, twice := got[m[1]]; err != nil || twice {
			t.Fatal(m[0], err)
		}
		got[m[1]] = value
	}
	for k, v := range map[string]string{"ID": ID, "NAME": Name, "DATA_DIR": WindowsData, "WINDOW": WindowsWindow, "UI_MUTEX": `Local\` + ID + "-ui"} {
		if got[k] != v {
			t.Errorf("product.rs 的 %s = %q，Go 是 %q", k, got[k], v)
		}
	}
	if WindowsPipe != `\\.\pipe\`+ID { // common/src/lib.rs 的 server_pipe
		t.Errorf("管道是 %q", WindowsPipe)
	}

	guids := map[string]string{}
	for _, m := range regexp.MustCompile(`pub const (CLSID_TIP|GUID_PROFILE\w*): GUID = GUID::from_u128\(0x(\w{8})_(\w{4})_(\w{4})_(\w{4})_(\w{12})\);`).
		FindAllStringSubmatch(rustHalf(t, "tsf/src/guids.rs"), -1) {
		guids[m[1]] = "{" + strings.ToUpper(strings.Join(m[2:], "-")) + "}"
	}
	if guids["CLSID_TIP"] != WindowsCLSID {
		t.Errorf("guids.rs 的 CLSID 是 %s，Go 是 %s", guids["CLSID_TIP"], WindowsCLSID)
	}
	// 只註冊這套的輸入法，名稱、順序與 Go 相同。
	profiles := regexp.MustCompile(`\((GUID_PROFILE\w*), "(.+?)", Kind::(\w+)\)`).FindAllStringSubmatch(rustHalf(t, "tsf/src/register.rs"), -1)
	if len(profiles) != len(InputMethods) {
		t.Fatalf("register.rs 註冊 %d 種，Go 有 %d 種：%q", len(profiles), len(InputMethods), profiles)
	}
	for i, m := range InputMethods {
		p := profiles[i]
		if guids[p[1]] != m.TSF || p[2] != m.Name || strings.ToLower(p[3]) != m.Kind {
			t.Errorf("register.rs 的 %q 是 %s，Go 是 %+v", p[1:], guids[p[1]], m)
		}
	}
}

// kind.rs 照種類給的字、圖示與沒有碼表時的提示要和 Go 相同；圖示索引是 build.rs 連入 DLL 的順序，0 是品牌圖示。
func TestWindowsKindsMatchGo(t *testing.T) {
	kinds, build := rustHalf(t, "tsf/src/kind.rs"), rustHalf(t, "tsf/build.rs")
	icons := regexp.MustCompile(`"\.\./(?:\.\./settings/)?icons/([\w/]+)\.ico"`).FindAllStringSubmatch(build, -1)
	for _, m := range InputMethods {
		arm := func(value string) bool {
			return strings.Contains(strings.ToLower(kinds), "kind::"+m.Kind+" => "+value+",")
		}
		if !arm(`"` + m.Symbol + `"`) {
			t.Errorf("kind.rs 的 %s 不是「%s」", m.Kind, m.Symbol)
		}
		if (m.Table || m.Kind == "dayi") != strings.Contains(kinds, `"`+m.NoTable()+`"`) { // kind.rs 自己的測試寫著全文
			t.Errorf("kind.rs 要不要有「%s」：%v", m.NoTable(), m.Table)
		}
		icon := 0
		if Zigen {
			icon = slices.IndexFunc(icons, func(i []string) bool { return i[1] == m.Kind })
		}
		if icon < 0 || !arm(strconv.Itoa(icon)) {
			t.Errorf("%s 的圖示在 build.rs 的索引是 %d，kind.rs 不是", m.Kind, icon)
		}
	}
}
