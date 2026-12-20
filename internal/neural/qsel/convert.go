// Package qsel 把桌面的兩個模型（選字 sequence-v2 decoder、補標點雙向 encoder，fp32 的 model.onnx）
// 選字預設轉成 qsel v3，補標點使用 qsel v2，交給原生推論 platforms/neural/qsel（0c-neural）以唯讀 mmap 執行。
//
// 只接受認得的圖：整張圖的運算子數量、每層的接法、常數（eps、注意力縮放、√2、遮罩填值）都要相符，
// 不認得就拒絕，不猜。v2 保留 fp32 權重，v3 的轉換見 compact.go。線性層從 ONNX MatMul 的 [K,N] 轉成 qsel 的 [N][K]。
// 選字的輸出層與輸入嵌入共用同一份（tied），檔案裡只放一次。
//
// 檔案格式見 platforms/neural/qsel/README.md。同一個 model.onnx 以相同格式轉檔會得到
// 相同的位元組，打包與本機下載後轉出的檔案可以直接比對雜湊。
package qsel

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"slices"
)

// 模型種類（同 qsel.h）
const (
	KindSelect = 0
	KindPunct  = 1
)

const (
	magic       = "0CQSEL1\x00"
	version     = 2
	hdrFixed    = 424
	hdrEntry    = 32
	dataAlign   = 65536 // 資料段在檔案裡的位置
	tensorAlign = 4096  // 每個張量在資料段裡的對齊（頁）
)

const (
	dtF32 = 1
	dtI64 = 3
)

// slot（同 qsel.c）
const (
	sEmbNorm = iota
	sFinalNorm
	sHeadDense
	sHeadNorm
	sDecEmb
	sBaseEmb
	sToneEmb
	sTypeEmb
	sOutIDs
	sOutBias
	sOutQ
	sOutS
	sCls1W
	sCls1B
	sCls2W
	sCls2B
	sLayer0      = 16
	sLayerStride = 16
)

const (
	lAttnNorm = 0
	lMLPNorm  = 1
	lQ        = 2
	lK        = 4
	lV        = 6
	lO        = 8
	lUp       = 10
	lDown     = 12
)

// 認得的圖：8 層、D512、8 頭、head_dim 64、MLP 768（GEGLU，up 為 1536）。
const (
	wantLayers = 8
	wantHidden = 512
	wantHeads  = 8
	headDim    = 64
	wantInter  = 768
)

var selectOps = map[string]int{
	"Mul": 66, "MatMul": 65, "Add": 51, "Transpose": 41, "Reshape": 32, "Slice": 32, "Concat": 19,
	"LayerNormalization": 18, "Neg": 16, "Div": 9, "Erf": 9, "Unsqueeze": 8, "Softmax": 8, "Split": 8,
	"Gather": 5, "GatherND": 4, "Where": 2, "Gemm": 2, "Shape": 1, "Equal": 1, "Expand": 1, "Not": 1,
	"Cast": 1, "Cos": 1, "Sin": 1, "LogSoftmax": 1, "ReduceSum": 1,
}

var punctOps = map[string]int{
	"Mul": 68, "MatMul": 65, "Add": 51, "Transpose": 41, "Reshape": 32, "Slice": 32, "Concat": 18,
	"LayerNormalization": 18, "Neg": 16, "Div": 10, "Erf": 10, "Softmax": 9, "Split": 8, "Gather": 3,
	"Unsqueeze": 3, "Gemm": 3, "Shape": 2, "Expand": 2, "Squeeze": 1, "Range": 1, "Cast": 1, "Cos": 1, "Sin": 1,
}

var selectInputs = []string{"ids", "bases", "tones", "types", "positions", "mask", "proj_pos", "target_node", "target_ids"}

// Info 是轉出的模型摘要。
type Info struct {
	Kind                         int
	Hidden, Layers, Inter, Vocab int
	Classes                      int    // 補標點的類別數
	SourceSHA256                 string // model.onnx
	DataSHA256                   string // qsel 的資料段
}

type refused struct{ what string }

func (e refused) Error() string { return "qsel: 不認得的模型：" + e.what }

// IsRefused 回報錯誤是不是「圖不認得」（不是讀檔或格式損毀）。
func IsRefused(err error) bool {
	var r refused
	return errors.As(err, &r)
}

func need(ok bool, format string, args ...any) {
	if !ok {
		panic(refused{fmt.Sprintf(format, args...)})
	}
}

// tensorOut 是要寫進資料段的一個張量；same 不為負時與那個 slot 共用位置（tied 輸出層）。內容寫出時才由 data 產生，
// 轉檔時同時只有一個張量的副本（大部分直接是 model.onnx 的 raw_data，不複製）。
type tensorOut struct {
	slot, dtype, rows, cols int
	size                    int
	data                    func() []byte
	same                    int
}

type conv struct {
	g        *graph
	producer map[string]*node
	users    map[string][]*node
	out      []tensorOut
	used     map[string]bool // 已經放進檔案的初始值
}

func (c *conv) src(name string) *node { return c.producer[name] }

func (c *conv) onlyUser(name, op string) *node {
	us := c.users[name]
	need(len(us) == 1 && us[0].OpType == op, "%s 應該只給一個 %s", name, op)
	return us[0]
}

func (c *conv) init(name string) *tensor {
	t, ok := c.g.Init[name]
	need(ok, "%s 不是初始值", name)
	need(!t.External, "%s 在外部檔案", name)
	return t
}

func (c *conv) scalar(name string) float64 {
	t := c.init(name)
	need(t.size() == 1, "%s 不是純量", name)
	switch t.DataType {
	case onnxFloat:
		v, err := t.float32s()
		need(err == nil, "%v", err)
		return float64(v[0])
	case onnxInt64:
		v, err := t.int64s()
		need(err == nil, "%v", err)
		return float64(v[0])
	}
	need(false, "%s 型別 %d", name, t.DataType)
	return 0
}

func (c *conv) wantScalar(name string, want float64, what string) {
	v := c.scalar(name)
	need(math.Abs(v-want) <= math.Abs(want)*1e-7, "%s 應為 %v，是 %v", what, want, v)
}

func (c *conv) attrInt(n *node, name string, def int64) int64 {
	if a, ok := n.Attr[name]; ok {
		return a.I
	}
	return def
}

func f32bytes(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func (c *conv) dims(name string, want ...int64) *tensor {
	t := c.init(name)
	need(slices.Equal(t.Dims, want), "%s 形狀 %v，應為 %v", name, t.Dims, want)
	return t
}

// f32raw 回傳 fp32 初始值的小端位元組：raw_data 直接用，float_data 才轉換。
func (c *conv) f32raw(t *tensor) func() []byte {
	n := t.size()
	need(t.DataType == onnxFloat && !t.External, "%s 不是內嵌的 float32", t.Name)
	if t.Raw != nil {
		need(int64(len(t.Raw)) == 4*n, "%s raw_data %d bytes，應為 %d", t.Name, len(t.Raw), 4*n)
		for i := 0; i < len(t.Raw); i += 4 {
			x := float64(math.Float32frombits(binary.LittleEndian.Uint32(t.Raw[i:])))
			need(!math.IsNaN(x) && !math.IsInf(x, 0), "%s 有非有限值", t.Name)
		}
		return func() []byte { return t.Raw }
	}
	need(int64(len(t.Floats)) == n, "%s float_data %d 個，應為 %d", t.Name, len(t.Floats), n)
	for _, x := range t.Floats {
		need(!math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0), "%s 有非有限值", t.Name)
	}
	return func() []byte { return f32bytes(t.Floats) }
}

// putF32 放一個 fp32 初始值（形狀 rows x cols，照原樣）。
func (c *conv) putF32(slot int, name string, rows, cols int) {
	t := c.init(name)
	need(t.size() == int64(rows*cols), "%s 大小 %d，應為 %d x %d", name, t.size(), rows, cols)
	c.used[name] = true
	c.out = append(c.out, tensorOut{slot: slot, dtype: dtF32, rows: rows, cols: cols, size: 4 * rows * cols, data: c.f32raw(t), same: -1})
}

// putLinear 放 MatMul 的權重 [K,N]，轉成 [N][K]。
func (c *conv) putLinear(slot int, name string, k, n int) {
	src := c.f32raw(c.dims(name, int64(k), int64(n)))
	c.used[name] = true
	c.out = append(c.out, tensorOut{slot: slot, dtype: dtF32, rows: n, cols: k, size: 4 * k * n, same: -1, data: func() []byte {
		v, w := src(), make([]byte, 4*k*n)
		for i := range k {
			for j := range n {
				copy(w[4*(j*k+i):4*(j*k+i)+4], v[4*(i*n+j):])
			}
		}
		return w
	}})
}

func (c *conv) layerNorms() []*node {
	var lns []*node
	for _, n := range c.g.Nodes {
		if n.OpType == "LayerNormalization" {
			need(len(n.Input) == 2, "%s：LayerNormalization 不應有 bias", n.Name)
			need(c.attrInt(n, "axis", -1) == -1 && c.attrInt(n, "stash_type", 1) == 1, "%s 屬性", n.Name)
			a, ok := n.Attr["epsilon"]
			need(ok && a.F == float32(1e-5), "%s epsilon", n.Name)
			c.dims(n.Input[1], wantHidden)
			lns = append(lns, n)
		}
	}
	need(len(lns) == 2*wantLayers+2, "LayerNormalization %d 個", len(lns))
	return lns
}

// gelu 核對 x * (0.5 * (erf(x / √2) + 1))，回傳 x。
func (c *conv) gelu(out string) string {
	mul := c.src(out)
	need(mul != nil && mul.OpType == "Mul", "%s 應是 GELU", out)
	half := c.src(mul.Input[1])
	need(half != nil && half.OpType == "Mul", "%s 的 GELU 係數", out)
	c.wantScalar(half.Input[0], 0.5, "GELU 0.5")
	add := c.src(half.Input[1])
	need(add != nil && add.OpType == "Add", "GELU +1")
	c.wantScalar(add.Input[1], 1, "GELU 1")
	erf := c.src(add.Input[0])
	need(erf != nil && erf.OpType == "Erf", "GELU erf")
	div := c.src(erf.Input[0])
	need(div != nil && div.OpType == "Div" && div.Input[0] == mul.Input[0], "GELU x / √2")
	c.wantScalar(div.Input[1], 1.4142135381698608, "GELU √2")
	return mul.Input[0]
}

// trunk 核對骨幹的 8 層並放入權重；回傳骨幹最後的殘差流（final norm 的輸入）與每層用到的遮罩加數。
func (c *conv) trunk(lns []*node, xIn string) (string, string) {
	var linears, softmaxes []*node
	for _, n := range c.g.Nodes {
		if n.OpType == "MatMul" {
			if _, w := c.g.Init[n.Input[1]]; w {
				linears = append(linears, n)
			}
		}
		if n.OpType == "Softmax" && c.attrInt(n, "axis", -1) == -1 && len(softmaxes) < wantLayers {
			softmaxes = append(softmaxes, n)
		}
	}
	need(len(linears) == 6*wantLayers, "線性層 %d 個", len(linears))
	need(len(softmaxes) == wantLayers, "注意力 %d 個", len(softmaxes))
	maskAdd := ""
	for l := range wantLayers {
		base := sLayer0 + l*sLayerStride
		q, k, v, o, up, down := linears[6*l], linears[6*l+1], linears[6*l+2], linears[6*l+3], linears[6*l+4], linears[6*l+5]
		attnIn := xIn
		if l > 0 {
			ln := lns[2*l]
			need(ln.Input[0] == xIn, "第 %d 層 attn norm 的輸入", l)
			attnIn = ln.Output[0]
			c.putF32(base+lAttnNorm, ln.Input[1], 1, wantHidden)
		}
		need(q.Input[0] == attnIn && k.Input[0] == attnIn && v.Input[0] == attnIn, "第 %d 層 q、k、v 的輸入", l)
		// 注意力：softmax(q·kᵀ × 0.125 + 遮罩) · v，q 與 k 轉過位置
		sm := softmaxes[l]
		av := c.onlyUser(sm.Output[0], "MatMul")
		vt := c.src(av.Input[1])
		need(vt != nil && vt.OpType == "Transpose" && c.src(c.src(vt.Input[0]).Input[0]) == v, "第 %d 層 value", l)
		add := c.src(sm.Input[0])
		need(add != nil && add.OpType == "Add", "第 %d 層遮罩", l)
		need(maskAdd == "" || add.Input[1] == maskAdd, "第 %d 層遮罩與其他層不同", l)
		maskAdd = add.Input[1]
		scale := c.src(add.Input[0])
		need(scale != nil && scale.OpType == "Mul", "第 %d 層縮放", l)
		c.wantScalar(scale.Input[1], 0.125, "注意力縮放 1/√64")
		qk := c.src(scale.Input[0])
		need(qk != nil && qk.OpType == "MatMul", "第 %d 層 q·k", l)
		kt := c.src(qk.Input[1])
		need(kt != nil && kt.OpType == "Transpose", "第 %d 層 kᵀ", l)
		for _, side := range []struct {
			name string
			lin  *node
		}{{qk.Input[0], q}, {kt.Input[0], k}} {
			rot := c.src(side.name) // x·cos + rotate_half(x)·sin
			need(rot != nil && rot.OpType == "Add", "第 %d 層旋轉位置", l)
			m1, m2 := c.src(rot.Input[0]), c.src(rot.Input[1])
			need(m1 != nil && m2 != nil && m1.OpType == "Mul" && m2.OpType == "Mul", "第 %d 層旋轉位置的乘法", l)
			tr := c.src(m1.Input[0])
			need(tr != nil && tr.OpType == "Transpose" && c.src(c.src(tr.Input[0]).Input[0]) == side.lin, "第 %d 層旋轉位置的輸入", l)
			cat := c.src(m2.Input[0])
			need(cat != nil && cat.OpType == "Concat" && c.src(cat.Input[0]).OpType == "Neg", "第 %d 層 rotate_half", l)
		}
		need(c.src(c.src(c.src(o.Input[0]).Input[0]).Input[0]) == av, "第 %d 層注意力輸出", l)
		res1 := c.onlyUser(o.Output[0], "Add")
		need(slices.Contains(res1.Input, xIn), "第 %d 層注意力殘差", l)
		mln := lns[2*l+1]
		need(mln.Input[0] == res1.Output[0] && up.Input[0] == mln.Output[0], "第 %d 層 mlp norm", l)
		c.putF32(base+lMLPNorm, mln.Input[1], 1, wantHidden)
		// GEGLU：up 輸出 [gate, up]，down(gelu(gate) * up)
		sp := c.onlyUser(up.Output[0], "Split")
		need(len(sp.Output) == 2 && c.attrInt(sp, "axis", 0) == 2 && len(sp.Input) == 1, "第 %d 層 split", l)
		gmul := c.src(down.Input[0])
		need(gmul != nil && gmul.OpType == "Mul" && gmul.Input[1] == sp.Output[1], "第 %d 層 gate * up", l)
		need(c.gelu(gmul.Input[0]) == sp.Output[0], "第 %d 層 gelu(gate)", l)
		res2 := c.onlyUser(down.Output[0], "Add")
		need(slices.Contains(res2.Input, res1.Output[0]), "第 %d 層 mlp 殘差", l)
		xIn = res2.Output[0]
		c.putLinear(base+lQ, q.Input[1], wantHidden, wantHidden)
		c.putLinear(base+lK, k.Input[1], wantHidden, wantHidden)
		c.putLinear(base+lV, v.Input[1], wantHidden, wantHidden)
		c.putLinear(base+lO, o.Input[1], wantHidden, wantHidden)
		c.putLinear(base+lUp, up.Input[1], wantHidden, 2*wantInter)
		c.putLinear(base+lDown, down.Input[1], wantInter, wantHidden)
	}
	return xIn, maskAdd
}

// rotary 核對 freqs = inv_freq · positions、emb = cat(freqs, freqs)，回傳 inv_freq 與位置的來源。
func (c *conv) rotary() ([]float32, string) {
	var mm []*node
	for _, n := range c.g.Nodes {
		if n.OpType == "MatMul" {
			if _, w := c.g.Init[n.Input[0]]; w {
				mm = append(mm, n)
			}
		}
	}
	need(len(mm) == 1, "旋轉位置的頻率")
	t := c.dims(mm[0].Input[0], 1, headDim/2, 1)
	inv, err := t.float32s()
	need(err == nil, "%v", err)
	cast := c.src(mm[0].Input[1])
	need(cast != nil && cast.OpType == "Cast" && c.attrInt(cast, "to", 0) == onnxFloat, "旋轉位置的 Cast")
	un := c.src(cast.Input[0])
	need(un != nil && un.OpType == "Unsqueeze", "旋轉位置的 Unsqueeze")
	return inv, un.Input[0]
}

func (c *conv) head(lns []*node, last string, gatherAxis0 *node) {
	fln := lns[2*wantLayers]
	need(fln.Input[0] == last, "final norm 的輸入")
	c.putF32(sEmbNorm, lns[0].Input[1], 1, wantHidden)
	c.putF32(sFinalNorm, fln.Input[1], 1, wantHidden)
	need(gatherAxis0.Input[0] == fln.Output[0] && c.attrInt(gatherAxis0, "axis", 0) == 0, "去掉批次維度")
	c.wantScalar(gatherAxis0.Input[1], 0, "批次索引")
}

// denseGemm 核對 Gemm(x, Wᵀ[, b])。
func (c *conv) denseGemm(n *node, bias bool) {
	need(n.OpType == "Gemm" && c.attrInt(n, "transB", 0) == 1 && c.attrInt(n, "transA", 0) == 0, "%s Gemm", n.Name)
	for _, k := range []string{"alpha", "beta"} {
		if a, ok := n.Attr[k]; ok {
			need(a.F == 1, "%s %s", n.Name, k)
		}
	}
	need(len(n.Input) == 2 || bias && len(n.Input) == 3, "%s 的 bias", n.Name)
}

func (c *conv) convert() (cfg header) {
	counts := map[string]int{}
	for _, n := range c.g.Nodes {
		counts[n.OpType]++
		need(n.Domain == "", "%s 的運算子網域 %q", n.Name, n.Domain)
	}
	cfg.inv = [64]float32{}
	switch {
	case slices.Equal(c.g.Inputs, selectInputs) && slices.Equal(c.g.Outputs, []string{"scores"}):
		cfg.kind = KindSelect
		need(mapsEqual(counts, selectOps), "運算子數量不同：%v", counts)
	case slices.Equal(c.g.Inputs, []string{"ids"}) && slices.Equal(c.g.Outputs, []string{"probs"}):
		cfg.kind = KindPunct
		need(mapsEqual(counts, punctOps), "運算子數量不同：%v", counts)
	default:
		need(false, "輸入 %v、輸出 %v", c.g.Inputs, c.g.Outputs)
	}
	lns := c.layerNorms()
	gathers := map[string]*node{} // 輸入名稱 → Gather(初始值, 輸入)
	var gatherAxis0 *node
	for _, n := range c.g.Nodes {
		if n.OpType != "Gather" {
			continue
		}
		if _, w := c.g.Init[n.Input[0]]; w {
			gathers[n.Input[1]] = n
		} else {
			need(gatherAxis0 == nil, "多出的 Gather")
			gatherAxis0 = n
		}
	}
	need(gatherAxis0 != nil, "去掉批次維度的 Gather")
	dec, ok := gathers["ids"]
	need(ok, "字的嵌入")
	decT := c.init(dec.Input[0])
	need(len(decT.Dims) == 2 && decT.Dims[1] == wantHidden && decT.Dims[0] > 8, "字的嵌入形狀 %v", decT.Dims)
	vocab := int(decT.Dims[0])
	inv, posSrc := c.rotary()
	copy(cfg.inv[:], inv)
	cfg.hidden, cfg.layers, cfg.heads, cfg.headDim, cfg.inter, cfg.vocab = wantHidden, wantLayers, wantHeads, headDim, wantInter, vocab
	cfg.eps, cfg.scale = float32(1e-5), 0.125
	cfg.block = 16
	c.putF32(sDecEmb, dec.Input[0], vocab, wantHidden)

	if cfg.kind == KindSelect {
		// 嵌入：where(types == 1, base[bases] + tone[tones], decoder[ids]) + type[types]
		need(posSrc == "positions", "旋轉位置應來自 positions")
		for _, in := range []string{"bases", "tones", "types"} {
			_, ok := gathers[in]
			need(ok, "%s 的嵌入", in)
		}
		base, tone, typ := gathers["bases"], gathers["tones"], gathers["types"]
		var where []*node
		for _, n := range c.g.Nodes {
			if n.OpType == "Where" && c.src(n.Input[2]) == dec {
				where = append(where, n)
			}
		}
		need(len(where) == 1, "嵌入的 Where")
		un := c.src(where[0].Input[0])
		eq := c.src(un.Input[0])
		need(un.OpType == "Unsqueeze" && eq != nil && eq.OpType == "Equal" && eq.Input[0] == "types", "讀音位置是 types == k")
		cfg.readingType = int(c.scalar(eq.Input[1]))
		addRT := c.src(where[0].Input[1])
		need(addRT != nil && addRT.OpType == "Add" && c.src(addRT.Input[0]) == base && c.src(addRT.Input[1]) == tone, "base + tone")
		addTy := c.onlyUser(where[0].Output[0], "Add")
		need(c.src(addTy.Input[1]) == typ, "type 嵌入")
		need(c.onlyUser(addTy.Output[0], "LayerNormalization") == lns[0], "嵌入的 norm")
		bT, tT, yT := c.init(base.Input[0]), c.init(tone.Input[0]), c.init(typ.Input[0])
		need(len(bT.Dims) == 2 && len(tT.Dims) == 2 && len(yT.Dims) == 2, "嵌入形狀")
		cfg.nBases, cfg.nTones, cfg.nTypes = int(bT.Dims[0]), int(tT.Dims[0]), int(yT.Dims[0])
		c.putF32(sBaseEmb, base.Input[0], cfg.nBases, wantHidden)
		c.putF32(sToneEmb, tone.Input[0], cfg.nTones, wantHidden)
		c.putF32(sTypeEmb, typ.Input[0], cfg.nTypes, wantHidden)

		last, maskAdd := c.trunk(lns, lns[0].Output[0])
		// 遮罩：mask 為真處加 0，否則加 float32 最小值
		mf := c.src(maskAdd)
		need(mf != nil && mf.OpType == "Where", "遮罩的 Where")
		not := c.src(mf.Input[0])
		need(not != nil && not.OpType == "Not" && not.Input[0] == "mask", "遮罩取反")
		c.wantScalar(mf.Input[1], -math.MaxFloat32, "遮罩填值")
		zeros := c.src(mf.Input[2])
		need(zeros != nil && zeros.OpType == "Expand", "遮罩的 0")
		c.wantScalar(zeros.Input[0], 0, "遮罩的 0")

		c.head(lns, last, gatherAxis0)
		// 頭：proj_pos 的列 → dense → GELU → norm → 輸出層（tied，只取 out_ids 列）→ log softmax
		gnd := c.onlyUser(gatherAxis0.Output[0], "GatherND")
		pu := c.src(gnd.Input[1])
		need(pu != nil && pu.OpType == "Unsqueeze" && pu.Input[0] == "proj_pos", "頭只取 proj_pos 的列")
		dense := c.onlyUser(gnd.Output[0], "Gemm")
		c.denseGemm(dense, false)
		c.dims(dense.Input[1], wantHidden, wantHidden)
		c.putF32(sHeadDense, dense.Input[1], wantHidden, wantHidden)
		hln := lns[2*wantLayers+1]
		need(c.gelu(hln.Input[0]) == dense.Output[0], "頭的 GELU")
		c.putF32(sHeadNorm, hln.Input[1], 1, wantHidden)
		out := c.onlyUser(hln.Output[0], "Gemm")
		c.denseGemm(out, true)
		wg, bg := c.src(out.Input[1]), c.src(out.Input[2])
		need(wg != nil && bg != nil && wg.OpType == "GatherND" && bg.OpType == "GatherND", "輸出層取 out_ids 列")
		need(wg.Input[0] == dec.Input[0], "輸出層與輸入嵌入共用（tied）")
		need(wg.Input[1] == bg.Input[1], "權重與 bias 取同樣的列")
		ou := c.src(wg.Input[1])
		need(ou != nil && ou.OpType == "Unsqueeze", "out_ids 索引")
		ids, err := c.init(ou.Input[0]).int64s()
		need(err == nil && len(ids) > 0, "out_ids")
		seen := map[int64]bool{}
		for _, x := range ids {
			need(x >= 0 && x < int64(vocab) && !seen[x], "out_ids 範圍或重複")
			seen[x] = true
		}
		cfg.nOut = len(ids)
		c.used[ou.Input[0]] = true
		idb := i64bytes(ids)
		c.out = append(c.out, tensorOut{slot: sOutIDs, dtype: dtI64, rows: 1, cols: len(ids), size: len(idb), data: func() []byte { return idb }, same: -1})
		bias := c.dims(bg.Input[0], int64(vocab))
		bv, err := bias.float32s()
		need(err == nil, "%v", err)
		c.used[bg.Input[0]] = true
		full := make([]float32, vocab) // 不在 out_ids 的列機率為 0
		for i := range full {
			full[i] = float32(math.Inf(-1))
		}
		for _, x := range ids {
			need(!math.IsNaN(float64(bv[x])) && !math.IsInf(float64(bv[x]), 0), "輸出 bias 不是有限值")
			full[x] = bv[x]
		}
		fb := f32bytes(full)
		c.out = append(c.out, tensorOut{slot: sOutBias, dtype: dtF32, rows: 1, cols: vocab, size: len(fb), data: func() []byte { return fb }, same: -1})
		c.out = append(c.out, tensorOut{slot: sOutQ, dtype: dtF32, rows: vocab, cols: wantHidden, size: 4 * vocab * wantHidden, same: sDecEmb})
		lsm := c.onlyUser(out.Output[0], "LogSoftmax")
		need(c.attrInt(lsm, "axis", -1) == -1, "log softmax 的軸")
		// 分數：sum(log_softmax[target_node, target_ids])
		tg := c.onlyUser(lsm.Output[0], "GatherND")
		cat := c.src(tg.Input[1])
		need(cat != nil && cat.OpType == "Concat" && len(cat.Input) == 2, "目標索引")
		tn, ti := c.src(cat.Input[0]), c.src(cat.Input[1])
		need(tn != nil && ti != nil && tn.Input[0] == "target_node" && ti.Input[0] == "target_ids", "目標索引是 [target_node, target_ids]")
		rs := c.onlyUser(tg.Output[0], "ReduceSum")
		need(rs.Output[0] == "scores" && c.attrInt(rs, "keepdims", 1) == 0, "分數是目標的對數機率和")
		c.wantScalar(rs.Input[1], -1, "加總的軸")
	} else {
		// 嵌入：decoder[ids] + type[0]；位置 0..L-1；沒有遮罩
		typ, ok := gathers["zeros_like"]
		if !ok {
			for in, n := range gathers {
				if in != "ids" {
					typ = n
				}
			}
		}
		need(typ != nil && len(gathers) == 2, "type 嵌入")
		zl := c.src(typ.Input[1])
		need(zl != nil && zl.OpType == "Expand", "type 全為 0")
		c.wantScalar(zl.Input[0], 0, "type 0")
		add := c.onlyUser(dec.Output[0], "Add")
		need(c.src(add.Input[1]) == typ && c.onlyUser(add.Output[0], "LayerNormalization") == lns[0], "嵌入的和與 norm")
		yT := c.init(typ.Input[0])
		need(len(yT.Dims) == 2, "type 嵌入形狀")
		cfg.nTypes = int(yT.Dims[0])
		c.putF32(sTypeEmb, typ.Input[0], cfg.nTypes, wantHidden)
		rg := c.src(posSrc)
		need(rg != nil && rg.OpType == "Range", "位置是 Range")
		c.wantScalar(rg.Input[0], 0, "位置從 0")
		c.wantScalar(rg.Input[2], 1, "位置間隔 1")
		cfg.readingType = 1 // 用不到：補標點的 types 全為 0

		last, maskAdd := c.trunk(lns, lns[0].Output[0])
		zeros := c.src(maskAdd)
		need(zeros != nil && zeros.OpType == "Expand", "雙向注意力沒有遮罩")
		c.wantScalar(zeros.Input[0], 0, "注意力加 0")

		c.head(lns, last, gatherAxis0)
		dense := c.onlyUser(gatherAxis0.Output[0], "Gemm")
		c.denseGemm(dense, false)
		c.dims(dense.Input[1], wantHidden, wantHidden)
		c.putF32(sHeadDense, dense.Input[1], wantHidden, wantHidden)
		hln := lns[2*wantLayers+1]
		need(c.gelu(hln.Input[0]) == dense.Output[0], "頭的 GELU")
		c.putF32(sHeadNorm, hln.Input[1], 1, wantHidden)
		g1 := c.onlyUser(hln.Output[0], "Gemm")
		c.denseGemm(g1, true)
		c.dims(g1.Input[1], wantHidden, wantHidden)
		c.dims(g1.Input[2], wantHidden)
		c.putF32(sCls1W, g1.Input[1], wantHidden, wantHidden)
		c.putF32(sCls1B, g1.Input[2], 1, wantHidden)
		var g2 *node
		for _, n := range c.users[g1.Output[0]] {
			if n.OpType == "Mul" && len(c.users[n.Output[0]]) == 1 && c.users[n.Output[0]][0].OpType == "Gemm" {
				g2 = c.users[n.Output[0]][0]
			}
		}
		need(g2 != nil && c.gelu(g2.Input[0]) == g1.Output[0], "分類頭的 GELU")
		c.denseGemm(g2, true)
		w2 := c.init(g2.Input[1])
		need(len(w2.Dims) == 2 && w2.Dims[1] == wantHidden && w2.Dims[0] >= 2 && w2.Dims[0] <= 64, "分類頭形狀 %v", w2.Dims)
		cfg.classes = int(w2.Dims[0])
		c.dims(g2.Input[2], int64(cfg.classes))
		c.putF32(sCls2W, g2.Input[1], cfg.classes, wantHidden)
		c.putF32(sCls2B, g2.Input[2], 1, cfg.classes)
		sm := c.onlyUser(g2.Output[0], "Softmax")
		need(sm.Output[0] == "probs" && c.attrInt(sm, "axis", -1) == -1, "輸出是 softmax 機率")
	}
	// 每個大的初始值都要用到（小的是常數）
	for name, t := range c.g.Init {
		need(t.size() < 4096 || c.used[name], "沒用到的權重 %s", name)
	}
	return cfg
}

func i64bytes(v []int64) []byte {
	b := make([]byte, 8*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint64(b[8*i:], uint64(x))
	}
	return b
}

func mapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

type header struct {
	kind                                                                       int
	hidden, layers, heads, headDim, inter, vocab, nBases, nTones, nTypes, nOut int
	block, readingType, classes                                                int
	eps, scale                                                                 float32
	inv                                                                        [64]float32
}

// Convert 讀 model.onnx 的內容，把 qsel 檔寫到 w：先留檔頭的位置，資料段逐個張量寫出並算雜湊，最後回頭寫檔頭。
func Convert(model []byte, w io.WriteSeeker) (Info, error) { return convert(model, w, nil) }

// 未指定格式時依計算圖決定，與來源檔名和所在目錄無關。
func useCompact(kind int, override *bool) bool {
	if override != nil {
		return *override
	}
	return kind == KindSelect
}

func convert(model []byte, w io.WriteSeeker, compact *bool) (info Info, err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(refused)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	g, err := parseModel(model)
	if err != nil {
		return info, err
	}
	c := &conv{g: g, producer: map[string]*node{}, users: map[string][]*node{}, used: map[string]bool{}}
	for _, n := range g.Nodes {
		for _, o := range n.Output {
			need(c.producer[o] == nil, "%s 有兩個來源", o)
			c.producer[o] = n
		}
		for _, in := range n.Input {
			c.users[in] = append(c.users[in], n)
		}
	}
	cfg := c.convert()
	fileVersion := version
	if useCompact(cfg.kind, compact) {
		c.out = compactTensors(cfg.kind, c.out)
		fileVersion = versionCompact
	}

	// 資料段：照 slot 排，每個張量對齊一頁；共用的 slot 指向同一段
	slices.SortFunc(c.out, func(a, b tensorOut) int { return a.slot - b.slot })
	type entry struct{ slot, dtype, rows, cols, off, length int }
	at := map[int]entry{}
	var table []entry
	end := 0
	for _, t := range c.out {
		if t.same >= 0 {
			continue
		}
		off := (end + tensorAlign - 1) / tensorAlign * tensorAlign
		e := entry{t.slot, t.dtype, t.rows, t.cols, off, t.size}
		end = off + t.size
		at[t.slot] = e
		table = append(table, e)
	}
	for _, t := range c.out {
		if t.same >= 0 {
			e := at[t.same]
			need(e.length == t.size, "共用的 slot 大小")
			table = append(table, entry{t.slot, t.dtype, t.rows, t.cols, e.off, e.length})
		}
	}
	slices.SortFunc(table, func(a, b entry) int { return a.slot - b.slot })
	size := hdrFixed + hdrEntry*len(table)
	need(size <= dataAlign, "張量表太大")

	if _, err = w.Write(make([]byte, dataAlign)); err != nil {
		return info, err
	}
	sum := sha256.New()
	out := io.MultiWriter(w, sum)
	written := 0
	for _, t := range c.out {
		if t.same >= 0 {
			continue
		}
		e := at[t.slot]
		if _, err = out.Write(make([]byte, e.off-written)); err != nil {
			return info, err
		}
		b := t.data()
		need(len(b) == t.size, "slot %d 大小 %d，應為 %d", t.slot, len(b), t.size)
		if _, err = out.Write(b); err != nil {
			return info, err
		}
		written = e.off + len(b)
	}
	dataSHA := sum.Sum(nil)
	srcSHA := sha256.Sum256(model)
	h := make([]byte, size)
	copy(h, magic)
	le := binary.LittleEndian
	le.PutUint32(h[8:], uint32(fileVersion))
	le.PutUint32(h[12:], uint32(size))
	le.PutUint32(h[20:], uint32(cfg.kind))
	le.PutUint64(h[24:], dataAlign)
	le.PutUint64(h[32:], uint64(written))
	copy(h[40:], dataSHA)
	copy(h[72:], srcSHA[:])
	for i, v := range []int{cfg.hidden, cfg.layers, cfg.heads, cfg.headDim, cfg.inter, cfg.vocab, cfg.nBases, cfg.nTones,
		cfg.nTypes, cfg.nOut, cfg.block, cfg.readingType} {
		le.PutUint32(h[104+4*i:], uint32(v))
	}
	le.PutUint32(h[152:], math.Float32bits(cfg.eps))
	le.PutUint32(h[156:], math.Float32bits(cfg.scale))
	for i, v := range cfg.inv {
		le.PutUint32(h[160+4*i:], math.Float32bits(v))
	}
	le.PutUint32(h[416:], uint32(len(table)))
	for i, e := range table {
		p := h[hdrFixed+hdrEntry*i:]
		le.PutUint32(p, uint32(e.slot))
		le.PutUint32(p[4:], uint32(e.dtype))
		le.PutUint32(p[8:], uint32(e.rows))
		le.PutUint32(p[12:], uint32(e.cols))
		le.PutUint64(p[16:], uint64(e.off))
		le.PutUint64(p[24:], uint64(e.length))
	}
	le.PutUint32(h[16:], crc32.ChecksumIEEE(h)) // 計算時這 4 bytes 是 0
	if _, err = w.Seek(0, io.SeekStart); err == nil {
		_, err = w.Write(h)
	}
	if err == nil {
		_, err = w.Seek(0, io.SeekEnd)
	}
	info = Info{Kind: cfg.kind, Hidden: cfg.hidden, Layers: cfg.layers, Inter: cfg.inter, Vocab: cfg.vocab,
		Classes: cfg.classes, SourceSHA256: hex.EncodeToString(srcSHA[:]), DataSHA256: hex.EncodeToString(dataSHA)}
	return info, err
}
