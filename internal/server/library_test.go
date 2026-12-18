package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"guildhall/internal/auth"
	"guildhall/internal/knowledge"
)

// testSessionKey 是測試用的工作階段金鑰（32 個位元組，剛好是下限）。
const testSessionKey = "test-session-key-0123456789-abcd"

var adminViewer = knowledge.Viewer{Subject: "seed-check", Admin: true}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func TestConfigStorageAndSeedCombinations(t *testing.T) {
	base := "listen: 127.0.0.1:8080\npublic_url: http://localhost:8080\n"
	for name, tc := range map[string]struct {
		yaml string
		ok   bool
	}{
		"memory":          {"storage: memory\n", true},
		"memory 加 seed":   {"storage: memory\nseed: ../../testdata/demo.json\n", true},
		"postgres 加連線":    {"storage: postgres\ndatabase: {url: 'postgres://u@h/db'}\nauth: {session_key: '" + testSessionKey + "'}\n", true},
		"沒寫 storage":      {"", false},
		"沒寫 storage 但有連線": {"database: {url: 'postgres://u@h/db'}\n", false},
		"storage 打錯":      {"storage: mem\n", false},
		"memory 卻設連線":     {"storage: memory\ndatabase: {url: 'postgres://u@h/db'}\n", false},
		"postgres 沒連線":    {"storage: postgres\n", false},
		"postgres 加 seed": {"storage: postgres\ndatabase: {url: 'postgres://u@h/db'}\nseed: x.json\n", false},
	} {
		_, err := ParseConfig([]byte(base + tc.yaml))
		if (err == nil) != tc.ok {
			t.Errorf("%s：ok=%v，錯誤 %v", name, tc.ok, err)
		}
	}
	// OpenStorage 自己也擋：不靠 ParseConfig 的單一道防線。
	for name, cfg := range map[string]Config{
		"沒寫 storage":      {},
		"postgres 加 seed": {Storage: StoragePostgres, Database: Database{URL: "postgres://u@h/db"}, Seed: "x.json"},
		"memory 卻設連線":     {Storage: StorageMemory, Database: Database{URL: "postgres://u@h/db"}},
		"postgres 沒連線":    {Storage: StoragePostgres},
	} {
		if _, err := OpenStorage(context.Background(), cfg, quietLogger()); err == nil {
			t.Errorf("OpenStorage：%s 應報錯", name)
		}
	}
}

func TestApplySeedLoadsDemoEvents(t *testing.T) {
	st, err := OpenStorage(context.Background(), Config{Storage: StorageMemory, Seed: "../../testdata/demo.json"}, quietLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib := st.Library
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
	ok := `{"ID":"d1","Action":"capture","Epoch":1,"Title":"t","Author":"a","Group":"g","Source":"other","SharedBy":"b","Date":"2026-01-02","File":"a.md"}`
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

func TestOpenStorageDatabaseErrorDoesNotLeakPassword(t *testing.T) {
	// 埠 1 連不上，一定失敗；密碼不可出現在錯誤訊息裡。
	_, err := OpenStorage(context.Background(), Config{Storage: StoragePostgres, Auth: auth.Config{SessionKey: testSessionKey}, Database: Database{URL: "postgres://guild:s3cret-pw@127.0.0.1:1/db?sslmode=disable&connect_timeout=2"}}, quietLogger())
	if err == nil {
		t.Fatal("連不上的資料庫應報錯")
	}
	if strings.Contains(err.Error(), "s3cret-pw") {
		t.Fatalf("錯誤訊息洩漏了密碼: %v", err)
	}
}
