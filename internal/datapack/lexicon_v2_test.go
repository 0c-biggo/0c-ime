package datapack

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 詞庫 v2（預建語言模型詞 ID）經資料包載入端（Open：manifest 雜湊＋格式檢查）的端到端：
// 新格式檔通過，版本不明、CRC 損壞、截斷、魔術字錯的檔被拒；v1 照舊可讀。
func TestOpenLexiconV2(t *testing.T) {
	lex, err := lexicon.Build([]lexicon.Entry{
		{Surface: "甲", Reading: zhuyin.ParseReading("ㄐㄧㄚˇ"), PRW: 1},
		{Surface: "乙", Reading: zhuyin.ParseReading("ㄧˇ"), PRW: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	sys, err := lm.BuildCompact(map[string]float64{"甲": 0.5, "乙": 0.5}, map[[2]string]float64{{"甲", "乙"}: 0.3})
	if err != nil {
		t.Fatal(err)
	}
	desktop := sys.EncodeDesktop()
	v2 := lex.EncodeLM(sys.ID, lm.FileCRC(desktop))

	patch := func(b []byte, f func([]byte)) []byte {
		b = append([]byte(nil), b...)
		f(b)
		return b
	}
	fixCRC := func(b []byte) {
		binary.LittleEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
	}
	open := func(lexBytes []byte) error {
		dir := t.TempDir()
		files := map[string]any{}
		for name, data := range map[string][]byte{"lexicon.bin": lexBytes, "lm.bin": desktop} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
			files[name] = map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256(data))}
		}
		manifest, _ := json.Marshal(map[string]any{"format": 1, "files": files})
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := OpenCompact(dir)
		return err
	}

	for name, b := range map[string][]byte{"v1": lex.Encode(), "v2": v2} {
		if err := open(b); err != nil {
			t.Fatalf("%s 應能載入：%v", name, err)
		}
	}
	bad := map[string][]byte{
		"版本不明（3，CRC 重算）": patch(v2, func(b []byte) { b[8] = 3; fixCRC(b) }),
		"CRC 損壞":         patch(v2, func(b []byte) { b[len(b)-1] ^= 0xff }),
		"內容被改（CRC 未重算）":  patch(v2, func(b []byte) { b[len(b)/2] ^= 0xff }),
		"截斷":             v2[:len(v2)-8],
		"魔術字錯":           patch(v2, func(b []byte) { b[0] = 'X'; fixCRC(b) }),
	}
	for name, b := range bad {
		if err := open(b); err == nil {
			t.Fatalf("%s 應被拒絕", name)
		}
	}
}
