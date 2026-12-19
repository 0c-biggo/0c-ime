// Package binfmt 是執行期資料包的底層格式：魔術字、版本、依序排列的區段、CRC32 校驗。
// 全部為小端序、不含指標，所以同一份位元組可以直接讀入，也可以由宿主 mmap 後直接查詢（Reader.View、lexicon.Map）。
package binfmt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
)

// Writer 依序寫入區段。
type Writer struct{ buf []byte }

func NewWriter(magic string, version uint32) *Writer {
	w := &Writer{}
	w.buf = append(w.buf, magic...)
	w.U32(version)
	return w
}

func (w *Writer) U32(v uint32) { w.buf = binary.LittleEndian.AppendUint32(w.buf, v) }

func (w *Writer) U16s(xs []uint16) {
	w.U32(uint32(len(xs)))
	for _, x := range xs {
		w.buf = binary.LittleEndian.AppendUint16(w.buf, x)
	}
}

func (w *Writer) U32s(xs []uint32) {
	w.U32(uint32(len(xs)))
	for _, x := range xs {
		w.buf = binary.LittleEndian.AppendUint32(w.buf, x)
	}
}

func (w *Writer) U64s(xs []uint64) {
	w.U32(uint32(len(xs)))
	for _, x := range xs {
		w.buf = binary.LittleEndian.AppendUint64(w.buf, x)
	}
}

func (w *Writer) F32s(xs []float32) {
	w.U32(uint32(len(xs)))
	for _, x := range xs {
		w.buf = binary.LittleEndian.AppendUint32(w.buf, math.Float32bits(x))
	}
}

func (w *Writer) Bytes8(xs []uint8) {
	w.U32(uint32(len(xs)))
	w.buf = append(w.buf, xs...)
}

func (w *Writer) String(s string) {
	w.U32(uint32(len(s)))
	w.buf = append(w.buf, s...)
}

// Raw 寫入 count 個元素、已經是小端序的區段內容（例如 Reader.View 讀出的位元組）。
func (w *Writer) Raw(count int, data []byte) {
	w.U32(uint32(count))
	w.buf = append(w.buf, data...)
}

// Finish 附上整份內容的 CRC32 並回傳。
func (w *Writer) Finish() []byte {
	return binary.LittleEndian.AppendUint32(w.buf, crc32.ChecksumIEEE(w.buf))
}

// Reader 依序讀出區段。任何錯誤都記在 Err，之後的讀取回傳零值；呼叫端最後檢查一次即可。
type Reader struct {
	b       []byte
	Err     error
	Version uint32 // NewReader／NewReaderVersions 讀到的版本
}

// NewReader 驗證魔術字、版本與 CRC32。
func NewReader(b []byte, magic string, version uint32) *Reader {
	return NewReaderVersions(b, magic, version)
}

// NewReaderVersions 同 NewReader，但接受多個版本；讀到的版本放在 Reader.Version，
// 呼叫端依版本決定後面有哪些區段。
func NewReaderVersions(b []byte, magic string, versions ...uint32) *Reader {
	r := &Reader{}
	if len(versions) == 0 {
		r.Err = errors.New("沒有指定可接受的版本")
		return r
	}
	if len(b) < len(magic)+8 || string(b[:len(magic)]) != magic {
		r.Err = errors.New("不是預期的資料檔（魔術字不符）")
		return r
	}
	body, sum := b[:len(b)-4], binary.LittleEndian.Uint32(b[len(b)-4:])
	if crc32.ChecksumIEEE(body) != sum {
		r.Err = errors.New("資料檔損毀（CRC32 不符）")
		return r
	}
	r.b = body[len(magic):]
	v := r.U32()
	r.Version = v
	ok := false
	for _, w := range versions {
		ok = ok || v == w
	}
	if !ok {
		r.Err = fmt.Errorf("資料檔版本 %d，程式需要 %d", v, versions[0])
	}
	return r
}

func (r *Reader) take(n int) []byte {
	if r.Err != nil {
		return nil
	}
	if n < 0 || n > len(r.b) {
		r.Err = errors.New("資料檔截斷")
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *Reader) U32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

// count 讀出元素數，並確認 n 個 size 位元組的元素放得進剩下的資料。比較用無號寬整數，
// 不先轉 int 再相乘：32 位元平台上 int 只有 32 位元，過大的元素數會變負數或乘積溢位成小數字。
func (r *Reader) count(size int) int {
	n := r.U32()
	if r.Err != nil {
		return 0
	}
	if size <= 0 {
		r.Err = fmt.Errorf("資料欄元素寬度 %d 不合法", size)
		return 0
	}
	if uint64(n) > uint64(len(r.b)/size) {
		r.Err = errors.New("資料檔截斷")
		return 0
	}
	return int(n) // n ≤ len(r.b)/size，int 一定放得下，n*size 也不會溢位
}

func (r *Reader) U16s() []uint16 {
	n := r.count(2)
	b := r.take(2 * n)
	out := make([]uint16, n)
	for i := range out {
		out[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return out
}

func (r *Reader) U32s() []uint32 {
	n := r.count(4)
	b := r.take(4 * n)
	out := make([]uint32, n)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	return out
}

func (r *Reader) U64s() []uint64 {
	n := r.count(8)
	b := r.take(8 * n)
	out := make([]uint64, n)
	for i := range out {
		out[i] = binary.LittleEndian.Uint64(b[8*i:])
	}
	return out
}

func (r *Reader) F32s() []float32 {
	n := r.count(4)
	b := r.take(4 * n)
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

func (r *Reader) Bytes8() []uint8 {
	n := r.count(1)
	return append([]uint8(nil), r.take(n)...)
}

// View 讀出每個元素 size 位元組的區段，不複製也不轉換：回傳的切片指向原本的位元組（小端序），
// 呼叫端之後不能再改那些位元組。
func (r *Reader) View(size int) []byte {
	n := r.count(size)
	return r.take(size * n)
}

func (r *Reader) String() string {
	n := r.count(1)
	return string(r.take(n))
}

// Done 確認所有內容都已讀完。
func (r *Reader) Done() error {
	if r.Err == nil && len(r.b) != 0 {
		r.Err = fmt.Errorf("資料檔結尾有 %d 位元組未讀", len(r.b))
	}
	return r.Err
}
