package main

import (
	"errors"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func pages(e *nativeinput.Evaluator, list *proto.CandidateList) ([]string, error) {
	var items []string
	for i := 0; i < list.Pages; i++ {
		page := e.Do(proto.Request{Type: proto.Page, Index: i}).Candidates
		if page == nil || page.Page != i || page.Pages != list.Pages || page.Start != list.Start || page.Length != list.Length {
			return nil, errors.New("單字候選翻頁失敗")
		}
		for _, item := range page.Items {
			items = append(items, item.Text)
		}
	}
	return items, nil
}
