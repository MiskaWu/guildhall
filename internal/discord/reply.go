package discord

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"guildhall/internal/knowledge"
)

const (
	// maxReply 是 Discord 一則訊息的字元上限（2000）留一點餘裕。
	maxReply = 1900
	// maxShown 是回覆裡顯示的檔名長度，太長的截短，才放得下 Discord 一則訊息最多的 10 個附件。
	maxShown = 60
)

// formats 是回覆裡寫給人看的可收格式；測試會和 knowledge.Extract 實際收的比對。
var formats = []string{"txt", "md", "csv", "xlsx", "pptx"}

const replyLater = "現在收不了，請稍後再試一次。"

// Reply 是收錄結果的文字。site 是 Guildhall 的公開網址，groupName 把群組 ID 換成顯示名稱。
// 收了東西就一定寫明記在誰名下：Discord 帳號連錯人時，按的人第一次就看得出來。
func Reply(site string, groupName func(string) string, res Result, err error) string {
	switch {
	case errors.Is(err, ErrPlace):
		return "這裡不能收錄。只有管理者開放的頻道可以，私訊和私人討論串不行。"
	case errors.Is(err, ErrForwarded):
		return "這是轉傳的訊息，看不出原本是誰、哪一天分享的。請到原本那則訊息按右鍵收錄。"
	case errors.Is(err, knowledge.ErrForbidden):
		return "你不在這個頻道對應的群組裡，不能收錄到這裡。"
	case err != nil:
		return replyLater
	case len(res.Items) == 0 && len(res.Links) == 0:
		return "這則訊息沒有檔案可以收。"
	}
	var lines []string
	if saved := countSaved(res.Items); saved > 0 {
		lines = append(lines, fmt.Sprintf("「%s」的人看得到，收錄者是 %s：", escape(groupName(res.Group)), escape(res.By)))
	}
	for _, it := range res.Items {
		lines = append(lines, line(site, it))
	}
	if n := len(res.Links); n > 0 {
		lines = append(lines, fmt.Sprintf("訊息裡有 %d 個 Google 文件連結，這裡還收不了。請到網頁的收錄頁貼上連結。", n))
	}
	return join(lines)
}

func countSaved(items []Item) (n int) {
	for _, it := range items {
		if it.Err == nil {
			n++
		}
	}
	return n
}

func line(site string, it Item) string {
	name := it.Name
	if r := []rune(name); len(r) > maxShown {
		name = string(r[:maxShown-1]) + "…"
	}
	name = escape(name)
	var bad *unreadable
	switch {
	case it.Err == nil:
		verb := "收好了"
		if it.Already {
			verb = "之前收過了"
		}
		return fmt.Sprintf("- %s：%s <%s/docs/%s?v=%d>", verb, name, strings.TrimSuffix(site, "/"), url.PathEscape(it.Doc), it.Version)
	case errors.Is(it.Err, ErrTooLarge):
		return fmt.Sprintf("- 沒收：%s 超過 %d MB", name, knowledge.MaxBytes>>20)
	case errors.Is(it.Err, knowledge.ErrUnsupported):
		return fmt.Sprintf("- 沒收：%s 的格式還不支援（目前能收 %s）", name, strings.Join(formats, "、"))
	case errors.As(it.Err, &bad):
		return fmt.Sprintf("- 沒收：%s 讀不出文字，檔案可能是空的或壞了", name)
	default:
		return fmt.Sprintf("- 沒收：%s，請稍後再試一次", name)
	}
}

// join 把行接起來；放不下的不硬切，改說還有幾行。
func join(lines []string) string {
	var b strings.Builder
	used := 0
	for i, l := range lines {
		n := utf8.RuneCountInString(l) + 1
		if used+n > maxReply {
			fmt.Fprintf(&b, "（還有 %d 行放不下，請到網頁查看）", len(lines)-i)
			break
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
		used += n
	}
	return b.String()
}

var escaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`, "<", `\<`,
	"[", `\[`, "]", `\]`, "#", `\#`, ":", `\:`, "\n", " ", "\r", " ")

// escape 讓外部來的文字照原樣顯示，不變成格式、連結或提及。
func escape(s string) string { return escaper.Replace(s) }
