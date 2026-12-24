package knowledge

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func office(t *testing.T, parts ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, err := z.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// 試算表的文字照人看到的樣子：工作表用分頁上的名稱、照分頁的順序，日期與百分比照格式寫。
func TestWorkbookText(t *testing.T) {
	const styles = `<styleSheet><numFmts><numFmt numFmtId="164" formatCode="yyyy/m/d"/></numFmts><cellStyleXfs><xf numFmtId="9"/></cellStyleXfs><cellXfs><xf numFmtId="0"/><xf numFmtId="164"/><xf numFmtId="10"/></cellXfs></styleSheet>`
	parts := []string{
		"xl/worksheets/sheet1.xml", `<worksheet><c r="A1" s="1"><v>46387.0</v></c><c r="B1"><v>46387.0</v></c><c r="C1" s="2"><v>0.02</v></c><c r="D1" t="b"><v>1</v></c><c r="E1" s="1" t="s"><v>0</v></c><c r="F1" s="9"><v>7.0</v></c><c r="G1" t="str"><v>7.0</v></c></worksheet>`,
		"xl/worksheets/sheet2.xml", `<worksheet><c r="A1" t="inlineStr"><is><t>第一張</t></is></c></worksheet>`,
		"xl/worksheets/sheet3.xml", `<worksheet><c r="A1"><v>3</v></c></worksheet>`,
		"xl/sharedStrings.xml", `<sst><si><t>46387</t></si></sst>`,
		"xl/styles.xml", styles,
		"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="a" Target="/xl/worksheets/sheet1.xml"/><Relationship Id="b" Target="worksheets/sheet2.xml"/><Relationship Id="c" Target="styles.xml"/></Relationships>`,
	}
	book := func(pr string) string {
		return `<workbook xmlns:r="x">` + pr + `<sheets><sheet name="新手  教學" sheetId="a" r:id="b"/><sheet name="甘特圖" sheetId="b" r:id="a"/><sheet name="樣式" sheetId="1" r:id="c"/><sheet name="不見了" sheetId="2" r:id="z"/></sheets></workbook>`
	}
	const want = "[新手 教學 A1] 第一張\n[甘特圖 A1] 2026/12/31\n[甘特圖 B1] 46387\n[甘特圖 C1] 2%\n[甘特圖 D1] TRUE\n[甘特圖 E1] 46387\n[甘特圖 F1] 7\n[甘特圖 G1] 7.0\n[xl/worksheets/sheet3.xml A1] 3\n"
	got, err := Extract("a.xlsx", office(t, append(parts, "xl/workbook.xml", book(""))...))
	if err != nil || got.Text != want {
		t.Errorf("%v\n got %s\nwant %s", err, got.Text, want)
	}
	got, err = Extract("a.xlsx", office(t, append(parts, "xl/workbook.xml", book(`<workbookPr date1904="1"/>`))...))
	if err != nil || !strings.Contains(got.Text, "[甘特圖 A1] 2031/1/1\n") || !strings.Contains(got.Text, "[甘特圖 B1] 46387\n") {
		t.Errorf("從 1904 年算起：%v\n%s", err, got.Text)
	}
	long := strings.Repeat("名", 200)
	got, err = Extract("a.xlsx", office(t, append(parts, "xl/workbook.xml", strings.Replace(book(""), "甘特圖", long, 1))...))
	if err != nil || !strings.Contains(got.Text, "["+long[:300]+" A1] 2026/12/31\n") {
		t.Errorf("很長的名稱：%v", err)
	}
	for _, name := range []string{"xl/workbook.xml", "xl/styles.xml", "xl/sharedStrings.xml", "xl/_rels/workbook.xml.rels"} {
		if _, err := Extract("a.xlsx", office(t, "xl/worksheets/sheet1.xml", `<worksheet><c r="A1"><v>1</v></c></worksheet>`, name, "<broken")); err == nil {
			t.Errorf("%s 壞了卻照收", name)
		}
	}
}

func TestNumberFormats(t *testing.T) {
	for _, c := range []struct {
		code string
		x    float64
		want string
	}{
		{"General", 46387, "46387"},
		{"0.00", 7, "7"},
		{`#,##0"天"`, 12, "12"},
		{`"y"0`, 12, "12"},
		{`\d0`, 12, "12"},
		{"[Red]0.0", 12.5, "12.5"},
		{"0;[Red]yy", 12, "12"},
		{"0%", 0.07, "7%"},
		{"0.0%;[Red]-0.0%", 0.12345, "12.345%"},
		{"yyyy/m/d", 46387, "2026/12/31"},
		{`[$-404]e"年"m"月"d"日"`, 46387, "2026/12/31"},
		{`m"月"`, 46387, "2026/12/31"},
		{"yyyy-mm-dd hh:mm", 46387.5, "2026/12/31 12:00"},
		{"yyyy/m/d", 46387.999999999, "2027/1/1"},
		{"h:mm AM/PM", 0.75, "18:00"},
		{"h:mm:ss", 0.7500115740740741, "18:00:01"},
		{"[h]:mm", 1.5, "36:00"},
		{"[mm]:ss", 0.0625115740740741, "1:30:01"},
		{"yyyy/m/d", -1, "-1"},
		{"yyyy/m/d", 3000000, "3000000"},
		{"[h]:mm", -0.5, "-0.5"},
	} {
		if got := formatOf(c.code).show(c.x); got != c.want {
			t.Errorf("%s 的 %v：%q，要 %q", c.code, c.x, got, c.want)
		}
	}
	for id, want := range map[int]format{0: plain, 2: plain, 4: plain, 9: percent, 10: percent, 11: plain, 13: plain, 14: moment, 22: moment, 23: plain, 31: moment, 37: plain, 45: moment, 46: elapsed, 47: moment, 48: plain, 49: plain, 58: moment, 59: plain} {
		if got := builtin(id); got != want {
			t.Errorf("內建格式 %d：%d，要 %d", id, got, want)
		}
	}
	for x, want := range map[float64]string{7: "7", 1e7: "10000000", 0.1 + 0.2: "0.3", -2.5: "-2.5", 0: "0", 123456789012345: "123456789012345", 1e15: "", 1e-7: ""} {
		if got := decimal(x); got != want {
			t.Errorf("%v：%q，要 %q", x, got, want)
		}
	}
}
