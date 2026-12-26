package product

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// platforms/macos 裡寫著識別碼的檔案：Swift 的 Product.swift、Makefile 與各份 plist，都要和這裡的常數一致。
const macDir = "../../platforms/macos"

// macRes 是這套產品的 plist 與字串檔所在的目錄（Makefile 的 RES）。
func macRes(zigen bool) string {
	if zigen {
		return filepath.Join(macDir, "zigen")
	}
	return macDir
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ourHalf 取出 #if／ifeq 兩個分支裡屬於這套產品的一半。
func ourHalf(t *testing.T, text, begin, middle, end string) string {
	t.Helper()
	_, rest, ok := strings.Cut(text, begin)
	zigen, rest, ok2 := strings.Cut(rest, middle)
	zhuyin, _, ok3 := strings.Cut(rest, end)
	if !ok || !ok2 || !ok3 {
		t.Fatalf("找不到 %q、%q、%q", begin, middle, end)
	}
	if Zigen {
		return zigen
	}
	return zhuyin
}

func TestSwiftMatchesGo(t *testing.T) {
	half := ourHalf(t, readFile(t, filepath.Join(macDir, "Sources/Product.swift")), "#if ZIGEN", "#else", "#endif")
	var kinds []string
	for _, m := range InputMethods {
		kinds = append(kinds, `"`+m.Kind+`"`)
	}
	want := map[string]string{
		"id": ID, "name": Name, "settings": Settings, "bundle": MacBundle, "legacyBundle": MacLegacyBundle,
		"data": MacData, "caches": MacCaches, "agent": MacAgent,
	}
	for k, v := range want {
		want[k] = `"` + v + `"`
	}
	want["methods"] = "[" + strings.Join(kinds, ", ") + "]"
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^    static let (\w+) = ("[^"]*"|\[[^\]]*\])`).FindAllStringSubmatch(half, -1) {
		got[m[1]] = m[2]
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Product.swift 是 %v\nGo 是 %v", got, want)
	}
	noTable := strings.ReplaceAll(InputMethod{}.NoTable(), Settings, `\(Product.settings)`)
	if !strings.Contains(readFile(t, filepath.Join(macDir, "Sources/InputKind.swift")), `"`+noTable+`"`) {
		t.Errorf("InputKind.swift 沒有這一句：%s", noTable)
	}
}

func TestMacPropertyListsMatchGo(t *testing.T) {
	res := macRes(Zigen)
	info := plist(t, filepath.Join(res, "Info.plist"))
	for k, v := range map[string]any{
		"CFBundleIdentifier": MacBundle, "TISInputSourceID": MacBundle, "InputMethodConnectionName": MacBundle + "_Connection",
		"CFBundleExecutable": ID, "CFBundleDisplayName": ID, "CFBundleName": Name,
	} {
		if info[k] != v {
			t.Errorf("Info.plist 的 %s 是 %v，應為 %v", k, info[k], v)
		}
	}
	var modes []any
	names := map[string]string{"CFBundleDisplayName": Name, "CFBundleName": Name}
	dict := info["ComponentInputModeDict"].(map[string]any)
	list := dict["tsInputModeListKey"].(map[string]any)
	for _, m := range InputMethods {
		modes = append(modes, m.MacMode())
		names[m.MacMode()] = m.Name
		mode, _ := list[m.MacMode()].(map[string]any)
		// 只有一種輸入法時預設啟用（安裝時允許一次就好）；要使用者自己選的不能預設啟用。
		if mode["TISInputSourceID"] != m.MacMode() || mode["tsInputModeDefaultStateKey"] != (len(InputMethods) == 1) {
			t.Errorf("Info.plist 的 %s：%v", m.MacMode(), mode)
		}
		if _, err := os.Stat(filepath.Join(macDir, "Icon", mode["tsInputModeMenuIconFileKey"].(string))); err != nil {
			t.Error(err)
		}
	}
	if len(list) != len(modes) || !reflect.DeepEqual(dict["tsVisibleInputModeOrderedArrayKey"], modes) {
		t.Errorf("Info.plist 的模式是 %v，應為 %v", dict["tsVisibleInputModeOrderedArrayKey"], modes)
	}
	for _, lang := range []string{"en", "zh_TW"} {
		got := map[string]string{}
		text := readFile(t, filepath.Join(res, "Resources", lang+".lproj/InfoPlist.strings"))
		for _, m := range regexp.MustCompile(`(?m)^"([^"]+)" = "([^"]+)";$`).FindAllStringSubmatch(text, -1) {
			got[m[1]] = m[2]
		}
		if !reflect.DeepEqual(got, names) {
			t.Errorf("%s 的名稱是 %v，應為 %v", lang, got, names)
		}
	}
	agent := plist(t, filepath.Join(res, "UpdateAgent.plist"))
	if agent["Label"] != MacAgent || agent["BundleProgram"] != "Contents/MacOS/"+ID+"-update" ||
		!reflect.DeepEqual(agent["AssociatedBundleIdentifiers"], []any{MacBundle}) {
		t.Errorf("UpdateAgent.plist：%v", agent)
	}
	launcher := plist(t, filepath.Join(res, "SettingsLauncher/Info.plist"))
	if launcher["CFBundleIdentifier"] != MacLauncher || launcher["CFBundleExecutable"] != ID+"-settings-launcher" ||
		launcher["CFBundleDisplayName"] != Settings+"（0c）" {
		t.Errorf("SettingsLauncher/Info.plist：%v", launcher)
	}
	half := ourHalf(t, readFile(t, filepath.Join(macDir, "Makefile")), "ifeq ($(PRODUCT),zigen)", "else ifeq", "else\n$(error")
	for _, line := range []string{"ID := " + ID, "AGENT := " + MacAgent} {
		if !strings.Contains(half, "\n"+line+"\n") {
			t.Errorf("Makefile 沒有 %q", line)
		}
	}
}

// 靈犀字根的 plist 除了識別碼、名稱、圖示與模式，要和靈犀注音的相同：改了一份忘了另一份時在這裡擋下。
func TestMacPropertyListsDifferOnlyInIdentity(t *testing.T) {
	names := strings.NewReplacer("com.biggo.inputmethod.zigen", "com.biggo.inputmethod.0c", "com.biggo.zigen", "com.biggo.0c",
		"0c-zigen", "0c", "0c Zigen", "0c", "靈犀字根", "靈犀注音", "0c-cangjie.tiff", "0c.tiff")
	for _, name := range []string{"Info.plist", "UpdateAgent.plist", "SettingsLauncher/Info.plist"} {
		zhuyin := parsePlist(t, readFile(t, filepath.Join(macRes(false), name)))
		zigen := parsePlist(t, names.Replace(readFile(t, filepath.Join(macRes(true), name))))
		delete(zhuyin, "ComponentInputModeDict")
		delete(zigen, "ComponentInputModeDict")
		if !reflect.DeepEqual(zhuyin, zigen) {
			t.Errorf("%s 不一致：\n靈犀注音 %v\n靈犀字根 %v", name, zhuyin, zigen)
		}
	}
}

func plist(t *testing.T, path string) map[string]any {
	t.Helper()
	return parsePlist(t, readFile(t, path))
}

// parsePlist 讀 XML 格式的 property list；只處理這幾份檔案用到的型別。
func parsePlist(t *testing.T, text string) map[string]any {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader([]byte(strings.ReplaceAll(text, "@INTERVAL@", "900"))))
	var value func(xml.StartElement) any
	children := func(each func(xml.StartElement)) {
		for {
			tok, err := d.Token()
			if err != nil {
				t.Fatal(err)
			}
			switch e := tok.(type) {
			case xml.StartElement:
				each(e)
			case xml.EndElement:
				return
			}
		}
	}
	value = func(s xml.StartElement) any {
		switch s.Name.Local {
		case "dict":
			m, key := map[string]any{}, ""
			children(func(e xml.StartElement) {
				if v := value(e); e.Name.Local == "key" {
					key = v.(string)
				} else {
					m[key] = v
				}
			})
			return m
		case "array":
			var list []any
			children(func(e xml.StartElement) { list = append(list, value(e)) })
			return list
		case "true", "false":
			d.Skip()
			return s.Name.Local == "true"
		}
		var v string
		if err := d.DecodeElement(&v, &s); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			t.Fatal("不是 property list")
		}
		if err != nil {
			t.Fatal(err)
		}
		if s, ok := tok.(xml.StartElement); ok && s.Name.Local == "dict" {
			return value(s).(map[string]any)
		}
	}
}
