package ipc_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// 固定舊版 IPC v0 的欄位、空值及整數精度。不開引擎也能驗證新舊兩端的訊框。
func TestVocabProtocolV0(t *testing.T) {
	for _, tc := range []struct {
		raw string
		out any
	}{
		{`{"op":"vocab","vocab":{"op":"readings","text":"銀行","readings":["ㄧㄣ ㄏㄤˊ"],"expect":["ㄧㄣ ㄒㄧㄥˊ"]}}`, &ipc.Envelope{}},
		{`{"op":"vocab","vocab":{"op":"learned-undo","undo":9007199254740993}}`, &ipc.Envelope{}},
		{`{"ok":true,"vocab":{"ok":true,"version":7,"count":0,"limit":10000,"annotations":[{"word":"行","reading":"ㄒㄧㄥˊ","chars":[{"char":"行","reading":"ㄒㄧㄥˊ","options":["ㄒㄧㄥˊ","ㄏㄤˊ"],"ambiguous":true}]}]}}`, &ipc.Reply{}},
		{`{"ok":true,"vocab":{"ok":false,"error":{"code":"limit_words","item":-1,"message":"已滿","limit":10000},"version":8,"count":10000,"limit":10000}}`, &ipc.Reply{}},
	} {
		frame := make([]byte, 4)
		binary.LittleEndian.PutUint32(frame, uint32(len(tc.raw)))
		frame = append(frame, tc.raw...)
		if err := ipc.ReadFrame(bytes.NewReader(frame), tc.out); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := ipc.WriteFrame(&buf, tc.out); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf.Bytes(), frame) {
			t.Fatalf("訊框改變 %q", buf.Bytes())
		}
	}
	for _, op := range []string{"unlearn", "forget", "relearn", "learned-undo"} {
		if !proto.LearningOp(op) {
			t.Fatalf("%s 未排程儲存 user.json", op)
		}
	}
	if proto.LearningOp("remove") || proto.LearningOp("undo") {
		t.Fatal("自訂詞操作應儲存 vocab.json")
	}
}
