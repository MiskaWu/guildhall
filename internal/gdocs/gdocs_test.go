package gdocs_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"guildhall/internal/gdocs"
	"guildhall/internal/gdocs/gdocstest"
	"guildhall/internal/knowledge"
)

const id = "1AbCdEfGhIjKlMnOpQrStUvWxYz_-0123456789"

const (
	docURL   = "https://docs.google.com/document/d/" + id + "/edit"
	sheetURL = "https://docs.google.com/spreadsheets/d/" + id + "/edit"
	slideURL = "https://docs.google.com/presentation/d/" + id + "/edit"
	fileURL  = "https://drive.google.com/file/d/" + id + "/view"
)

var (
	alice = knowledge.Viewer{Subject: "u-alice", Name: "alice", Groups: []string{"planning", "art"}}
	bob   = knowledge.Viewer{Subject: "u-bob", Name: "bob", Groups: []string{"planning"}}
	artie = knowledge.Viewer{Subject: "u-artie", Name: "artie", Groups: []string{"art"}}
	early = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
)

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"https://docs.google.com/document/d/" + id + "/edit?tab=t.0#heading=h.1":     docURL,
		" http://docs.google.com/document/u/1/d/" + id + "/mobilebasic\n":            docURL,
		"https://docs.google.com/document/d/" + id:                                   docURL,
		"https://docs.google.com/a/example.com/document/d/" + id + "/edit":           docURL,
		"https://docs.google.com/spreadsheets/d/" + id + "/edit?usp=sharing#gid=7":   sheetURL,
		"https://docs.google.com/presentation/d/" + id + "/edit#slide=id.p":          slideURL,
		"https://drive.google.com/file/d/" + id + "/view?usp=drive_link":             fileURL,
		"https://drive.google.com/open?id=" + id:                                     fileURL,
		"https://drive.google.com/open?usp=sharing&id=" + id:                         fileURL,
		"https://drive.google.com/drive/folders/" + id:                               "",
		"https://docs.google.com/document/d/e/2PACX-" + id + "/pub":                  "",
		"https://docs.google.com/forms/d/" + id + "/edit":                            "",
		"https://docs.google.com.evil.example/document/d/" + id + "/edit":            "",
		"https://evil.example/?u=https://docs.google.com/document/d/" + id + "/edit": "",
		"https://user@docs.google.com/document/d/" + id:                              "",
		"file:///etc/passwd": "", "": "",
	} {
		got := ""
		if l, ok := gdocs.Parse(in); ok {
			got = l.URL()
		}
		if got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	got := gdocs.Find("規格 https://docs.google.com/spreadsheets/d/" + id + "/edit#gid=0 還有 <https://docs.google.com/document/u/1/d/" + id + "2/edit>\n" +
		"[檔](https://drive.google.com/file/d/" + id + "3/view?usp=sharing) https://drive.google.com/open?id=" + id + "4 重複 https://docs.google.com/spreadsheets/d/" + id + "/view\n" +
		"不算：https://drive.google.com/drive/folders/" + id + "5 https://docs.google.com/document/d/e/2PACX-" + id + "/pub https://example.com/d/" + id)
	want := []gdocs.Link{{Kind: "spreadsheets", ID: id}, {Kind: "document", ID: id + "2"}, {Kind: "file", ID: id + "3"}, {Kind: "file", ID: id + "4"}}
	if !slices.Equal(got, want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
}

type fixture struct {
	*gdocstest.Google
	fetch gdocs.Fetcher
	lib   knowledge.Library
}

func setup(t *testing.T) fixture {
	g := gdocstest.New(t)
	return fixture{g, gdocs.NewFetcher(g.Transport), knowledge.NewLibrary(knowledge.NewMemoryRepository())}
}

func sharing(group string) knowledge.Sharing {
	return knowledge.Sharing{Group: group, Source: "drive", SharedBy: "小明", SharedOn: "2026-12-23"}
}

func (f fixture) capture(t *testing.T, v knowledge.Viewer, address, group string) (gdocs.Receipt, error) {
	t.Helper()
	return gdocs.Capture(t.Context(), f.lib, f.fetch, v, address, sharing(group))
}

func (f fixture) mustCapture(t *testing.T, v knowledge.Viewer, address, group string) gdocs.Receipt {
	t.Helper()
	r, err := f.capture(t, v, address, group)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f fixture) docs(t *testing.T, v knowledge.Viewer, q knowledge.Query) int {
	t.Helper()
	r, err := f.lib.Search(t.Context(), v, q)
	if err != nil {
		t.Fatal(err)
	}
	return len(r.Docs)
}

func sheet(t *testing.T, at time.Time, cell string) []byte {
	return gdocstest.Zip(t, at, "xl/worksheets/sheet1.xml",
		`<worksheet><sheetData><row><c r="A1" t="inlineStr"><is><t>`+cell+`</t></is></c></row></sheetData></worksheet>`)
}

// slides 是一張放了兩張圖的投影片；圖片的檔名由 a、b 決定。
func slides(t *testing.T, at time.Time, text, a, b, first, second string) []byte {
	return gdocstest.Zip(t, at,
		"ppt/slides/slide1.xml", `<p:sld xmlns:p="p" xmlns:a="a"><a:t>`+text+`</a:t></p:sld>`,
		"ppt/slides/_rels/slide1.xml.rels", `<Relationships><Relationship Id="rId1" Target="../media/`+first+`"/><Relationship Id="rId2" Target="../media/`+second+`"/></Relationships>`,
		"ppt/media/"+a, "picture A", "ppt/media/"+b, "picture B")
}

func TestCaptureStoresWhatIsThereNow(t *testing.T) {
	f := setup(t)
	f.Put("md", id, "升星/規格 v2.md", []byte("# 升星\n\n角色 hero\\_07 需要 8 枚碎片\\!\n\n![][image1]\n\n[image1]: <data:image/png;base64,AAAA>\n"))
	f.Put("xlsx", id, "機率表.xlsx", sheet(t, early, "傳說 2%"))
	f.Put("pptx", id, "提案.pptx", slides(t, early, "營地提案", "image1.png", "image2.png", "image1.png", "image2.png"))
	f.Put("file", id, "筆記.md", []byte("手寫筆記"))
	for _, c := range []struct{ address, kept, title, name, find string }{
		{"https://docs.google.com/document/d/" + id + "/edit?tab=t.0", docURL, "升星／規格 v2", "升星／規格 v2.md", "hero_07"},
		{sheetURL + "#gid=3", sheetURL, "機率表", "機率表.xlsx", "傳說"},
		{slideURL, slideURL, "提案", "提案.pptx", "營地提案"},
		{"https://drive.google.com/open?id=" + id, fileURL, "筆記", "筆記.md", "手寫"},
	} {
		r := f.mustCapture(t, alice, c.address, "planning")
		if !r.Created || r.Version != 1 || r.TextOnly || r.Title != c.title {
			t.Errorf("%s：%+v", c.address, r)
		}
		page, err := f.lib.Open(t.Context(), bob, r.Doc, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := sharing("planning")
		want.URL, want.Version, want.RecordedBy = c.kept, 1, knowledge.Recorder{Subject: "u-alice", Name: "alice"}
		got := page.Sharings[0]
		got.Recorded = time.Time{}
		if got != want || page.Version.Title != c.title || page.Version.Name != c.name {
			t.Errorf("%s：\n got %+v %q %q\nwant %+v", c.address, got, page.Version.Title, page.Version.Name, want)
		}
		if strings.Contains(page.Version.Text, "base64") {
			t.Errorf("圖片的資料混進了內文：%q", page.Version.Text)
		}
		if n := f.docs(t, bob, knowledge.Query{Terms: c.find}); n != 1 {
			t.Errorf("搜「%s」找到 %d 份", c.find, n)
		}
	}
	if n := f.docs(t, artie, knowledge.Query{}); n != 0 {
		t.Errorf("別的群組看得到 %d 份", n)
	}
}

func TestSecondCaptureGoesToTheSameDocument(t *testing.T) {
	later := early.Add(48 * time.Hour)
	for name, c := range map[string]struct {
		format, address, file string
		first, same, changed  []byte
	}{
		"文件":  {"md", docURL, "a.md", []byte("一版"), []byte("一版"), []byte("二版")},
		"試算表": {"xlsx", sheetURL, "a.xlsx", sheet(t, early, "甲"), sheet(t, later, "甲"), sheet(t, later, "乙")},
		"簡報（圖片重新編號）": {"pptx", slideURL, "a.pptx", slides(t, early, "甲", "image1.png", "image2.png", "image1.png", "image2.png"),
			slides(t, later, "甲", "image7.png", "image3.png", "image7.png", "image3.png"),
			slides(t, later, "乙", "image1.png", "image2.png", "image1.png", "image2.png")},
		"簡報（只有圖片互換位置）": {"pptx", slideURL, "a.pptx", slides(t, early, "甲", "image1.png", "image2.png", "image1.png", "image2.png"),
			slides(t, later, "甲", "image1.png", "image2.png", "image1.png", "image2.png"),
			slides(t, later, "甲", "image1.png", "image2.png", "image2.png", "image1.png")},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.Put(c.format, id, c.file, c.first)
			one := f.mustCapture(t, alice, c.address, "planning")
			f.Put(c.format, id, c.file, c.same)
			again := f.mustCapture(t, bob, c.address+"?usp=sharing", "planning")
			if again.Doc != one.Doc || again.Version != 1 || again.Created {
				t.Errorf("內容沒變：%+v，第一次 %+v", again, one)
			}
			f.Put(c.format, id, c.file, c.changed)
			next := f.mustCapture(t, bob, c.address, "planning")
			if next.Doc != one.Doc || next.Version != 2 || !next.Created {
				t.Errorf("內容變了：%+v", next)
			}
			if _, raw, err := f.lib.Raw(t.Context(), alice, one.Doc, 1); err != nil || string(raw) != string(c.first) {
				t.Errorf("第 1 版不是當時的內容（%v）", err)
			}
		})
	}
}

// workbook 是一份有字串表與樣式表的試算表，和 Google 匯出的一樣用編號指過去。
type workbook struct {
	name, a1, b1  string // 工作表名稱、兩格的字
	fill          string // A1 的底色
	code          string // C1 的數字格式；C1 是 46387，也就是 2026/12/31
	col, row, dxf string // 整欄、整列、條件格式的底色
	band          string // 交錯顏色
}

var plan = workbook{"甘特圖", "企劃", "程式", "FF0000", "yyyy/m/d", "00FF00", "0000FF", "FFFF00", "00FFFF"}

// export 匯出一次；flip 把字串與樣式的編號倒過來排，內容不變。
func (w workbook) export(t *testing.T, at time.Time, flip bool) []byte {
	list := func(items ...string) (string, func(string) string) {
		var once []string // 照給的順序，不排序：排序會讓倒過來的編號又對上
		for _, s := range items {
			if !slices.Contains(once, s) {
				once = append(once, s)
			}
		}
		if items = once; flip {
			slices.Reverse(items)
		}
		return strings.Join(items, ""), func(item string) string { return fmt.Sprint(slices.Index(items, item)) }
	}
	si := func(s string) string { return "<si><t>" + s + "</t></si>" }
	fill := func(c string) string { return `<fill><patternFill><fgColor rgb="` + c + `"/></patternFill></fill>` }
	texts, text := list(si(w.a1), si(w.b1))
	fills, fillID := list(fill(w.fill), fill(w.col), fill(w.row), fill("FFFFFF"))
	xf := func(c, format string) string {
		return `<xf fontId="0" fillId="` + fillID(fill(c)) + `" numFmtId="` + format + `" xfId="0"/>`
	}
	format := "164"
	if flip {
		format = "170"
	}
	xfs, style := list(xf(w.fill, "0"), xf(w.col, "0"), xf(w.row, "0"), xf("FFFFFF", format))
	look := func(c string) string { return "<dxf>" + fill(c) + "</dxf>" }
	dxfs, dxf := list(look(w.dxf), look(w.band), look("ABCDEF"), look("123456"))
	return gdocstest.Zip(t, at,
		"xl/workbook.xml", `<workbook xmlns:r="r"><sheets><sheet name="`+w.name+`" sheetId="9" r:id="rId3"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId3" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml", `<sst>`+texts+`</sst>`,
		"xl/styles.xml", `<styleSheet><numFmts count="1"><numFmt numFmtId="`+format+`" formatCode="`+w.code+`"/></numFmts><fonts><font/></fonts><fills>`+fills+
			`</fills><cellStyleXfs><xf/></cellStyleXfs><cellXfs>`+xfs+`</cellXfs><dxfs>`+dxfs+`</dxfs><tableStyles><tableStyle><tableStyleElement dxfId="`+dxf(look(w.band))+`"/></tableStyle></tableStyles></styleSheet>`,
		"xl/worksheets/sheet1.xml", `<worksheet><cols><col min="1" style="`+style(xf(w.col, "0"))+`"/></cols><sheetData><row r="1" s="`+style(xf(w.row, "0"))+`">`+
			`<c r="A1" s="`+style(xf(w.fill, "0"))+`" t="s"><v>`+text(si(w.a1))+`</v></c><c r="B1" t="s"><v>`+text(si(w.b1))+`</v></c>`+
			`<c r="C1" s="`+style(xf("FFFFFF", format))+`"><v>46387.0</v></c></row></sheetData>`+
			`<conditionalFormatting><cfRule dxfId="`+dxf(look(w.dxf))+`"/></conditionalFormatting></worksheet>`)
}

// Google 每次匯出試算表，字串與樣式的編號順序都可能不同：那不算改過。看得出來的改動，只有顏色也算。
func TestRenumberedWorkbookIsNotANewVersion(t *testing.T) {
	later := early.Add(time.Hour)
	for name, change := range map[string]func(*workbook){
		"改字":      func(w *workbook) { w.a1 = "美術" },
		"兩格的字對調":  func(w *workbook) { w.a1, w.b1 = w.b1, w.a1 },
		"改底色":     func(w *workbook) { w.fill = "00FF00" },
		"改數字格式":   func(w *workbook) { w.code = "m/d" },
		"改整欄的底色":  func(w *workbook) { w.col = "FF0000" },
		"改整列的底色":  func(w *workbook) { w.row = "FF0000" },
		"改條件格式":   func(w *workbook) { w.dxf = "ABCDEF" },
		"改交錯顏色":   func(w *workbook) { w.band = "ABCDEF" },
		"改工作表的名稱": func(w *workbook) { w.name = "時程" },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.Put("xlsx", id, "a.xlsx", plan.export(t, early, false))
			f.mustCapture(t, alice, sheetURL, "planning")
			f.Put("xlsx", id, "a.xlsx", plan.export(t, later, true))
			if r := f.mustCapture(t, alice, sheetURL, "planning"); r.Version != 1 || r.Created {
				t.Fatalf("只有編號的順序不同：%+v", r)
			}
			w := plan
			change(&w)
			for i, flip := range []bool{false, true} {
				f.Put("xlsx", id, "a.xlsx", w.export(t, later, flip))
				if r := f.mustCapture(t, alice, sheetURL, "planning"); r.Version != 2 || r.Created != (i == 0) {
					t.Errorf("第 %d 次貼：%+v", i+1, r)
				}
			}
		})
	}
}

// 比不出來的當作改過：寧可多一版，不能少收。
func TestUnreadablePartCountsAsChanged(t *testing.T) {
	f := setup(t)
	for i := range 2 {
		f.Put("xlsx", id, "a.xlsx", gdocstest.Zip(t, early.Add(time.Duration(i)*time.Hour),
			"xl/worksheets/sheet1.xml", `<worksheet><c r="A1"><v>1</v></c></worksheet>`, "xl/tables/table1.xml", fmt.Sprintf("<table %d", i)))
		if r := f.mustCapture(t, alice, sheetURL, "planning"); r.Version != i+1 || !r.Created {
			t.Errorf("第 %d 次：%+v", i+1, r)
		}
	}
}

// 讀法改進之後，沒改過的文件再貼一次會換成新讀出來的文字，而且只換一次。
func TestSameFileWithBetterTextIsReadAgain(t *testing.T) {
	f := setup(t)
	raw := plan.export(t, early, false)
	link, _ := gdocs.Parse(sheetURL)
	s := sharing("planning")
	s.URL = link.URL()
	old, err := f.lib.Upload(t.Context(), alice, knowledge.Upload{At: early, Title: "a", Name: "a.xlsx", Raw: raw, Text: "[xl/worksheets/sheet1.xml C1] 46387.0\n", Sharing: s})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		f.Put("xlsx", id, "a.xlsx", plan.export(t, early.Add(time.Duration(i+1)*time.Hour), true))
		if r := f.mustCapture(t, alice, sheetURL, "planning"); r.Doc != old.Doc || r.Version != 2 || r.Created != want {
			t.Errorf("第 %d 次貼：%+v", i+1, r)
		}
	}
	if n := f.docs(t, alice, knowledge.Query{Terms: "甘特圖 2026/12/31"}); n != 1 {
		t.Errorf("用工作表名稱與日期搜到 %d 份", n)
	}
}

// 看不到的收錄不透露，也不會被加上新版本。
func TestCaptureNeverTouchesWhatTheViewerCannotSee(t *testing.T) {
	f := setup(t)
	f.Put("md", id, "a.md", []byte("一版"))
	hidden := f.mustCapture(t, alice, docURL, "art")
	r := f.mustCapture(t, bob, docURL, "planning")
	if r.Doc == hidden.Doc || r.Version != 1 || !r.Created {
		t.Errorf("看不到的那份影響了結果：%+v", r)
	}
	if page, err := f.lib.Open(t.Context(), artie, hidden.Doc, 0); err != nil || len(page.Sharings) != 1 {
		t.Errorf("別的群組那份被動到了：%+v %v", page, err)
	}
	// alice 兩邊都看得到：加到最近收錄的那一份。
	if r2 := f.mustCapture(t, alice, docURL, "art"); r2.Doc != r.Doc || r2.Created {
		t.Errorf("應加到最近收錄的 %s：%+v", r.Doc, r2)
	}
	if _, err := f.capture(t, bob, docURL, "art"); !errors.Is(err, knowledge.ErrForbidden) {
		t.Errorf("不在群組裡：%v", err)
	}
}

func (f fixture) page(t *testing.T, v knowledge.Viewer, doc string) knowledge.Page {
	t.Helper()
	p, err := f.lib.Open(t.Context(), v, doc, 0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRefetch(t *testing.T) {
	f := setup(t)
	f.Put("xlsx", id, "排程.xlsx", sheet(t, early, "甲"))
	s := sharing("planning")
	s.Channel = "排程"
	first, err := gdocs.Capture(t.Context(), f.lib, f.fetch, alice, sheetURL, s)
	if err != nil {
		t.Fatal(err)
	}
	before := f.page(t, alice, first.Doc)

	// 沒改：Google 每次匯出的位元組都不同，內容一樣就什麼都不記。
	f.Put("xlsx", id, "排程.xlsx", sheet(t, early.Add(time.Hour), "甲"))
	r, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, first.Doc, "2026-12-28")
	if err != nil || r.Doc != first.Doc || r.Version != 1 || r.Created {
		t.Errorf("沒改：%+v %v", r, err)
	}
	if after := f.page(t, alice, first.Doc); !reflect.DeepEqual(after, before) {
		t.Errorf("沒改卻動到了：\n got %+v\nwant %+v", after, before)
	}

	// 改了：多一版，分享沿用，收錄的人是按的人。
	f.Put("xlsx", id, "排程.xlsx", sheet(t, early, "乙"))
	r, err = gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, first.Doc, "2026-12-28")
	if err != nil || r.Doc != first.Doc || r.Version != 2 || !r.Created {
		t.Fatalf("改了：%+v %v", r, err)
	}
	after := f.page(t, alice, first.Doc)
	want := s
	want.URL, want.SharedOn, want.Version, want.RecordedBy = sheetURL, "2026-12-28", 2, knowledge.Recorder{Subject: "u-bob", Name: "bob"}
	got := after.Sharings[0]
	got.Recorded = time.Time{}
	if len(after.Sharings) != 2 || got != want || !strings.Contains(after.Version.Text, "乙") {
		t.Errorf("新版本：\n got %+v\nwant %+v", got, want)
	}

	// 只改標題也算改了。
	f.Put("xlsx", id, "新排程.xlsx", sheet(t, early, "乙"))
	if r, err = gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, first.Doc, "2026-12-28"); err != nil || r.Version != 3 || !r.Created || r.Title != "新排程" {
		t.Errorf("改了標題：%+v %v", r, err)
	}
}

// 上傳檔案時附的原連結也能重新抓取；作者是那時候填的，不能因此不見。
func TestRefetchKeepsTheAuthor(t *testing.T) {
	f := setup(t)
	s := sharing("planning")
	s.URL = docURL + "?tab=t.0"
	old, err := f.lib.Upload(t.Context(), alice, knowledge.Upload{At: early, Title: "a", Author: "企劃甲", Name: "a.md", Raw: []byte("一版"), Text: "一版", Sharing: s})
	if err != nil {
		t.Fatal(err)
	}
	f.Put("md", id, "a.md", []byte("一版"))
	if r, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, old.Doc, "2026-12-28"); err != nil || r.Created {
		t.Errorf("沒改：%+v %v", r, err)
	}
	f.Put("md", id, "a.md", []byte("二版"))
	if r, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, old.Doc, "2026-12-28"); err != nil || !r.Created {
		t.Errorf("改了：%+v %v", r, err)
	}
	if p := f.page(t, bob, old.Doc); p.Version.N != 2 || p.Version.Author != "企劃甲" || p.Sharings[0].URL != docURL {
		t.Errorf("%+v %+v", p.Version, p.Sharings[0])
	}
}

func TestRefetchNeedsADocumentTheViewerSeesWithALink(t *testing.T) {
	f := setup(t)
	f.Put("md", id, "a.md", []byte("一版"))
	hidden := f.mustCapture(t, alice, docURL, "art")
	asked := len(f.Asked())
	for _, doc := range []string{hidden.Doc, "doc-none", "不合格的 編號"} {
		if _, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, doc, "2026-12-28"); !errors.Is(err, knowledge.ErrNotFound) {
			t.Errorf("%s：%v", doc, err)
		}
	}
	s := sharing("planning")
	s.URL = "https://example.com/a.md"
	other, err := f.lib.Upload(t.Context(), alice, knowledge.Upload{At: early, Title: "a", Name: "a.md", Raw: []byte("x"), Text: "x", Sharing: s})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, other.Doc, "2026-12-28"); !errors.Is(err, gdocs.ErrLink) {
		t.Errorf("沒有 Google 連結：%v", err)
	}
	if n := len(f.Asked()); n != asked {
		t.Errorf("不該去問 Google，卻問了 %d 次", n-asked)
	}
}

// 同一份文件分享給兩個群組：用最近收錄的那次，另一個群組不會因此看到新的內容。
func TestRefetchStaysInTheGroupOfTheLastCapture(t *testing.T) {
	f := setup(t)
	put := func(doc, group, channel, address string, at time.Time) string {
		s := sharing(group)
		s.URL, s.Channel = address, channel
		r, err := f.lib.Upload(t.Context(), alice, knowledge.Upload{Doc: doc, At: at, Title: "a", Name: "a.md", Raw: []byte("一版"), Text: "一版", Sharing: s})
		if err != nil {
			t.Fatal(err)
		}
		return r.Doc
	}
	doc := put("", "planning", "丙", docURL, early.Add(2*time.Hour))
	put(doc, "art", "甲", fileURL, early.Add(time.Hour))
	put(doc, "planning", "乙", fileURL, early.Add(time.Hour))              // 分享列出來的順序和收錄的先後無關：最近的排在中間
	put(doc, "art", "甲", "https://example.com/a", early.Add(3*time.Hour)) // 最近，但不是 Google 的
	f.Put("md", id, "a.md", []byte("二版"))
	f.Put("file", id, "a.md", []byte("另一個連結的內容"))
	if r, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, alice, doc, "2026-12-28"); err != nil || r.Version != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if p := f.page(t, bob, doc); p.Version.Text != "二版" {
		t.Errorf("企劃看到 %q", p.Version.Text)
	}
	if p := f.page(t, artie, doc); p.Version.N != 1 {
		t.Errorf("美術看到第 %d 版", p.Version.N)
	}
}

// 抓到了就是確認過了：來源失效、已恢復待確認的文件，內容沒變也要記一次，標記才會消失。
func TestRefetchConfirmsAFlaggedDocument(t *testing.T) {
	admin := knowledge.Viewer{Subject: "u-admin", Name: "admin", Admin: true}
	for name, flag := range map[string]func(*testing.T, fixture, string) error{
		"來源失效": func(t *testing.T, f fixture, doc string) error {
			return f.lib.Apply(t.Context(), knowledge.Change{Doc: doc, Action: knowledge.Missing, Epoch: 1, At: early})
		},
		"已恢復待確認": func(t *testing.T, f fixture, doc string) error {
			return errors.Join(f.lib.SetAccess(t.Context(), admin, doc, false), f.lib.SetAccess(t.Context(), admin, doc, true))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.Put("md", id, "a.md", []byte("一版"))
			doc := f.mustCapture(t, alice, docURL, "planning").Doc
			if err := flag(t, f, doc); err != nil {
				t.Fatal(err)
			}
			if p := f.page(t, bob, doc); !p.Missing && !p.Restored {
				t.Fatal("沒有標記，測不到東西")
			}
			f.Reply("md", id, gdocstest.Login)
			if _, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, doc, "2026-12-28"); !errors.Is(err, gdocs.ErrClosed) {
				t.Errorf("抓不到：%v", err)
			}
			if p := f.page(t, bob, doc); !p.Missing && !p.Restored || len(p.Sharings) != 1 {
				t.Errorf("抓不到卻動到了：%+v", p)
			}
			f.Put("md", id, "a.md", []byte("一版"))
			r, err := gdocs.Refetch(t.Context(), f.lib, f.fetch, bob, doc, "2026-12-28")
			if err != nil || r.Created || r.Version != 1 {
				t.Errorf("%+v %v", r, err)
			}
			if p := f.page(t, bob, doc); p.Missing || p.Restored || len(p.Sharings) != 2 {
				t.Errorf("標記還在：%+v", p)
			}
		})
	}
}

func TestTooLargeFallsBackToText(t *testing.T) {
	big := []byte(strings.Repeat("x", knowledge.MaxBytes+1))
	f := setup(t)
	f.Put("md", id, "大.md", big)
	f.Put("txt", id, "大.txt", []byte("\ufeff只有文字"))
	r := f.mustCapture(t, alice, docURL, "planning")
	page, err := f.lib.Open(t.Context(), alice, r.Doc, 0)
	if err != nil || !r.TextOnly || r.Title != "大" || page.Version.Name != "大.txt" || page.Version.Text != "只有文字" {
		t.Errorf("%+v %+v %v", r, page.Version, err)
	}
	f.Put("pptx", id, "大.pptx", big)
	f.Put("txt", id, "大.txt", big)
	f.Put("xlsx", id, "大.xlsx", big)
	f.Put("file", id, "大.pptx", big)
	for _, address := range []string{slideURL, sheetURL, fileURL} {
		if _, err := f.capture(t, alice, address, "planning"); !errors.Is(err, gdocs.ErrTooLarge) {
			t.Errorf("%s：%v", address, err)
		}
	}
	if n := f.docs(t, alice, knowledge.Query{}); n != 1 {
		t.Errorf("失敗的也存了東西：%d 份", n)
	}
	// 剛好在上限內的照收。
	f.Put("md", id, "剛好.md", big[1:])
	if r := f.mustCapture(t, alice, docURL, "planning"); r.TextOnly {
		t.Error("剛好 8 MiB 不該退成純文字")
	}
}

func TestFailuresSayWhyAndStoreNothing(t *testing.T) {
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	to := func(address string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, address, http.StatusFound) }
	}
	html := func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>說明頁</html>") }
	for name, c := range map[string]struct {
		address, format string
		reply           http.HandlerFunc
		want            error
	}{
		"不是 Google 的連結": {"https://example.com/a.md", "", nil, gdocs.ErrLink},
		"資料夾":           {"https://drive.google.com/drive/folders/" + id, "", nil, gdocs.ErrLink},
		"不存在":           {docURL, "", nil, gdocs.ErrClosed},
		"要登入":           {docURL, "md", gdocstest.Login, gdocs.ErrClosed},
		"401":           {docURL, "md", status(401), gdocs.ErrClosed},
		"403":           {sheetURL, "xlsx", status(403), gdocs.ErrClosed},
		"回說明頁":          {docURL, "md", html, gdocs.ErrClosed},
		"檔案要先確認掃毒":      {fileURL, "file", html, gdocs.ErrTooLarge},
		"太多次":           {docURL, "md", status(429), gdocs.ErrUnavailable},
		"Google 壞了":     {docURL, "md", status(500), gdocs.ErrUnavailable},
		"轉到別的網站":        {docURL, "md", to("https://evil.example/x"), gdocs.ErrUnavailable},
		"轉到名字像的網站":      {docURL, "md", to("https://evilgoogleusercontent.com/x"), gdocs.ErrUnavailable},
		"轉到內部位址":        {docURL, "md", to("https://10.0.0.1/x"), gdocs.ErrUnavailable},
		"轉到 http":       {docURL, "md", to("http://docs.google.com/x"), gdocs.ErrUnavailable},
		"連線中斷":          {docURL, "md", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, gdocs.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			if c.reply != nil {
				f.Reply(c.format, id, c.reply)
			}
			_, err := f.capture(t, alice, c.address, "planning")
			if !errors.Is(err, c.want) {
				t.Errorf("得到 %v，應為 %v", err, c.want)
			}
			if err != nil && strings.Contains(err.Error(), id) {
				t.Errorf("錯誤裡帶著連結：%v", err)
			}
			if n := f.docs(t, alice, knowledge.Query{}); n != 0 {
				t.Errorf("存了 %d 份", n)
			}
		})
	}
	f := setup(t)
	for file, want := range map[string]error{"a.docx": gdocs.ErrFormat, "a.pdf": gdocs.ErrFormat, "沒有副檔名.": gdocs.ErrFormat} {
		f.Put("file", id, file, []byte("x"))
		if _, err := f.capture(t, alice, fileURL, "planning"); !errors.Is(err, want) {
			t.Errorf("%s：%v", file, err)
		}
	}
	for file, raw := range map[string]string{"空.md": "", "空白.md": " \n", "壞.xlsx": "not a zip", "亂碼.txt": "\xff\xfe"} {
		f.Put("file", id, file, []byte(raw))
		if _, err := f.capture(t, alice, fileURL, "planning"); !errors.Is(err, gdocs.ErrUnreadable) {
			t.Errorf("%s：%v", file, err)
		}
	}
}

func TestRedirectsStop(t *testing.T) {
	f := setup(t)
	hops := 0
	f.Reply("md", id, func(w http.ResponseWriter, r *http.Request) {
		if hops++; hops > 20 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, r.URL.String(), http.StatusFound)
	})
	if _, err := f.capture(t, alice, docURL, "planning"); !errors.Is(err, gdocs.ErrUnavailable) || hops > 10 {
		t.Errorf("轉了 %d 次：%v", hops, err)
	}
}

func TestLongTitleIsCut(t *testing.T) {
	f := setup(t)
	f.Put("md", id, strings.Repeat("長", 201)+".md", []byte("x"))
	f.Put("xlsx", id, strings.Repeat("長", 200)+".xlsx", sheet(t, early, "甲"))
	if r := f.mustCapture(t, alice, docURL, "planning"); r.Title != strings.Repeat("長", 199)+"…" {
		t.Errorf("201 個字的標題：%q", r.Title)
	}
	if r := f.mustCapture(t, alice, sheetURL, "planning"); r.Title != strings.Repeat("長", 200) {
		t.Errorf("剛好 200 個字的標題：%q", r.Title)
	}
}

func TestCanceledFetchIsReportedAsCanceled(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	f.Reply("md", id, func(_ http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() })
	if _, err := gdocs.Capture(ctx, f.lib, f.fetch, alice, docURL, sharing("planning")); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}
