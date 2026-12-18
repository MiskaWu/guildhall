package auth

import "sync"

// flights 讓同一個工作階段同時到來的多個請求只向提供者重新取得一次 claims。
// 提供者常常每次 refresh 都換發新的 refresh token、舊的立刻作廢，
// 兩個請求同時各用一次，其中一個會失敗並把使用者登出。
type flights struct {
	mu sync.Mutex
	m  map[string]*flight
}

type flight struct {
	done chan struct{}
	sess Session
	ok   bool
}

func (g *flights) do(key string, fn func() (Session, bool)) (Session, bool) {
	g.mu.Lock()
	if g.m == nil {
		g.m = map[string]*flight{}
	}
	if f, ok := g.m[key]; ok {
		g.mu.Unlock()
		<-f.done
		return f.sess, f.ok
	}
	f := &flight{done: make(chan struct{})}
	g.m[key] = f
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.m, key)
		g.mu.Unlock()
		close(f.done)
	}()
	f.sess, f.ok = fn()
	return f.sess, f.ok
}
