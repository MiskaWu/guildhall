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
	s.URL = link.URL()
	got, err := fetch.Fetch(ctx, link, knowledge.MaxBytes)
	if err != nil {
		return Receipt{}, err
	}
	ext, err := knowledge.Extract(got.Name, got.Raw)
	if errors.Is(err, knowledge.ErrUnsupported) {
		return Receipt{}, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if err != nil {
		return Receipt{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	if strings.TrimSpace(ext.Text) == "" {
		return Receipt{}, ErrUnreadable
	}
	u := knowledge.Upload{At: time.Now().UTC(), Title: got.Title, Name: ext.Name, Raw: ext.Raw, Text: ext.Text, Sharing: s}
	if u.Doc, err = known(ctx, lib, v, s.URL); err != nil {
		return Receipt{}, err
	}
	if u.Doc != "" {
		old, raw, err := lib.Raw(ctx, v, u.Doc, 0)
		if err != nil {
			return Receipt{}, err
		}
		page, err := lib.Open(ctx, v, u.Doc, old.N)
		if err != nil {
			return Receipt{}, err
		}
		// 讀出來的文字也要相同：讀法改進之後，再貼一次才換得到新的文字。
		if page.Version.Text == u.Text && same(old.Name, raw, u.Name, u.Raw) {
			u.Raw = raw // 內容相同：交同樣的位元組，不會多一個版本
		}
	}
	r, err := lib.Upload(ctx, v, u)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{r, u.Title, got.TextOnly}, nil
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
