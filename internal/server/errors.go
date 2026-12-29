package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"guildhall/internal/gdocs"
	"guildhall/internal/knowledge"
	"guildhall/internal/preview"
	"guildhall/internal/server/problem"
	"guildhall/internal/store"
)

// op 是知識路由的操作種類；同一種錯誤在不同操作可以對應不同狀態碼（例如 ErrInvalid）。
type op string

const (
	opSearch  op = "search"
	opOpen    op = "open"
	opRaw     op = "raw"
	opSheets  op = "sheets"
	opSlides  op = "slides"
	opPreview op = "preview"
	opAccess  op = "access"
	opCapture op = "capture"
	opCorrect op = "correct"
	opLink    op = "link"
)

// errTooLarge 是伺服器自己的錯誤：上傳超過大小上限。
var errTooLarge = errors.New("request too large")

// errorRule 是錯誤對照表的一列。status 對每一種操作都必須有一格：
// 新增操作卻忘了表態，測試會抓到（TestErrorTableCoversEveryRouteAndErrorType）。
type errorRule struct {
	err        error
	status     map[op]int
	retryAfter map[op]int // 秒；有值的操作，回應帶 Retry-After
	// detail 給人看的說明；回傳空字串就是留白。404 一律留白：存在與否、看不看得到，回應長得完全一樣。
	detail func(op, error) string
	// bug 標出「領域層在這個操作根本不該回這個錯誤」的格子：照表回應之後，仍然記成錯誤（程式有誤），
	// 不會因為回的是 404 就悄悄吞掉。
	bug map[op]bool
	// reason 是連結收不了的原因（契約的 LinkReason），只有收錄連結時會有。
	reason string
}

var (
	readOps  = []op{opSearch, opOpen, opRaw, opSheets, opSlides, opPreview}
	writeOps = []op{opAccess, opCapture, opCorrect, opLink}
)

func all(status int) map[op]int { return byKind(status, status) }

// byKind 讀取類操作（搜尋、開啟、下載、看表格、看簡報）一個狀態碼，寫入類操作（撤下、上傳、改分享者）另一個。
func byKind(read, write int) map[op]int {
	m := map[op]int{}
	for _, o := range readOps {
		m[o] = read
	}
	for _, o := range writeOps {
		m[o] = write
	}
	return m
}

func onOps(v int, ops ...op) map[op]int {
	m := map[op]int{}
	for _, o := range ops {
		m[o] = v
	}
	return m
}

func flag(ops ...op) map[op]bool {
	m := map[op]bool{}
	for _, o := range ops {
		m[o] = true
	}
	return m
}

// onlyRule 是只會在一種操作出現的錯誤；在別的操作出現就是程式有誤。
func onlyRule(o op, err error, status int, detail string) errorRule {
	others := slices.DeleteFunc(slices.Concat(readOps, writeOps), func(other op) bool { return other == o })
	r := errorRule{err: err, status: all(http.StatusInternalServerError), bug: flag(others...),
		detail: func(at op, _ error) string {
			if at == o {
				return detail
			}
			return ""
		}}
	r.status[o] = status
	if status == http.StatusServiceUnavailable {
		r.retryAfter = onOps(30, o)
	}
	return r
}

// linkRule 是連結本身的問題，只會在收錄連結時出現。
func linkRule(err error, status int, reason string) errorRule {
	r := onlyRule(opLink, err, status, "the link cannot be captured")
	r.reason = reason
	return r
}

func busyDetail(op, error) string { return "busy; try again shortly" }

// errorTable 是領域錯誤到 HTTP 狀態的唯一對照表。其他地方不寫狀態碼。
// 表裡沒有的錯誤一律 500、說明留白，原始錯誤只進紀錄。
var errorTable = []errorRule{
	{err: knowledge.ErrNotFound, status: all(http.StatusNotFound)},
	{err: knowledge.ErrInvalid, detail: invalidDetail, status: byKind(http.StatusBadRequest, http.StatusUnprocessableEntity)},
	// 讀取路由上「看不到」就是「不存在」：領域層本來就不會回 Forbidden，這裡不靠它剛好不回；
	// 萬一回了，對外一律 404（回應與不存在完全相同），並記成程式錯誤。只有寫入才有「你沒有權限」可說。
	{err: knowledge.ErrForbidden, status: byKind(http.StatusNotFound, http.StatusForbidden), bug: flag(readOps...), detail: func(o op, _ error) string {
		if slices.Contains(writeOps, o) {
			return "not allowed"
		}
		return ""
	}},
	// 寫入重試用盡（和別的寫入者連續搶輸）：請對方稍後再試。讀取不會寫入，回 Conflict 就是程式有誤，回 500。
	{err: knowledge.ErrConflict, status: byKind(http.StatusInternalServerError, http.StatusServiceUnavailable),
		retryAfter: onOps(1, writeOps...), bug: flag(readOps...), detail: func(o op, _ error) string {
			if slices.Contains(writeOps, o) {
				return "busy; try again shortly"
			}
			return ""
		}},
	// 資料庫單一陳述式超過時間上限：暫時的，請稍後再試。
	{err: store.ErrTimeout, status: all(http.StatusServiceUnavailable), retryAfter: onOps(1, slices.Concat(readOps, writeOps)...), detail: busyDetail},
	{err: errTooLarge, detail: func(op, error) string { return "upload too large" }, status: all(http.StatusRequestEntityTooLarge)},
	linkRule(gdocs.ErrLink, http.StatusUnprocessableEntity, "unsupported_link"),
	linkRule(gdocs.ErrClosed, http.StatusUnprocessableEntity, "not_public"),
	linkRule(gdocs.ErrTooLarge, http.StatusUnprocessableEntity, "too_large"),
	linkRule(gdocs.ErrFormat, http.StatusUnprocessableEntity, "unsupported_format"),
	linkRule(gdocs.ErrUnreadable, http.StatusUnprocessableEntity, "unreadable"),
	linkRule(gdocs.ErrUnavailable, http.StatusServiceUnavailable, "source_unavailable"),
	onlyRule(opPreview, preview.ErrUnavailable, http.StatusServiceUnavailable, "the preview is not ready; try again shortly"),
}

func invalidDetail(_ op, err error) string {
	return strings.TrimPrefix(err.Error(), knowledge.ErrInvalid.Error()+": ")
}

// outcome 是 classify 的結果。
type outcome struct {
	status     int
	detail     string
	retryAfter int
	bug        bool
	reason     string
}

// classify 回傳 err 對 o 操作該回的結果；表裡沒有就是 500（也是程式有誤）。
func classify(o op, err error) outcome {
	for _, r := range errorTable {
		if errors.Is(err, r.err) {
			out := outcome{status: r.status[o], retryAfter: r.retryAfter[o], bug: r.bug[o]}
			if o == opLink {
				out.reason = r.reason
			}
			if r.detail != nil {
				out.detail = r.detail(o, err)
			}
			return out
		}
	}
	return outcome{status: http.StatusInternalServerError, bug: true}
}

// fail 把錯誤寫成 problem+json。所有知識路由的失敗都從這裡出去。
func (s *Server) fail(w http.ResponseWriter, r *http.Request, o op, err error) {
	// 用戶端自己斷線（關頁面、取消請求）不是伺服器的錯：不記成錯誤，也沒有人在等回應。
	// 要先看請求本身的 context：資料庫的取消有時會被歸成逾時，光看錯誤種類分不出來。
	if errors.Is(err, context.Canceled) || errors.Is(r.Context().Err(), context.Canceled) {
		s.logger.Debug("用戶端已中斷", "op", string(o), "method", r.Method, "path", r.URL.Path)
		w.WriteHeader(statusClientClosed)
		return
	}
	out := classify(o, err)
	if out.status >= 500 || out.bug {
		// 原始錯誤只進紀錄，回應不洩漏內部細節。
		s.logger.Error("請求失敗", "op", string(o), "method", r.Method, "path", r.URL.Path, "status", out.status, "bug", out.bug, "err", err)
	}
	if out.retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(out.retryAfter))
	}
	problem.WriteReason(w, out.status, out.detail, out.reason)
}

// statusClientClosed 是用戶端已經離開時寫給請求紀錄看的狀態碼（沿用 nginx 的 499）；沒有人會收到它。
const statusClientClosed = 499
