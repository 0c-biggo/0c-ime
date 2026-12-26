package tables

import "encoding/binary"

// liu-uni.tab 的格式（公開整理見 PTT Liu 板 M.1164374563.A.41C）；除了最後一段都是小端序，位元從每個位元組的高位排起：
//
//	0     1024 個 uint16：以第一、二鍵開頭（k1*32+k2）的第一項是全部的第幾項，結束在下一格
//	2048  uint16：項數 n
//	2050  2n 位元：每個字的最高 2 位元
//	      n 位元、n 位元：用途不明的旗標、是不是最簡碼（都不用）
//	      n 個 3 位元組（大端序）：第三鍵 5 位元、第四鍵 5 位元、字的低 14 位元
//
// 不會有空白開頭的碼，所以前 4 格另外放：第二段的位置與長度、n、第三與第四段各自的長度。各版補齊的長度不同，
// 位置要照這裡寫的算，不能從 n 推。後面可能還有別的資料。
const (
	tabKeys  = " abcdefghijklmnopqrstuvwxyz,.'[]" // 0 是沒有這一鍵
	tabCount = 1024
	tabHigh  = 2050
)

// parseTab 讀 liu-uni.tab；不是這個格式或壞掉時回 nil。同一個碼的字照檔案裡的順序，相同的碼不一定相鄰。
func parseTab(data []byte) *Table {
	if len(data) < tabHigh {
		return nil
	}
	word := func(i int) int { return int(binary.LittleEndian.Uint16(data[2*i:])) }
	n := word(tabCount)
	highLen, flagLen := word(1), word(3)
	const padding = 16
	if word(0) != tabHigh || word(2) != n || word(32) != 0 || highLen < (2*n+7)/8 || highLen > (2*n+7)/8+padding || flagLen < (n+7)/8 || flagLen > (n+7)/8+padding {
		return nil
	}
	for i := 32; i < tabCount; i++ {
		if word(i) > word(i+1) {
			return nil
		}
	}
	low := tabHigh + highLen + 2*flagLen
	if low+3*n > len(data) {
		return nil
	}
	b := newBuilder(KindLingmi)
	for i := 32; i < tabCount; i++ {
		for w := word(i); w < word(i+1); w++ {
			record := int(data[low+3*w])<<16 | int(data[low+3*w+1])<<8 | int(data[low+3*w+2])
			keys := [4]int{i / 32, i % 32, record >> 19, record >> 14 & 31}
			char := rune(int(data[tabHigh+w/4])>>(6-w%4*2)&3)<<14 | rune(record&0x3fff)
			code, end := "", false
			for _, k := range keys {
				if k != 0 && end { // 空白只會在碼的後面
					code = ""
					break
				}
				if end = k == 0; !end {
					code += tabKeys[k : k+1]
				}
			}
			if char >= 0xd800 && char < 0xe000 || char >= 0xfffe {
				code = ""
			}
			b.add(code, string(char))
		}
	}
	if b.bad*100 > n { // 位置錯開或內容壞掉，不能收下一份錯字
		return nil
	}
	entries, err := b.finish()
	if err != nil {
		return nil
	}
	return &Table{Title: "嘸蝦米", Names: map[string]string{}, entries: entries}
}
