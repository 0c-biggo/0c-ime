package personal

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

// 加入版本號以前的檔案照常讀；存檔寫入目前版本；較新版本的檔案拒絕讀入，避免舊版誤讀後寫回。
func TestStoreFormatVersion(t *testing.T) {
	legacy, err := LoadStore(bytes.NewBufferString(`{"Uni":{"丼":1},"Total":1}`))
	if err != nil || legacy.Uni["丼"] != 1 || legacy.Format != 0 {
		t.Fatalf("舊格式讀取失敗：%v %+v", err, legacy)
	}
	var buf bytes.Buffer
	if err := legacy.Save(&buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte(fmt.Sprintf(`"Format":%d`, StoreFormat))) {
		t.Fatalf("存檔未寫入格式版本：%s", buf.String())
	}
	_, err = LoadStore(bytes.NewBufferString(fmt.Sprintf(`{"Format":%d,"Uni":{"丼":1},"Later":{"x":1}}`, StoreFormat+1)))
	var newer *NewerFormatError
	if !errors.As(err, &newer) || newer.Format != StoreFormat+1 {
		t.Fatalf("應拒絕較新格式：%v", err)
	}
}
