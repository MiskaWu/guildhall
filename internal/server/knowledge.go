package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"guildhall/internal/gdocs"
	"guildhall/internal/knowledge"
	"guildhall/internal/preview"
)

// 這個檔案只做翻譯：HTTP 請求轉成 Library 的呼叫，結果轉成契約的 JSON。
// 規則（誰看得到什麼、版本怎麼釘、能不能上傳）全部在 knowledge.Library；
// 這裡不寫規則，也不碰 Repository。身分只從 viewerOf 來。

type knowledgeHandler func(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error

func (s *Server) registerKnowledge() {
	s.knowledge("GET /api/search", opSearch, s.search)
	s.knowledge("GET /api/docs/{id}", opOpen, s.openLatest)
	s.knowledge("GET /api/docs/{id}/versions/{n}", opOpen, s.openVersion)
	s.knowledge("GET /api/docs/{id}/versions/{n}/raw", opRaw, s.downloadRaw)
	s.knowledge("GET /api/docs/{id}/versions/{n}/sheets", opSheets, s.openSheets)
	s.knowledge("GET /api/docs/{id}/versions/{n}/pictures/{i}", opSheets, s.openPicture)
	s.knowledge("GET /api/docs/{id}/versions/{n}/slides", opSlides, s.openSlides)
	s.knowledge("GET /api/docs/{id}/versions/{n}/slides/preview", opPreview, s.previewSlides)
	s.knowledge("PUT /api/docs/{id}/access", opAccess, s.setAccess)
	s.knowledge("PUT /api/docs/{id}/sharings/{sharing}/shared-by", opCorrect, s.setSharedBy)
	s.knowledge("POST /api/captures", opCapture, s.capture)
	s.knowledge("POST /api/captures/link", opLink, s.captureLink)
	s.knowledge("POST /api/docs/{id}/refetch", opLink, s.refetch)
}

// knowledge 註冊一條知識路由：一定要登入、取出觀看者、失敗統一走 fail。
func (s *Server) knowledge(pattern string, o op, h knowledgeHandler) {
	s.handleOp(pattern, Authenticated, o, func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.viewerOf(r)
		if !ok { // requireViewer 已擋過；這裡是第二道，不讓沒身分的請求進到 Library
			s.fail(w, r, o, errors.New("no viewer"))
			return
		}
		if err := h(w, r, v); err != nil {
			s.fail(w, r, o, err)
		}
	})
}

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", knowledge.ErrInvalid, fmt.Sprintf(format, args...))
}

// tooLong 檢查契約的 maxLength（以字元計）。
func tooLong(name, s string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return invalidf("%s is longer than %d characters", name, max)
	}
	return nil
}

// ---- 線上格式（api/openapi.yaml 的 schemas） ----

type recorderJSON struct {
	Subject string `json:"subject"`
	Name    string `json:"name"`
}

// sharingJSON 的 sharedBy 是收錄者（或事後更正的管理者）說的「原本是誰分享的」；recordedBy 是誰收錄的，由程式庫依登入身分填，
// 不從請求來。兩者分開，看得到文件的人才不能冒名加新版。
type sharingJSON struct {
	ID         string       `json:"id"`
	Group      groupJSON    `json:"group"`
	Source     string       `json:"source"`
	Channel    string       `json:"channel"`
	SharedBy   string       `json:"sharedBy"`
	SharedOn   string       `json:"sharedOn"`
	URL        string       `json:"url"`
	Version    int          `json:"version"`
	Recorded   string       `json:"recorded"`
	RecordedBy recorderJSON `json:"recordedBy"`
}

type statusJSON struct {
	Missing  bool    `json:"missing"`
	Restored bool    `json:"restored"`
	Checked  *string `json:"checked"`
}

type matchJSON struct {
	Sharing sharingJSON `json:"sharing"`
	Title   string      `json:"title"`
	Author  string      `json:"author"`
	Snippet string      `json:"snippet"`
	Sheet   string      `json:"sheet"`
	Cell    string      `json:"cell"`
	Page    int         `json:"page"`
}

type resultJSON struct {
	Doc string `json:"doc"`
	statusJSON
	Latest  int         `json:"latest"`
	Matches []matchJSON `json:"matches"`
}

type versionJSON struct {
	N        int    `json:"n"`
	Digest   string `json:"digest"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Name     string `json:"name"`
	Text     string `json:"text"`
	Captured string `json:"captured"`
}

type pageJSON struct {
	Doc string `json:"doc"`
	statusJSON
	Version     versionJSON   `json:"version"`
	Versions    []int         `json:"versions"`
	Sharings    []sharingJSON `json:"sharings"`
	Refetchable bool          `json:"refetchable"`
}

func timeJSON(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func checkedJSON(t time.Time) *string {
	if t.IsZero() {
		return nil // 契約：零值時間送 null
	}
	s := timeJSON(t)
	return &s
}

func (srv *Server) toSharing(s knowledge.Sharing) sharingJSON {
	return sharingJSON{s.ID(), srv.group(s.Group), s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL, s.Version, timeJSON(s.Recorded),
		recorderJSON{s.RecordedBy.Subject, s.RecordedBy.Name}}
}

func (srv *Server) toSharings(ss []knowledge.Sharing) []sharingJSON {
	out := make([]sharingJSON, 0, len(ss))
	for _, s := range ss {
		out = append(out, srv.toSharing(s))
	}
	return out
}

func toVersion(v knowledge.Version) versionJSON {
	return versionJSON{v.N, v.Digest, v.Title, v.Author, v.Name, v.Text, timeJSON(v.Captured)}
}

// ---- 路由 ----

func (s *Server) search(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	p := r.URL.Query()
	q := knowledge.Query{
		Terms: p.Get("q"), Source: p.Get("source"), Channel: p.Get("channel"),
		SharedBy: p.Get("sharedBy"), From: p.Get("from"), To: p.Get("to"),
	}
	if err := tooLong("q", q.Terms, 200); err != nil {
		return err
	}
	res, err := s.lib.Search(r.Context(), v, q)
	if err != nil {
		return err
	}
	out := struct {
		Results   []resultJSON `json:"results"`
		Truncated bool         `json:"truncated"`
	}{Results: make([]resultJSON, 0, len(res.Docs)), Truncated: res.Truncated}
	for _, d := range res.Docs {
		rj := resultJSON{Doc: d.Doc, Latest: d.Latest, Matches: make([]matchJSON, 0, len(d.Matches)),
			statusJSON: statusJSON{d.Missing, d.Restored, checkedJSON(d.Checked)}}
		for _, m := range d.Matches {
			rj.Matches = append(rj.Matches, matchJSON{s.toSharing(m.Sharing), m.Title, m.Author, m.Snippet, m.Sheet, m.Cell, m.Page})
		}
		out.Results = append(out.Results, rj)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) openLatest(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	return s.open(w, r, v, 0)
}

func (s *Server) openVersion(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	n, err := numberParam(r, "n")
	if err != nil {
		return err
	}
	return s.open(w, r, v, n)
}

// versionPattern 是契約寫的版本號與圖片編號寫法：沒有前導零、沒有正負號、沒有空白，只有 ASCII 數字。
var versionPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

// numberParam 讀路徑上的版本號或圖片編號。契約規定只收 ^[1-9][0-9]*$，其他寫法一律 404；
// strconv.Atoi 會放過 01、+1，0 在 Library 裡的意思又是「最新版」，所以先比對寫法再轉數字。
// 超過 int 範圍的數字轉不出來，也是 404。
func numberParam(r *http.Request, name string) (int, error) {
	raw := r.PathValue(name)
	if !versionPattern.MatchString(raw) {
		return 0, knowledge.ErrNotFound
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, knowledge.ErrNotFound
	}
	return n, nil
}

func (s *Server) open(w http.ResponseWriter, r *http.Request, v knowledge.Viewer, n int) error {
	page, err := s.lib.Open(r.Context(), v, r.PathValue("id"), n)
	if err != nil {
		return err
	}
	_, _, refetchable := gdocs.Origin(page.Sharings)
	writeJSON(w, http.StatusOK, pageJSON{
		Doc: page.Doc, Refetchable: refetchable, statusJSON: statusJSON{page.Missing, page.Restored, checkedJSON(page.Checked)},
		Version: toVersion(page.Version), Versions: append([]int{}, page.Versions...), Sharings: s.toSharings(page.Sharings),
	})
	return nil
}

func (s *Server) downloadRaw(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	n, err := numberParam(r, "n")
	if err != nil {
		return err
	}
	ver, raw, err := s.lib.Raw(r.Context(), v, r.PathValue("id"), n)
	if err != nil {
		return err
	}
	// ETag 留著給人核對內容；不做條件請求（If-None-Match → 304）：本來就是 no-store，契約也沒有 304。
	w.Header().Set("ETag", `"`+ver.Digest+`"`)
	sendFile(w, "application/octet-stream", ver.Name, raw)
	return nil
}

// writeUntrusted 送出上傳檔案裡的、或從它做出來的位元組：不准瀏覽器自己猜種類、不留快取，單獨打開時關在沙箱裡。
func writeUntrusted(w http.ResponseWriter, contentType string, data []byte) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// openPicture 送出試算表裡的一張圖片。看不看得到，和下載原檔是同一個判斷（lib.Raw）；種類照內容的開頭判斷，
// 只有 PNG、JPEG、GIF、WebP。沒有這張圖、不是這幾種、檔案讀不出來，對外都和「不存在」一樣是 404。
func (s *Server) openPicture(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	n, err := numberParam(r, "n")
	if err != nil {
		return err
	}
	i, err := numberParam(r, "i")
	if err != nil {
		return err
	}
	ver, raw, err := s.lib.Raw(r.Context(), v, r.PathValue("id"), n)
	if err != nil {
		return err
	}
	data, kind, err := knowledge.Picture(ver.Name, raw, i)
	if err != nil {
		if !errors.Is(err, knowledge.ErrNotFound) {
			s.logger.Warn("讀不出圖片", "doc", r.PathValue("id"), "version", n, "picture", i, "err", err)
		}
		return knowledge.ErrNotFound
	}
	writeUntrusted(w, kind, data)
	return nil
}

// openSheets 從留下的原檔讀出表格。看不看得到，和下載原檔是同一個判斷（lib.Raw）。
// 不是試算表、或讀不出表格的，對外和「不存在」一樣是 404；看得到的人仍然讀得到這一版的文字。
func (s *Server) openSheets(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	n, err := numberParam(r, "n")
	if err != nil {
		return err
	}
	ver, raw, err := s.lib.Raw(r.Context(), v, r.PathValue("id"), n)
	if err != nil {
		return err
	}
	book, err := knowledge.Table(ver.Name, raw)
	if err != nil {
		if !errors.Is(err, knowledge.ErrUnsupported) {
			s.logger.Warn("讀不出表格", "doc", r.PathValue("id"), "version", n, "err", err)
		}
		return knowledge.ErrNotFound
	}
	writeJSON(w, http.StatusOK, book)
	return nil
}

type slidesJSON struct {
	Slides  []knowledge.Slide `json:"slides"`
	Preview bool              `json:"preview"`
}

// openSlides 從留下的原檔讀出每一張的文字。看不看得到、讀不出來怎麼回，和表格一樣（見 openSheets）。
func (s *Server) openSlides(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	n, err := numberParam(r, "n")
	if err != nil {
		return err
	}
	ver, raw, err := s.lib.Raw(r.Context(), v, r.PathValue("id"), n)
	if err != nil {
		return err
	}
	slides, err := knowledge.Slides(ver.Name, raw)
	if err != nil {
		if !errors.Is(err, knowledge.ErrUnsupported) {
			s.logger.Warn("讀不出簡報", "doc", r.PathValue("id"), "version", n, "err", err)
		}
		return knowledge.ErrNotFound
	}
	writeJSON(w, http.StatusOK, slidesJSON{slides, s.slides != nil})
	return nil
}

// previewDeadline 是等轉檔的時間上限，加上把結果送出去的時間。全站預設的寫入逾時太緊。
const previewDeadline = preview.Timeout + 30*time.Second

// previewSlides 把簡報轉成 PDF 給頁面畫。不是簡報、這個網站沒有轉檔服務、轉不出來，對外都和「不存在」一樣是 404；
// 轉檔服務暫時沒空是 503。轉檔可能要等好幾秒，所以轉完再確認一次還看不看得到：等的時候被撤下的，拿不到。
func (s *Server) previewSlides(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	n, err := numberParam(r, "n")
	if err != nil {
		return err
	}
	doc := r.PathValue("id")
	ver, raw, err := s.lib.Raw(r.Context(), v, doc, n)
	if err != nil {
		return err
	}
	if s.slides == nil || !strings.EqualFold(filepath.Ext(ver.Name), ".pptx") {
		return knowledge.ErrNotFound
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(previewDeadline)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	pdf, err := s.slides.PDF(r.Context(), raw)
	if errors.Is(err, preview.ErrUnreadable) {
		s.logger.Warn("簡報轉不出畫面", "doc", doc, "version", n, "err", err)
		return knowledge.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := s.lib.Open(r.Context(), v, doc, n); err != nil {
		return err
	}
	sendFile(w, "application/pdf", "slides.pdf", pdf)
	return nil
}

// sendFile 是 writeUntrusted，再加上永遠當附件下載、不在本站內渲染：內容可能是 HTML 或 SVG。
func sendFile(w http.ResponseWriter, contentType, name string, content []byte) {
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+encodeFilename(name))
	writeUntrusted(w, contentType, content)
}

// encodeFilename 依 RFC 5987 把檔名編成 ext-value：attr-char 以外的位元組全部百分比編碼。
func encodeFilename(name string) string {
	if name == "" {
		name = "download"
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte("!#$&+-.^_`|~", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// readJSON 讀一個小的 JSON 本文；不認得的欄位、多餘的內容都不收。
func readJSON(w http.ResponseWriter, r *http.Request, in any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxField))
	dec.DisallowUnknownFields()
	return dec.Decode(in) == nil && !dec.More()
}

func (s *Server) setSharedBy(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	var in struct {
		SharedBy string `json:"sharedBy"`
	}
	if !readJSON(w, r, &in) {
		return invalidf(`body must be {"sharedBy": "name"}`)
	}
	if err := tooLong("sharedBy", in.SharedBy, 200); err != nil {
		return err
	}
	doc, sharing := r.PathValue("id"), r.PathValue("sharing")
	if err := s.lib.SetSharedBy(r.Context(), v, doc, sharing, in.SharedBy); err != nil {
		return err
	}
	// 資料裡只留更正後的名字，是誰改的只有這裡查得到。
	s.logger.Info("改分享者", "by", v.Subject, "doc", doc, "sharing", sharing)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) setAccess(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	var in struct {
		Allowed *bool `json:"allowed"`
	}
	if !readJSON(w, r, &in) || in.Allowed == nil {
		return invalidf(`body must be {"allowed": true|false}`)
	}
	if err := s.lib.SetAccess(r.Context(), v, r.PathValue("id"), *in.Allowed); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
