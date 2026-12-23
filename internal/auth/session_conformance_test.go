package auth_test

import (
	"testing"

	"guildhall/internal/auth"
	"guildhall/internal/auth/sessiontest"
)

// 記憶體版跑工作階段的行為規格；資料庫版在 internal/store 跑同一套。
func TestMemoryStoreConformance(t *testing.T) {
	sessiontest.Run(t, func(t *testing.T) (auth.SessionStore, auth.SessionStore) {
		s := auth.NewMemoryStore()
		return s, s
	})
}

func TestMemoryLinksConformance(t *testing.T) {
	sessiontest.RunLinks(t, func(t *testing.T) (auth.LinkStore, auth.LinkStore) {
		s := auth.NewMemoryLinks()
		return s, s
	})
}
