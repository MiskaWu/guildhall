package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"guildhall/internal/server/problem"
	"guildhall/internal/tracker"
)

// 工單的路由：讀請求、呼叫 Service、寫回應。誰能做什麼、值合不合法、缺什麼都由 Service 回答；
// 這裡只擋契約的線上格式（本文的形狀與大小、路徑的寫法、查詢參數的長度）。

// maxTrackerBody 是 JSON 本文的上限。最長的合法請求是一張欄位全部填滿的單；就算每個字都寫成跳脫序列也不到 600 KiB。
const maxTrackerBody = 1 << 20

// badRequest 是「請求的形狀不對」：和 Service 說值不合法是同一種回應，但指不出欄位。
func badRequest() error { return &tracker.InvalidError{} }

// ---- 路徑 ----

var (
	trackerFilePattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	trackerActionPattern = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)
)

// ticketID 讀路徑上的工單編號。寫法不是契約那種正整數的，就是沒有這張單。
func ticketID(r *http.Request) (int64, error) { return ticketNumber(r, "id") }

func ticketNumber(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	if !versionPattern.MatchString(raw) { // 和版本號同一種寫法
		return 0, tracker.ErrNotFound
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, tracker.ErrNotFound
	}
	return id, nil
}

func pathMatching(r *http.Request, name string, pattern *regexp.Regexp) (string, error) {
	raw := r.PathValue(name)
	if !pattern.MatchString(raw) {
		return "", tracker.ErrNotFound
	}
	return raw, nil
}

// ---- 本文 ----

type member struct {
	name     string
	into     any
	optional bool
}

func required(name string, into any) member { return member{name: name, into: into} }
func optional(name string, into any) member { return member{name, into, true} }

// readMembers 讀一個 JSON 物件本文。鍵要和契約一字不差（encoding/json 讀 struct 時不分大小寫，所以逐一比對），
// 不認得的鍵、缺必填、null、型別不對、物件後面還有東西都不收。
func readMembers(w http.ResponseWriter, r *http.Request, members ...member) error {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTrackerBody))
	if err != nil {
		if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
			return errTooLarge
		}
		return badRequest()
	}
	return readObject(raw, members...)
}

// readObject 是 readMembers 不管本文怎麼讀的那一半：巢狀的物件也用同一套規矩。
func readObject(raw []byte, members ...member) error {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil {
		return badRequest()
	}
	for _, m := range members {
		value, ok := object[m.name]
		delete(object, m.name)
		if !ok && m.optional {
			continue
		}
		if !ok || string(value) == "null" {
			return badRequest()
		}
		if err := json.Unmarshal(value, m.into); err != nil {
			if invalid := (*tracker.InvalidError)(nil); errors.As(err, &invalid) {
				return invalid
			}
			return badRequest()
		}
	}
	if len(object) > 0 {
		return badRequest()
	}
	return nil
}

// wireChanges 是契約的 Fields。null 只有日期與兩個人收，意思和空字串一樣：清掉。
type wireChanges tracker.Changes

func (c *wireChanges) UnmarshalJSON(raw []byte) error {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil {
		return badRequest()
	}
	out := wireChanges{}
	var bad []tracker.Field
	for _, f := range tracker.Fields() {
		value, ok := object[string(f)]
		if !ok {
			continue
		}
		delete(object, string(f))
		var s *string
		nullable := f == tracker.Due || f == tracker.Assignee || f == tracker.Reviewer
		if json.Unmarshal(value, &s) != nil || (s == nil && !nullable) {
			bad = append(bad, f)
			continue
		}
		out[f] = ""
		if s != nil {
			out[f] = *s
		}
	}
	if len(bad) > 0 || len(object) > 0 { // 剩下的是沒有這種欄位，指不出名字
		return &tracker.InvalidError{Fields: bad}
	}
	*c = out
	return nil
}

// wireMentions 是契約的 Mentions。位置對不對、是不是還在的人由 Service 判斷。
type wireMentions []tracker.Mention

func (l *wireMentions) UnmarshalJSON(raw []byte) error {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return badRequest()
	}
	out := make(wireMentions, len(items))
	for i, item := range items {
		m := &out[i]
		if err := readObject(item, required("at", &m.At), required("length", &m.Len), required("person", &m.Person)); err != nil {
			return err
		}
	}
	*l = out
	return nil
}

// ---- 人與流程 ----

func (s *Server) trackerMe(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	me, err := s.tracker.Me(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, trackerMeJSON{toTrackerPerson(me.Person), me.Person.Role.Manager(), me.CanManagePeople, me.Unread})
	return nil
}

func (s *Server) trackerFlow(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	kinds, err := s.tracker.Flow(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Kinds []trackerKindJSON `json:"kinds"`
	}{each(kinds, toTrackerKind)})
	return nil
}

func (s *Server) trackerPeople(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	people, err := s.tracker.People(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		People []trackerPersonJSON `json:"people"`
	}{each(people, toTrackerPerson)})
	return nil
}

func (s *Server) trackerSetPerson(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	var c tracker.PersonChange
	if err := readMembers(w, r, required("rev", &c.Rev), required("subject", &c.Subject), required("role", &c.Role),
		required("displayName", &c.DisplayName), required("active", &c.Active)); err != nil {
		return err
	}
	if c.Rev < 1 {
		return badRequest()
	}
	p, err := s.tracker.SetPerson(r.Context(), v, c)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTrackerPerson(p))
	return nil
}

// ---- 工單 ----

func (s *Server) trackerHome(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	home, err := s.tracker.Home(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Mine    []homeRowJSON `json:"mine"`
		Review  []homeRowJSON `json:"review"`
		Waiting []homeRowJSON `json:"waiting"`
	}{each(home.Mine, toHomeRow), each(home.Review, toHomeRow), each(home.Waiting, toHomeRow)})
	return nil
}

func (s *Server) trackerTickets(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	p := r.URL.Query()
	q := tracker.Query{
		Text: p.Get("q"), Kind: tracker.Kind(p.Get("kind")), Category: tracker.Category(p.Get("category")),
		State: p.Get("state"), Rank: p.Get("rank"), Assignee: p.Get("assignee"), Holder: p.Get("holder"), Reporter: p.Get("reporter"),
		Milestone: p.Get("milestone"), Scope: tracker.Scope(p.Get("scope")), After: p.Get("after"),
	}
	q.Sort, q.Desc = sortOf(p.Get("sort"))
	// 契約的 maxLength。有哪些值可以選由 Service 判斷。
	for _, limit := range []struct {
		value string
		max   int
	}{{q.Text, 200}, {q.State, 40}, {q.Assignee, 200}, {q.Holder, 200}, {q.Reporter, 200}, {q.Milestone, 100}, {q.After, 300}} {
		if utf8.RuneCountInString(limit.value) > limit.max {
			return badRequest()
		}
	}
	page, err := s.tracker.Tickets(r.Context(), v, q)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Tickets []ticketRowJSON `json:"tickets"`
		Next    *string         `json:"next"`
	}{each(page.Tickets, toTicketRow), orNull(page.Next)})
	return nil
}

func (s *Server) trackerTicket(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := ticketID(r)
	if err != nil {
		return err
	}
	d, err := s.tracker.Ticket(r.Context(), v, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTicket(d))
	return nil
}

func (s *Server) trackerCreate(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	var kind tracker.Kind
	var fields wireChanges
	var key string
	if err := readMembers(w, r, required("kind", &kind), required("fields", &fields), optional("key", &key)); err != nil {
		return err
	}
	d, err := s.tracker.Create(r.Context(), v, kind, tracker.Changes(fields), key)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/api/tracker/tickets/"+strconv.FormatInt(d.Ticket.ID, 10))
	writeJSON(w, http.StatusCreated, toTicket(d))
	return nil
}

func (s *Server) trackerEdit(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := ticketID(r)
	if err != nil {
		return err
	}
	var rev int64
	var fields wireChanges
	var note string
	if err := readMembers(w, r, required("rev", &rev), required("fields", &fields), required("note", &note)); err != nil {
		return err
	}
	if rev < 1 {
		return badRequest()
	}
	d, err := s.tracker.Edit(r.Context(), v, id, rev, tracker.Changes(fields), note)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTicket(d))
	return nil
}

func (s *Server) trackerAct(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := ticketID(r)
	if err != nil {
		return err
	}
	action, err := pathMatching(r, "action", trackerActionPattern)
	if err != nil {
		return err
	}
	var rev int64
	fields := wireChanges{}
	var note string
	var mentions wireMentions
	if err := readMembers(w, r, required("rev", &rev), optional("fields", &fields), optional("note", &note), optional("mentions", &mentions)); err != nil {
		return err
	}
	if rev < 1 {
		return badRequest()
	}
	d, err := s.tracker.Act(r.Context(), v, id, rev, action, tracker.Changes(fields), note, mentions)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTicket(d))
	return nil
}

func (s *Server) trackerComment(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := ticketID(r)
	if err != nil {
		return err
	}
	var text string
	var mentions wireMentions
	if err := readMembers(w, r, required("text", &text), optional("mentions", &mentions)); err != nil {
		return err
	}
	e, err := s.tracker.Comment(r.Context(), v, id, text, mentions)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, toTrackerEvent(e))
	return nil
}

// trackerRelate 是加關聯與移除關聯：請求一樣，只差叫 Service 的哪一個。
func (s *Server) trackerRelate(do func(tracker.Service, context.Context, tracker.Visitor, int64, int64) (tracker.Detail, error)) trackerHandler {
	return func(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
		id, err := ticketID(r)
		if err != nil {
			return err
		}
		other, err := ticketNumber(r, "other")
		if err != nil {
			return err
		}
		d, err := do(s.tracker, r.Context(), v, id, other)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, toTicket(d))
		return nil
	}
}

// ---- 附件 ----

func (s *Server) trackerAddFile(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := ticketID(r)
	if err != nil {
		return err
	}
	// 全站預設的讀寫逾時對慢速網路上傳太短；和收錄上傳一樣只放寬這一條。
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(uploadDeadline)
	for _, set := range []func(time.Time) error{rc.SetReadDeadline, rc.SetWriteDeadline} {
		if err := set(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}
	name, raw, err := readAttachment(w, r)
	if err != nil {
		return err
	}
	// 是什麼類型由 Service 看內容決定；上傳時自稱的類型到這裡為止，不往下傳。
	f, err := s.tracker.AddFile(r.Context(), v, id, name, raw)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, toTrackerFile(f))
	return nil
}

// readAttachment 讀只有一個 file 欄位的表單。串流讀、不落地，超過單檔上限就停。
func readAttachment(w http.ResponseWriter, r *http.Request) (name string, raw []byte, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, tracker.MaxFileBytes+formOverhead)
	bodyFailed := func(err error) error {
		if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
			return tracker.ErrFileTooLarge
		}
		return badRequest()
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "multipart/form-data" {
		return "", nil, badRequest()
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return "", nil, badRequest()
	}
	seen := false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, bodyFailed(err)
		}
		if part.FormName() != "file" || seen {
			return "", nil, badRequest()
		}
		seen = true
		// 多讀一個位元組，才分得出「剛好到上限」和「超過」。
		if raw, err = io.ReadAll(io.LimitReader(part, tracker.MaxFileBytes+1)); err != nil {
			return "", nil, bodyFailed(err)
		}
		if len(raw) > tracker.MaxFileBytes {
			return "", nil, tracker.ErrFileTooLarge
		}
		name = part.FileName()
	}
	if !seen {
		return "", nil, badRequest()
	}
	return name, raw, nil
}

func (s *Server) trackerRemoveFile(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	file, err := pathMatching(r, "file", trackerFilePattern)
	if err != nil {
		return err
	}
	if err := s.tracker.RemoveFile(r.Context(), v, file); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) trackerFileRaw(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	id, err := pathMatching(r, "file", trackerFilePattern)
	if err != nil {
		return err
	}
	f, raw, err := s.tracker.OpenFile(r.Context(), v, id)
	if err != nil {
		return err
	}
	// 上傳的內容不可信：類型用 Service 從內容判斷的那個、不准瀏覽器另外猜，直接打開時關在沙箱裡。
	h := w.Header()
	h.Set("Content-Type", f.Type)
	h.Set("Content-Disposition", "inline; filename*=UTF-8''"+encodeFilename(f.Name))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")

	// ServeContent 給影片分段讀取。契約只有整份（200）和一段（206）：
	// 一次要很多段的照整份回；不做條件請求（本來就是 no-store），那些標頭拿掉。
	req := r.Clone(r.Context())
	for _, header := range []string{"If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "If-Range"} {
		req.Header.Del(header)
	}
	if strings.Contains(req.Header.Get("Range"), ",") {
		req.Header.Del("Range")
	}
	http.ServeContent(&rangeRefusal{ResponseWriter: w}, req, "", time.Time{}, bytes.NewReader(raw))
	return nil
}

// rangeRefusal 把 ServeContent 的「要的範圍不在檔案裡」（416，純文字）換成和其他拒絕一樣的 problem+json。
type rangeRefusal struct {
	http.ResponseWriter
	refused bool
}

func (w *rangeRefusal) WriteHeader(status int) {
	if status != http.StatusRequestedRangeNotSatisfiable {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.refused = true
	w.Header().Del("Content-Disposition")
	problem.Write(w.ResponseWriter, status, "")
}

func (w *rangeRefusal) Write(b []byte) (int, error) {
	if w.refused {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

// ---- 通知 ----

func (s *Server) trackerNotices(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	n, err := s.tracker.Notices(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Unread  int                 `json:"unread"`
		Notices []trackerNoticeJSON `json:"notices"`
	}{n.Unread, each(n.Notices, toTrackerNotice)})
	return nil
}

func (s *Server) trackerReadNotices(w http.ResponseWriter, r *http.Request, v tracker.Visitor) error {
	from, upTo := int64(1), int64(0)
	if err := readMembers(w, r, optional("from", &from), required("upTo", &upTo)); err != nil {
		return err
	}
	if from < 1 || upTo < 1 {
		return badRequest()
	}
	if err := s.tracker.ReadNotices(r.Context(), v, from, upTo); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
