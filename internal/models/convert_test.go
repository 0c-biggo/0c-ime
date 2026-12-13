package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
)

// 測試的 model.onnx 是假的位元組：轉檔換成寫一個檔頭雜湊正確的 model.qsel（內容就是原本的位元組）。
func TestMain(m *testing.M) {
	ConvertModel = func(onnx, out string) (string, error) {
		b, err := os.ReadFile(onnx)
		if err != nil {
			return "", err
		}
		d := sha256.Sum256(b)
		sha := hex.EncodeToString(d[:])
		return sha, os.WriteFile(out, qsel.Stub(0, sha, b), 0o644)
	}
	os.Exit(m.Run())
}

// 0.2.19 以前下載的模型：權重與配對目錄只有 model.onnx。升級後要在本機重新配對一次（不連網）：轉成 model.qsel、
// 刪掉 model.onnx；引擎看得出狀態變了（EngineState），會叫 0c-update 處理。
func TestOldDownloadIsConvertedByRepair(t *testing.T) {
	f := newFixture(t)
	s := Store{Root: filepath.Join(t.TempDir(), "models")}
	if err := s.Install(context.Background(), f.lock, f.pairing(t, dictA), dictA, f.fetcher, nil); err != nil {
		t.Fatal(err)
	}
	// 改回舊版的布局
	for _, role := range Roles {
		m := f.lock.Models[role]
		w, pair := s.WeightsDir(role, m.Revision), filepath.Join(s.PairDir(dictA), role)
		onnx := f.hub.files[f.path(role, upstreamModel)]
		os.WriteFile(filepath.Join(w, upstreamModel), onnx, 0o644)
		os.Remove(filepath.Join(w, nativeModel))
		os.Remove(filepath.Join(pair, nativeModel))
		os.Link(filepath.Join(w, upstreamModel), filepath.Join(pair, upstreamModel))
	}
	old := s.EngineState(dictA)
	in := s.Inspect(f.lock, dictA)
	if in.Paired || !in.Weights || in.Need() != "repair" || in.DownloadSize() != 0 {
		t.Fatalf("舊版的模型應在本機重新配對：%+v need=%s", in, in.Need())
	}
	hits := f.hub.hits.Load()
	if err := s.Install(context.Background(), f.lock, f.pairing(t, dictA), dictA, nil, nil); err != nil {
		t.Fatal(err)
	}
	if f.hub.hits.Load() != hits {
		t.Fatal("轉檔不應連網")
	}
	assertUsable(t, s, f.lock, dictA)
	for _, role := range Roles {
		w := s.WeightsDir(role, f.lock.Models[role].Revision)
		if regular(filepath.Join(w, upstreamModel)) || !regular(filepath.Join(w, nativeModel)) ||
			!regular(filepath.Join(s.PairDir(dictA), role, nativeModel)) {
			t.Fatalf("%s：轉檔後應只留 model.qsel", role)
		}
	}
	if s.EngineState(dictA) == old {
		t.Fatal("轉檔前後的 EngineState 應不同")
	}
}
