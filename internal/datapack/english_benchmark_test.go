package datapack_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/englishpack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

var benchmarkSnapshot proto.Snapshot

func BenchmarkEnglishPackLoad(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "pack")
	if err := englishpack.CompileRanked("../../data/english", dir); err != nil {
		b.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	d, _, err := englishpack.Load(dir)
	if err != nil {
		b.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	runtime.KeepAlive(d)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d, _, err := englishpack.Load(dir)
		if err != nil {
			b.Fatal(err)
		}
		runtime.KeepAlive(d)
	}
	b.StopTimer()
	b.ReportMetric(float64(retained), "retained-B")
}

// ns/op 含 Go 管道往返，配置統計只涵蓋 Go 行程。engine-ns/op、p95-ns 和 p99-ns
// 只計 C 核心處理按鍵的時間。四組都先走過一次相同的輸入再開始量測。
func BenchmarkFullPackMixedKeys(b *testing.B) {
	benchmarkFullPackMixedKeys(b, false, false)
}

func BenchmarkFullPackMixedKeysWithPersonalStore(b *testing.B) {
	benchmarkFullPackMixedKeys(b, true, false)
}

func BenchmarkFullPackEnglishModeKeys(b *testing.B) {
	benchmarkFullPackMixedKeys(b, false, true)
}

func BenchmarkFullPackEnglishModeKeysWithPersonalStore(b *testing.B) {
	benchmarkFullPackMixedKeys(b, true, true)
}

// 舊基準在第 100 至 102 天每天確認每個識別字一次，時鐘推到第 103 天。
// 每個詞的證據相同，用單筆快照展開，保留一次尚待計算的衰減。
func fullEnglishStore(t testing.TB) []byte {
	t.Helper()
	words := make(map[string]any, 1024)
	for i := range 1024 {
		key := fmt.Sprintf("project_%04d", i)
		words[key] = map[string]any{
			"Text": key, "Confirmed": 2.9770426991973746, "Days": 2.988484533483519,
			"Usage": 2.9320015723446624, "Updated": 102 * 86400, "Day": 102, "DayConfirmed": 1, "Suspicious": false,
		}
	}
	data, err := json.Marshal(map[string]any{"Format": 8, "Time": 103 * 86400, "TimeSet": true, "English": words})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func benchmarkFullPackMixedKeys(b *testing.B, saturated, englishMode bool) {
	e := openKeyboard(b, keyboardPack(b))
	var store []byte
	if saturated {
		store = fullEnglishStore(b)
	}
	opts := nativeinput.Options{Layout: "standard", MixedInput: true, EnglishAutocomplete: englishMode}
	if err := e.RestoreKeyboard(opts, store); err != nil {
		b.Fatal(err)
	}
	if englishMode {
		if s := e.Do(proto.Request{Type: proto.Mode, On: true}); s.Mode != proto.ModeEnglish || e.Err() != nil {
			b.Fatal("切換英文模式失敗", e.Err())
		}
	}
	var events []proto.Request
	texts := []string{"ji3helloji3", "configuration", "recieve", "https://example.com/a?q=1", "I need notification", "aji3t "}
	if englishMode {
		texts = []string{"hello", "configuration", "recieve", "teh", "https://example.com/a?q=1", "I need notification"}
	}
	for _, text := range texts {
		for _, k := range text {
			events = append(events, proto.Request{Type: proto.Key, Key: string(k)})
		}
		events = append(events, proto.Request{Type: proto.Cancel})
	}
	for _, event := range events {
		if _, _, err := e.Timed(event); err != nil {
			b.Fatal(err)
		}
	}
	samples := make([]int64, 0, min(b.N, 100000))
	var total time.Duration
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap, duration, err := e.Timed(events[i%len(events)])
		if err != nil {
			b.Fatal(err)
		}
		benchmarkSnapshot = snap
		total += duration
		if len(samples) < cap(samples) {
			samples = append(samples, duration.Nanoseconds())
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(total)/float64(b.N), "engine-ns/op")
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	if len(samples) > 0 {
		b.ReportMetric(float64(samples[(len(samples)-1)*95/100]), "p95-ns")
		b.ReportMetric(float64(samples[(len(samples)-1)*99/100]), "p99-ns")
	}
}
