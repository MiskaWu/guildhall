package server

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.yaml.in/yaml/v3"
)

func deployPath(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "deploy"}, parts...)...)
}

// 部署設定範本是給人照抄的：它要是被伺服器拒絕，或寫了不該寫的值（顯示名稱、設定檔裡的秘密），
// 照抄的人在正式環境才發現。這裡用伺服器自己的設定載入器驗它。
// exampleConfig 把範本裡的 /run/secrets/ 換成一個暫時目錄、放好金鑰檔（容器裡由 compose 掛進來），再用伺服器自己的載入器讀。
// secretFiles 是要放的檔案；缺了哪個，伺服器就該拒絕。
func exampleConfig(t *testing.T, secretFiles map[string]string) (Config, error) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range secretFiles {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(deployPath("config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return ParseConfig([]byte(strings.ReplaceAll(string(raw), "/run/secrets/", dir+"/")))
}

var goodSecrets = map[string]string{
	"client_secret":   "example-client-secret-from-a-file",
	"session_key":     "example-session-key-at-least-32-bytes-long-0123456789",
	"login_state_key": "example-login-state-key-at-least-32-bytes-long-abcdef",
	"db_password":     "example-db-password:with/special?chars#x",
}

func TestDeployExampleConfigIsValid(t *testing.T) {
	cfg, err := exampleConfig(t, goodSecrets)
	if err != nil {
		t.Fatalf("部署範本被伺服器拒絕：%v", err)
	}
	if !strings.HasPrefix(cfg.PublicURL, "https://") || cfg.Storage != StoragePostgres || cfg.WebDir != "/app/web" {
		t.Errorf("範本應是 https 公開網站、storage: postgres、web_dir: /app/web：%q %q %q", cfg.PublicURL, cfg.Storage, cfg.WebDir)
	}
	if !strings.Contains(cfg.Database.URL, "@db:5432/") {
		t.Errorf("database.url 的主機要是 compose 裡資料庫的服務名 db：%q", cfg.Database.URL)
	}
	if pc, err := pgconn.ParseConfig(cfg.Database.URL); err != nil || pc.User != "guildhall" || pc.Password != goodSecrets["db_password"] {
		t.Errorf("資料庫密碼要從 db_password 檔讀進連線網址：%v %+v", err, pc)
	}
	if cfg.Auth.LoginStateKey != goodSecrets["login_state_key"] || cfg.Auth.SessionKey != goodSecrets["session_key"] || cfg.Auth.ClientSecret != goodSecrets["client_secret"] {
		t.Error("login_state_key、session_key 與 client_secret 都要從各自的檔案讀進來")
	}
	if _, local, err := publicOrigin(cfg.PublicURL); err != nil || local {
		t.Errorf("範本要照公開網站的規則驗（public_url 不是本機）：%q %v", cfg.PublicURL, err)
	}
	if len(cfg.AdminGroups) == 0 {
		t.Error("範本要示範 admin_groups")
	}
	if n := cfg.Auth.NameClaim; n != "" && n != "name" {
		t.Errorf("name_claim 是 %q：要用使用者自己改不了的欄位（預設 name），不能是 displayName", n)
	}
	if cfg.Auth.ClaimsMaxAge <= 0 || cfg.Auth.ClaimsMaxAge > time.Hour {
		t.Errorf("claims_max_age 要明寫、且不超過 1 小時：%v", cfg.Auth.ClaimsMaxAge)
	}
	// 範本裡沒有任何秘密：四個值（資料庫密碼、工作階段金鑰、login_state_key、client secret）都只能用 _file 或 _env 指向掛進來的檔案。
	raw, err := os.ReadFile(deployPath("config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	if err := yaml.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	secretKeys := map[string]bool{"password": true, "token": true, "client_secret": true, "session_key": true, "login_state_key": true}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if secretKeys[k] {
					t.Errorf("範本不能直接寫秘密的值：%s.%s 要改成 %s_file（或 %s_env）", path, k, k, k)
				}
				walk(path+"."+k, child)
			}
		case string:
			if dbURLHasPassword(x) {
				t.Errorf("範本的 %s 帶了密碼：%q", path, x)
			}
		}
	}
	walk("", generic)
	for name, value := range goodSecrets {
		if strings.Contains(string(raw), value) {
			t.Errorf("範本裡出現了 %s 檔的內容", name)
		}
	}
	for _, forbidden := range []string{"dev-only-client-secret", "CHANGE-ME"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("範本不該有 %q（沒有要替換的秘密了）", forbidden)
		}
	}
	for _, mount := range []string{"/run/secrets/db_password", "/run/secrets/session_key", "/run/secrets/login_state_key", "/run/secrets/client_secret"} {
		if !strings.Contains(string(raw), mount) {
			t.Errorf("範本要用 compose 掛進來的 %s", mount)
		}
	}
}

// 範本最後那段註解掉的 discord，照說明拿掉「# 」之後伺服器要收，權杖要從檔案讀進來。
func TestDeployExampleDiscordBlock(t *testing.T) {
	raw, err := os.ReadFile(deployPath("config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	head, block, ok := strings.Cut(string(raw), "\n# discord:\n")
	if !ok {
		t.Fatal("範本要示範 discord 這一段")
	}
	block = "discord:\n" + regexp.MustCompile(`(?m)^# `).ReplaceAllString(block, "")
	dir := t.TempDir()
	for name, content := range goodSecrets {
		write(t, filepath.Join(dir, name), content+"\n")
	}
	write(t, filepath.Join(dir, "discord_token"), "example-bot-token\n")
	cfg, err := ParseConfig([]byte(strings.ReplaceAll(head+"\n"+block, "/run/secrets/", dir+"/")))
	if err != nil {
		t.Fatalf("開啟之後被伺服器拒絕：%v", err)
	}
	if d := cfg.Discord; d == nil || d.Token != "example-bot-token" || len(d.Channels) != 1 || d.Channels[0].Name == "" {
		t.Errorf("讀成 %+v", cfg.Discord)
	}
	compose, err := os.ReadFile(deployPath("compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"      # - discord_token", "  # discord_token:\n  #   file: ${GUILDHALL_SECRETS_DIR}/discord_token"} {
		if !strings.Contains(string(compose), line) {
			t.Errorf("compose.yaml 要示範掛 discord_token：少了 %q", line)
		}
	}
}

// 簡報的畫面：範本註解掉的 slides 拿掉「# 」之後伺服器要收，而且指向 compose.slides.yaml 裡的那個服務。
// 轉檔容器打開的是同事上傳的檔案，要連不出去、碰不到資料庫與金鑰，這幾條改壞了不會有錯誤訊息，所以釘住。
func TestDeployExampleSlidesConverter(t *testing.T) {
	raw, err := os.ReadFile(deployPath("config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	opened := regexp.MustCompile(`(?m)^# (slides:|  converter_url: .*)$`).ReplaceAllString(string(raw), "$1")
	dir := t.TempDir()
	for name, content := range goodSecrets {
		write(t, filepath.Join(dir, name), content+"\n")
	}
	cfg, err := ParseConfig([]byte(strings.ReplaceAll(opened, "/run/secrets/", dir+"/")))
	if err != nil || cfg.Slides == nil {
		t.Fatalf("開啟之後要被伺服器接受：%v %+v", err, cfg)
	}

	raw, err = os.ReadFile(deployPath("compose.slides.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Services map[string]struct {
			Image       string         `yaml:"image"`
			Ports       []string       `yaml:"ports"`
			Networks    []string       `yaml:"networks"`
			Secrets     []string       `yaml:"secrets"`
			Volumes     []string       `yaml:"volumes"`
			Command     []string       `yaml:"command"`
			CapDrop     []string       `yaml:"cap_drop"`
			ReadOnly    bool           `yaml:"read_only"`
			MemLimit    string         `yaml:"mem_limit"`
			Healthcheck map[string]any `yaml:"healthcheck"`
		} `yaml:"services"`
		Networks map[string]struct {
			Internal bool `yaml:"internal"`
		} `yaml:"networks"`
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(cfg.Slides.ConverterURL)
	if err != nil {
		t.Fatal(err)
	}
	conv, ok := c.Services[at.Hostname()]
	if !ok {
		t.Fatalf("converter_url 的主機 %q 要是 compose.slides.yaml 裡的服務", at.Hostname())
	}
	if len(conv.Networks) != 1 || !c.Networks[conv.Networks[0]].Internal {
		t.Errorf("轉檔容器只能在一個 internal 的網路裡：%v", conv.Networks)
	}
	if app := c.Services["guildhall"].Networks; !slices.Contains(app, "default") || !slices.Contains(app, conv.Networks[0]) {
		t.Errorf("Guildhall 要同時連得到資料庫和轉檔容器：%v", app)
	}
	if len(conv.Ports) != 0 || len(conv.Secrets) != 0 {
		t.Errorf("轉檔容器不開埠、不掛金鑰：%v %v", conv.Ports, conv.Secrets)
	}
	for _, v := range conv.Volumes {
		if !strings.HasSuffix(v, ":ro") {
			t.Errorf("掛進轉檔容器的只能唯讀：%q", v)
		}
	}
	if !conv.ReadOnly || !slices.Contains(conv.CapDrop, "ALL") || conv.MemLimit == "" || conv.Healthcheck == nil {
		t.Error("轉檔容器要唯讀、丟掉所有 capability、有記憶體上限與 healthcheck")
	}
	for _, want := range []string{"--libreoffice-deny-private-ips", "--libreoffice-deny-public-ips", "--webhook-disable", "--api-disable-download-from"} {
		if !slices.Contains(conv.Command, want) {
			t.Errorf("轉檔容器的對外功能要關掉：少了 %s", want)
		}
	}
	if !regexp.MustCompile(`:[0-9.]+-libreoffice@sha256:[0-9a-f]{64}$`).MatchString(conv.Image) {
		t.Errorf("轉檔的映像要寫版本並釘 digest：%s", conv.Image)
	}
}

// 少了任何一個金鑰檔，伺服器都該拒絕（而不是用空的金鑰起來）：證明上面的測試真的有走過金鑰檢查。
func TestDeployExampleConfigNeedsItsSecretFiles(t *testing.T) {
	for missing := range goodSecrets {
		partial := map[string]string{}
		for k, v := range goodSecrets {
			if k != missing {
				partial[k] = v
			}
		}
		if _, err := exampleConfig(t, partial); err == nil {
			t.Errorf("沒有 %s 檔時，部署範本應被拒絕", missing)
		}
	}
}

// compose.yaml 的不變條件：Guildhall 只綁 127.0.0.1、PostgreSQL 不對外、資料放具名 volume、金鑰用檔案、映像不用預設 tag。
// 這些在網路與資料上都是安全邊界，改壞了不會有任何錯誤訊息，所以逐條釘住。
func TestComposeFileKeepsItsBoundaries(t *testing.T) {
	raw, err := os.ReadFile(deployPath("compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Services map[string]struct {
			Image       string            `yaml:"image"`
			Ports       []string          `yaml:"ports"`
			Volumes     []string          `yaml:"volumes"`
			Secrets     []string          `yaml:"secrets"`
			Environment map[string]string `yaml:"environment"`
			ReadOnly    bool              `yaml:"read_only"`
			Privileged  bool              `yaml:"privileged"`
			NetworkMode string            `yaml:"network_mode"`
			Healthcheck map[string]any    `yaml:"healthcheck"`
		} `yaml:"services"`
		Secrets map[string]struct {
			File string `yaml:"file"`
		} `yaml:"secrets"`
		Volumes map[string]any `yaml:"volumes"`
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	db, app := c.Services["db"], c.Services["guildhall"]
	if db.Image == "" || app.Image == "" {
		t.Fatal("compose.yaml 要有 db 與 guildhall 兩個服務")
	}
	if len(db.Ports) != 0 {
		t.Errorf("PostgreSQL 不能對外開埠：%v", db.Ports)
	}
	if len(app.Ports) == 0 {
		t.Error("Guildhall 要對本機開埠（給同一台的反向代理）")
	}
	for _, p := range app.Ports {
		if !strings.HasPrefix(p, "127.0.0.1:") {
			t.Errorf("Guildhall 的埠只能綁 127.0.0.1，實際 %q", p)
		}
	}
	for name, svc := range c.Services {
		if svc.Privileged || svc.NetworkMode != "" {
			t.Errorf("%s 不能 privileged 或指定 network_mode（會繞過內部網路）", name)
		}
		for k := range svc.Environment {
			if k != "POSTGRES_PASSWORD_FILE" && regexp.MustCompile(`(?i)PASSWORD|SECRET|KEY|TOKEN`).MatchString(k) {
				t.Errorf("%s 的環境變數 %s 看起來是秘密：秘密用檔案掛進去", name, k)
			}
		}
		if svc.Healthcheck == nil {
			t.Errorf("%s 要有 healthcheck（不依賴映像的 HEALTHCHECK，OCI 格式會丟掉它）", name)
		}
	}
	if db.Environment["POSTGRES_PASSWORD_FILE"] != "/run/secrets/db_password" || !slices.Contains(db.Secrets, "db_password") {
		t.Error("資料庫密碼要用 POSTGRES_PASSWORD_FILE 指向掛進來的 db_password 檔")
	}
	if !slices.Contains(db.Volumes, "guildhall-pgdata:/var/lib/postgresql/data") {
		t.Errorf("資料要放具名 volume guildhall-pgdata：%v", db.Volumes)
	}
	if _, ok := c.Volumes["guildhall-pgdata"]; !ok {
		t.Error("具名 volume guildhall-pgdata 要在頂層宣告")
	}
	for _, v := range db.Volumes {
		if strings.HasPrefix(v, "/") || strings.HasPrefix(v, ".") {
			t.Errorf("資料庫的資料不能用主機路徑 bind mount：%q", v)
		}
	}
	if !strings.Contains(db.Image, "@sha256:") {
		t.Errorf("PostgreSQL 映像要釘 digest：%s", db.Image)
	}
	if !strings.Contains(app.Image, ":?") || strings.Contains(app.Image, "latest") {
		t.Errorf("Guildhall 映像必填、沒有預設值、不用 latest：%s", app.Image)
	}
	if !app.ReadOnly {
		t.Error("Guildhall 的根檔案系統要唯讀（映像只有執行檔與網頁）")
	}
	for _, want := range []string{"session_key", "client_secret"} {
		if !slices.Contains(app.Secrets, want) {
			t.Errorf("Guildhall 要掛 %s 檔", want)
		}
	}
	for name, sec := range c.Secrets {
		if !strings.Contains(sec.File, "GUILDHALL_SECRETS_DIR") {
			t.Errorf("secret %s 要來自金鑰目錄的檔案：%q", name, sec.File)
		}
	}
	// 範本指向的每個金鑰檔，Guildhall 服務都要掛：少掛一個，容器起來才發現讀不到檔案。
	example, err := os.ReadFile(deployPath("config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	mounts := regexp.MustCompile(`/run/secrets/([a-z_]+)`).FindAllStringSubmatch(regexp.MustCompile(`(?m)^#.*$`).ReplaceAllString(string(example), ""), -1) // 註解掉的（discord）是選用
	if len(mounts) != 4 {
		t.Errorf("範本應指向 4 個金鑰檔，實際 %d 個", len(mounts))
	}
	for _, m := range mounts {
		if !slices.Contains(app.Secrets, m[1]) {
			t.Errorf("設定範本用到 /run/secrets/%s，Guildhall 服務沒有掛這個 secret", m[1])
		}
		if _, ok := c.Secrets[m[1]]; !ok {
			t.Errorf("secret %s 沒有在 compose.yaml 頂層宣告", m[1])
		}
	}
	if !slices.ContainsFunc(app.Volumes, func(v string) bool { return strings.HasSuffix(v, ":/etc/guildhall/config.yaml:ro") }) {
		t.Error("設定檔要唯讀掛到 /etc/guildhall/config.yaml")
	}
	// 腳本與 compose 對 PostgreSQL 映像、資料庫容器名稱的預設要一致：兩邊各寫一份，改一邊忘了另一邊，演練就驗到別的版本。
	pin := regexp.MustCompile(`docker\.io/library/postgres:[0-9.]+@sha256:[0-9a-f]{64}`)
	want := pin.FindString(db.Image)
	if want == "" {
		t.Fatalf("PostgreSQL 映像的格式不對：%s", db.Image)
	}
	for _, f := range []string{"restore-drill.sh", filepath.Join("..", "tools", "image-smoke.mjs")} {
		body, err := os.ReadFile(deployPath(f))
		if err != nil {
			t.Fatal(err)
		}
		if got := pin.FindString(string(body)); got != want {
			t.Errorf("%s 的 PostgreSQL 映像 %q 和 compose.yaml 的 %q 不同", f, got, want)
		}
	}
	backup, _ := os.ReadFile(deployPath("backup.sh"))
	if !strings.Contains(string(raw), "GUILDHALL_DB_CONTAINER:-guildhall-db") || !strings.Contains(string(backup), "GUILDHALL_DB_CONTAINER:-guildhall-db") {
		t.Error("資料庫容器名稱的預設值（guildhall-db）在 compose.yaml 與 backup.sh 要一致")
	}
}

// systemd 範例：每天跑一次備份，備份硬碟沒掛上就不跑；--dir 與 RequiresMountsFor 要是同一個路徑。
func TestSystemdBackupUnits(t *testing.T) {
	svc, err := os.ReadFile(deployPath("systemd", "guildhall-backup.service"))
	if err != nil {
		t.Fatal(err)
	}
	timer, err := os.ReadFile(deployPath("systemd", "guildhall-backup.timer"))
	if err != nil {
		t.Fatal(err)
	}
	line := func(body, key string) string {
		m := regexp.MustCompile(`(?m)^` + key + `=(.*)$`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("缺 %s=", key)
		}
		return m[1]
	}
	if line(string(svc), "Type") != "oneshot" {
		t.Error("備份是跑完就結束的工作，Type 要是 oneshot")
	}
	exec := line(string(svc), "ExecStart")
	dir := regexp.MustCompile(`--dir (\S+)`).FindStringSubmatch(exec)
	if !strings.Contains(exec, "/deploy/backup.sh") || dir == nil || !strings.Contains(exec, "--require-mount") || !strings.Contains(exec, "--keep-days 14") {
		t.Errorf("ExecStart 要呼叫 backup.sh，帶 --dir、--require-mount 與 --keep-days 14：%s", exec)
	}
	if dir != nil && line(string(svc), "RequiresMountsFor") != dir[1] {
		t.Errorf("RequiresMountsFor 要和 --dir 是同一個路徑（%s）：備份硬碟沒掛上時不該跑", dir[1])
	}
	if dir != nil && (strings.HasPrefix(dir[1], "/var/") || dir[1] == "/" || dir[1] == "/tmp") {
		t.Errorf("--dir 範例要是另一顆硬碟的掛載點，不是系統碟上的路徑：%s", dir[1])
	}
	if line(string(timer), "OnCalendar") != "*-*-* 03:00:00" || line(string(timer), "Persistent") != "true" {
		t.Error("timer 要每天凌晨 3 點跑（OnCalendar=*-*-* 03:00:00），錯過的開機後補跑（Persistent=true）")
	}
	if line(string(timer), "Unit") != "guildhall-backup.service" {
		t.Error("timer 要啟動 guildhall-backup.service")
	}
}

// nginx 範例：Guildhall 自己送的安全標頭代理不能重複加；Origin、Sec-Fetch-* 不能被改寫或清掉；上傳與逾時要放寬到伺服器的上限之上。
func TestNginxExample(t *testing.T) {
	raw, err := os.ReadFile(deployPath("nginx.example.conf"))
	if err != nil {
		t.Fatal(err)
	}
	// 只看設定本體，註解裡會講「不要做什麼」。
	var body []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			body = append(body, l)
		}
	}
	conf := strings.Join(body, "\n")
	for _, want := range []string{"proxy_pass http://127.0.0.1:8080;", "client_max_body_size 10m;", "proxy_read_timeout 70s;", "proxy_set_header Host $host;", "server_name guildhall.example.invalid;", "return 301 https://"} {
		if !strings.Contains(conf, want) {
			t.Errorf("nginx 範例缺 %q", want)
		}
	}
	for _, forbidden := range []string{"Strict-Transport-Security", "add_header", "proxy_hide_header", "proxy_set_header Origin", "Sec-Fetch", "proxy_set_header Cookie", "proxy_set_header Content-Type"} {
		if strings.Contains(conf, forbidden) {
			t.Errorf("nginx 範例不該有 %q：Guildhall 自己送或需要原樣轉送", forbidden)
		}
	}
	// 範例的 server_name 要和部署設定範本的 public_url 一致。
	example, _ := os.ReadFile(deployPath("config.example.yaml"))
	if !strings.Contains(string(example), "https://guildhall.example.invalid") && !strings.Contains(string(example), "https://guildhall.example.com") {
		t.Error("設定範本的 public_url 要是範例網域")
	}
}

// 部署文件要把部署的人需要知道的幾件事寫明，且文件裡的路徑、指令與 Containerfile、範本一致：
// 文件講的設定鍵要是範本裡真的有的；容器的設定路徑要和 Containerfile 的 CMD 相同。
func TestDeployDocsCoverWhatOperatorsNeed(t *testing.T) {
	readme, err := os.ReadFile(deployPath("README.md"))
	if err != nil {
		t.Fatal(err)
	}
	example, _ := os.ReadFile(deployPath("config.example.yaml"))
	containerfile, _ := os.ReadFile(deployPath("Containerfile"))
	doc := string(readme)
	for _, want := range []string{
		"public_url", "redirect_url", "login_state_key", "session_key", "admin_groups", "name_claim", "client_secret", // 必填與金鑰
		"Strict-Transport-Security", "Origin", "Sec-Fetch-Site", // 反向代理
		"pg_dump", "pg_restore", "versions.raw", // 備份與還原
		"breaking", // 升級與退版
		"node tools/image.mjs", "node tools/image-smoke.mjs",
		"compose.yaml", "backup.sh", "restore-drill.sh", "--allow-same-disk", "guildhall-backup.timer", "nginx.example.conf", // 部署與備份
		"上線前清單", "備份硬碟", "/auth/callback", "整台主機", // 上線前清單與備份的限制
		"discord_token", "applications.commands", "Public Bot", // 從 Discord 收錄
		"database.password_file", "login_state_key_file", "login_state_key_env", "password_env", // 資料庫密碼與 login_state_key 的來源
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("deploy/README.md 沒有提到 %q", want)
		}
	}
	// 設定檔裡已經沒有秘密：文件不能再叫人把設定檔當秘密保管，也不能說這兩個值只能寫在設定檔。
	for _, stale := range []string{"設定檔要當秘密保管", "只能寫在設定檔裡", "沒有 `_env`／`_file`"} {
		if strings.Contains(doc, stale) {
			t.Errorf("deploy/README.md 還有過時的說法 %q：資料庫密碼與 login_state_key 已經可以用檔案或環境變數提供", stale)
		}
	}
	// 設定檔掛載位置：文件、Containerfile 的 CMD 與健康檢查要一致。
	const mount = "/etc/guildhall/config.yaml"
	if !strings.Contains(doc, mount) || strings.Count(string(containerfile), mount) < 2 {
		t.Errorf("設定檔的掛載位置 %s 要同時出現在文件與 Containerfile（CMD 與 HEALTHCHECK）", mount)
	}
	// 文件提到的設定鍵，範本裡都要有（寫在設定或說明的註解裡都算）：文件與範本講的是同一組設定。
	for _, k := range []string{"public_url", "storage", "admin_groups", "web_dir", "session_key_file", "client_secret_file", "groups_claim", "claims_max_age", "login_state_key", "redirect_url", "name_claim"} {
		if !strings.Contains(string(example), k) {
			t.Errorf("部署範本應提到設定鍵 %s", k)
		}
	}
}
