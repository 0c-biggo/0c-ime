package neuraltest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// PrepareFixtures 讀取 models repo 的 Python worker 產生的測資，也可用 ZUIN_NEURAL_FIXTURES 指定檔案。
func PrepareFixtures(t *testing.T) []byte {
	p := os.Getenv("ZUIN_NEURAL_FIXTURES")
	if p == "" {
		p = filepath.Join("..", "..", "..", "models", "data", "fixtures", "sequence-prepare-v2", "fixtures.json")
	}
	raw, err := os.ReadFile(p)
	if os.IsNotExist(err) && os.Getenv("ZUIN_NEURAL_FIXTURES") == "" {
		t.Skipf("models fixtures not available: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type FixtureTensor struct {
	Dtype     string          `json:"dtype"`
	Shape     []int           `json:"shape"`
	Data      json.RawMessage `json:"data"`
	Encoding  string          `json:"encoding"`
	TrueCount int             `json:"true_count"`
}
