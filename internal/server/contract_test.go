package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"

	"guildhall/internal/gdocs/gdocstest"
	"guildhall/internal/knowledge"
	"guildhall/internal/store"
)

// 契約符合性測試：載入 api/openapi.yaml，讓每一個真實的請求與回應都對照契約檢查。
// 欄位名稱、型別、必填、狀態碼、回應標頭只要和契約對不上，這裡就紅。
// 套件版本由 go.mod 釘住（kin-openapi v0.153.0）；當初釘它是為了相容 Go 1.25，現在 Go 版本已是 1.26.5，
// 這個理由不再成立，只是這次沒有升級套件。

func init() {
	// 契約的錯誤回應是 application/problem+json，要註冊它才會被當作 JSON 解析。
	openapi3filter.RegisterBodyDecoder("application/problem+json", openapi3filter.JSONBodyDecoder)
	for _, kind := range []string{"png", "jpeg", "gif", "webp"} {
		openapi3filter.RegisterBodyDecoder("image/"+kind, openapi3filter.FileBodyDecoder)
	}
}

// 契約裡圖與圖表的每個欄位都要在一次真的回應裡出現過：一張 1×1 的 GIF、一個什麼都有的長條圖。
const (
	dotGIF          = "GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"
	contractDrawing = `<wsDr xmlns:r="r"><twoCellAnchor><from><col>0</col><colOff>9525</colOff><row>0</row><rowOff>0</rowOff></from><to><col>3</col><colOff>9525</colOff><row>4</row><rowOff>9525</rowOff></to>` +
		`<pic><nvPicPr><cNvPr descr="草圖"/></nvPicPr><blipFill><blip r:embed="p"/></blipFill></pic></twoCellAnchor>` +
		`<oneCellAnchor><from><col>1</col><colOff>0</colOff><row>5</row><rowOff>0</rowOff></from><ext cx="952500" cy="952500"/><graphicFrame><graphic><graphicData><chart r:id="c"/></graphicData></graphic></graphicFrame></oneCellAnchor></wsDr>`
	contractChart = `<chartSpace><chart><title><tx><rich><p><r><t>進度</t></r></p></rich></tx></title><plotArea><barChart><barDir val="bar"/><grouping val="stacked"/>` +
		`<ser><tx><v>墊底</v></tx><spPr><noFill/></spPr><val><numLit><formatCode>0%</formatCode><ptCount val="2"/><pt idx="0"><v>1</v></pt></numLit></val></ser>` +
		`<ser><tx><v>完成</v></tx><spPr><solidFill><srgbClr val="FF8800"/></solidFill></spPr><dPt><idx val="1"/><spPr><solidFill><srgbClr val="0088FF"/></solidFill></spPr></dPt><val><numLit><formatCode>0%</formatCode><ptCount val="2"/><pt idx="0"><v>1</v></pt></numLit></val></ser></barChart>` +
		`<catAx><title><tx><rich><p><r><t>項目</t></r></p></rich></tx></title></catAx><valAx><scaling><max val="2"/><min val="0"/></scaling><title><tx><rich><p><r><t>比例</t></r></p></rich></tx></title></valAx></plotArea></chart></chartSpace>`
)

type contract struct {
	doc    *openapi3.T
	router routers.Router
}

func loadContract(t *testing.T) contract {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("契約本身不合法: %v", err)
	}
	// 契約的 servers 是相對的 "/"；測試伺服器在隨機埠，清掉它讓路由只比路徑。
	doc.Servers = nil
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return contract{doc, router}
}

// observed 是一次「操作 × 狀態碼」的紀錄。
type observed struct {
	operation  string
	status     int
	documented bool
}

// contractTransport 夾在客戶端與伺服器之間，把每一組請求／回應拿去對契約。
type contractTransport struct {
	t      *testing.T
	c      contract
	base   http.RoundTripper
	seen   map[string]observed
	strict bool // 請求本身也要符合契約（預期成功的請求）；刻意送錯的請求設 false，只驗回應
}

func newContractTransport(t *testing.T, c contract) *contractTransport {
	return &contractTransport{t: t, c: c, base: http.DefaultTransport, seen: map[string]observed{}, strict: true}
}

// 契約沒有逐條列出、但實際會出現的狀態碼：受保護的路徑沒登入回 401；改狀態的請求在 Origin 不符時回 403。
// 它們必須是 problem+json。403 只對非 GET 放行：讀取路由上「看不到」就是 404，出現 403 就是洩漏了存在與否。
func crossCutting(method string, status int) bool {
	switch status {
	case 401:
		return true
	case 403:
		return method != http.MethodGet && method != http.MethodHead
	}
	return false
}

// 已知的契約缺口：伺服器依錯誤表回的狀態碼，契約該操作沒列。api/ 由負責人持有，這裡只登記、不改契約。
// 契約補上後這一列會變成多餘，測試會要求刪掉它（見 TestContractConformance 結尾）。
var knownGaps = map[string]string{}

func (ct *contractTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t := ct.t
	t.Helper()
	var reqBody []byte
	if req.Body != nil {
		reqBody, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(reqBody))
	}
	route, pathParams, findErr := ct.c.router.FindRoute(req)
	resp, err := ct.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if findErr != nil {
		t.Errorf("%s %s 不在契約裡（%v）→ %d", req.Method, req.URL.Path, findErr, resp.StatusCode)
		return resp, nil
	}
	opID := route.Operation.OperationID
	input := &openapi3filter.RequestValidationInput{
		Request: req, PathParams: pathParams, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
	if ct.strict && resp.StatusCode < 400 {
		req.Body = io.NopCloser(bytes.NewReader(reqBody))
		if err := openapi3filter.ValidateRequest(context.Background(), input); err != nil {
			t.Errorf("%s：請求不符合契約: %v", opID, err)
		}
		req.Body = io.NopCloser(bytes.NewReader(reqBody))
	}
	_, documented := route.Operation.Responses.Map()[strconv.Itoa(resp.StatusCode)]
	if !documented && route.Operation.Responses.Default() == nil {
		_, known := knownGaps[opID+" "+strconv.Itoa(resp.StatusCode)]
		if !(crossCutting(req.Method, resp.StatusCode) || known) || resp.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s 回了契約沒列的狀態碼 %d（%s）", opID, resp.StatusCode, body)
		}
	} else if err := openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: input, Status: resp.StatusCode, Header: resp.Header,
		Body: io.NopCloser(bytes.NewReader(body)), Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}); err != nil {
		t.Errorf("%s → %d：回應不符合契約: %v\n%s", opID, resp.StatusCode, err, body)
	}
	// 契約寫了的回應標頭要真的有。
	if r := route.Operation.Responses.Status(resp.StatusCode); r != nil && r.Value != nil {
		for name := range r.Value.Headers {
			if resp.Header.Get(name) == "" {
				t.Errorf("%s → %d：契約列了標頭 %s，回應沒有", opID, resp.StatusCode, name)
			}
		}
	}
	ct.seen[opID+" "+strconv.Itoa(resp.StatusCode)] = observed{opID, resp.StatusCode, documented}
	return resp, nil
}

// TestContractRoutesMatchSpec：契約的每一條操作都有註冊對應的路由，反過來也是。
func TestContractRoutesMatchSpec(t *testing.T) {
	c := loadContract(t)
	f := newFixture(t)
	registered := map[string]bool{}
	for _, r := range f.srv.Routes() {
		if r.Op != "" || (strings.Contains(r.Pattern, " ") && (strings.Contains(r.Pattern, "/api/") || strings.Contains(r.Pattern, "/auth/") || strings.Contains(r.Pattern, "/healthz"))) {
			registered[r.Pattern] = true
		}
	}
	specRoutes := map[string]bool{}
	for path, item := range c.doc.Paths.Map() {
		for method := range item.Operations() {
			specRoutes[method+" "+path] = true
		}
	}
	for p := range specRoutes {
		if !registered[p] {
			t.Errorf("契約有 %s，伺服器沒有註冊", p)
		}
	}
	for p := range registered {
		if p == "/auth/" || !specRoutes[p] {
			if p != "/auth/" {
				t.Errorf("伺服器註冊了 %s，契約沒有", p)
			}
		}
	}
}

// 契約的來源清單與領域層的唯一定義（knowledge.Sources()）必須逐項相同：只改其中一邊，這裡就紅。
// 伺服器自己不留一份清單。
func TestSourceListMatchesContract(t *testing.T) {
	c := loadContract(t)
	var spec []string
	for _, v := range c.doc.Components.Schemas["Source"].Value.Enum {
		spec = append(spec, v.(string))
	}
	if !slices.Equal(spec, knowledge.Sources()) {
		t.Fatalf("契約的來源清單 %v 與 knowledge.Sources() 的 %v 不同", spec, knowledge.Sources())
	}
}

// TestContractConformance 走過契約裡每一個操作的每一個狀態碼，並要求全部走到。
func TestContractConformance(t *testing.T) {
	c := loadContract(t)
	f := newFixtureWith(t, withConverter(t, convertAll))
	ct := newContractTransport(t, c)
	client := func() *http.Client {
		return &http.Client{Transport: ct, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	negative := func(do func()) { ct.strict = false; do(); ct.strict = true }

	anon := client()
	f.get(t, anon, "GET", "/healthz")
	f.get(t, anon, "GET", "/api/branding")
	f.get(t, anon, "GET", "/auth/login?next=/search%3Fq%3D1")
	negative(func() { f.get(t, anon, "GET", "/auth/callback?code=x&state=y") }) // 400
	f.get(t, anon, "POST", "/auth/logout")                                      // 204（Origin 由輔助函式補上）
	negative(func() {
		req, _ := http.NewRequest("POST", f.url+"/auth/logout", nil)
		anon.Do(req) // 沒有 Origin → 403：契約沒有逐條列，但要是 problem+json
	})
	// 沒登入：每一條受保護的路由都是 401。
	negative(func() {
		for _, r := range f.srv.Routes() {
			if r.Access == Authenticated && r.Pattern != "/api/" {
				method, path := probe(r.Pattern)
				f.get(t, anon, method, path)
			}
		}
	})

	alice := f.loginClient(t, aliceClaims, ct)
	bob := f.loginClient(t, bobClaims, ct)
	dave := f.loginClient(t, daveClaims, ct)
	f.get(t, alice, "GET", "/api/me")
	f.get(t, dave, "GET", "/api/me")

	resp, body := f.upload(t, alice, append(validFields("planning"), formField{"channel", "玩法設計"}, formField{"url", "https://example.invalid/x"}, formField{"author", "企劃甲"}), "升星.md", "升星規格內容")
	if resp.StatusCode != 201 {
		t.Fatalf("upload %d %s", resp.StatusCode, body)
	}
	var rec struct{ Doc string }
	decode(t, body, &rec)
	// 同一份文件第二版，才有多個版本與多筆分享可驗。
	f.upload(t, alice, append(validFields("everyone"), formField{"doc", rec.Doc}), "升星.md", "升星規格內容第二版")
	correct := func(c *http.Client, sharing, body string) *http.Response {
		resp, _ := f.send(t, c, "PUT", "/api/docs/"+rec.Doc+"/sharings/"+sharing+"/shared-by", "application/json", strings.NewReader(body))
		return resp
	}
	second := f.sharings(t, alice, rec.Doc)[0]
	if resp := correct(alice, second.ID, `{"sharedBy":"小芳"}`); resp.StatusCode != 204 {
		t.Fatalf("改分享者 %d", resp.StatusCode)
	}
	second = f.sharings(t, alice, rec.Doc)[0]

	f.get(t, alice, "GET", "/api/search?q=%E5%8D%87%E6%98%9F&sharedBy=Alice&from=2026-01-01&to=2026-12-31&source=other")
	f.get(t, alice, "GET", "/api/docs/"+rec.Doc)
	f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1")
	f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/2/raw")

	table := gdocstest.Zip(t, time.Now(), "xl/worksheets/sheet1.xml", `<worksheet><sheetViews><sheetView><pane ySplit="1" state="frozen"/></sheetView></sheetViews><row><c t="inlineStr" s="1"><is><t>排程</t></is></c><c s="1"/></row><mergeCells><mergeCell ref="A1:B1"/></mergeCells><drawing r:id="d" xmlns:r="r"/></worksheet>`,
		"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships><Relationship Id="d" Target="../drawings/drawing1.xml"/></Relationships>`,
		"xl/drawings/drawing1.xml", contractDrawing, "xl/media/image1.gif", dotGIF, "xl/charts/chart1.xml", contractChart,
		"xl/drawings/_rels/drawing1.xml.rels", `<Relationships><Relationship Id="p" Target="../media/image1.gif"/><Relationship Id="c" Target="../charts/chart1.xml"/></Relationships>`,
		"xl/styles.xml", `<styleSheet><fonts><font><b/><color rgb="FF990000"/></font></fonts><fills><fill><patternFill patternType="solid"><fgColor rgb="FFB6D7A8"/></patternFill></fill></fills><cellXfs><xf/><xf fontId="0" fillId="0"><alignment horizontal="center"/></xf></cellXfs></styleSheet>`)
	_, body = f.upload(t, alice, validFields("planning"), "排程.xlsx", string(table))
	var sheet struct{ Doc string }
	decode(t, body, &sheet)
	if resp, body := f.get(t, alice, "GET", "/api/docs/"+sheet.Doc+"/versions/1/sheets"); resp.StatusCode != 200 || !strings.Contains(body, `"fill":"#b6d7a8"`) || !strings.Contains(body, `"picture":1`) || !strings.Contains(body, `"values":[1,null]`) {
		t.Fatalf("看表格 %d %s", resp.StatusCode, body)
	}
	f.get(t, alice, "GET", "/api/docs/"+sheet.Doc+"/versions/1/pictures/1")
	f.get(t, alice, "GET", "/api/search?q=%E6%8E%92%E7%A8%8B") // 命中在儲存格裡

	deck := f.deck(t, alice)
	if resp, body := f.get(t, alice, "GET", deck+"/slides"); resp.StatusCode != 200 || !strings.Contains(body, `"preview":true`) {
		t.Fatalf("看簡報 %d %s", resp.StatusCode, body)
	}
	if resp, body := f.get(t, alice, "GET", deck+"/slides/preview"); resp.StatusCode != 200 {
		t.Fatalf("看簡報的畫面 %d %s", resp.StatusCode, body)
	}
	f.get(t, alice, "GET", "/api/search?q=%E6%98%A5%E5%AD%A3") // 命中在投影片裡

	negative(func() {
		f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/slides")                                                   // 404 不是簡報
		f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/slides/preview")                                           // 404
		f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/sheets")                                                   // 404 不是試算表
		f.get(t, alice, "GET", "/api/docs/"+sheet.Doc+"/versions/1/pictures/2")                                             // 404 沒有這張圖
		f.get(t, alice, "GET", "/api/search?from=2026-13-40")                                                               // 400
		f.get(t, bob, "GET", "/api/docs/"+rec.Doc)                                                                          // 404 看不到
		f.get(t, bob, "GET", "/api/docs/"+rec.Doc+"/versions/1")                                                            // 404
		f.get(t, bob, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw")                                                        // 404
		f.upload(t, bob, validFields("planning"), "x.md", "x")                                                              // 403
		f.upload(t, alice, validFields("planning"), "", "")                                                                 // 422 沒有檔案
		f.upload(t, alice, append(validFields("planning"), formField{"doc", "doc-none"}), "x.md", "x")                      // 404
		f.upload(t, alice, validFields("planning"), "big.md", strings.Repeat("a", knowledge.MaxBytes+1))                    // 413
		f.send(t, alice, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`)) // 403
		f.send(t, dave, "PUT", "/api/docs/doc-none/access", "application/json", strings.NewReader(`{"allowed":false}`))     // 404
		f.send(t, dave, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{}`))                 // 422
		correct(bob, second.ID, `{"sharedBy":"小明"}`)                                                                        // 403 看得到但不是他收錄的
		correct(alice, "0", `{"sharedBy":"小明"}`)                                                                            // 404
		correct(alice, second.ID, `{}`)                                                                                     // 422
		// 寫入重試用盡 → 503 + Retry-After
		f.lib.failWith(knowledge.ErrConflict)
		correct(alice, second.ID, `{"sharedBy":"小明"}`)
		f.upload(t, alice, validFields("planning"), "x.md", "x")
		f.send(t, dave, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":true}`))
		f.lib.failWith(nil)
	})
	// 資料庫逾時 → 讀取路由 503 + Retry-After（契約的 Busy）。
	negative(func() {
		f.lib.failWith(store.ErrTimeout)
		f.get(t, alice, "GET", "/api/search?q=x")
		f.get(t, alice, "GET", "/api/docs/"+rec.Doc)
		f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1")
		f.get(t, alice, "GET", "/api/docs/"+rec.Doc+"/versions/1/raw")
		f.get(t, alice, "GET", "/api/docs/"+sheet.Doc+"/versions/1/sheets")
		f.get(t, alice, "GET", "/api/docs/"+sheet.Doc+"/versions/1/pictures/1")
		f.get(t, alice, "GET", deck+"/slides")
		f.get(t, alice, "GET", deck+"/slides/preview")
		f.lib.failWith(nil)
	})
	// 工作階段的身分資料到期、身分提供者又連不上 → /api/me 503 + Retry-After（工作階段保留，不是 401）。
	negative(func() {
		g := newFixtureWith(t, func(c *Config) { c.Auth.ClaimsMaxAge = 50 * time.Millisecond })
		gc := g.loginClient(t, aliceClaims, ct)
		g.idp.Close()
		time.Sleep(80 * time.Millisecond)
		if resp, _ := g.get(t, gc, "GET", "/api/me"); resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("身分提供者連不上時 /api/me 應 503，實際 %d", resp.StatusCode)
		}
	})
	captureLinkRoute(t, f, alice, bob, negative)
	discordLinkRoutes(t, f, ct, alice, negative)
	if resp, _ := f.send(t, dave, "PUT", "/api/docs/"+rec.Doc+"/access", "application/json", strings.NewReader(`{"allowed":false}`)); resp.StatusCode != 204 {
		t.Fatalf("撤下 %d", resp.StatusCode)
	}
	negative(func() { f.get(t, alice, "GET", "/api/docs/"+rec.Doc) }) // 撤下後 404

	// 契約每個操作的每個狀態碼都要走過。
	var missing []string
	for path, item := range c.doc.Paths.Map() {
		for method, op := range item.Operations() {
			for code := range op.Responses.Map() {
				if _, ok := ct.seen[op.OperationID+" "+code]; !ok {
					missing = append(missing, fmt.Sprintf("%s %s（%s）→ %s", method, path, op.OperationID, code))
				}
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("契約裡這些回應沒有被測到:\n  %s", strings.Join(missing, "\n  "))
	}
	// 契約沒逐條列出、但實際會出現的狀態碼，列在紀錄裡，當作契約的建議修正。
	var gaps []string
	for _, o := range ct.seen {
		if !o.documented {
			gaps = append(gaps, o.operation+" → "+strconv.Itoa(o.status))
		}
	}
	sort.Strings(gaps)
	for k := range knownGaps {
		if o, ok := ct.seen[k]; ok && o.documented {
			t.Errorf("契約已經列了 %s，從 knownGaps 刪掉它", k)
		}
	}
	t.Logf("契約沒有逐條列出的回應（皆為 problem+json）: %v", gaps)
}
