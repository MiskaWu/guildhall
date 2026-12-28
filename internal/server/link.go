package server

import (
	"errors"
	"net/http"
	"time"

	"guildhall/internal/gdocs"
	"guildhall/internal/knowledge"
)

// linkDeadline 是收錄一個連結的時間上限：等 Google 給內容，再加上寫資料庫。全站預設的寫入逾時太緊。
const linkDeadline = 90 * time.Second

// FetchGoogle 換掉連到 Google 的方式，給測試用；要在開始服務之前呼叫。
func (s *Server) FetchGoogle(transport http.RoundTripper) { s.google = gdocs.NewFetcher(transport) }

// captureLink 收錄一個 Google 文件的連結。規則在 internal/gdocs/doc.go；這裡只擋契約寫的線上格式限制。
func (s *Server) captureLink(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(linkDeadline)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	var in struct {
		URL      string `json:"url"`
		Group    string `json:"group"`
		Source   string `json:"source"`
		Channel  string `json:"channel"`
		SharedBy string `json:"sharedBy"`
		SharedOn string `json:"sharedOn"`
	}
	if !readJSON(w, r, &in) {
		return invalidf("malformed body")
	}
	for _, f := range []struct {
		name, value string
		max         int
	}{{"url", in.URL, 2000}, {"channel", in.Channel, 200}, {"sharedBy", in.SharedBy, 200}} {
		if err := tooLong(f.name, f.value, f.max); err != nil {
			return err
		}
	}
	if in.SharedBy == "" {
		in.SharedBy = v.Name
	}
	rec, err := gdocs.Capture(r.Context(), s.lib, s.google, v, in.URL, knowledge.Sharing{
		Group: in.Group, Source: in.Source, Channel: in.Channel, SharedBy: in.SharedBy, SharedOn: in.SharedOn,
	})
	if err != nil {
		return err
	}
	s.logCapture(v, rec.Receipt, in.Group, in.Source)
	writeJSON(w, http.StatusCreated, struct {
		Doc      string `json:"doc"`
		Version  int    `json:"version"`
		Created  bool   `json:"created"`
		Title    string `json:"title"`
		TextOnly bool   `json:"textOnly"`
	}{rec.Doc, rec.Version, rec.Created, rec.Title, rec.TextOnly})
	return nil
}

// refetch 把一份文件的連結再抓一次。規則在 internal/gdocs/doc.go 的「重新抓取」。
func (s *Server) refetch(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(linkDeadline)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	var in struct {
		SharedOn string `json:"sharedOn"`
	}
	if !readJSON(w, r, &in) {
		return invalidf("malformed body")
	}
	// 內容沒變時什麼都不存，領域層看不到這個日期，所以在這裡先擋。
	if _, err := time.Parse(time.DateOnly, in.SharedOn); err != nil {
		return invalidf("sharedOn must be a date")
	}
	rec, err := gdocs.Refetch(r.Context(), s.lib, s.google, v, r.PathValue("id"), in.SharedOn)
	if err != nil {
		return err
	}
	s.logger.Info("重新抓取", "by", v.Subject, "doc", rec.Doc, "version", rec.Version, "created", rec.Created)
	writeJSON(w, http.StatusOK, struct {
		Version  int  `json:"version"`
		Created  bool `json:"created"`
		TextOnly bool `json:"textOnly"`
	}{rec.Version, rec.Created, rec.TextOnly})
	return nil
}
