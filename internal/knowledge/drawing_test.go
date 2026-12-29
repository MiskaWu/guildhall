package knowledge

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func pngOf(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// drawn 是一份試算表：一張工作表（A1 有字）加上一個繪圖檔，rels 是繪圖檔指到的東西。
func drawnOn(t *testing.T, sheet, drawing, rels string, more ...string) []byte {
	t.Helper()
	return office(t, append([]string{
		"xl/worksheets/sheet1.xml", `<worksheet xmlns:r="r">` + sheet + `<sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>字</t></is></c></row></sheetData><drawing r:id="d"/></worksheet>`,
		"xl/worksheets/_rels/sheet1.xml.rels", `<Relationships><Relationship Id="d" Target="../drawings/drawing1.xml"/></Relationships>`,
		"xl/drawings/drawing1.xml", `<xdr:wsDr xmlns:xdr="x" xmlns:a="a" xmlns:r="r" xmlns:c="c">` + drawing + `</xdr:wsDr>`,
		"xl/drawings/_rels/drawing1.xml.rels", `<Relationships>` + rels + `</Relationships>`,
	}, more...)...)
}

func corners(tag string, col, colOff, row, rowOff int) string {
	return fmt.Sprintf(`<xdr:%s><xdr:col>%d</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>%d</xdr:rowOff></xdr:%s>`, tag, col, colOff*emu, row, rowOff*emu, tag)
}

func pic(id string) string {
	return `<xdr:pic><xdr:nvPicPr><xdr:cNvPr id="2" name="n" descr=" 港口的 &#10; 草圖"/></xdr:nvPicPr><xdr:blipFill><a:blip r:embed="` + id + `"/></xdr:blipFill></xdr:pic><xdr:clientData/>`
}

func two(from, to, what string) string {
	return `<xdr:twoCellAnchor>` + from + to + what + `</xdr:twoCellAnchor>`
}
func one(from string, w, h int, what string) string {
	return `<xdr:oneCellAnchor>` + from + fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, w*emu, h*emu) + what + `</xdr:oneCellAnchor>`
}

const toPicture = `<Relationship Id="p" Target="../media/image1.png"/>`

// 圖片照檔案說的位置放：兩個角都寫的、只寫左上角加大小的；欄寬、列高、隱藏的列都算進去。
func TestDrawingPlaces(t *testing.T) {
	const sizes = `<sheetFormatPr defaultColWidth="10" defaultRowHeight="15"/><cols><col min="2" max="2" width="20"/><col min="3" max="3" width="9" hidden="1"/></cols>` +
		`<row r="3" ht="75"/><row r="4" hidden="1"/><row ht="30"/>` // 欄 75、145、0、75…；列 20、20、100、0、40、20…
	from := corners("from", 1, 29, 1, 5)
	for name, c := range map[string]struct{ anchor, want string }{
		"兩個角":            {two(from, corners("to", 3, 15, 2, 25), pic("p")), `B2+0.2,0.25 D3+0.2,0.25`},
		"剛好在格子的開頭結束":     {two(from, corners("to", 3, 0, 4, 0), pic("p")), `B2+0.2,0.25 C4+1,1`},
		"超出格子的位移不會跑到隔壁":  {two(corners("from", 0, 900, 0, 900), corners("to", 1, 10, 1, 10), pic("p")), `A1+1,1 B2+0.069,0.5`},
		"只有大小":           {one(from, 145, 15, pic("p")), `B2+0.2,0.25 D2+0.387,1`},
		"只有大小，跨過隱藏的列":    {one(from, 10, 15+100+10, pic("p")), `B2+0.2,0.25 B5+0.269,0.25`},
		"很高的只留到上限":       {one(corners("from", 0, 0, 0, 0), 10, 1<<20, pic("p")), `A1+0,0 A1000+0.133,1`},
		"寫得很遠的角也只留到上限":   {two(corners("from", 0, 0, 0, 0), corners("to", 5000, 5, 900_000, 5), pic("p")), `A1+0,0 ALL1000+1,0.25`},
		"沒有大小":           {two(from, from2to(from), pic("p")), ``},
		"倒過來的":           {two(corners("from", 3, 0, 3, 0), corners("to", 1, 0, 1, 0), pic("p")), ``},
		"在表格放不下的欄":       {one(corners("from", maxShown, 0, 0, 0), 10, 10, pic("p")), ``},
		"不靠格子的（表格裡沒有這種）": {`<xdr:absoluteAnchor><xdr:pos x="0" y="0"/><xdr:ext cx="9525" cy="9525"/>` + pic("p") + `</xdr:absoluteAnchor>`, ``},
	} {
		w, err := Table("a.xlsx", drawnOn(t, sizes, c.anchor, toPicture, "xl/media/image1.png", pngOf(t, 4, 4)))
		if err != nil {
			t.Errorf("%s：%v", name, err)
			continue
		}
		got := ""
		for _, d := range w.Sheets[0].Drawings {
			spot := func(s Spot) string { return fmt.Sprintf("%s+%v,%v", cellName(s.Row, s.Col), s.X, s.Y) }
			got += spot(d.From) + " " + spot(d.To)
			if d.Picture != 1 || d.Alt != "港口的 草圖" || d.Chart != nil {
				t.Errorf("%s：%+v", name, d)
			}
			if n := len(w.Sheets[0].Widths); n != d.To.Col+1 {
				t.Errorf("%s：圖到第 %d 欄，表格只有 %d 欄", name, d.To.Col+1, n)
			}
		}
		left := 0
		if c.want == "" {
			left = 1
		}
		if got != c.want || w.Pictures != left {
			t.Errorf("%s：放在 %q，要 %q；沒顯示 %d", name, got, c.want, w.Pictures)
		}
	}
}

func from2to(from string) string { return strings.ReplaceAll(from, "xdr:from", "xdr:to") }

// 只放網頁顯示得出來的圖片；其他的照舊算進「未顯示」，外部連結的絕不去抓。
func TestDrawingPictures(t *testing.T) {
	var jpg, gifs bytes.Buffer
	if err := errors.Join(jpeg.Encode(&jpg, image.NewGray(image.Rect(0, 0, 4, 4)), nil), gif.Encode(&gifs, image.NewGray(image.Rect(0, 0, 4, 4)), nil)); err != nil {
		t.Fatal(err)
	}
	huge := pngOf(t, 4, 4)
	head := []byte(huge[12:29]) // IHDR 與它的長寬
	binary.BigEndian.PutUint32(head[4:], 1<<14)
	binary.BigEndian.PutUint32(head[8:], 1<<14)
	huge = huge[:12] + string(head) + string(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(head))) + huge[33:]
	const webp = "RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00"
	const svg = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`

	at := func(what string) string { return two(corners("from", 0, 0, 0, 0), corners("to", 1, 1, 1, 1), what) }
	anchors, rels := "", ""
	add := func(what, target string) {
		n := strings.Count(rels, "<R")
		rels += fmt.Sprintf(`<Relationship Id="p%d" Target="%s"/>`, n, target)
		anchors += at(strings.ReplaceAll(what, "ID", fmt.Sprintf("p%d", n)))
	}
	add(pic("ID"), "../media/a.png")
	add(pic("ID"), "../media/b.png")  // 其實是 JPEG
	add(pic("ID"), "/xl/media/c.emf") // 其實是 GIF
	add(pic("ID"), "../media/d.webp")
	add(pic("ID"), "../media/a.png") // 同一張用兩次
	// 以下都不顯示
	add(pic("ID"), "../media/e.png") // 其實是 SVG
	add(pic("ID"), "../media/f.png") // 一打開就是 2.7 億點
	add(pic("ID"), "../media/g.png") // 空的
	add(pic("ID"), "../media/none.png")
	add(pic("ID"), "https://a.example/a.png")
	add(pic("ID"), "../worksheets/sheet1.xml")
	add(strings.Replace(pic("ID"), "r:embed", "r:link", 1), "../media/a.png")
	add(strings.Replace(pic("ID"), "<xdr:cNvPr", `<xdr:cNvPr hidden="1"`, 1), "../media/a.png")
	add(`<xdr:grpSp>`+pic("ID")+pic("ID")+`</xdr:grpSp>`, "../media/a.png")
	raw := drawnOn(t, "", anchors, rels, "xl/media/a.png", pngOf(t, 4, 4), "xl/media/b.png", jpg.String(), "xl/media/c.emf", gifs.String(),
		"xl/media/d.webp", webp, "xl/media/e.png", svg, "xl/media/f.png", huge, "xl/media/g.png", "", "xl/media/more/h.png", pngOf(t, 4, 4))
	w, err := Table("a.xlsx", raw)
	if err != nil {
		t.Fatal(err)
	}
	var shown []int
	for _, d := range w.Sheets[0].Drawings {
		shown = append(shown, d.Picture)
	}
	if !slices.Equal(shown, []int{1, 2, 3, 4, 1}) || w.Pictures != 10 || w.Charts != 0 {
		t.Errorf("顯示 %v，沒顯示 %d 張圖片、%d 個圖表", shown, w.Pictures, w.Charts)
	}

	for n, want := range map[int]string{1: "image/png", 2: "image/jpeg", 3: "image/gif", 4: "image/webp"} {
		if data, kind, err := Picture("A.XLSX", raw, n); err != nil || kind != want || len(data) == 0 {
			t.Errorf("第 %d 張：%d 位元組 %s %v", n, len(data), kind, err)
		}
	}
	for _, n := range []int{-1, 0, 5, 6, 7, 8, 9, 1 << 40} { // SVG、太大的、空的、不在清單裡的
		if data, kind, err := Picture("a.xlsx", raw, n); !errors.Is(err, ErrNotFound) || data != nil || kind != "" {
			t.Errorf("第 %d 張不該給：%d 位元組 %s %v", n, len(data), kind, err)
		}
	}
	if _, _, err := Picture("a.pptx", raw, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("不是試算表：%v", err)
	}
	if _, _, err := Picture("a.xlsx", []byte("不是壓縮檔"), 1); err == nil {
		t.Error("不是壓縮檔卻讀得出圖片")
	}
	bomb := drawnOn(t, "", at(pic("p")), toPicture, "xl/media/image1.png", pngOf(t, 4, 4)+strings.Repeat("\x00", MaxBytes))
	if data, _, err := Picture("a.xlsx", bomb, 1); err == nil {
		t.Errorf("解開來太大的圖片給了 %d 位元組", len(data))
	}
	if w, err := Table("a.xlsx", bomb); err != nil || len(w.Sheets[0].Drawings) != 0 || w.Pictures != 1 {
		t.Errorf("解開來太大的圖片：%+v %v", w, err)
	}
}

// 圖有問題時格子照樣看得到，而且說得出少了東西。
func TestBrokenDrawingsLeaveTheCells(t *testing.T) {
	good := two(corners("from", 0, 0, 0, 0), corners("to", 1, 1, 1, 1), pic("p"))
	chart := two(corners("from", 0, 0, 0, 0), corners("to", 1, 1, 1, 1), chartFrame("c"))
	for name, c := range map[string]struct {
		drawing, rels string
		more          []string
		pictures      int
		charts        int
	}{
		"沒有關起來":    {good + "<xdr:pic>", toPicture, nil, 2, 0},
		"看不出有什麼":   {"</xdr:oops>", toPicture, nil, 1, 0},
		"位置不是數字":   {strings.Replace(good, "<xdr:row>0", "<xdr:row>x", 1), toPicture, nil, 1, 0},
		"指到哪裡讀不出來": {good, `<Relationship`, nil, 1, 0},
		"包得太深":     {good + strings.Repeat("<a:g>", 200) + strings.Repeat("</a:g>", 200), toPicture, nil, 1, 0},
		"圖表壞了":     {good + chart, toPicture + toChart, []string{"xl/charts/chart1.xml", "<c:chartSpace>"}, 0, 1},
		"圖表包得太深":   {good + chart, toPicture + toChart, []string{"xl/charts/chart1.xml", chartXMLOf(strings.Repeat("<a>", 200)+strings.Repeat("</a>", 200), "")}, 0, 1},
		"圖表不見了":    {good + chart, toPicture + toChart, nil, 0, 1},
		"圖表大得離譜":   {good + chart, toPicture + toChart, []string{"xl/charts/chart1.xml", chartXMLOf(barPlot, "<!--"+strings.Repeat(" ", maxDrawn)+"-->")}, 0, 1},
		"說明大得離譜":   {good + "<!--" + strings.Repeat(" ", maxDrawn) + "-->", toPicture, nil, 1, 0},
	} {
		w, err := Table("a.xlsx", drawnOn(t, "", c.drawing, c.rels, append(c.more, "xl/media/image1.png", pngOf(t, 4, 4))...))
		if err != nil || len(w.Sheets) != 1 || len(w.Sheets[0].Rows) != 1 || w.Sheets[0].Rows[0].Cells[0].Text != "字" {
			t.Errorf("%s：格子不見了 %+v %v", name, w.Sheets, err)
			continue
		}
		if shown := len(w.Sheets[0].Drawings); w.Pictures != c.pictures || w.Charts != c.charts || shown != max(1-c.pictures, 0) {
			t.Errorf("%s：顯示 %d，沒顯示 %d 張圖片、%d 個圖表（要 %d、%d）", name, shown, w.Pictures, w.Charts, c.pictures, c.charts)
		}
	}
}

// 小小的檔案可以把同一張圖、同一個圖表放上很多次：張數與圖表的數字都有上限，放不下的說出來。
func TestDrawingLimits(t *testing.T) {
	at := func(what string) string { return two(corners("from", 0, 0, 0, 0), corners("to", 1, 1, 1, 1), what) }
	w, err := Table("a.xlsx", drawnOn(t, "", strings.Repeat(at(pic("p")), maxDrawings+7), toPicture, "xl/media/image1.png", pngOf(t, 4, 4)))
	if err != nil || len(w.Sheets[0].Drawings) != maxDrawings || w.Pictures != 7 {
		t.Errorf("顯示 %d 張，沒顯示 %d，%v", len(w.Sheets[0].Drawings), w.Pictures, err)
	}

	points := func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<c:ptCount val="%d"/>`, n)
		for i := range min(n, 2) {
			fmt.Fprintf(&b, `<c:pt idx="%d"><c:v>1</c:v></c:pt>`, i)
		}
		return b.String()
	}
	long := func(n int) string {
		return chartXMLOf(`<c:barChart><c:barDir val="col"/><c:ser><c:val><c:numRef><c:numCache>`+points(n)+`</c:numCache></c:numRef></c:val></c:ser></c:barChart>`+axes, "")
	}
	w, err = Table("a.xlsx", drawnOn(t, "", strings.Repeat(at(chartFrame("c")), 12), toChart, "xl/charts/chart1.xml", long(maxLong)))
	if fit := maxPoints / maxLong; err != nil || len(w.Sheets[0].Drawings) != fit || w.Charts != 12-fit {
		t.Errorf("很長的圖表：顯示 %d，沒顯示 %d，%v", len(w.Sheets[0].Drawings), w.Charts, err)
	}
	for _, n := range []int{maxLong + 1, 1 << 40, -1} {
		w, err = Table("a.xlsx", drawnOn(t, "", at(chartFrame("c")), toChart, "xl/charts/chart1.xml", long(n)))
		if err != nil || len(w.Sheets[0].Drawings) != 0 || w.Charts != 1 {
			t.Errorf("說自己有 %d 個數字的圖表：顯示 %d，沒顯示 %d，%v", n, len(w.Sheets[0].Drawings), w.Charts, err)
		}
	}
}

// 圖上的字不進搜尋：搜得到的字一定在格子裡。
func TestDrawingsAreNotSearched(t *testing.T) {
	raw := drawnOn(t, "", two(corners("from", 0, 0, 0, 0), corners("to", 1, 1, 1, 1), pic("p"))+two(corners("from", 0, 0, 0, 0), corners("to", 1, 1, 1, 1), chartFrame("c")),
		toPicture+toChart, "xl/media/image1.png", pngOf(t, 4, 4), "xl/charts/chart1.xml", chartXMLOf(barPlot, ""))
	v, err := Extract("a.xlsx", raw)
	if err != nil || v.Text != "[xl/worksheets/sheet1.xml A1] 字\n" {
		t.Errorf("%q %v", v.Text, err)
	}
	w, err := Table("a.xlsx", raw)
	if js, _ := json.Marshal(w.Sheets[0].Drawings); err != nil || len(w.Sheets[0].Drawings) != 2 || w.Pictures+w.Charts != 0 {
		t.Errorf("%s %v", js, err)
	}
}
