package auth

import "sync"

// flights 讓同一個行程裡、同一個工作階段同時到來的多個請求共用一次重新確認，省得每個請求都去輪詢資料庫。
// 多台伺服器之間的合併由 SessionStore.Claim 負責，這裡只管同一個行程。
type flights struct {
	mu sync.Mutex
	m  map[string]*flight
}

type flight struct {
	done chan struct{}
	res  confirmed
}

func (g *flights) do(key string, fn func() confirmed) confirmed {
	g.mu.Lock()
	if g.m == nil {
		g.m = map[string]*flight{}
	}
	if f, ok := g.m[key]; ok {
		g.mu.Unlock()
		<-f.done
		return f.res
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
	f.res = fn()
	return f.res
}
