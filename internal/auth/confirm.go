package auth

import (
	"context"
	"fmt"
	"time"
)

// grantStore 是重新確認身分要用到的那一部分儲存。工作階段（SessionStore）與帳號連結（LinkStore）都有這四個方法，
// 語意以 SessionStore 的說明為準。
type grantStore interface {
	Get(ctx context.Context, id string) (s Session, ok bool, err error)
	Update(ctx context.Context, s Session) (ok bool, err error)
	Delete(ctx context.Context, id string) error
	Claim(ctx context.Context, id string, until time.Time) (ok bool, err error)
}

// confirmer 替一種授權（工作階段或帳號連結）回答「這是誰、現在在哪些群組」，太久沒確認就先問提供者。
// 兩種授權走同一條路，差別只在下面幾個欄位。
type confirmer struct {
	svc    *Service
	store  grantStore
	kind   string        // 紀錄裡怎麼稱呼這種授權
	maxAge time.Duration // 多久內確認過就不再問
	extend time.Duration // 大於 0：確認成功時，期限改成從現在起這麼久；0：期限不動
	flight flights
}

// confirmState 是確認的三種結果；暫時失敗和沒有授權必須分開，否則提供者重啟的那幾秒會把人全部登出。
type confirmState int

const (
	confirmNone  confirmState = iota // 沒有授權：沒有、過期、被刪除、被提供者明確拒絕
	confirmOK                        // 有效，身分資料夠新
	confirmLater                     // 有授權，這次確認不了；保留，不延長確認時間，也不沿用舊群組
)

type confirmed struct {
	sess  Session
	state confirmState
}

func (c *confirmer) fresh(sess Session) bool { return c.svc.now().Sub(sess.ClaimsAt) < c.maxAge }

func (c *confirmer) confirm(ctx context.Context, id string) confirmed {
	sess, ok, err := c.store.Get(ctx, id)
	if err != nil {
		c.svc.logger.Error("讀取授權失敗", "kind", c.kind, "err", err)
		return confirmed{state: confirmLater}
	}
	if !ok {
		return confirmed{}
	}
	if !c.svc.now().Before(sess.ExpiresAt) {
		_ = c.store.Delete(ctx, id)
		return confirmed{}
	}
	if c.fresh(sess) {
		return confirmed{sess, confirmOK}
	}
	return c.flight.do(id, func() confirmed { return c.reconfirm(ctx, id) })
}

// storeCtx 是收尾用的 context：不跟著請求或提供者的期限結束，免得作廢、釋放持有這些收尾動作自己被取消。
func storeCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

// reconfirm 重新向提供者確認身分，多台伺服器共用儲存時同一份授權同時只由一台去問：
// 提供者常在 refresh 時換發新的 refresh token、舊的立刻作廢，兩台各換一次會有一台被拒、把人登出。
//   - 重讀授權，別人剛確認過就直接用。
//   - 否則 Claim 到「現在＋等待上限」：拿到的去問提供者；沒拿到的輪詢，看到別人確認完就用新的，授權消失就是沒有，
//     等滿上限還沒結果就當暫時失敗（持有者掛了時，持有到期後下一個請求就接得上）。
//   - 等過才接手的，問提供者的時間從接手那一刻重新算，和持有的期限是同一個時間點。不能只用等待剩下的零頭：
//     提供者可能已經換發新的 token、我們卻沒等到回應，下一次確認就被拒、把人登出。
func (c *confirmer) reconfirm(ctx context.Context, id string) confirmed {
	s := c.svc
	// 不跟著觸發的那個請求一起被取消；它斷線不該害同時在等的其他請求失敗。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.reconfirmWait)
	defer cancel()
	for {
		sess, ok, err := c.store.Get(ctx, id)
		switch {
		case err != nil:
			s.logger.Error("重新確認身分時讀取授權失敗", "kind", c.kind, "err", err)
			return confirmed{state: confirmLater}
		case !ok:
			return confirmed{}
		case c.fresh(sess):
			return confirmed{sess, confirmOK}
		}
		until := time.Now().Add(s.reconfirmWait) // 持有的期限用儲存的時鐘比，所以是真實時間，不是 WithClock 的假時間
		won, err := c.store.Claim(ctx, id, until)
		if err != nil {
			s.logger.Error("重新確認身分時取得持有失敗", "kind", c.kind, "err", err)
			return confirmed{state: confirmLater}
		}
		if won {
			ask, cancel := context.WithDeadline(context.WithoutCancel(ctx), until)
			defer cancel()
			return c.askProvider(ask, id)
		}
		select {
		case <-ctx.Done():
			s.logger.Warn("別台伺服器正在重新確認身分，等到上限還沒完成；這個請求請對方稍後再試", "kind", c.kind, "wait", s.reconfirmWait.String())
			return confirmed{state: confirmLater}
		case <-time.After(s.pollEvery):
		}
	}
}

// askProvider 是拿到持有的那一台做的事。結束時持有一定要放掉：成功 Update、明確拒絕刪除，
// 暫時失敗則原樣寫回（Update 會結束持有），下一個請求才不必等到期限。
func (c *confirmer) askProvider(ctx context.Context, id string) confirmed {
	s := c.svc
	sess, ok, err := c.store.Get(ctx, id) // 贏得持有之前別人可能剛完成，重讀一次
	switch {
	case err != nil:
		s.logger.Error("重新確認身分時讀取授權失敗", "kind", c.kind, "err", err)
		return confirmed{state: confirmLater}
	case !ok:
		return confirmed{}
	case c.fresh(sess):
		c.release(ctx, sess)
		return confirmed{sess, confirmOK}
	}
	reject := func(reason string, err error) confirmed {
		s.logger.Warn("提供者明確拒絕重新確認身分，授權作廢", "kind", c.kind, "reason", reason, "err", err)
		sctx, cancel := storeCtx(ctx)
		defer cancel()
		_ = c.store.Delete(sctx, id)
		return confirmed{}
	}
	later := func(reason string, err error) confirmed {
		s.logger.Warn("暫時無法向提供者重新確認身分，授權保留，請對方稍後再試", "kind", c.kind, "reason", reason, "err", err)
		c.release(ctx, sess)
		return confirmed{state: confirmLater}
	}
	oc, verifier, err := s.ready()
	if err != nil {
		return later("無法連上提供者（探索失敗）", err)
	}
	tok, outcome, err := requestRefresh(ctx, oc, clientOrDefault(s.client), sess.RefreshToken)
	switch outcome {
	case refreshRejected:
		return reject("提供者回應了，但不給新的 token（OAuth 錯誤、帳號被刪除、停權或撤銷）", err)
	case refreshLater:
		return later("向提供者 refresh 沒有得到回應或提供者暫時故障", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return reject("refresh 的回應沒有 id_token", nil)
	}
	idt, err := verifier.Verify(s.withClient(ctx), raw)
	if err != nil {
		if isTransient(err) {
			return later("id_token 驗證時連不上提供者的金鑰端點", err)
		}
		return reject("refresh 的 id_token 驗證失敗", err)
	}
	if idt.Subject != sess.Viewer.Subject {
		return reject("refresh 回來的是另一個人", fmt.Errorf("%q → %q", sess.Viewer.Subject, idt.Subject))
	}
	viewer, err := s.viewerFromToken(idt)
	if err != nil {
		return reject("無法解析 claims", err)
	}
	sess.Viewer = viewer
	sess.ClaimsAt = s.now()
	if c.extend > 0 {
		sess.ExpiresAt = sess.ClaimsAt.Add(c.extend)
	}
	if tok.RefreshToken != "" {
		sess.RefreshToken = tok.RefreshToken // 提供者輪替 refresh token 時，舊的已經作廢
	}
	sctx, cancel := storeCtx(ctx)
	defer cancel()
	ok, err = c.store.Update(sctx, sess)
	switch {
	case err != nil:
		// 提供者已經換發新的 refresh token 而我們存不下來：舊的可能已作廢，下一次確認多半會被拒。這是儲存的問題，記成錯誤。
		s.logger.Error("重新確認成功但寫回授權失敗", "kind", c.kind, "err", err)
		return confirmed{state: confirmLater}
	case !ok:
		return confirmed{} // 處理中被登出、取消連結或強制登出了
	}
	return confirmed{sess, confirmOK}
}

// release 結束自己對 sess 的持有而不改變它：原樣 Update（Update 會結束持有）。
// 只在授權還是我們讀到的那個樣子時才寫，免得持有已過期、別台已經接手並換發新 token 之後，這裡把舊的 refresh token 寫回去。
func (c *confirmer) release(ctx context.Context, sess Session) {
	sctx, cancel := storeCtx(ctx)
	defer cancel()
	cur, ok, err := c.store.Get(sctx, sess.ID)
	if err != nil || !ok || cur.RefreshToken != sess.RefreshToken || !cur.ClaimsAt.Equal(sess.ClaimsAt) {
		return
	}
	if _, err := c.store.Update(sctx, sess); err != nil {
		c.svc.logger.Warn("放掉重新確認的持有失敗，下一個請求要等持有到期", "kind", c.kind, "err", err)
	}
}
