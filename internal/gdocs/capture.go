package gdocs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"guildhall/internal/knowledge"
)

// Library 是收錄用到的部分。
type Library interface {
	Upload(ctx context.Context, v knowledge.Viewer, u knowledge.Upload) (knowledge.Receipt, error)
	Search(ctx context.Context, v knowledge.Viewer, q knowledge.Query) (knowledge.Results, error)
	Open(ctx context.Context, v knowledge.Viewer, doc string, version int) (knowledge.Page, error)
	Raw(ctx context.Context, v knowledge.Viewer, doc string, version int) (knowledge.Version, []byte, error)
}

// Receipt 是收錄一個連結的結果。
type Receipt struct {
	knowledge.Receipt
	Title    string
	TextOnly bool // 太大，只收了文字
}

// Capture 以 v 的身分收錄 address 指到的文件。s 說明這次分享，其中的 URL 由這裡填。
func Capture(ctx context.Context, lib Library, fetch Fetcher, v knowledge.Viewer, address string, s knowledge.Sharing) (Receipt, error) {
	link, ok := Parse(address)
	if !ok {
		return Receipt{}, ErrLink
	}
	u, textOnly, err := grab(ctx, fetch, link)
	if err != nil {
		return Receipt{}, err
	}
	u.Sharing, u.Sharing.URL = s, link.URL()
	if u.Doc, err = known(ctx, lib, v, u.Sharing.URL); err != nil {
		return Receipt{}, err
	}
	if u.Doc != "" {
		page, err := lib.Open(ctx, v, u.Doc, 0)
		if err != nil {
			return Receipt{}, err
		}
		if _, err := reuse(ctx, lib, v, page, &u); err != nil {
			return Receipt{}, err
		}
	}
	return store(ctx, lib, v, u, textOnly)
}

// Refetch 以 v 的身分把 doc 的連結再抓一次；on 是記在新版本上的分享日期（YYYY-MM-DD）。
func Refetch(ctx context.Context, lib Library, fetch Fetcher, v knowledge.Viewer, doc, on string) (Receipt, error) {
	page, err := lib.Open(ctx, v, doc, 0)
	if err != nil {
		return Receipt{}, err // 看不到就到此為止，不去問 Google
	}
	link, from, ok := Origin(page.Sharings)
	if !ok {
		return Receipt{}, ErrLink
	}
	u, textOnly, err := grab(ctx, fetch, link)
	if err != nil {
		return Receipt{}, err
	}
	u.Doc, u.Author = doc, page.Version.Author
	u.Sharing = knowledge.Sharing{Group: from.Group, Source: from.Source, Channel: from.Channel, SharedBy: from.SharedBy, SharedOn: on, URL: link.URL()}
	unchanged, err := reuse(ctx, lib, v, page, &u)
	if err != nil {
		return Receipt{}, err
	}
	if unchanged && !page.Missing && !page.Restored {
		return Receipt{knowledge.Receipt{Doc: doc, Version: page.Version.N}, u.Title, textOnly}, nil
	}
	return store(ctx, lib, v, u, textOnly)
}

// Origin 是重新抓取要用的那次分享和它的連結：有 Google 連結的之中，最近收錄的。沒有就回 false。
func Origin(sharings []knowledge.Sharing) (Link, knowledge.Sharing, bool) {
	var link Link
	var from knowledge.Sharing
	found := false
	for _, s := range sharings {
		if l, ok := Parse(s.URL); ok && (!found || s.Recorded.After(from.Recorded)) {
			link, from, found = l, s, true
		}
	}
	return link, from, found
}

// grab 抓 link 現在的內容，讀出文字。還沒填的是加到哪一份、誰分享的。
func grab(ctx context.Context, fetch Fetcher, link Link) (u knowledge.Upload, textOnly bool, err error) {
	got, err := fetch.Fetch(ctx, link, knowledge.MaxBytes)
	if err != nil {
		return u, false, err
	}
	ext, err := knowledge.Extract(got.Name, got.Raw)
	if errors.Is(err, knowledge.ErrUnsupported) {
		return u, false, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if err != nil {
		return u, false, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	if strings.TrimSpace(ext.Text) == "" {
		return u, false, ErrUnreadable
	}
	return knowledge.Upload{At: time.Now().UTC(), Title: got.Title, Name: ext.Name, Raw: ext.Raw, Text: ext.Text}, got.TextOnly, nil
}

// reuse 比 u 和 page 這一版。內容相同就把 u 換成同樣的位元組，存進去才不會多一個版本；標題也相同才回 true。
func reuse(ctx context.Context, lib Library, v knowledge.Viewer, page knowledge.Page, u *knowledge.Upload) (bool, error) {
	_, raw, err := lib.Raw(ctx, v, page.Doc, page.Version.N)
	if err != nil {
		return false, err
	}
	// 讀出來的文字也要相同：讀法改進之後，再抓一次才換得到新的文字。
	if page.Version.Text != u.Text || !same(page.Version.Name, raw, u.Name, u.Raw) {
		return false, nil
	}
	u.Raw = raw
	return page.Version.Title == u.Title, nil
}

func store(ctx context.Context, lib Library, v knowledge.Viewer, u knowledge.Upload, textOnly bool) (Receipt, error) {
	r, err := lib.Upload(ctx, v, u)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{r, u.Title, textOnly}, nil
}

// known 找出 v 看得到、從同一個原連結收過的文件，沒有就是空的；有好幾份時是最近收錄的那一份。
func known(ctx context.Context, lib Library, v knowledge.Viewer, address string) (string, error) {
	found, err := lib.Search(ctx, v, knowledge.Query{URL: address})
	if err != nil {
		return "", err
	}
	doc, last := "", time.Time{}
	for _, d := range found.Docs {
		for _, m := range d.Matches {
			if doc == "" || m.Sharing.Recorded.After(last) {
				doc, last = d.Doc, m.Sharing.Recorded
			}
		}
	}
	return doc, nil
}
