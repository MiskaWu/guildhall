package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func workbook(t *testing.T, parts ...string) []byte {
	t.Helper()
	return office(t, append(parts,
		"xl/workbook.xml", `<workbook><sheets><sheet name="排程" id="a"/><sheet name="藏起來的" state="hidden" id="b"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="a" Target="worksheets/sheet1.xml"/><Relationship Id="b" Target="worksheets/sheet2.xml"/></Relationships>`)...)
}

const tableStyles = `<styleSheet>
<numFmts><numFmt numFmtId="164" formatCode="yyyy/m/d"/></numFmts>
<fonts><font><color rgb="FF000000"/></font><font><b/><i val="1"/><strike/><color theme="0"/></font><font><b val="0"/><i val="false"/><color rgb="FF990000"/></font></fonts>
<fills><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"><fgColor rgb="FF123456"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFFFFFFF"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFB6D7A8"/><bgColor rgb="FF000001"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor theme="4" tint="0.5"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor theme="3" tint="-0.5"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor indexed="13"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor auto="1"/></patternFill></fill></fills>
<cellStyleXfs><xf fontId="2" fillId="3"/></cellStyleXfs>
<cellXfs><xf fontId="0" fillId="0"/><xf numFmtId="164" fontId="0" fillId="3"/><xf fontId="1" fillId="1"/><xf fontId="2" fillId="2"><alignment horizontal="center"/></xf>
<xf fontId="0" fillId="4"><alignment horizontal="left"/></xf><xf fontId="0" fillId="5"/><xf fontId="0" fillId="6"/><xf fontId="99" fillId="7"/><xf fontId="0" fillId="0"><alignment horizontal="right"/></xf></cellXfs></styleSheet>`

const tableTheme = `<a:theme xmlns:a="x"><a:themeElements><a:clrScheme><a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1>
<a:dk2><a:srgbClr val="204060"/></a:dk2><a:lt2><a:srgbClr val="EEEEEE"/></a:lt2><a:accent1><a:srgbClr val="4080C0"/></a:accent1></a:clrScheme></a:themeElements><a:extra><a:srgbClr val="111111"/></a:extra></a:theme>`

// 表格要和原檔看起來一樣：底色、粗體、對齊、欄寬、凍結、合併；白底黑字是預設，不當成顏色。
func TestTable(t *testing.T) {
	got, err := Table("排程.XLSX", workbook(t,
		"xl/worksheets/sheet1.xml", `<worksheet><sheetViews><sheetView><pane xSplit="1" ySplit="2.0" state="frozen"/></sheetView></sheetViews>
<sheetFormatPr defaultColWidth="10"/><cols><col min="2" max="2" width="20"/><col min="4" max="9" width="0.5"/></cols><sheetData>
<row r="1"><c r="A1" s="2" t="inlineStr"><is><r><t>項</t></r><r><t>目</t></r><rPh><t>ㄒ</t></rPh></is></c><c r="B1" s="3" t="s"><v>0</v></c><c r="C1" s="4" t="s"><v>0</v></c></row>
<row r="2"><c r="A2" s="2"/><c r="B2" s="3"/></row>
<row r="4"><c r="A4" s="1"><v>46387</v></c><c r="C4" s="1"/><c r="D4" s="5"/><c r="E4" s="6"/><c r="F4" s="7"/></row>
<row><c><v>7</v></c><c t="b"><v>1</v></c><c t="str" s="8"><v>右</v></c><c s="4"><v>7</v></c><c t="e" s="77"><v>#REF!</v></c></row>
<row r="9"><c r="G9" s="3"/></row></sheetData><autoFilter ref="A1:B2"/>
<mergeCells><mergeCell ref="A1:B1"/><mergeCell ref="C4:ZZ99"/><mergeCell ref="A5"/><mergeCell ref="B7:C8"/><mergeCell ref="x"/></mergeCells>
<conditionalFormatting><cfRule/><cfRule/></conditionalFormatting></worksheet>`,
		"xl/worksheets/sheet2.xml", `<worksheet><autoFilter/><sheetViews><sheetView><pane ySplit="900" state="split"/></sheetView></sheetViews></worksheet>`,
		"xl/sharedStrings.xml", `<sst><si><t>負責</t></si></sst>`, "xl/styles.xml", tableStyles, "xl/theme/theme1.xml", tableTheme,
		"xl/drawings/drawing1.xml", `<wsDr><pic/><graphicFrame/></wsDr>`, "xl/drawings/drawing2.xml", `<wsDr><grpSp><pic/></grpSp></wsDr>`, "xl/drawings/other.xml", `<wsDr><pic/></wsDr>`))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"sheets":[{"name":"排程","frozenRows":2,"frozenCols":1,"widths":[75,145,75,24,24,75],"rows":[` +
		`{"n":1,"cells":[{"c":0,"t":"項目","s":1},{"c":1,"t":"負責","s":2},{"c":2,"t":"負責","s":3}]},` +
		`{"n":4,"cells":[{"c":0,"t":"2026/12/31","s":4},{"c":2,"s":5},{"c":3,"s":6},{"c":4,"s":7}]},` +
		`{"n":5,"cells":[{"c":0,"t":"7","s":8},{"c":1,"t":"TRUE","s":9},{"c":2,"t":"右","s":8},{"c":3,"t":"7","s":3},{"c":4,"t":"#REF!"}]}],` +
		`"merges":[{"row":1,"col":0,"rows":1,"cols":2},{"row":4,"col":2,"rows":2,"cols":3}],"cut":false},` +
		`{"name":"藏起來的","frozenRows":0,"frozenCols":0,"widths":[],"rows":[],"merges":[],"cut":false}],` +
		`"styles":[{},{"color":"#ffffff","bold":true,"italic":true,"strike":true},{"color":"#990000","align":"center"},{"fill":"#a0c0e0"},` +
		`{"fill":"#b6d7a8","align":"right"},{"fill":"#b6d7a8"},{"fill":"#102030"},{"fill":"#ffff00"},{"align":"right"},{"align":"center"}],` +
		`"pictures":2,"charts":1,"filters":2,"rules":2,"links":0}`
	want = strings.Replace(want, `[75,145,75,24,24,75]`, `[75,145,75,24,24]`, 1)
	js, _ := json.Marshal(got)
	if string(js) != want {
		t.Errorf("\n got %s\nwant %s", js, want)
	}
}

// 檔案說的範圍不合理時照格子實際有的來；分割視窗不是凍結；一格的合併不算合併；佈景裡色票以外的顏色不能用。
func TestTableOddities(t *testing.T) {
	const cells = `<sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1" s="1"/></row><row r="2"><c r="A2"><v>1</v></c></row></sheetData>`
	w, err := Table("a.xlsx", office(t,
		"xl/worksheets/sheet1.xml", `<worksheet><pane xSplit="9" ySplit="9" state="frozenSplit"/>`+cells+`</worksheet>`,
		"xl/worksheets/sheet2.xml", `<worksheet><pane xSplit="1" ySplit="1" state="split"/>`+cells+`<mergeCells><mergeCell ref="A1:A1"/><mergeCell ref="B2:C3"/></mergeCells></worksheet>`,
		"xl/theme/theme1.xml", tableTheme,
		"xl/styles.xml", `<styleSheet><fonts><font/></fonts><fills><fill><patternFill patternType="solid"><fgColor theme="5" rgb="FF00FF00"/></patternFill></fill></fills><cellXfs><xf fillId="9"/><xf/></cellXfs></styleSheet>`))
	if err != nil {
		t.Fatal(err)
	}
	if s := w.Sheets[0]; s.FrozenRows != 2 || s.FrozenCols != 2 {
		t.Errorf("凍結超過格子的範圍：%d 列 %d 欄", s.FrozenRows, s.FrozenCols)
	}
	if s := w.Sheets[1]; s.FrozenRows != 0 || s.FrozenCols != 0 || len(s.Merges) != 0 {
		t.Errorf("分割當成凍結，或留下一格的合併：%+v", s)
	}
	if fill := w.Styles[w.Sheets[0].Rows[0].Cells[1].Style].Fill; fill != "#00ff00" {
		t.Errorf("佈景沒有這個顏色，底色是 %q", fill)
	}
}

// 搜尋找得到的字，表格上一定有，而且一字不差、在同一格。
func TestTableHoldsTheSearchableText(t *testing.T) {
	raw := workbook(t, "xl/worksheets/sheet1.xml", `<worksheet><row r="2"><c r="B2" t="s"><v>1</v></c><c><v>0.5</v></c></row><row><c><v>3</v></c></row></worksheet>`,
		"xl/worksheets/sheet2.xml", `<worksheet><c r="AB12" t="s"><v>0</v></c></worksheet>`,
		"xl/worksheets/sheet3.xml", `<worksheet><c><v>9</v></c></worksheet>`,
		"xl/sharedStrings.xml", "<sst><si><t>第一行\n[假的 A1] 第二行</t></si><si><t>a</t></si></sst>")
	v, err := Extract("a.xlsx", raw)
	if err != nil {
		t.Fatal(err)
	}
	w, err := Table("a.xlsx", raw)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, s := range w.Sheets {
		for _, r := range s.Rows {
			for _, c := range r.Cells {
				fmt.Fprintf(&b, "[%s %s] %s\n", s.Name, cellName(r.N, c.Col), c.Text)
			}
		}
	}
	const want = "[排程 B2] a\n[排程 C2] 0.5\n[排程 A3] 3\n[藏起來的 AB12] 第一行\n[假的 A1] 第二行\n[xl/worksheets/sheet3.xml A1] 9\n"
	if v.Text != want || b.String() != want {
		t.Errorf("文字 %q\n表格 %q\n應為 %q", v.Text, b.String(), want)
	}
}

func TestTableRefusesWhatItCannotLayOut(t *testing.T) {
	if _, err := Table("a.csv", []byte("a,b")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("不是試算表：%v", err)
	}
	for name, parts := range map[string][]string{
		"列倒著寫":  {"xl/worksheets/sheet1.xml", `<worksheet><c r="A2"><v>1</v></c><c r="A1"><v>1</v></c></worksheet>`},
		"欄倒著寫":  {"xl/worksheets/sheet1.xml", `<worksheet><c r="B1"><v>1</v></c><c r="A1"><v>1</v></c></worksheet>`},
		"同一格兩次": {"xl/worksheets/sheet1.xml", `<worksheet><c r="A1"><v>1</v></c><c r="A1"><v>1</v></c></worksheet>`},
		"沒有這個字": {"xl/worksheets/sheet1.xml", `<worksheet><c r="A1" t="s"><v>5</v></c></worksheet>`},
		"樣式壞了":  {"xl/styles.xml", `<styleSheet>`},
		"佈景壞了":  {"xl/theme/theme1.xml", `<theme>`},
		"圖壞了":   {"xl/drawings/drawing1.xml", `<wsDr>`},
		"網址表壞了": {"xl/worksheets/sheet1.xml", `<worksheet><c><v>1</v></c><hyperlink ref="A1" id="a"/></worksheet>`, "xl/worksheets/_rels/sheet1.xml.rels", `<Relationships>`},
	} {
		if w, err := Table("a.xlsx", office(t, parts...)); err == nil {
			t.Errorf("%s：沒有回錯誤 %+v", name, w)
		}
	}
	if _, err := Table("a.xlsx", []byte("不是壓縮檔")); err == nil {
		t.Error("不是壓縮檔卻讀得出來")
	}
}

// 太大的表只送前面一部分，並且說出來。
func TestTableCutsWhatIsTooLarge(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<worksheet>`)
	for range maxCells/500 + 1 {
		b.WriteString(`<row>` + strings.Repeat(`<c><v>1</v></c>`, 500) + `</row>`)
	}
	b.WriteString(`</worksheet>`)
	small := `<worksheet><c r="ALL1"><v>1</v></c><c r="ALM1"><v>1</v></c><c r="A2"><v>1</v></c></worksheet>`
	w, err := Table("a.xlsx", office(t, "xl/worksheets/sheet1.xml", small, "xl/worksheets/sheet2.xml", b.String(), "xl/worksheets/sheet3.xml", `<worksheet><c><v>1</v></c></worksheet>`))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, s := range w.Sheets {
		for _, r := range s.Rows {
			total += len(r.Cells)
		}
		if !s.Cut {
			t.Errorf("%s 少了東西卻沒說", s.Name)
		}
	}
	if first := w.Sheets[0]; len(first.Widths) != maxShown || len(first.Rows) != 2 || total != maxCells {
		t.Errorf("第一張 %d 欄 %d 列，總共 %d 格", len(first.Widths), len(first.Rows), total)
	}
	if w, err = Table("a.xlsx", office(t, "xl/worksheets/sheet1.xml", `<worksheet><c><v>1</v></c></worksheet>`)); err != nil || w.Sheets[0].Cut {
		t.Errorf("沒有少卻說少了：%v", err)
	}
}

// 很長的字只存一次、到處引用：小小的檔案不能讓伺服器送出好幾 GB。
func TestTableCutsRepeatedText(t *testing.T) {
	const long = 1 << 20
	n := maxExpanded/long + 5
	w, err := Table("a.xlsx", office(t, "xl/sharedStrings.xml", `<sst><si><t>`+strings.Repeat("a", long)+`</t></si></sst>`,
		"xl/worksheets/sheet1.xml", `<worksheet>`+strings.Repeat(`<c t="s"><v>0</v></c>`, n)+`<c><v>1</v></c></worksheet>`))
	if err != nil {
		t.Fatal(err)
	}
	if s := w.Sheets[0]; !s.Cut || len(s.Rows[0].Cells) != maxExpanded/long {
		t.Errorf("留下 %d 格，有沒有說少了：%v", len(s.Rows[0].Cells), s.Cut)
	}
}

// linksOf 是表格上的每一個連結，例如「B3 https://…」。
func linksOf(w Workbook) []string {
	var out []string
	for _, s := range w.Sheets {
		for _, r := range s.Rows {
			for _, c := range r.Cells {
				if c.Link != "" {
					out = append(out, cellName(r.N, c.Col)+" "+c.Link)
				}
			}
		}
	}
	return out
}

// 連結只給 http 與 https 的網址；其他的、沒有字可以點的，算進「沒顯示的連結」。
func TestTableLinks(t *testing.T) {
	const targets = `<Relationships><Relationship Id="web" Target="https://a.example/文件?q=1&amp;r=2"/><Relationship Id="tab" Target="HTTP://a.example/edit?gid=7"/>` +
		`<Relationship Id="whole" Target=" https://a.example/x#top "/><Relationship Id="mail" Target="mailto:a@a.example"/><Relationship Id="js" Target="javascript:alert(1)"/>` +
		`<Relationship Id="file" Target="file:///c:/a.xlsx"/><Relationship Id="ftp" Target="ftp://a.example/x"/><Relationship Id="near" Target="//a.example/x"/><Relationship Id="bare" Target="https:///x"/><Relationship Id="odd" Target="https://a.example/%zz"/></Relationships>`
	row := func(formula string) string {
		return `<c r="A1" t="str"><f>` + formula + `</f><v>字</v></c><c r="C1" t="str"><v>字</v></c>`
	}
	for name, c := range map[string]struct {
		cells, links string
		want         []string
		left         int
	}{
		"網址原樣給":          {row(""), `<hyperlink ref="A1" r:id="web"/>`, []string{"A1 https://a.example/文件?q=1&r=2"}, 0},
		"井號後面另外寫的接回去":    {row(""), `<hyperlink ref="A1" r:id="tab" location="gid=7"/>`, []string{"A1 http://a.example/edit?gid=7#gid=7"}, 0},
		"網址自己有井號就不再接":    {row(""), `<hyperlink ref="A1" r:id="whole" location="again"/>`, []string{"A1 https://a.example/x#top"}, 0},
		"不是網址的只計數":       {row(""), `<hyperlink ref="A1" r:id="mail"/><hyperlink ref="A1" r:id="js"/><hyperlink ref="A1" r:id="file"/><hyperlink ref="A1" r:id="ftp"/><hyperlink ref="A1" r:id="near"/><hyperlink ref="A1" r:id="bare"/><hyperlink ref="A1" r:id="odd"/>`, nil, 7},
		"指到別格、查不到編號":     {row(""), `<hyperlink ref="A1" location="排程!B3"/><hyperlink ref="A1" r:id="none"/>`, nil, 2},
		"格子沒有字、不存在、寫錯":   {row("") + `<c r="D1" s="1"/>`, `<hyperlink ref="D1" r:id="web"/><hyperlink ref="B1" r:id="web"/><hyperlink ref="A9:B9" r:id="web"/><hyperlink ref="?" r:id="web"/>`, nil, 4},
		"一段範圍裡有字的都有":     {`<c r="A1"><v>1</v></c><c r="B1"><v>1</v></c><c r="C1"><v>1</v></c><c r="B2"><v>1</v></c><c r="C2" s="1"/><c r="A3"><v>1</v></c><c r="B4"><v>1</v></c>`, `<hyperlink ref="B1:C3" r:id="web"/>`, []string{"B1 https://a.example/文件?q=1&r=2", "C1 https://a.example/文件?q=1&r=2", "B2 https://a.example/文件?q=1&r=2"}, 0},
		"公式直接寫網址":        {row(`hyperlink( "https://a.example/""x""" , "字")`), "", []string{`A1 https://a.example/"x"`}, 0},
		"公式只有網址":         {row(`HYPERLINK("https://a.example")`), "", []string{"A1 https://a.example"}, 0},
		"公式的網址是算出來的":     {row(`HYPERLINK("https://a.example/"&amp;B1,"字")`), "", nil, 1},
		"公式指到別格":         {row(`HYPERLINK("#gid=1","字")`), "", nil, 1},
		"公式算不出來，但檔案另外寫了": {row(`HYPERLINK(B1,"字")`), `<hyperlink ref="A1" r:id="web"/>`, []string{"A1 https://a.example/文件?q=1&r=2"}, 0},
		"別的公式裡提到的不算":     {row(`IF(B1,HYPERLINK("https://a.example","字"),"")`), "", nil, 0},
		"公式的結果沒有字":       {`<c r="A1" s="1" t="str"><f>HYPERLINK("https://a.example","")</f><v></v></c>`, "", nil, 0},
		"同一格寫了兩次，後面的才算數": {row(""), `<hyperlink ref="A1" r:id="tab"/><hyperlink ref="A1" r:id="web"/>`, []string{"A1 https://a.example/文件?q=1&r=2"}, 0},
	} {
		w, err := Table("a.xlsx", office(t, "xl/styles.xml", tableStyles, "xl/worksheets/_rels/sheet1.xml.rels", targets,
			"xl/worksheets/sheet1.xml", `<worksheet xmlns:r="r"><sheetData>`+c.cells+`</sheetData><hyperlinks>`+c.links+`</hyperlinks></worksheet>`))
		if err != nil {
			t.Errorf("%s：%v", name, err)
		} else if got := linksOf(w); !slices.Equal(got, c.want) || w.Links != c.left {
			t.Errorf("%s：連結 %q 沒顯示 %d，要 %q 沒顯示 %d", name, got, w.Links, c.want, c.left)
		}
	}
}

// 連結屬於哪一張工作表要分清楚：編號每張各自從頭算。
func TestTableLinksOfEachSheet(t *testing.T) {
	sheet := `<worksheet><c><v>1</v></c><hyperlink ref="A1" id="a"/></worksheet>`
	w, err := Table("a.xlsx", workbook(t, "xl/worksheets/sheet1.xml", sheet, "xl/worksheets/sheet2.xml", sheet,
		"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships><Relationship Id="a" Target="https://one.example"/></Relationships>`,
		"xl/worksheets/_rels/sheet2.xml.rels", `<Relationships><Relationship Id="a" Target="https://two.example"/></Relationships>`))
	if got := linksOf(w); err != nil || !slices.Equal(got, []string{"A1 https://one.example", "A1 https://two.example"}) {
		t.Errorf("%q %v", got, err)
	}
}

// 小小的檔案可以把一個很長的網址放到整張表、或把整張表指上很多次：送出的大小與花的時間都有上限，放不下的說出來。
func TestTableLimitsLinks(t *testing.T) {
	const rows, long = 2000, 1 << 16
	sheet := func(links string) []byte {
		return office(t, "xl/worksheets/sheet1.xml", `<worksheet>`+strings.Repeat(`<row><c><v>1</v></c></row>`, rows)+links+`</worksheet>`,
			"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships><Relationship Id="long" Target="https://a.example/`+strings.Repeat("a", long)+`"/><Relationship Id="short" Target="https://a.example"/></Relationships>`)
	}
	w, err := Table("a.xlsx", sheet(`<hyperlink ref="A1:A1048576" id="long"/>`))
	if n := len(linksOf(w)); err != nil || w.Links != 1 || n == 0 || n*long > maxExpanded {
		t.Errorf("很長的網址：%d 格有連結，沒顯示 %d，%v", n, w.Links, err)
	}
	w, err = Table("a.xlsx", sheet(strings.Repeat(`<hyperlink ref="A1:A1048576" id="short"/>`, 1000)))
	if left := 1000 - 4*maxCells/(2*rows); err != nil || len(linksOf(w)) != rows || w.Links != left {
		t.Errorf("指上很多次：%d 格有連結，沒顯示 %d（要 %d），%v", len(linksOf(w)), w.Links, left, err)
	}
	w, err = Table("a.xlsx", sheet(strings.Repeat(`<hyperlink ref="B1:B1048576" id="short"/>`, 300)+`<hyperlink ref="A1" id="short"/>`))
	if err != nil || len(linksOf(w)) != 0 || w.Links != 301 {
		t.Errorf("指上很多次空的欄：%d 格有連結，沒顯示 %d，%v", len(linksOf(w)), w.Links, err)
	}
}

func TestCellNames(t *testing.T) {
	for name, at := range map[string][2]int{"A1": {1, 0}, "Z9": {9, 25}, "AA10": {10, 26}, "BC12": {12, 54}, "XFD1048576": {maxRow, maxCol - 1}} {
		if row, col, ok := cellAt(name); !ok || row != at[0] || col != at[1] || cellName(row, col) != name {
			t.Errorf("%s：第 %d 列第 %d 欄 %v，寫回去是 %s", name, row, col, ok, cellName(row, col))
		}
	}
	for _, bad := range []string{"", "A", "1", "A0", "a1", "A-1", "$A$1", "XFE1", "A1048577", "AAAAAAAAAAAAAAAAAAAAAAAAAA1"} {
		if row, col, ok := cellAt(bad); ok {
			t.Errorf("%q 被讀成第 %d 列第 %d 欄", bad, row, col)
		}
	}
}

// 搜尋結果說得出在哪一格：照查詢字詞的順序，第一個出現在文字裡的那個。
func TestHitCell(t *testing.T) {
	text := "[甘特圖 B3] 配音\n第二行 錄音室\n[新手 教學 AA10] 主線\n"
	for _, c := range []struct{ name, query, sheet, cell string }{
		{"a.xlsx", "配音", "甘特圖", "B3"},
		{"a.XLSX", "錄音室", "甘特圖", "B3"},
		{"a.xlsx", "排程 主線 配音", "新手 教學", "AA10"},
		{"a.xlsx", "排程", "", ""},
		{"a.xlsx", "", "", ""},
		{"a.txt", "配音", "", ""},
	} {
		hit := hitOf(Document{}, Version{Title: "排程", Name: c.name, Text: text}, strings.Fields(strings.ToLower(c.query)))
		if !hit.ok || hit.sheet != c.sheet || hit.cell != c.cell {
			t.Errorf("%s 找 %q：%+v，要 %s %s", c.name, c.query, hit, c.sheet, c.cell)
		}
	}
	if s, c := cellOf("沒有標記的一行", 0); s+c != "" {
		t.Errorf("沒有標記卻說在 %s %s", s, c)
	}
}
