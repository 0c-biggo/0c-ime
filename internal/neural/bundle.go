package neural

import "runtime"

// MaxThreads 是 worker 接受的 threads 上限，與 worker.c 的檢查一致。
const MaxThreads = 8

// DefaultThreads 用滿 CPU 到上限為止：推論只在按鍵與提交時短暫執行，閒置時不占用。
func DefaultThreads() int {
	return max(1, min(MaxThreads, runtime.NumCPU()))
}
