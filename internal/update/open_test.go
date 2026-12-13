package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Open（#410 的更新說明用）跟查詢索引同一套規則：同一個 User-Agent、只走 HTTPS、不是 200 就算失敗。
func TestOpenFollowsTheFeedRules(t *testing.T) {
	var agent string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		if r.URL.Path != "/feeds/public-beta-site.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"changelog":[]}`)
	}))
	defer srv.Close()
	defer func(old string) { UserAgent = old }(UserAgent)
	UserAgent = UpdaterUserAgent("0.2.19", "linux", "amd64")

	body, err := Open(context.Background(), srv.Client(), srv.URL+"/feeds/public-beta-site.json")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != `{"changelog":[]}` || agent != "0c-update/0.2.19 (linux; amd64)" {
		t.Errorf("內容 %q、User-Agent %q", b, agent)
	}
	if _, err = Open(context.Background(), srv.Client(), srv.URL+"/feeds/missing-site.json"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("404 要算失敗：%v", err)
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("不該連到 HTTP 伺服器") }))
	defer plain.Close()
	if _, err = Open(context.Background(), plain.Client(), plain.URL+"/feeds/public-beta-site.json"); err == nil {
		t.Error("HTTP 網址要拒絕")
	}
}
