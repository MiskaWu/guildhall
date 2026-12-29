package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// roundTrip 是假的轉檔服務，不開連線，讓測試能用假時鐘。
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func sent(t *testing.T, r *http.Request) string {
	t.Helper()
	f, _, err := r.FormFile("files")
	if err != nil {
		t.Error(err)
		return ""
	}
	b, _ := io.ReadAll(f)
	return string(b)
}

func faked(f roundTrip) *Converter {
	c := New("http://converter")
	c.client.Transport = f
	return c
}

func TestRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/forms/libreoffice/convert" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if got := sent(t, r); got != "deck" {
			t.Errorf("送出 %q", got)
		}
		if h := r.MultipartForm.File["files"][0]; h.Filename != "slides.pptx" {
			t.Errorf("檔名 %q", h.Filename)
		}
		// 隱藏的也要有一頁，頁碼才對得上第幾張。
		if r.FormValue("exportHiddenSlides") != "true" {
			t.Error("沒有要隱藏的投影片")
		}
		io.WriteString(w, "%PDF-1.7 ok")
	}))
	defer srv.Close()
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1") // 檔案不能繞去代理
	for _, url := range []string{srv.URL, srv.URL + "/"} {
		if pdf, err := New(url).PDF(t.Context(), []byte("deck")); err != nil || string(pdf) != "%PDF-1.7 ok" {
			t.Errorf("%s：%q %v", url, pdf, err)
		}
	}
	if New("http://x").client.Transport.(*http.Transport).Proxy != nil {
		t.Error("會走環境變數設的代理")
	}
}

func TestAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"轉不出來":    {500, "LibreOffice failed to convert the document", ErrUnreadable},
		"檔案不對":    {400, "Invalid form data", ErrUnreadable},
		"太大":      {200, "%PDF-" + strings.Repeat("x", maxPDF), ErrUnreadable},
		"排隊滿了":    {429, "", ErrUnavailable},
		"逾時":      {503, "", ErrUnavailable},
		"位址是別的服務": {200, "<html>", ErrUnavailable},
		"位址不對":    {404, "", ErrUnavailable},
		"轉址，不跟過去": {307, "", ErrUnavailable},
	} {
		conv := faked(func(*http.Request) (*http.Response, error) {
			r := answer(c.status, c.body)
			r.Header.Set("Location", "http://elsewhere/")
			return r, nil
		})
		if pdf, err := conv.PDF(t.Context(), []byte("deck")); !errors.Is(err, c.want) || pdf != nil {
			t.Errorf("%s：%.20q %v，應為 %v", name, pdf, err, c.want)
		}
		if len(conv.kept) != 0 || len(conv.running) != 0 {
			t.Errorf("%s：失敗被記住了，下次不會再試", name)
		}
	}
	conv := faked(func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") })
	if _, err := conv.PDF(t.Context(), []byte("deck")); !errors.Is(err, ErrUnavailable) {
		t.Errorf("連不上：%v", err)
	}
}

// 同一份同時有好幾個人看，只轉一次；第一個人走了，轉檔照樣做完。一次只轉一份。
func TestSharedAndOneAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls, now atomic.Int32
		conv := faked(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			if now.Add(1) > 1 {
				t.Error("同時轉兩份")
			}
			defer now.Add(-1)
			select {
			case <-time.After(5 * time.Second):
				return answer(200, "%PDF-"+sent(t, r)), nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		})
		leaving, leave := context.WithTimeout(t.Context(), time.Second)
		defer leave()
		got := make(chan string, 4)
		ask := func(ctx context.Context, deck string) {
			pdf, err := conv.PDF(ctx, []byte(deck))
			got <- fmt.Sprint(string(pdf), err)
		}
		go ask(leaving, "a")
		synctest.Wait()
		go ask(t.Context(), "a")
		go ask(t.Context(), "a")
		go ask(t.Context(), "b")
		start := time.Now()
		if s := <-got; s != "context deadline exceeded" || time.Since(start) != time.Second {
			t.Errorf("離開的人：%s，%v", s, time.Since(start))
		}
		if x, y := <-got, <-got; x != "%PDF-a<nil>" || y != x || time.Since(start) != 5*time.Second {
			t.Errorf("一起等的人：%q %q，%v", x, y, time.Since(start))
		}
		if s := <-got; s != "%PDF-b<nil>" || time.Since(start) != 10*time.Second {
			t.Errorf("另一份：%q，%v", s, time.Since(start))
		}
		ask(t.Context(), "a")
		if s := <-got; s != "%PDF-a<nil>" || time.Since(start) != 10*time.Second || calls.Load() != 2 {
			t.Errorf("再看一次：%q，%v，轉了 %d 次", s, time.Since(start), calls.Load())
		}
	})
}

// 轉檔服務卡住：等到上限就說沒空，不會一直佔著；等的檔案有上限。
func TestStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stuck := true
		conv := faked(func(r *http.Request) (*http.Response, error) {
			if !stuck {
				return answer(200, "%PDF-"), nil
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		start := time.Now()
		got := make(chan error, maxWaiting)
		for i := range maxWaiting {
			go func() {
				_, err := conv.PDF(t.Context(), []byte{byte(i)})
				got <- err
			}()
		}
		synctest.Wait()
		if _, err := conv.PDF(t.Context(), []byte("one more")); !errors.Is(err, ErrUnavailable) || time.Since(start) != 0 {
			t.Errorf("等的檔案太多：%v，%v", err, time.Since(start))
		}
		for range maxWaiting {
			if err := <-got; !errors.Is(err, ErrUnavailable) {
				t.Errorf("卡住：%v", err)
			}
		}
		if time.Since(start) != Timeout {
			t.Errorf("等了 %v", time.Since(start))
		}
		stuck = false
		if _, err := conv.PDF(t.Context(), []byte("one more")); err != nil {
			t.Errorf("恢復之後：%v", err)
		}
	})
}

// 記得的結果有大小上限，先忘記最久沒看的。
func TestKept(t *testing.T) {
	calls := map[string]int{}
	page := bytes.Repeat([]byte("x"), maxKept/4)
	conv := faked(func(r *http.Request) (*http.Response, error) {
		calls[sent(t, r)]++
		return answer(200, "%PDF-"+string(page)), nil
	})
	for _, deck := range strings.Fields("a b c a d a b") {
		if _, err := conv.PDF(t.Context(), []byte(deck)); err != nil {
			t.Fatal(err)
		}
		if conv.size > maxKept {
			t.Fatalf("記了 %d 個位元組", conv.size)
		}
	}
	if calls["a"] != 1 || calls["b"] != 2 || calls["c"] != 1 || calls["d"] != 1 {
		t.Errorf("各轉了幾次：%v", calls)
	}
}
