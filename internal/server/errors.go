package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"guildhall/internal/knowledge"
	"guildhall/internal/server/problem"
)

// op 是知識路由的操作種類；同一種錯誤在不同操作可以對應不同狀態碼（例如 ErrInvalid）。
type op string

const (
	opSearch  op = "search"
	opOpen    op = "open"
	opRaw     op = "raw"
	opAccess  op = "access"
	opCapture op = "capture"
)

// errTooLarge 是伺服器自己的錯誤：上傳超過大小上限。
var errTooLarge = errors.New("request too large")

// errorRule 是錯誤對照表的一列。status 對每一種操作都必須有一格：
// 新增操作卻忘了表態，測試會抓到（TestErrorTableCoversEveryOperation）。
type errorRule struct {
	err        error
	status     map[op]int
	retryAfter int // 秒；非 0 時回應帶 Retry-After
	// detail 給人看的說明。NotFound 一律空白：存在與否、看不看得到，回應長得完全一樣。
	detail func(error) string
}

func all(status int) map[op]int {
	return map[op]int{opSearch: status, opOpen: status, opRaw: status, opAccess: status, opCapture: status}
}

// errorTable 是領域錯誤到 HTTP 狀態的唯一對照表。其他地方不寫狀態碼。
// 表裡沒有的錯誤一律 500、說明留白，原始錯誤只進紀錄。
var errorTable = []errorRule{
	{err: knowledge.ErrNotFound, status: all(http.StatusNotFound)},
	{err: knowledge.ErrInvalid, detail: invalidDetail, status: map[op]int{
		opSearch:  http.StatusBadRequest,
		opOpen:    http.StatusBadRequest,
		opRaw:     http.StatusBadRequest,
		opAccess:  http.StatusUnprocessableEntity,
		opCapture: http.StatusUnprocessableEntity,
	}},
	{err: knowledge.ErrForbidden, detail: func(error) string { return "not allowed" }, status: all(http.StatusForbidden)},
	// 寫入重試用盡（和別的寫入者連續搶輸）：請對方稍後再試。
	{err: knowledge.ErrConflict, detail: func(error) string { return "busy; try again shortly" }, status: all(http.StatusServiceUnavailable), retryAfter: 1},
	{err: errTooLarge, detail: func(error) string { return "upload too large" }, status: all(http.StatusRequestEntityTooLarge)},
}

func invalidDetail(err error) string {
	return strings.TrimPrefix(err.Error(), knowledge.ErrInvalid.Error()+": ")
}

// classify 回傳 err 對 o 操作該回的狀態碼、說明與 Retry-After；表裡沒有就是 500。
func classify(o op, err error) (status int, detail string, retryAfter int) {
	for _, r := range errorTable {
		if errors.Is(err, r.err) {
			if r.detail != nil {
				detail = r.detail(err)
			}
			return r.status[o], detail, r.retryAfter
		}
	}
	return http.StatusInternalServerError, "", 0
}

// fail 把錯誤寫成 problem+json。所有知識路由的失敗都從這裡出去。
func (s *Server) fail(w http.ResponseWriter, r *http.Request, o op, err error) {
	status, detail, retry := classify(o, err)
	if status >= 500 {
		// 原始錯誤只進紀錄，回應不洩漏內部細節。
		s.logger.Error("請求失敗", "op", string(o), "method", r.Method, "path", r.URL.Path, "status", status, "err", err)
	}
	if retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	}
	problem.Write(w, status, detail)
}
