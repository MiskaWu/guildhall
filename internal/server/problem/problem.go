// Package problem 寫出 RFC 9457 的 problem details 錯誤回應（application/problem+json）。
// 放在獨立的小套件，讓 auth 與 server 共用而不互相依賴。
package problem

import (
	"encoding/json"
	"net/http"
)

// Body 是錯誤回應的內容，欄位同 api/openapi.yaml 的 Problem。
type Body struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Write 回應一個錯誤。detail 給人看，不要放內部細節或能分辨資源存不存在的資訊。
func Write(w http.ResponseWriter, status int, detail string) { WriteReason(w, status, detail, "") }

// WriteReason 多帶一個給程式看的原因，畫面靠它決定要說什麼；值是契約 Problem.reason 列的那些。
func WriteReason(w http.ResponseWriter, status int, detail, reason string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Body{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: detail, Reason: reason})
}
