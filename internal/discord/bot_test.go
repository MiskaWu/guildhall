package discord

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"guildhall/internal/knowledge"
)

// people 記下被問了幾次，回預先放好的答案。
type people struct {
	viewer knowledge.Viewer
	err    error
	urlErr error
	asked  []string
}

func (p *people) Viewer(_ context.Context, account string) (knowledge.Viewer, error) {
	p.asked = append(p.asked, account)
	return p.viewer, p.err
}
func (p *people) LinkURL(account, handle string) (string, error) {
	return "https://g.example/connect?for=" + account + "," + handle, p.urlErr
}

func (f fixture) click(t *testing.T, p *people, m Message) Answer {
	t.Helper()
	b := NewBot(f.Capturer, p, "https://g.example", "知識_庫", func(id string) string { return "群組 " + id }, slog.New(slog.NewTextHandler(f.log, nil)))
	return b.Click(t.Context(), Click{Account: "500000000000000001", Handle: "alice_dc", Message: m})
}

func TestClickSavesAsTheLinkedPerson(t *testing.T) {
	f := setup(t)
	p := &people{viewer: alice}
	got := f.click(t, p, message(f.cdn.put("a.md", "x")))
	if got.LinkURL != "" || !strings.HasPrefix(got.Text, "「群組 planning」的人看得到，收錄者是 alice：\n- 收好了：a.md <https://g.example/docs/") {
		t.Fatalf("%+v", got)
	}
	if docs := f.docs(t, alice); len(docs) != 1 || docs[0].Matches[0].Sharing.RecordedBy != (knowledge.Recorder{Subject: "u-alice", Name: "alice"}) {
		t.Fatalf("%+v", docs)
	}
	if len(p.asked) != 1 || p.asked[0] != "500000000000000001" {
		t.Fatalf("要用按的人的帳號問一次，實際 %v", p.asked)
	}
}

// 確認不了是誰，就什麼都不下載、不存。
func TestClickWithoutAConfirmedPersonSavesNothing(t *testing.T) {
	const later = "現在確認不了你的身分，什麼都沒收。請過一會兒再試一次。"
	for _, c := range []struct {
		name string
		p    people
		text string
		url  string
		logs bool
	}{
		{"沒連結", people{viewer: alice, err: ErrNotLinked}, "什麼都還沒收。要先把你的 Discord 帳號連到你的「知識\\_庫」帳號，之後才能用你的身分收錄。按下面的按鈕登入一次（10 分鐘內有效），連好再回來按一次收錄。", "https://g.example/connect?for=500000000000000001,alice_dc", false},
		{"沒連結，網址也產生不了", people{viewer: alice, err: ErrNotLinked, urlErr: errors.New("secret-detail")}, "現在收不了，請稍後再試一次。", "", true},
		{"確認不了", people{viewer: alice, err: ErrUnconfirmed}, later, "", false},
		{"其他錯誤", people{viewer: alice, err: errors.New("secret-detail")}, later, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := setup(t)
			got := f.click(t, &c.p, message(f.cdn.put("a.md", "x")))
			if got.Text != c.text || got.LinkURL != c.url {
				t.Errorf("got %+v", got)
			}
			if f.cdn.hits != 0 || len(f.docs(t, alice)) != 0 {
				t.Errorf("下載了 %d 次、存了 %d 份，都該是 0", f.cdn.hits, len(f.docs(t, alice)))
			}
			if logged := strings.Contains(f.log.String(), "secret-detail"); logged != c.logs {
				t.Errorf("原始錯誤進紀錄：want %v，got %v", c.logs, logged)
			}
		})
	}
}

// 訊息本身就收不了時，不去問是誰，也不請人連帳號。
func TestClickChecksTheMessageBeforeThePerson(t *testing.T) {
	f := setup(t)
	att := f.cdn.put("a.md", "x")
	elsewhere, forwarded, private := message(att), message(att), message(att)
	elsewhere.Place.ID = secret
	forwarded.Forwarded = true
	private.Place = Place{Guild: guild, ID: "400000000000000001", Type: privateThread, ParentID: design}
	for name, c := range map[string]struct {
		m    Message
		want string
	}{
		"沒開放的頻道": {elsewhere, "這裡不能收錄"},
		"私人討論串":  {private, "這裡不能收錄"},
		"轉傳":     {forwarded, "這是轉傳的訊息"},
		"沒有附件":   {message(), "沒有檔案可以收"},
	} {
		p := &people{err: ErrNotLinked}
		if got := f.click(t, p, c.m); !strings.Contains(got.Text, c.want) || got.LinkURL != "" || len(p.asked) != 0 {
			t.Errorf("%s：%+v，問了 %d 次身分", name, got, len(p.asked))
		}
	}
}

func TestClickOutsideTheGroupIsRefused(t *testing.T) {
	f := setup(t)
	got := f.click(t, &people{viewer: artie}, message(f.cdn.put("a.md", "x")))
	if !strings.Contains(got.Text, "你不在這個頻道對應的群組裡") || len(f.docs(t, alice)) != 0 {
		t.Fatalf("%+v", got)
	}
}
