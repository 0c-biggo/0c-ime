// 0c-qsel 把桌面的神經模型（model.onnx）轉成原生推論用的 qsel 檔（internal/neural/qsel）。
//
//	0c-qsel -model select/model.onnx -out select/model.qsel
//	0c-qsel -fp32 -model select/model.onnx -out select/model.qsel   （產原本的 fp32 檔）
//
// 打包（scripts/prepare_neural.py）與本機下載模型（0c-update models）用同一份轉檔程式，結果逐位元相同。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
)

func main() {
	model := flag.String("model", "", "model.onnx")
	out := flag.String("out", "", "輸出的 qsel 檔")
	fp32 := flag.Bool("fp32", false, "產原本的 fp32 檔（v2），不轉精簡檔；預設產精簡檔（v3）：層內線性層 binary16、輸出層 int16，體積與常駐記憶體約減半，分數與 fp32 有小差異")
	flag.Parse()
	if *model == "" || *out == "" || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	info, err := qsel.ConvertFileCompact(*model, *out, qsel.DefaultCompact && !*fp32)
	if err != nil {
		fmt.Fprintln(os.Stderr, "0c-qsel:", err)
		os.Exit(1)
	}
	kind := map[int]string{qsel.KindSelect: "select", qsel.KindPunct: "punct"}[info.Kind]
	fmt.Printf("%s: %s, vocab %d, classes %d, model.onnx %s, data %s\n", filepath.Base(*out), kind, info.Vocab, info.Classes,
		info.SourceSHA256, info.DataSHA256)
}
