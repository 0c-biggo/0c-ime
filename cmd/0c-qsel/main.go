// 0c-qsel 把桌面的神經模型（model.onnx）轉成原生推論用的 qsel 檔（internal/neural/qsel）。
//
//	0c-qsel -model select/model.onnx -out select/model.qsel
//
// 打包與本機下載預設使用相同格式。選字用 v3，補標點用 v2。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
)

func main() {
	model := flag.String("model", "", "model.onnx")
	out := flag.String("out", "", "輸出的 qsel 檔")
	var compact *bool
	flag.BoolFunc("compact", "指定 v3 精簡格式（僅選字），-compact=false 強制使用 FP32 v2。省略時依模型種類決定", func(value string) error {
		v, err := strconv.ParseBool(value)
		compact = &v
		return err
	})
	flag.Parse()
	if *model == "" || *out == "" || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	info, err := qsel.ConvertFileCompact(*model, *out, compact)
	if err != nil {
		fmt.Fprintln(os.Stderr, "0c-qsel:", err)
		os.Exit(1)
	}
	kind := map[int]string{qsel.KindSelect: "select", qsel.KindPunct: "punct"}[info.Kind]
	fmt.Printf("%s: %s, vocab %d, classes %d, model.onnx %s, data %s\n", filepath.Base(*out), kind, info.Vocab, info.Classes,
		info.SourceSHA256, info.DataSHA256)
}
