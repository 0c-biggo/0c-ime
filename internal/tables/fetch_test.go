package tables

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestRawFile(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/o/r/blob/main/cin/liu.cin":                   "https://github.com/o/r/raw/main/cin/liu.cin",
		"https://www.github.com/o/r/blob/a/b/%E7%A2%BC%20.cin?plain=1":   "https://www.github.com/o/r/raw/a/b/%E7%A2%BC%20.cin",
		"https://github.com/o/r/raw/main/liu.cin":                        "https://github.com/o/r/raw/main/liu.cin",
		"https://github.com/o/r":                                         "https://github.com/o/r",
		"https://raw.githubusercontent.com/o/r/main/blob/x/y.cin?token=": "https://raw.githubusercontent.com/o/r/main/blob/x/y.cin?token=",
		"https://gist.github.com/o/0123abc":                              "https://gist.github.com/o/0123abc/raw",
		"https://gist.github.com/o/0123abc/raw/liu.cin":                  "https://gist.github.com/o/0123abc/raw/liu.cin",
		"https://gitlab.com/g/s/p/-/blob/main/liu.cin?ref_type=heads":    "https://gitlab.com/g/s/p/-/raw/main/liu.cin",
		"https://git.example.org/g/p/-/blob/main/liu.cin":                "https://git.example.org/g/p/-/raw/main/liu.cin",
		"https://example.org/blob/liu.cin?id=1":                          "https://example.org/blob/liu.cin?id=1",
	} {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if rawFile(u); u.String() != want {
			t.Errorf("%s\n有 %s\n要 %s", in, u, want)
		}
	}
}

// toServer 把每個 https 網址都送到測試伺服器，原本的主機留在 Host。
type toServer struct{ address string }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host, r.URL.Scheme, r.URL.Host = r.URL.Host, "http", s.address
	return http.DefaultTransport.RoundTrip(r)
}

func TestFetch(t *testing.T) {
	big := strings.Repeat("a 天\n", MaxSource/6+1)
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "0c-test/1" {
			t.Errorf("User-Agent：%q", r.UserAgent())
		}
		switch r.Host + r.URL.Path {
		case "github.com/o/r/raw/main/liu.cin":
			http.Redirect(w, r, "https://raw.example/o/r/main/liu.cin", http.StatusFound)
		case "raw.example/o/r/main/liu.cin", "example.org/secret-token":
			io.WriteString(w, sample)
		case "example.org/dl":
			w.Header().Set("Content-Disposition", `attachment; filename="C:\\temp\\my.cin"`)
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, sample)
		case "example.org/page":
			io.WriteString(w, "\n<!DOCTYPE html><html></html>")
		case "example.org/insecure":
			http.Redirect(w, r, "http://example.org/liu.cin", http.StatusFound)
		case "example.org/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "example.org/login":
			w.WriteHeader(http.StatusForbidden)
		case "example.org/busy":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "example.org/big":
			w.Header().Set("Content-Length", "33554433")
			w.WriteHeader(http.StatusOK)
		case "example.org/endless":
			w.(http.Flusher).Flush() // 沒有 Content-Length
			io.WriteString(w, big)
		case "example.org/cut":
			w.Header().Set("Content-Length", "1000")
			io.WriteString(w, sample)
		case "example.org/slow":
			io.WriteString(w, sample)
			w.(http.Flusher).Flush()
			<-stop
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	defer close(stop)
	client := &http.Client{Transport: toServer{strings.TrimPrefix(server.URL, "http://")}}
	get := func(address string) ([]byte, string, error) { return Fetch(client, "0c-test/1", address) }

	for address, want := range map[string]string{
		" https://github.com/o/r/blob/main/liu.cin#L3 ": "liu.cin", "https://example.org/secret-token": "", "https://example.org/dl": "my.cin",
	} {
		if data, name, err := get(address); err != nil || string(data) != sample || name != want {
			t.Errorf("%s：%q %v", address, name, err)
		}
	}

	old := fetchTimeout
	defer func() { fetchTimeout = old }()
	for address, want := range map[string]string{
		"http://example.org/liu.cin": "請貼 https:// 開頭的完整網址。", "example.org/liu.cin": "請貼 https:// 開頭的完整網址。", "": "請貼 https:// 開頭的完整網址。",
		"file:///etc/passwd": "請貼 https:// 開頭的完整網址。", "https://me:pw@example.org/a.cin": "網址裡不能有帳號或密碼。",
		"https://example.org/page": "這個網址是網頁，不是碼表檔。請貼碼表檔案的網址。", "https://example.org/none.cin": "這個網址沒有檔案（404），請檢查網址。",
		"https://example.org/insecure": "這個網址會轉到不安全的 http:// 位址，沒有下載。",
		"https://example.org/login":    "這個網站不讓程式直接下載（403）。請用瀏覽器下載，再選檔案匯入。", "https://example.org/busy": "這個網站現在不能下載（503），請稍後再試。",
		"https://example.org/big": "這個檔案超過 32 MB，不像是碼表檔。", "https://example.org/endless": "這個檔案超過 32 MB，不像是碼表檔。",
		"https://example.org/loop": "連不上這個網站，或下載到一半中斷。請檢查網址和網路。", "https://example.org/cut": "連不上這個網站，或下載到一半中斷。請檢查網址和網路。",
		"https://example.org/slow": "下載太久沒有完成。請檢查網路，或用瀏覽器下載後再選檔案匯入。",
	} {
		fetchTimeout = old
		if strings.HasSuffix(address, "/slow") {
			fetchTimeout = 100 * time.Millisecond
		}
		if _, _, err := get(address); err == nil || err.Error() != want {
			t.Errorf("%s：%v", address, err)
		}
	}
}
