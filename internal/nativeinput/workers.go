package nativeinput

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// Evaluate 各行程只載入一次詞庫，執行 setup 後暫停學習，每例開始前取消組字。
// 結果按輸入順序合併。任一引擎失敗時停止分派，等所有管道關閉後回報錯誤。
func Evaluate[T, R any](server, pack string, workers int, jobs []T, setup func(*Evaluator) error, visit func(*Evaluator, T) ([]R, error)) ([]R, error) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	var wg sync.WaitGroup
	var next atomic.Int64
	rows := make([][]R, len(jobs))
	for range min(max(1, workers), len(jobs)) {
		wg.Go(func() {
			e, err := OpenEvaluator(server, pack)
			if err != nil {
				cancel(err)
				return
			}
			defer func() {
				if err := e.Close(); err != nil {
					cancel(err)
				}
			}()
			if setup != nil {
				if err = setup(e); err != nil {
					cancel(err)
					return
				}
			}
			e.Do(proto.Request{Type: proto.Pause, On: true})
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(jobs) {
					return
				}
				e.Do(proto.Request{Type: proto.Cancel})
				if e.Err() != nil {
					cancel(e.Err())
					return
				}
				rows[i], err = visit(e, jobs[i])
				if err = errors.Join(e.Err(), err); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	var results []R
	for _, row := range rows {
		results = append(results, row...)
	}
	return results, nil
}
