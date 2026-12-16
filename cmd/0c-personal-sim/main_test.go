package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/datapack"
)

func TestPersonalSimulation(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行個人學習模擬")
	}
	dir := t.TempDir()
	path := func(s string) string { return filepath.Join(dir, s) }
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path(name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write("lexicon.tsv", []byte("城市\tㄔㄥˊ ㄕˋ\t1\n程式\tㄔㄥˊ ㄕˋ\t1\n我\tㄨㄛˇ\t1\n你\tㄋㄧˇ\t1\n他\tㄊㄚ\t1\n好\tㄏㄠˇ\t1\n"))
	write("lm.tsv", []byte("城市\t0.05\n程式\t0.003\n我\t0.01\n你\t0.01\n他\t0.01\n好\t0.01\n"))
	if err := datapack.CompileTSV(dir, path("data")); err != nil {
		t.Fatal(err)
	}
	write("train", []byte("程式\n你程式\n他程式\n好程式\n"))
	write("cases", []byte("甲\t我程式\n乙\t我城市\n"))
	args := []string{"-data", path("data"), "-history", path("train"), "-per-day", "1", "-miss", "0", "-habit-lift", "0", "-save-user", path("user")}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if err := run(args); err == nil {
		t.Fatal("覆寫既有檔案")
	}
	var store struct {
		Time, CorrectionSerial int64
		Uni                    map[string]float64
	}
	b := read("user")
	if err := json.Unmarshal(b, &store); err != nil {
		t.Fatal(err)
	}
	if store.Time != 1790000000/3600*3600+3*86400 || store.CorrectionSerial != 4 || math.Abs(store.Uni["你"]-0.25*math.Exp2(-2.0/30)) > 1e-12 {
		t.Fatalf("手選或衰減錯誤 %+v", store)
	}
	// 既有檔可超過鍵盤請求的 1 MiB。兩組評測從同一份檔案開始，未見過的前文「我」只有開啟習慣時才選「程式」。
	initial := append(bytes.Repeat([]byte(" "), 1<<20), b...)
	write("initial", initial)
	for _, tc := range []struct{ lift, want string }{{"0", "我城市"}, {"3.5", "我程式"}} {
		if err := run([]string{"-data", path("data"), "-user", path("initial"), "-habit-lift", tc.lift, "-workers", "2", "-cases", path("cases"), "-details", path(tc.lift)}); err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(bytes.NewReader(read(tc.lift)))
		for _, cat := range []string{"甲", "乙"} {
			var got result
			if err := dec.Decode(&got); err != nil || got.Cat != cat || got.Got != tc.want {
				t.Fatalf("權重 %s，結果 %+v %v", tc.lift, got, err)
			}
		}
	}
	if !bytes.Equal(initial, read("initial")) {
		t.Fatal("修改了起始個人資料")
	}
	write("newer", []byte(`{"Format":9999}`))
	if err := run([]string{"-data", path("data"), "-user", path("newer"), "-save-user", path("bad")}); err == nil {
		t.Fatal("接受了較新的個人資料格式")
	}
	if _, err := os.Stat(path("bad")); !os.IsNotExist(err) {
		t.Fatal("留下不完整的個人資料")
	}
}
