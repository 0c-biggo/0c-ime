//go:build nativecheck || nativegolden

package nativecheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
)

// Go 和 C 各自載入原檔，另核對 C 指出的錯誤檔名。選字失配仍須能載入統計引擎。
func checkData(t *testing.T, dir, failed, selection string, paired bool) {
	t.Helper()
	e, err := datapack.Open(dir)
	if (err != nil) != (failed != "") {
		t.Fatalf("Go 載入，預期失敗檔案 %q，實際 %v", failed, err)
	}
	want := "invalid\t" + failed
	args := []string{"--inspect", dir}
	if err == nil {
		sys := e.LM.(*lm.Compact)
		weight := 0.1
		if e.DocumentContextWeight != nil {
			weight = *e.DocumentContextWeight
		}
		manifest := dataRead(t, dir, "manifest.json")
		want = fmt.Sprintf("%d\t%d\t%d\t%d\t%s\t%.17g\t%x", e.Lex.(*lexicon.Compact).Len(), sys.Words(), sys.Bigrams(), e.English.Len(), e.EnglishPack, weight, sha256.Sum256(manifest))
		if selection != "" {
			args = append(args, selection)
			want += fmt.Sprintf("\t%d", btoi(paired))
		}
	}
	got, err := driver(t, "decode", args...).CombinedOutput()
	if err != nil || string(got) != want+"\n" {
		t.Fatalf("%v C %q 預期 %q", err, got, want)
	}
}

// 「甲」的固定資料包。兩份密文的初值都是 16 個 0xff，涵蓋計數器進位與末段不足整塊。
func TestDataGolden(t *testing.T) {
	dir := t.TempDir()
	dataWrite(t, dir, "manifest.json", []byte(`{"files":{"lexicon.bin":{"sha256":"8ccc7e62c9cdc89c39467f882f246740a473423a9631073bd9945da7b7f0e43a"},"lm.bin":{"sha256":"b68ac5dcbf2cd26d792d1b9af784fb38f9db78d094724ebf8b1ad24a513a6d89"}},"format":2,"runtime":{"document_context_weight":0,"version":1}}`))
	for name, encoded := range map[string]string{
		"lexicon.bin": "MGNEQVRBAAH/////////////////////4dQ7s8Y5IBFf+Nsbg7tLMW3c6jk6p9h3xZEWXxi9B3128hSTHheNhyY0mZP4eyv5Q954KoBW69A+bhxbrNp+4/NqIdgLpn9LQVhSgN2aCEj8jyPuACRsLdR9hlSW",
		"lm.bin":      "MGNEQVRBAAH/////////////////////4dQ7s8YxeBFc+NsbjLtLMWnMyNi+ADvzX1qRfBm9B3x28hWTHpeyhSY0mJP4eyv5Q955KoBW6NA/bhzuoVVW",
	} {
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		dataWrite(t, dir, name, raw)
	}
	const want = "1\t1\t0\t104\t\t0\t01588e756be7294057e86cf1c6ce59781fc98cc63f2bf18702afeb80e100ada0\n"
	got, err := driver(t, "decode", "--inspect", dir).CombinedOutput()
	if err != nil || string(got) != want {
		t.Fatalf("%v C %q 預期 %q", err, got, want)
	}
}

func TestDataRuntime(t *testing.T) {
	dir, m := dataFixture(t)
	checkData(t, dir, "", "", false)
	files := m["files"].(map[string]any)
	files["other"] = map[string]int{"sha256": 1}
	dataJSON(t, dir, m)
	checkData(t, dir, "manifest.json", "", false)
	delete(files, "other")
	for _, tc := range []struct {
		format int
		config any
		valid  bool
	}{
		{1, nil, true}, {2, nil, false}, {3, nil, false}, {1, .1, false},
		{2, 0, true}, {2, .075, true}, {2, 1, true}, {2, -1, false}, {2, 1.01, false}, {2, "0.1", false},
	} {
		m["format"] = tc.format
		m["runtime"] = nil
		if tc.config != nil {
			m["runtime"] = map[string]any{"version": 1, "document_context_weight": tc.config}
		}
		dataJSON(t, dir, m)
		fail := "manifest.json"
		if tc.valid {
			fail = ""
		}
		checkData(t, dir, fail, "", false)
	}
	m["format"] = 2
	for _, config := range []any{
		map[string]int{"version": 1},
		map[string]any{"version": 1, "document_context_weight": nil},
		map[string]any{"version": 2, "document_context_weight": .1}, true,
	} {
		m["runtime"] = config
		dataJSON(t, dir, m)
		checkData(t, dir, "manifest.json", "", false)
	}
	dataWrite(t, dir, "manifest.json", []byte("{"))
	checkData(t, dir, "manifest.json", "", false)
}

func TestDataSealed(t *testing.T) {
	for _, name := range []string{"lexicon.bin", "lm.bin"} {
		dir, m := dataFixture(t)
		plain := dataRead(t, dir, name)
		sealed, err := datapack.Seal(plain)
		if err != nil {
			t.Fatal(err)
		}
		dataWrite(t, dir, name, sealed)
		checkData(t, dir, "", "", false)
		if !bytes.Equal(sealed, dataRead(t, dir, name)) {
			t.Fatal("載入後原檔被修改")
		}
		for _, n := range []int{7, 8, 23, 24, len(sealed) - 1} {
			dataWrite(t, dir, name, sealed[:n])
			checkData(t, dir, name, "", false)
		}
		sealed[len(sealed)-1] ^= 1
		dataWrite(t, dir, name, sealed)
		checkData(t, dir, name, "", false)
		// 明文雜湊正確但二進位標頭損壞，仍須拒絕。
		plain[0] ^= 1
		dataWrite(t, dir, name, plain)
		m["files"].(map[string]any)[name] = map[string]string{"sha256": englishpack.Sum(plain)}
		dataJSON(t, dir, m)
		checkData(t, dir, name, "", false)
	}
}

func TestDataEnglish(t *testing.T) {
	for _, compile := range []func(string, string) error{englishpack.Compile, englishpack.CompileRanked} {
		dir, _ := dataFixture(t)
		path := filepath.Join(dir, "english")
		if err := compile("../../data/english", path); err != nil {
			t.Fatal(err)
		}
		checkData(t, dir, "", "", false)
		if err := datapack.SealDir(dir); err != nil {
			t.Fatal(err)
		}
		checkData(t, dir, "", "", false)
		for _, name := range []string{"words.bin", "NOTICE.txt"} {
			raw := dataRead(t, path, name)
			raw[len(raw)-1] ^= 1
			dataWrite(t, path, name, raw)
			checkData(t, dir, "english/"+name, "", false)
			raw[len(raw)-1] ^= 1
			dataWrite(t, path, name, raw)
		}
		var m englishpack.Manifest
		if err := json.Unmarshal(dataRead(t, path, "manifest.json"), &m); err != nil {
			t.Fatal(err)
		}
		var malformed map[string]any
		if err := json.Unmarshal(dataRead(t, path, "manifest.json"), &malformed); err != nil {
			t.Fatal(err)
		}
		malformed["inputs"] = map[string]int{"a": 1}
		dataJSON(t, path, malformed)
		checkData(t, dir, "english/manifest.json", "", false)
		m.Words--
		dataJSON(t, path, m)
		checkData(t, dir, "english/words.bin", "", false)
		m.Words++
		entry := m.Files["words.bin"]
		entry.Size++
		m.Files["words.bin"] = entry
		dataJSON(t, path, m)
		checkData(t, dir, "english/words.bin", "", false)
		entry.Size--
		m.Files["words.bin"] = entry
		blank := []byte("　\n ")
		dataWrite(t, path, "NOTICE.txt", blank)
		m.Files["NOTICE.txt"] = englishpack.File{Size: int64(len(blank)), SHA256: englishpack.Sum(blank)}
		dataJSON(t, path, m)
		checkData(t, dir, "english/NOTICE.txt", "", false)
		m.Sources[0].SHA256 = strings.Repeat("G", 64)
		dataJSON(t, path, m)
		checkData(t, dir, "english/manifest.json", "", false)
	}
}

func TestDataOptionalEnglish(t *testing.T) {
	dir, _ := dataFixture(t)
	path := filepath.Join(dir, "english")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	checkData(t, dir, "", "", false)
	dataWrite(t, path, "words.bin", []byte("partial"))
	checkData(t, dir, "english/manifest.json", "", false)
	if runtime.GOOS != "windows" {
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path+".old", path); err != nil {
			t.Fatal(err)
		}
		checkData(t, dir, "english", "", false)
	}
}

func TestDataPack(t *testing.T) {
	dir := os.Getenv("ZC_NATIVE_DATA")
	if dir == "" {
		t.Skip("未指定完整資料包")
	}
	selection := os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
	checkData(t, dir, "", selection, true)
	if selection != "" {
		other, _ := dataFixture(t)
		checkData(t, other, "", selection, false)
	}
}

func TestDesktopBigram(t *testing.T) {
	dir, m := dataFixture(t)
	sys, err := lm.DecodeCompact(dataRead(t, dir, "lm.bin"))
	if err != nil {
		t.Fatal(err)
	}
	var queries strings.Builder
	sys.EachBigram(func(left, w string, p float64) { fmt.Fprintf(&queries, "?\t%s\t%s\n", left, w) })
	if queries.Len() == 0 {
		t.Fatal("missing bigrams")
	}
	run := func() []byte {
		cmd := driver(t, "decode", "--data", dir)
		cmd.Stdin = strings.NewReader(queries.String())
		got, err := cmd.CombinedOutput()
		if err != nil || bytes.Count(got, []byte("\n")) != sys.Bigrams()+1 {
			t.Fatalf("%v %s", err, got)
		}
		return got
	}
	want := run()
	write := func(b []byte) {
		dataWrite(t, dir, "lm.bin", b)
		m["files"].(map[string]any)["lm.bin"] = map[string]string{"sha256": englishpack.Sum(b)}
		dataJSON(t, dir, m)
	}
	b := sys.EncodeDesktop()
	write(b)
	checkData(t, dir, "", "", false)
	if got := run(); !bytes.Equal(got, want) {
		t.Fatalf("v3 %s, v2 %s", got, want)
	}
	// 保留正確的資料包雜湊和 CRC，讓兩個讀取端實際驗證 18-bit 欄位。
	id := len(b) - 4 - sys.Bigrams() - 4 - (18*sys.Bigrams()+7)/8
	b[id], b[id+1] = 255, 255
	binary.LittleEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
	write(b)
	checkData(t, dir, "lm.bin", "", false)
}
