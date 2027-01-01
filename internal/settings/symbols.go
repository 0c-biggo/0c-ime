package settings

import (
	"hash/fnv"
	"io"
	"os"
)

// SymbolsFile 讀 symbols.txt（與設定檔同層，見 SymbolsPath），給核心的 SymbolFile 回呼用：
// 每次呼叫重讀檔案（上限 1MiB），stamp 是內容雜湊，改過檔下次開表生效，內容沒變核心不重解析。
// 檔案不存在、讀不到或太大時 present 為 false 或 data 為 nil，核心退回內建目錄。
func SymbolsFile(userStore string) (data []byte, stamp uint64, present bool) {
	f, err := os.Open(SymbolsPath(userStore))
	if err != nil {
		return nil, 0, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, 0, false
	}
	if info.Size() > 1<<20 {
		return nil, uint64(info.Size()) ^ 0x9e3779b97f4a7c15, true
	}
	data, err = io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		return nil, 0, false
	}
	h := fnv.New64a()
	h.Write(data)
	return data, h.Sum64() ^ uint64(len(data)), true
}
