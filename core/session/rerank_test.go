package session

import (
	"github.com/0c-biggo/0c-ime/core/rerank"
)

type rankFunc func(rerank.Request) ([]float64, error)

func (f rankFunc) Score(r rerank.Request) ([]float64, error) { return f(r) }
