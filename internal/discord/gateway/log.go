package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

// scrubber 是這個套件與 Discord 函式庫共用的紀錄出口，擋掉不能寫下來的東西：
//
//   - Debug 一律不記：函式庫在 Debug 會記下整則收送內容，包含機器人權杖、點按的權杖與訊息文字。
//   - 請求與回應的內容（body）不記。
//   - 其他文字裡的機器人權杖與網址裡的點按權杖換成 ***；太長的截短。
type scrubber struct {
	next  slog.Handler
	token string
}

func newScrubber(next slog.Handler, token string) scrubber { return scrubber{next, token} }

// clickToken 是帶著點按權杖的 API 路徑（回應點按、修改回覆）。
var clickToken = regexp.MustCompile(`(/(?:interactions|webhooks)/\d+/)[^/?\s"]+`)

const maxLogged = 4000 // 放得下一份 stack

func (s scrubber) clean(text string) string {
	if s.token != "" {
		text = strings.ReplaceAll(text, s.token, "***")
	}
	text = clickToken.ReplaceAllString(text, "${1}***")
	if len(text) > maxLogged {
		text = strings.ToValidUTF8(text[:maxLogged], "") + "…"
	}
	return text
}

func (s scrubber) attr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	switch {
	case a.Key == "body" || a.Key == "data":
		return slog.Attr{}
	case v.Kind() == slog.KindGroup:
		var in []slog.Attr
		for _, g := range v.Group() {
			in = append(in, s.attr(g))
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(in...)}
	case v.Kind() == slog.KindString:
		return slog.String(a.Key, s.clean(v.String()))
	case v.Kind() == slog.KindAny:
		return slog.String(a.Key, s.clean(fmt.Sprint(v.Any())))
	}
	return slog.Attr{Key: a.Key, Value: v}
}

func (s scrubber) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelInfo && s.next.Enabled(ctx, l)
}

func (s scrubber) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, s.clean(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(s.attr(a))
		return true
	})
	return s.next.Handle(ctx, out)
}

func (s scrubber) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = s.attr(a)
	}
	return scrubber{s.next.WithAttrs(clean), s.token}
}

func (s scrubber) WithGroup(name string) slog.Handler {
	return scrubber{s.next.WithGroup(name), s.token}
}
