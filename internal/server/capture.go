package server

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"

	"guildhall/internal/knowledge"
)

const (
	// formOverhead 是檔案以外的表單內容（欄位、分隔線、標頭）可以多出的位元組。
	formOverhead = 1 << 20
	// maxField 限制單一文字欄位的位元組數；最長的 url 是 2000 字元（UTF-8 最多 4 位元組）。
	maxField = 16 << 10
	// uploadDeadline 是這條路由讀完整個請求的時間上限；全站預設的讀取逾時對慢速網路上傳 8 MiB 太短。
	uploadDeadline = 3 * time.Minute
)

var captureFields = map[string]bool{
	"doc": true, "title": true, "author": true, "group": true, "source": true,
	"channel": true, "sharedBy": true, "sharedOn": true, "url": true,
}

// capture 把表單轉成 knowledge.Upload。檔案內容的規則（大小、文字抽取失敗、群組、日期）
// 由 knowledge.Extract 與 Library 判斷；這裡只擋契約寫的線上格式限制。
func (s *Server) capture(w http.ResponseWriter, r *http.Request, v knowledge.Viewer) error {
	// 預設的讀寫逾時對上傳太短；只放寬這一條路由。
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(uploadDeadline)
	for _, set := range []func(time.Time) error{rc.SetReadDeadline, rc.SetWriteDeadline} {
		if err := set(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, knowledge.MaxBytes+formOverhead)

	form, err := readCaptureForm(r)
	if err != nil {
		return err
	}
	// 表單用的是「串流」讀法而不是 ParseMultipartForm：後者超過記憶體上限會寫到暫存檔，
	// 這裡檔案最多 8 MiB 放記憶體，其餘欄位各有上限，不落地。
	ext, err := knowledge.Extract(form.filename, form.file)
	if err != nil {
		return invalidf("%v", err)
	}
	title := form.fields["title"]
	if title == "" {
		title = ext.Name
	}
	sharedBy := form.fields["sharedBy"]
	if sharedBy == "" {
		sharedBy = v.Name
	}
	rec, err := s.lib.Upload(r.Context(), v, knowledge.Upload{
		Doc: form.fields["doc"], At: time.Now().UTC(),
		Title: title, Author: form.fields["author"], Name: ext.Name, Raw: ext.Raw, Text: ext.Text,
		Sharing: knowledge.Sharing{
			Group: form.fields["group"], Source: form.fields["source"], Channel: form.fields["channel"],
			SharedBy: sharedBy, SharedOn: form.fields["sharedOn"], URL: form.fields["url"],
		},
	})
	if err != nil {
		return err
	}
	s.logCapture(v, rec, form.fields["group"], form.fields["source"])
	writeJSON(w, http.StatusCreated, struct {
		Doc     string `json:"doc"`
		Version int    `json:"version"`
		Created bool   `json:"created"`
	}{rec.Doc, rec.Version, rec.Created})
	return nil
}

type captureForm struct {
	file     []byte
	filename string
	fields   map[string]string
}

func readCaptureForm(r *http.Request) (captureForm, error) {
	form := captureForm{fields: map[string]string{}}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" {
		return form, invalidf("expected multipart/form-data")
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return form, invalidf("malformed multipart body")
	}
	seenFile := false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return form, bodyError(err, "malformed multipart body")
		}
		if err := form.take(part, &seenFile); err != nil {
			return form, err
		}
	}
	if !seenFile {
		return form, invalidf("missing file")
	}
	if err := checkCaptureFields(form.fields); err != nil {
		return form, err
	}
	return form, nil
}

func (f *captureForm) take(part *multipart.Part, seenFile *bool) error {
	defer part.Close()
	name := part.FormName()
	if name == "file" {
		if *seenFile {
			return invalidf("only one file")
		}
		*seenFile = true
		// 多讀一個位元組，才分得出「剛好 8 MiB」和「超過」。
		raw, err := io.ReadAll(io.LimitReader(part, knowledge.MaxBytes+1))
		if err != nil {
			return bodyError(err, "could not read the file")
		}
		if len(raw) > knowledge.MaxBytes {
			return errTooLarge
		}
		f.file, f.filename = raw, part.FileName()
		return nil
	}
	if !captureFields[name] {
		_, err := io.Copy(io.Discard, io.LimitReader(part, maxField+1)) // 不認得的欄位忽略，但仍受請求總量上限約束
		return bodyError(err, "malformed multipart body")
	}
	if _, dup := f.fields[name]; dup {
		return invalidf("field %s given twice", name)
	}
	b, err := io.ReadAll(io.LimitReader(part, maxField+1))
	if err != nil {
		return bodyError(err, "could not read field "+name)
	}
	if len(b) > maxField {
		return invalidf("field %s is too long", name)
	}
	f.fields[name] = string(b)
	return nil
}

// bodyError 把讀請求本文時的錯誤分類：超過總量上限是 413，其餘是表單格式錯誤。
func bodyError(err error, msg string) error {
	if err == nil {
		return nil
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return errTooLarge
	}
	return invalidf("%s", msg)
}

// checkCaptureFields 檢查契約寫的欄位長度與格式（maxLength、format: uri）。
func checkCaptureFields(f map[string]string) error {
	for name, max := range map[string]int{"title": 200, "author": 200, "channel": 200, "sharedBy": 200, "url": 2000} {
		if err := tooLong(name, f[name], max); err != nil {
			return err
		}
	}
	// source 只收固定清單，由領域層用 knowledge.Sources() 驗：只有一份定義。
	if raw := f["url"]; raw != "" {
		// 只收 http(s)：畫面會把它當連結，javascript: 之類的網址不能進來。
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return invalidf("url must be an absolute http or https address")
		}
	}
	return nil
}

// logCapture：事後要查得到是誰收錄的。收錄者的身分來自登入，和資料庫裡存的 recordedBy 是同一個值。
func (s *Server) logCapture(v knowledge.Viewer, rec knowledge.Receipt, group, source string) {
	s.logger.Info("收錄", "recorder", v.Subject, "doc", rec.Doc, "version", rec.Version, "created", rec.Created, "group", group, "source", source)
}
