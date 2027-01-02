//go:build nativecheck && !windows

package servercheck

import "github.com/0c-biggo/0c-ime/internal/product"

// wordCount 是加入 n 個自訂詞後應回報的 count。靈犀字根的詞彙頁只管理片語，自訂詞不計入。
func wordCount(n int) int {
	if product.Zigen {
		return 0
	}
	return n
}
