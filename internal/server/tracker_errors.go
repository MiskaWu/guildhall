package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"guildhall/internal/server/problem"
	"guildhall/internal/store"
	"guildhall/internal/tracker"
)

// 工單自己的錯誤對照表。和知識路由的那張（errors.go）分開：工單的狀態碼與原因由 api/tracker.yaml 定，
// 同一個錯誤在每條路由都回一樣的結果，所以不分操作種類。

type trackerRule struct {
	err        error
	status     int
	reason     string // 契約 Problem.reason；附件與關聯被拒沒有原因，看狀態碼
	detail     string
	retryAfter int // 秒
}

var trackerRules = []trackerRule{
	{err: tracker.ErrNotFound, status: http.StatusNotFound},
	{err: tracker.ErrInactive, status: http.StatusForbidden, reason: "inactive"},
	{err: tracker.ErrConflict, status: http.StatusConflict, reason: "conflict"},
	{err: tracker.ErrUnavailable, status: http.StatusConflict, reason: "unavailable_action"},
	{err: tracker.ErrForbidden, status: http.StatusForbidden, reason: "forbidden"},
	{err: tracker.ErrInvalid, status: http.StatusUnprocessableEntity, reason: "invalid"},
	{err: tracker.ErrSelfReview, status: http.StatusUnprocessableEntity, reason: "self_review"},
	{err: tracker.ErrNotToday, status: http.StatusConflict, reason: "not_today"},
	{err: tracker.ErrMissing, status: http.StatusUnprocessableEntity, reason: "missing"},
	{err: tracker.ErrFileTooLarge, status: http.StatusRequestEntityTooLarge},
	{err: tracker.ErrFileType, status: http.StatusUnsupportedMediaType},
	{err: tracker.ErrTooManyFiles, status: http.StatusConflict},
	{err: tracker.ErrTooManyLinks, status: http.StatusConflict},
	{err: errTooLarge, status: http.StatusRequestEntityTooLarge, detail: "request too large"},
	// 和知識路由一樣：資料庫單一陳述式超過時間上限是暫時的。
	{err: store.ErrTimeout, status: http.StatusServiceUnavailable, detail: "busy; try again shortly", retryAfter: 1},
}

// trackerProblem 是 api/tracker.yaml 的 Problem：多了缺哪些、哪些欄位不合法；日報的另外放在 daily。
type trackerProblem struct {
	problem.Body
	Missing []tracker.Need       `json:"missing,omitempty"`
	Invalid []tracker.Field      `json:"invalid,omitempty"`
	Daily   []tracker.DailyField `json:"daily,omitempty"`
}

// trackerFail 是工單路由的失敗唯一的出口。表裡沒有的錯誤一律 500、說明留白，原始錯誤只進紀錄。
func (s *Server) trackerFail(w http.ResponseWriter, r *http.Request, err error) {
	// 用戶端自己斷線不是伺服器的錯，理由同 fail。
	if errors.Is(err, context.Canceled) || errors.Is(r.Context().Err(), context.Canceled) {
		s.logger.Debug("用戶端已中斷", "method", r.Method, "path", r.URL.Path)
		w.WriteHeader(statusClientClosed)
		return
	}
	rule := trackerRule{status: http.StatusInternalServerError}
	for _, c := range trackerRules {
		if errors.Is(err, c.err) {
			rule = c
			break
		}
	}
	if rule.status >= 500 {
		s.logger.Error("請求失敗", "method", r.Method, "path", r.URL.Path, "status", rule.status, "err", err)
	}
	out := trackerProblem{Body: problem.Body{Type: "about:blank", Title: http.StatusText(rule.status),
		Status: rule.status, Detail: rule.detail, Reason: rule.reason}}
	if missing := (*tracker.MissingError)(nil); errors.As(err, &missing) {
		out.Missing = missing.Needs
	}
	if invalid := (*tracker.InvalidError)(nil); errors.As(err, &invalid) {
		out.Invalid = invalid.Fields
	}
	if daily := (*tracker.DailyError)(nil); errors.As(err, &daily) {
		out.Daily = daily.Fields
	}
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	h.Set("Cache-Control", "no-store")
	if rule.retryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(rule.retryAfter))
	}
	w.WriteHeader(rule.status)
	_ = json.NewEncoder(w).Encode(out)
}
