package product

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// product.h 的兩個分支要和 Go 的常數一致；這個測試在兩種建置標籤下各核對自己的那一半。
func TestHeaderMatchesGo(t *testing.T) {
	b, err := os.ReadFile("product.h")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(b), "#ifdef ZC_PRODUCT_ZIGEN")
	zigen, rest, _ := strings.Cut(rest, "#else")
	zhuyin, _, _ := strings.Cut(rest, "#endif")
	half := zhuyin
	if Zigen {
		half = zigen
	}
	want := map[string]string{
		"ID": ID, "NAME": Name, "SETTINGS": Settings, "BUS": Bus,
		"LINUX_DATA": LinuxData, "LINUX_RUNTIME": LinuxRuntime, "LINUX_STATE": LinuxState, "ENGLISH_ICON": EnglishIcon,
		"WINDOWS_DATA": WindowsData, "WINDOWS_PIPE": WindowsPipe,
	}
	for _, m := range InputMethods {
		if m.Kind == "dayi" {
			want["NO_DAYI"] = strings.TrimPrefix(m.NoTable(), m.Name)
		}
		if m.Table {
			want["TABLE_KINDS"] += " " + m.Kind
			want["NO_TABLE"] = strings.TrimPrefix(m.NoTable(), m.Name)
		}
	}
	if Zigen {
		want["TABLE_KINDS"] += " "
	}
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^#define ZC_PRODUCT_(\w+) (".*")$`).FindAllStringSubmatch(half, -1) {
		if got[m[1]], err = strconv.Unquote(m[2]); err != nil {
			t.Fatal(m[0], err)
		}
	}
	if len(got) != len(want) {
		t.Errorf("product.h 有 %d 項，要 %d 項", len(got), len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("ZC_PRODUCT_%s = %q，Go 是 %q", k, got[k], v)
		}
	}
}
