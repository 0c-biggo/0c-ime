//go:build nativecheck || nativegolden

package nativecheck

import "testing"

// 第一欄開著 Caps Lock。第二欄切兩次回到注音，第一欄直到放開才打出「ㄨ」。
func TestEngineCapsGolden(t *testing.T) {
	r := newReplay(t)
	r.add("engine\t5\t", "0")
	r.add("openbox\t\t", "1")
	r.add("openbox\t\t", "2")
	r.add("keybox1\t6,1,0,0\t", "1,1\t1,0,1,1,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keybox2\t4,0,0,0\t", "1,0\t1,0,1,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("boxes\t\t", "2,0,1")
	r.add("keybox2\t4,0,0,0\t", "2,0\t1,0,0,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keybox1\t0,0,0,0\tA", "2,1\t0,0,1,1,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keybox1\t6,0,0,0\t", "3,0\t1,0,0,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keybox1\t0,0,0,0\tj", "4,0\t1,1,0,0,0,1,1\tㄨ\t\t\t0,0,0,0,0")
	r.add("boxes\t\t", "2,1,0")
	r.add("closebox\t1\t", "1")
	r.add("keybox1\t0,0,0,0\tj", "invalid")
	r.add("boxes\t\t", "1,0,0")
	r.run()
}

func TestEngineRestoreGolden(t *testing.T) {
	r := newReplay(t)
	r.add("engine\t1\t", "0")
	r.add("openbox\t\t", "1")
	r.add("keybox1\t0,0,0,0\tt", "1,0\t1,1,0,0,0,1,1\tㄔ\t\t\t0,0,0,0,0")
	r.add("keybox1\t4,0,0,0\t", "2,0\t1,0,1,0,0,0,0\t\t\t\t0,0,0,0,0")
	r.add("keybox1restore\t4,0,0,0\t", "3,0\t1,1,0,0,0,1,1\tㄔ\t\t\t0,0,0,0,0")
	r.add("keybox1\t0,0,0,0\t ", "4,0\t1,1,0,0,0,1,1\t吃\t\t\t0,0,0,0,0")
	r.run()
}
