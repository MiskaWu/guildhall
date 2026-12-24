package server

import (
	"net/http"
	"slices"

	"guildhall/internal/knowledge"
	"guildhall/internal/server/problem"
	"guildhall/internal/tracker"
)

// 這個檔案把 Team Tracker 接上網站：誰能用，和它的路由。規則在 internal/tracker/port.go，線上格式在 api/tracker.yaml。

// UseTracker 開啟 Team Tracker：從這裡開始才有它的路由。只在設定有 tracker 這一段時呼叫，而且要在開始服務之前。
// 沒呼叫時，/api/tracker 底下和任何不存在的路徑一樣是 404。
func (s *Server) UseTracker(svc tracker.Service) {
	s.tracker = svc
	s.registerTracker()
}

func (s *Server) registerTracker() {
	// 任務 3 把 trackerTodo 逐一換成真的處理函式。
	s.tracking("GET /api/tracker/me", trackerTodo)
	s.tracking("GET /api/tracker/flow", trackerTodo)
	s.tracking("GET /api/tracker/people", trackerTodo)
	s.tracking("PUT /api/tracker/people", trackerTodo)
	s.tracking("GET /api/tracker/home", trackerTodo)
	s.tracking("GET /api/tracker/tickets", trackerTodo)
	s.tracking("POST /api/tracker/tickets", trackerTodo)
	s.tracking("GET /api/tracker/tickets/{id}", trackerTodo)
	s.tracking("PATCH /api/tracker/tickets/{id}", trackerTodo)
	s.tracking("POST /api/tracker/tickets/{id}/actions/{action}", trackerTodo)
	s.tracking("POST /api/tracker/tickets/{id}/comments", trackerTodo)
	s.tracking("POST /api/tracker/tickets/{id}/files", trackerTodo)
	s.tracking("DELETE /api/tracker/files/{file}", trackerTodo)
	s.tracking("GET /api/tracker/files/{file}/raw", trackerTodo)
	s.tracking("GET /api/tracker/notices", trackerTodo)
	s.tracking("POST /api/tracker/notices/read", trackerTodo)
}

// tracking 註冊一條工單的路由：一定要登入；不能用 Team Tracker 的人和不存在的路徑一樣回 404。
func (s *Server) tracking(pattern string, h func(http.ResponseWriter, *http.Request, tracker.Visitor)) {
	s.handle(pattern, Authenticated, func(w http.ResponseWriter, r *http.Request) {
		viewer, _ := s.viewerOf(r)
		v, ok := s.trackerVisitor(viewer)
		if !ok {
			notFound(w, r)
			return
		}
		h(w, r, v)
	})
}

// trackerVisitor 是「這個人能不能用 Team Tracker」唯一的算法（port.go 規則 1）：網站有開，而且他屬於 tracker.groups 或是網站管理者。
// 路由與 /api/me 都只用它。
func (s *Server) trackerVisitor(v knowledge.Viewer) (tracker.Visitor, bool) {
	if s.tracker == nil {
		return tracker.Visitor{}, false
	}
	in := func(g string) bool { return slices.Contains(s.cfg.Tracker.Groups, g) }
	if !v.Admin && !slices.ContainsFunc(v.Groups, in) {
		return tracker.Visitor{}, false
	}
	return tracker.Visitor{Subject: v.Subject, Account: v.Name, Admin: v.Admin}, true
}

func trackerTodo(w http.ResponseWriter, _ *http.Request, _ tracker.Visitor) {
	problem.Write(w, http.StatusNotImplemented, "not built yet")
}
