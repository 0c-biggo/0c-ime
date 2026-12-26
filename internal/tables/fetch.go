package tables

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// fetchTimeout 是整個下載（含轉址）的上限；測試會縮短它。
var fetchTimeout = 2 * time.Minute

var errNotSecure = errors.New("redirected away from https")

// Fetch 下載網址上的碼表，回傳內容與檔名（看不出是碼表檔的名稱就留空）。只走 https，轉址後也是。
// 錯誤裡不帶網址：它可能含有使用者私人的下載連結。
func Fetch(client *http.Client, userAgent, address string) (data []byte, name string, err error) {
	u, err := url.Parse(strings.TrimSpace(address))
	switch {
	case err != nil || u.Hostname() == "" || u.Scheme != "https":
		return nil, "", errorf("請貼 https:// 開頭的完整網址。")
	case u.User != nil:
		return nil, "", errorf("網址裡不能有帳號或密碼。")
	}
	u.Fragment = ""
	rawFile(u)

	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", errorf("請貼 https:// 開頭的完整網址。")
	}
	if userAgent != "" {
		request.Header.Set("User-Agent", userAgent)
	}
	secured := *client
	secured.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" {
			return errNotSecure
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	response, err := secured.Do(request)
	if err != nil {
		return nil, "", fetchError(err)
	}
	defer response.Body.Close()
	switch code := response.StatusCode; {
	case code == http.StatusOK:
	case code == http.StatusNotFound || code == http.StatusGone:
		return nil, "", errorf("這個網址沒有檔案（%d），請檢查網址。", code)
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, "", errorf("這個網站不讓程式直接下載（%d）。請用瀏覽器下載，再選檔案匯入。", code)
	default:
		return nil, "", errorf("這個網站現在不能下載（%d），請稍後再試。", code)
	}
	if response.ContentLength > MaxSource {
		return nil, "", tooLarge()
	}
	data, err = io.ReadAll(io.LimitReader(response.Body, MaxSource+1))
	switch {
	case err != nil:
		return nil, "", fetchError(err)
	case len(data) > MaxSource:
		return nil, "", tooLarge()
	case isHTML(data):
		return nil, "", errorf("這個網址是網頁，不是碼表檔。請貼碼表檔案的網址。")
	}
	return data, fileName(response), nil
}

func fetchError(err error) error {
	var timeout net.Error
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errNotSecure):
		return &Error{"這個網址會轉到不安全的 http:// 位址，沒有下載。", err}
	case errors.As(err, &timeout) && timeout.Timeout():
		return &Error{"下載太久沒有完成。請檢查網路，或用瀏覽器下載後再選檔案匯入。", err}
	case errors.As(err, &cert):
		return &Error{"這個網站的安全憑證有問題，沒有下載。", err}
	}
	return &Error{"連不上這個網站，或下載到一半中斷。請檢查網址和網路。", err}
}

// rawFile 把程式碼網站上「看檔案」的網頁換成檔案本身的網址；這些網站的原始檔網址會自己轉到放檔案的主機。
func rawFile(u *url.URL) {
	seg := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	switch host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."); {
	case host == "github.com" && len(seg) >= 5 && seg[2] == "blob":
		seg[2] = "raw"
	case host == "gist.github.com" && len(seg) == 2: // <使用者>/<id>
		seg = append(seg, "raw")
	default: // GitLab 可以自己架設，看路徑
		i := strings.Index(u.EscapedPath(), "/-/blob/")
		if i < 0 {
			return
		}
		seg = strings.Split(strings.Trim(strings.Replace(u.EscapedPath(), "/-/blob/", "/-/raw/", 1), "/"), "/")
	}
	if raw, err := url.Parse("/" + strings.Join(seg, "/")); err == nil {
		u.Path, u.RawPath, u.RawQuery = raw.Path, raw.RawPath, ""
	}
}

// isHTML 看內容，不看 Content-Type：有些網站把純文字檔也標成 text/html。
func isHTML(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	return strings.HasPrefix(http.DetectContentType(data), "text/html")
}

// fileName 只收看起來是碼表檔的名稱：網址最後一段也可能是下載連結的密碼。
func fileName(response *http.Response) string {
	_, params, _ := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	for _, name := range []string{params["filename"], response.Request.URL.Path} {
		name = path.Base(strings.ReplaceAll(name, `\`, "/"))
		switch strings.ToLower(path.Ext(name)) {
		case ".cin", ".tab", ".txt":
			if printable(name) {
				return name
			}
		}
	}
	return ""
}
