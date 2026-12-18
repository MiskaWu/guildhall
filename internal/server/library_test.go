package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"guildhall/internal/knowledge"
)

var adminViewer = knowledge.Viewer{Subject: "seed-check", Admin: true}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestConfigRejectsDatabaseAndSeedTogether(t *testing.T) {
	yaml := "public_url: http://x\n"
	if _, err := ParseConfig([]byte(yaml + "database: {url: 'postgres://u@h/db'}\n")); err != nil {
		t.Fatalf("只設 database.url 應可: %v", err)
	}
	if _, err := ParseConfig([]byte(yaml + "seed: ../../testdata/demo.json\n")); err != nil {
		t.Fatalf("只設 seed 應可: %v", err)
	}
	if _, err := ParseConfig([]byte(yaml + "database: {url: 'postgres://u@h/db'}\nseed: x.json\n")); err == nil {
		t.Fatal("database.url 與 seed 同時設定應拒絕啟動")
	}
	// OpenLibrary 自己也擋：不靠 ParseConfig 的單一道防線。
	if _, _, err := OpenLibrary(context.Background(), Config{Database: Database{URL: "postgres://u@h/db"}, Seed: "x.json"}, quietLogger()); err == nil {
		t.Fatal("OpenLibrary 收到兩者都設應報錯")
	}
}

func TestApplySeedLoadsDemoEvents(t *testing.T) {
	lib, closeFn, err := OpenLibrary(context.Background(), Config{Seed: "../../testdata/demo.json"}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	res, err := lib.Search(context.Background(), adminViewer, knowledge.Query{Terms: "升星"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Docs) == 0 {
		t.Fatal("seed 套用後管理員應搜得到示範文件")
	}
	// 沒有群組的人看不到任何東西：seed 的文件屬於 design 群組。
	res, _ = lib.Search(context.Background(), knowledge.Viewer{Subject: "x", Groups: []string{"other"}}, knowledge.Query{Terms: "升星"})
	if len(res.Docs) != 0 {
		t.Fatalf("不在群組裡的人不該搜到: %+v", res.Docs)
	}
}

func TestApplySeedRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	secret := filepath.Join(filepath.Dir(dir), "outside.md")
	if err := os.WriteFile(secret, []byte("機密"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(secret) })
	grant := `{"ID":"d1","Action":"grant"},`
	ok := `{"ID":"d1","Action":"capture","Epoch":1,"Title":"t","Author":"a","Group":"g","Source":"s","SharedBy":"b","Date":"2026-01-02","File":"a.md"}`
	write("a.md", "內容")
	cases := map[string]string{
		"檔案跳出目錄":   strings.Replace(ok, `"a.md"`, `"../outside.md"`, 1),
		"絕對路徑":     strings.Replace(ok, `"a.md"`, strconv.Quote(secret), 1),
		"檔案不存在":    strings.Replace(ok, `"a.md"`, `"none.md"`, 1),
		"領域拒絕這筆事件": `{"ID":"d1","Action":"capture","Epoch":1,"Group":"","File":"a.md"}`,
	}
	whole := map[string]string{ // 整份檔案的格式問題，原樣寫入
		"不是陣列": `{"ID":"d1"}`,
		"空陣列":  `[]`,
		"多一個值": `[{"ID":"d1","Action":"grant"}] []`,
		"未知欄位": `[{"ID":"d1","Action":"grant","Typo":1}]`,
	}
	for name, body := range cases {
		whole[name] = "[" + grant + body + "]"
	}
	for name, body := range whole {
		p := write("seed.json", body)
		lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
		if n, err := ApplySeed(context.Background(), lib, p); err == nil {
			t.Errorf("%s：應拒絕，卻套用了 %d 筆", name, n)
		}
	}
	// 對照組：同一條路徑寫對就成功，確認上面不是因為別的原因失敗。
	p := write("seed.json", "["+grant+ok+"]")
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	if n, err := ApplySeed(context.Background(), lib, p); err != nil || n != 2 {
		t.Fatalf("對照組應成功: n=%d err=%v", n, err)
	}
}

func TestOpenLibraryDatabaseErrorDoesNotLeakPassword(t *testing.T) {
	// 埠 1 連不上，一定失敗；密碼不可出現在錯誤訊息裡。
	_, _, err := OpenLibrary(context.Background(), Config{Database: Database{URL: "postgres://guild:s3cret-pw@127.0.0.1:1/db?sslmode=disable&connect_timeout=2"}}, quietLogger())
	if err == nil {
		t.Fatal("連不上的資料庫應報錯")
	}
	if strings.Contains(err.Error(), "s3cret-pw") {
		t.Fatalf("錯誤訊息洩漏了密碼: %v", err)
	}
}
