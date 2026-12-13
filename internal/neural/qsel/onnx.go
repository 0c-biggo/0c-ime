package qsel

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// 讀 ONNX（protobuf）只需要的部分：圖的節點、初始值與輸入輸出名稱。不依賴 protobuf 套件，
// 欄位號碼照 onnx.proto（ModelProto.graph = 7；GraphProto.node = 1、initializer = 5、input = 11、
// output = 12；NodeProto.input = 1、output = 2、name = 3、op_type = 4、attribute = 5、domain = 7；
// AttributeProto.name = 1、f = 2、i = 3、s = 4、floats = 7、ints = 8；TensorProto.dims = 1、
// data_type = 2、float_data = 4、int64_data = 7、name = 8、raw_data = 9、external_data = 13、
// data_location = 14；ValueInfoProto.name = 1）。

// ONNX 的資料型別（TensorProto.DataType）
const (
	onnxFloat = 1
	onnxInt64 = 7
)

type tensor struct {
	Name     string
	Dims     []int64
	DataType int64
	Raw      []byte    // raw_data（小端）；指向模型檔內容，不複製
	Floats   []float32 // float_data
	Int64s   []int64   // int64_data
	External bool      // 權重在另一個檔案（不支援）
}

func (t *tensor) size() int64 {
	n := int64(1)
	for _, d := range t.Dims {
		n *= d
	}
	return n
}

// float32s 回傳初始值的 fp32 內容（小端）。
func (t *tensor) float32s() ([]float32, error) {
	if t.DataType != onnxFloat || t.External {
		return nil, fmt.Errorf("%s: 不是內嵌的 float32", t.Name)
	}
	n := t.size()
	if t.Raw != nil {
		if int64(len(t.Raw)) != 4*n {
			return nil, fmt.Errorf("%s: raw_data %d bytes，應為 %d", t.Name, len(t.Raw), 4*n)
		}
		out := make([]float32, n)
		for i := range out {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(t.Raw[4*i:]))
		}
		return out, nil
	}
	if int64(len(t.Floats)) != n {
		return nil, fmt.Errorf("%s: float_data %d 個，應為 %d", t.Name, len(t.Floats), n)
	}
	return t.Floats, nil
}

func (t *tensor) int64s() ([]int64, error) {
	if t.DataType != onnxInt64 || t.External {
		return nil, fmt.Errorf("%s: 不是內嵌的 int64", t.Name)
	}
	n := t.size()
	if t.Raw != nil {
		if int64(len(t.Raw)) != 8*n {
			return nil, fmt.Errorf("%s: raw_data %d bytes，應為 %d", t.Name, len(t.Raw), 8*n)
		}
		out := make([]int64, n)
		for i := range out {
			out[i] = int64(binary.LittleEndian.Uint64(t.Raw[8*i:]))
		}
		return out, nil
	}
	if int64(len(t.Int64s)) != n {
		return nil, fmt.Errorf("%s: int64_data %d 個，應為 %d", t.Name, len(t.Int64s), n)
	}
	return t.Int64s, nil
}

type attribute struct {
	Name   string
	F      float32
	I      int64
	S      []byte
	Floats []float32
	Ints   []int64
	has    map[int]bool // 出現過的欄位
}

type node struct {
	Name, OpType, Domain string
	Input, Output        []string
	Attr                 map[string]*attribute
}

type graph struct {
	Nodes   []*node
	Init    map[string]*tensor
	Inputs  []string
	Outputs []string
}

// reader 是 protobuf 的線路格式。
type reader struct {
	b   []byte
	err error
}

func (r *reader) varint() uint64 {
	var x uint64
	for shift := uint(0); shift < 64; shift += 7 {
		if len(r.b) == 0 {
			r.err = errors.New("protobuf: 截斷的 varint")
			return 0
		}
		c := r.b[0]
		r.b = r.b[1:]
		x |= uint64(c&0x7f) << shift
		if c < 0x80 {
			return x
		}
	}
	r.err = errors.New("protobuf: varint 太長")
	return 0
}

// field 讀下一個欄位：號碼、線路型別，以及長度前綴欄位的內容（其他型別的值放在 v）。
func (r *reader) field() (num int, wire int, v uint64, data []byte) {
	key := r.varint()
	if r.err != nil {
		return
	}
	num, wire = int(key>>3), int(key&7)
	switch wire {
	case 0:
		v = r.varint()
	case 1:
		if len(r.b) < 8 {
			r.err = errors.New("protobuf: 截斷的 fixed64")
			return
		}
		v = binary.LittleEndian.Uint64(r.b)
		r.b = r.b[8:]
	case 2:
		n := r.varint()
		if r.err == nil && n > uint64(len(r.b)) {
			r.err = errors.New("protobuf: 長度超出內容")
		}
		if r.err != nil {
			return
		}
		data, r.b = r.b[:n], r.b[n:]
	case 5:
		if len(r.b) < 4 {
			r.err = errors.New("protobuf: 截斷的 fixed32")
			return
		}
		v = uint64(binary.LittleEndian.Uint32(r.b))
		r.b = r.b[4:]
	default:
		r.err = fmt.Errorf("protobuf: 不支援的線路型別 %d", wire)
	}
	return
}

// packed 讀 repeated 的數值欄位：packed（長度前綴）或一次一個。
func packedVarints(wire int, v uint64, data []byte, out []int64) ([]int64, error) {
	if wire == 0 {
		return append(out, int64(v)), nil
	}
	if wire != 2 {
		return out, errors.New("protobuf: repeated int64 的線路型別不對")
	}
	r := reader{b: data}
	for len(r.b) > 0 && r.err == nil {
		out = append(out, int64(r.varint()))
	}
	return out, r.err
}

func packedFloats(wire int, v uint64, data []byte, out []float32) ([]float32, error) {
	if wire == 5 {
		return append(out, math.Float32frombits(uint32(v))), nil
	}
	if wire != 2 || len(data)%4 != 0 {
		return out, errors.New("protobuf: repeated float 的線路型別不對")
	}
	for i := 0; i < len(data); i += 4 {
		out = append(out, math.Float32frombits(binary.LittleEndian.Uint32(data[i:])))
	}
	return out, nil
}

func parseTensor(b []byte) (*tensor, error) {
	t := &tensor{}
	r := reader{b: b}
	var err error
	for len(r.b) > 0 && r.err == nil && err == nil {
		num, wire, v, data := r.field()
		switch num {
		case 1:
			t.Dims, err = packedVarints(wire, v, data, t.Dims)
		case 2:
			t.DataType = int64(v)
		case 4:
			t.Floats, err = packedFloats(wire, v, data, t.Floats)
		case 7:
			t.Int64s, err = packedVarints(wire, v, data, t.Int64s)
		case 8:
			t.Name = string(data)
		case 9:
			t.Raw = data
			if t.Raw == nil {
				t.Raw = []byte{}
			}
		case 13:
			t.External = true
		case 14:
			if v == 1 {
				t.External = true
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return t, err
}

func parseAttribute(b []byte) (*attribute, error) {
	a := &attribute{has: map[int]bool{}}
	r := reader{b: b}
	var err error
	for len(r.b) > 0 && r.err == nil && err == nil {
		num, wire, v, data := r.field()
		a.has[num] = true
		switch num {
		case 1:
			a.Name = string(data)
		case 2:
			a.F = math.Float32frombits(uint32(v))
		case 3:
			a.I = int64(v)
		case 4:
			a.S = data
		case 7:
			a.Floats, err = packedFloats(wire, v, data, a.Floats)
		case 8:
			a.Ints, err = packedVarints(wire, v, data, a.Ints)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return a, err
}

func parseNode(b []byte) (*node, error) {
	n := &node{Attr: map[string]*attribute{}}
	r := reader{b: b}
	for len(r.b) > 0 && r.err == nil {
		num, _, _, data := r.field()
		switch num {
		case 1:
			n.Input = append(n.Input, string(data))
		case 2:
			n.Output = append(n.Output, string(data))
		case 3:
			n.Name = string(data)
		case 4:
			n.OpType = string(data)
		case 5:
			a, err := parseAttribute(data)
			if err != nil {
				return nil, err
			}
			n.Attr[a.Name] = a
		case 7:
			n.Domain = string(data)
		}
	}
	return n, r.err
}

func valueName(b []byte) (string, error) {
	r := reader{b: b}
	for len(r.b) > 0 && r.err == nil {
		num, _, _, data := r.field()
		if num == 1 {
			return string(data), nil
		}
	}
	return "", r.err
}

// parseModel 讀 ModelProto 的圖。b 是整個 model.onnx；raw_data 直接指向 b。
func parseModel(b []byte) (*graph, error) {
	r := reader{b: b}
	var gb []byte
	for len(r.b) > 0 && r.err == nil {
		num, _, _, data := r.field()
		if num == 7 {
			if gb != nil {
				return nil, errors.New("onnx: 兩個 graph")
			}
			gb = data
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	if gb == nil {
		return nil, errors.New("onnx: 沒有 graph")
	}
	g := &graph{Init: map[string]*tensor{}}
	r = reader{b: gb}
	for len(r.b) > 0 && r.err == nil {
		num, _, _, data := r.field()
		switch num {
		case 1:
			n, err := parseNode(data)
			if err != nil {
				return nil, err
			}
			g.Nodes = append(g.Nodes, n)
		case 5:
			t, err := parseTensor(data)
			if err != nil {
				return nil, err
			}
			if _, dup := g.Init[t.Name]; dup {
				return nil, fmt.Errorf("onnx: 初始值 %s 重複", t.Name)
			}
			g.Init[t.Name] = t
		case 11, 12:
			name, err := valueName(data)
			if err != nil {
				return nil, err
			}
			if num == 11 {
				g.Inputs = append(g.Inputs, name)
			} else {
				g.Outputs = append(g.Outputs, name)
			}
		}
	}
	return g, r.err
}
