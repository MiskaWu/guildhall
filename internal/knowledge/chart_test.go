package knowledge

import (
	"encoding/json"
	"strings"
	"testing"
)

const toChart = `<Relationship Id="c" Target="../charts/chart1.xml"/>`

func chartFrame(id string) string {
	return `<xdr:graphicFrame><xdr:nvGraphicFramePr><xdr:cNvPr id="3" name="n"/></xdr:nvGraphicFramePr><a:graphic><a:graphicData uri="chart"><c:chart r:id="` + id + `"/></a:graphicData></a:graphic></xdr:graphicFrame><xdr:clientData/>`
}

func chartXMLOf(plot, more string) string {
	return `<c:chartSpace xmlns:c="c" xmlns:a="a">` + more + `<c:chart><c:plotArea><c:layout/>` + plot + `</c:plotArea><c:plotVisOnly val="1"/></c:chart></c:chartSpace>`
}

const (
	axes    = `<c:catAx><c:scaling><c:orientation val="minMax"/></c:scaling></c:catAx><c:valAx><c:scaling><c:orientation val="minMax"/></c:scaling></c:valAx>`
	months  = `<c:cat><c:strRef><c:f>S!$A$2:$A$3</c:f><c:strCache><c:ptCount val="2"/><c:pt idx="0"><c:v>一月</c:v></c:pt><c:pt idx="1"><c:v>二月</c:v></c:pt></c:strCache></c:strRef></c:cat>`
	sales   = `<c:val><c:numRef><c:f>S!$B$2:$B$3</c:f><c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="2"/><c:pt idx="0"><c:v>12.5</c:v></c:pt><c:pt idx="1"><c:v>-3</c:v></c:pt></c:numCache></c:numRef></c:val>`
	named   = `<c:tx><c:strRef><c:f>S!$B$1</c:f><c:strCache><c:pt idx="0"><c:v>銷量</c:v></c:pt></c:strCache></c:strRef></c:tx>`
	barPlot = `<c:barChart><c:barDir val="col"/><c:grouping val="clustered"/><c:ser>` + named + months + sales + `</c:ser></c:barChart>` + axes
	jsPlot  = `"title":"銷量","categories":["一月","二月"],"series":[{"name":"銷量","values":[12.5,-3]}]`
)

// tableOf 是只有一個圖表的試算表。
func chartOf(t *testing.T, chart string, more ...string) (string, Workbook) {
	t.Helper()
	w, err := Table("a.xlsx", drawnOn(t, "", two(corners("from", 0, 0, 0, 0), corners("to", 5, 0, 9, 0), chartFrame("c")), toChart, append(more, "xl/charts/chart1.xml", chart)...))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Sheets[0].Drawings) == 0 {
		if w.Charts != 1 {
			t.Errorf("沒顯示的圖表沒有算進去：%d", w.Charts)
		}
		return "", w
	}
	if w.Charts != 0 {
		t.Errorf("顯示了又算進沒顯示：%d", w.Charts)
	}
	js, _ := json.Marshal(w.Sheets[0].Drawings[0].Chart)
	return string(js), w
}

func ser(inside string) string { return `<c:ser>` + inside + `</c:ser>` }

func numbers(format string, values ...string) string {
	s := `<c:val><c:numRef><c:numCache><c:formatCode>` + format + `</c:formatCode><c:ptCount val="` + itoa(len(values)) + `"/>`
	for i, v := range values {
		if v != "" {
			s += `<c:pt idx="` + itoa(i) + `"><c:v>` + v + `</c:v></c:pt>`
		}
	}
	return s + `</c:numCache></c:numRef></c:val>`
}

func itoa(n int) string { js, _ := json.Marshal(n); return string(js) }

func fill(color string) string {
	return `<c:spPr><a:solidFill><a:srgbClr val="` + color + `"/></a:solidFill></c:spPr>`
}

// 每一種畫得出來的圖表：種類、方向、怎麼疊、標題、顏色，都照檔案寫的。
func TestCharts(t *testing.T) {
	plot := func(kind, inside string) string { return `<c:` + kind + `>` + inside + `</c:` + kind + `>` + axes }
	flipped := func(plot string) string {
		return strings.Replace(plot, `<c:catAx><c:scaling><c:orientation val="minMax"/>`, `<c:catAx><c:scaling><c:orientation val="maxMin"/>`, 1)
	}
	bars := `<c:barDir val="bar"/>`
	const colors = `<a:theme xmlns:a="a"><a:themeElements><a:clrScheme><a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1>` +
		`<a:dk2><a:srgbClr val="111111"/></a:dk2><a:lt2><a:srgbClr val="EEEEEE"/></a:lt2><a:accent1><a:srgbClr val="4080C0"/></a:accent1></a:clrScheme></a:themeElements></a:theme>`
	theme := func(name, mods string) string {
		return `<c:spPr><a:solidFill><a:schemeClr val="` + name + `">` + mods + `</a:schemeClr></a:solidFill></c:spPr>`
	}
	for name, c := range map[string]struct{ plot, want string }{
		"直條":      {barPlot, `{"kind":"column",` + jsPlot + `}`},
		"直條，反過來排": {flipped(barPlot), `{"kind":"column",` + strings.Replace(jsPlot, `"categories"`, `"backwards":true,"categories"`, 1) + `}`},
		"橫條從下往上排": {plot("barChart", bars+ser(named+months+sales)), `{"kind":"bar",` + strings.Replace(jsPlot, `"categories"`, `"backwards":true,"categories"`, 1) + `}`},
		"橫條，反過來排": {flipped(plot("barChart", bars+ser(named+months+sales))), `{"kind":"bar",` + jsPlot + `}`},
		"折線":      {plot("lineChart", `<c:grouping val="standard"/>`+ser(named+months+sales)), `{"kind":"line",` + jsPlot + `}`},
		"疊起來的面積":  {plot("areaChart", `<c:grouping val="stacked"/>`+ser(named+months+sales)), `{"kind":"area","stack":"sum",` + jsPlot + `}`},
		"疊成百分比":   {plot("barChart", `<c:grouping val="percentStacked"/>`+ser(named+months+sales)), `{"kind":"column","stack":"share",` + jsPlot + `}`},
		"圓餅只看第一組": {`<c:pieChart>` + ser(named+numbers("General", "1", "", "3")) + ser(sales) + `</c:pieChart>`,
			`{"kind":"pie","title":"銷量","categories":["1","2","3"],"series":[{"name":"銷量","values":[1,null,3]}]}`},
		"圓餅每一塊的顏色": {`<c:pieChart>` + ser(`<c:dPt><c:idx val="1"/>`+fill("00FF00")+`</c:dPt><c:dPt><c:idx val="0"/>`+fill("FF0000")+`</c:dPt><c:dPt><c:idx val="9"/>`+fill("FF0000")+`</c:dPt>`+numbers("General", "1", "3")) + `</c:pieChart>`,
			`{"kind":"pie","categories":["1","2"],"series":[{"name":"","values":[1,3],"colors":["#ff0000","#00ff00"]}]}`},
		"圓餅少一塊的顏色就都不用": {`<c:pieChart>` + ser(`<c:dPt><c:idx val="1"/>`+fill("00FF00")+`</c:dPt>`+numbers("General", "1", "3")) + `</c:pieChart>`,
			`{"kind":"pie","categories":["1","2"],"series":[{"name":"","values":[1,3]}]}`},
		"照 order 排；顏色取自檔案與佈景，百分比": {plot("barChart",
			ser(`<c:order val="1"/><c:tx><c:v>乙</c:v></c:tx>`+theme("accent1", `<a:lumMod val="50000"/><a:lumOff val="20000"/>`)+numbers("0%", "0.5"))+
				ser(`<c:order val="0"/><c:tx><c:v> 甲&#10;組 </c:v></c:tx>`+fill("FF8800")+`<c:dPt><c:idx val="1"/>`+theme("tx1", "")+`</c:dPt>`+numbers("0.0%", "0.25", "#N/A"))),
			`{"kind":"column","percent":true,"categories":["1","2"],"series":[{"name":"甲 組","values":[0.25,null],"color":"#ff8800","colors":["","#000000"]},{"name":"乙","values":[0.5,null],"color":"#537393"}]}`},
		"有一組看不出顏色就都不用檔案的": {plot("barChart", ser(fill("FF8800")+numbers("0%", "1"))+ser(numbers("General", "2"))),
			`{"kind":"column","categories":["1"],"series":[{"name":"","values":[1]},{"name":"","values":[2]}]}`},
		"甘特圖墊在下面看不見的那一組": {plot("barChart", bars+`<c:grouping val="stacked"/>`+ser(`<c:spPr><a:noFill/></c:spPr>`+numbers("General", "5"))+ser(fill("00AA00")+numbers("General", "2"))),
			`{"kind":"bar","stack":"sum","backwards":true,"categories":["1"],"series":[{"name":"","values":[5],"hidden":true},{"name":"","values":[2],"color":"#00aa00"}]}`},
		"完全透明也是看不見": {plot("areaChart", ser(`<c:spPr><a:solidFill><a:srgbClr val="FF0000"><a:alpha val="0"/></a:srgbClr></a:solidFill></c:spPr>`+numbers("General", "5"))+ser(numbers("General", "2"))),
			`{"kind":"area","categories":["1"],"series":[{"name":"","values":[5],"hidden":true},{"name":"","values":[2]}]}`},
		"折線的顏色在線上，不在填色": {plot("lineChart", ser(`<c:spPr><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill><a:ln><a:solidFill><a:srgbClr val="0000FF"/></a:solidFill></a:ln></c:spPr>`+numbers("General", "5", "6"))),
			`{"kind":"line","categories":["1","2"],"series":[{"name":"","values":[5,6],"color":"#0000ff"}]}`},
		"標題、軸的名稱、範圍": {`<c:lineChart>` + ser(named+numbers("General", "5", "", "6")) + `</c:lineChart>` +
			`<c:catAx><c:title><c:tx><c:rich><a:p><a:r><a:t>月</a:t></a:r><a:r><a:t>份</a:t></a:r></a:p></c:rich></c:tx></c:title></c:catAx>` +
			`<c:valAx><c:scaling><c:max val="10"/><c:min val="-2.5"/></c:scaling><c:title><c:tx><c:strRef><c:strCache><c:pt idx="0"><c:v>萬元</c:v></c:pt></c:strCache></c:strRef></c:tx></c:title></c:valAx>`,
			`{"kind":"line","title":"銷量","categoryTitle":"月份","valueTitle":"萬元","min":-2.5,"max":10,"categories":["1","2","3"],"series":[{"name":"銷量","values":[5,null,6]}]}`},
		"面積缺的當成零": {plot("areaChart", ser(numbers("General", "5", "", "6"))), `{"kind":"area","categories":["1","2","3"],"series":[{"name":"","values":[5,0,6]}]}`},
		"日期照格式寫": {plot("barChart", ser(`<c:cat><c:numRef><c:numCache><c:formatCode>m/d</c:formatCode><c:ptCount val="2"/><c:pt idx="0"><c:v>46387</c:v></c:pt><c:pt idx="1" formatCode="General"><c:v>46388</c:v></c:pt></c:numCache></c:numRef></c:cat>`+numbers("General", "5", "6"))),
			`{"kind":"column","categories":["2026/12/31","46388"],"series":[{"name":"","values":[5,6]}]}`},
	} {
		if got, _ := chartOf(t, chartXMLOf(c.plot, ""), "xl/theme/theme1.xml", colors, "xl/styles.xml", `<styleSheet/>`); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", name, got, c.want)
		}
	}
	plain := chartXMLOf(barPlot, "")
	if got, _ := chartOf(t, strings.Replace(plain, "<c:chart>", `<c:chart><c:autoTitleDeleted val="1"/>`, 1)); strings.Contains(got, `"title"`) {
		t.Errorf("檔案說不要標題：%s", got)
	}
	titled := strings.Replace(plain, "<c:chart>", `<c:chart><c:title><c:tx><c:rich><a:p><a:r><a:t>每月</a:t></a:r></a:p><a:p><a:r><a:t>銷量</a:t></a:r></a:p></c:rich></c:tx></c:title><c:autoTitleDeleted val="0"/>`, 1)
	if got, _ := chartOf(t, titled); !strings.Contains(got, `"title":"每月 銷量"`) {
		t.Errorf("標題：%s", got)
	}
	if got, _ := chartOf(t, strings.Replace(chartXMLOf(strings.Replace(barPlot, months, `<c:cat><c:numRef><c:numCache><c:formatCode>m/d</c:formatCode><c:ptCount val="2"/><c:pt idx="0"><c:v>1</c:v></c:pt></c:numCache></c:numRef></c:cat>`, 1), `<c:date1904 val="1"/>`), "", "", 1)); !strings.Contains(got, `"categories":["1904/1/2",""]`) {
		t.Errorf("從 1904 起算的日期：%s", got)
	}
	for blanks, want := range map[string]string{"zero": "[5,0,6]", "gap": "[5,null,6]", "": "[5,null,6]", "span": ""} {
		line := chartXMLOf(plot("lineChart", ser(numbers("General", "5", "", "6"))), "")
		if blanks != "" {
			line = strings.Replace(line, "</c:chart>", `<c:dispBlanksAs val="`+blanks+`"/></c:chart>`, 1)
		}
		if got, _ := chartOf(t, line); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("缺的數字當成 %q：%s", blanks, got)
		}
	}
}

// 畫了會跟原本不一樣的，寧可不畫，算進「未顯示」。
func TestChartsLeftOut(t *testing.T) {
	bar := `<c:barChart>` + ser(sales) + `</c:barChart>`
	in := func(old, new string) string { return strings.Replace(bar+axes, old, new, 1) }
	dates := func(days ...string) string {
		cat := strings.NewReplacer("c:val>", "c:cat>").Replace(numbers("m/d", days...))
		return `<c:lineChart>` + ser(cat+numbers("General", days...)) + `</c:lineChart>` + strings.ReplaceAll(axes, "catAx", "dateAx")
	}
	for name, plot := range map[string]string{
		"沒有圖":        axes,
		"沒有數列":       `<c:barChart></c:barChart>` + axes,
		"立體的":        strings.ReplaceAll(bar+axes, "barChart", "bar3DChart"),
		"甜甜圈":        strings.ReplaceAll(bar, "barChart", "doughnutChart"),
		"散佈圖":        strings.ReplaceAll(bar+axes, "barChart", "scatterChart"),
		"兩種混在一起":     bar + strings.ReplaceAll(bar, "barChart", "lineChart") + axes,
		"兩個刻度":       bar + axes + axes,
		"沒有軸":        bar,
		"對數刻度":       in(`<c:valAx><c:scaling>`, `<c:valAx><c:scaling><c:logBase val="10"/>`),
		"數值軸上下顛倒":    in(`<c:valAx><c:scaling><c:orientation val="minMax"/>`, `<c:valAx><c:scaling><c:orientation val="maxMin"/>`),
		"範圍不是數字":     in(`<c:valAx><c:scaling>`, `<c:valAx><c:scaling><c:max val="x"/>`),
		"範圍是空的":      in(`<c:valAx><c:scaling>`, `<c:valAx><c:scaling><c:max val="1"/><c:min val="1"/>`),
		"數字是日期":      `<c:barChart>` + ser(numbers("yyyy/m/d", "46387")) + `</c:barChart>` + axes,
		"數字是時間長度":    `<c:barChart>` + ser(numbers("[h]:mm", "1.5")) + `</c:barChart>` + axes,
		"大得記不住":      `<c:barChart>` + ser(numbers("General", "1e300")) + `</c:barChart>` + axes,
		"無限大":        `<c:barChart>` + ser(numbers("General", "Inf")) + `</c:barChart>` + axes,
		"位置超出範圍":     in(`<c:pt idx="1">`, `<c:pt idx="2">`),
		"檔案沒有存數字":    `<c:barChart>` + ser(`<c:val><c:numRef><c:numCache/></c:numRef></c:val>`) + `</c:barChart>` + axes,
		"沒有數字這一項":    `<c:barChart>` + ser(named) + `</c:barChart>` + axes,
		"名稱有兩層":      `<c:barChart>` + ser(`<c:cat><c:multiLvlStrRef/></c:cat>`+sales) + `</c:barChart>` + axes,
		"折線只看得到點":    `<c:lineChart>` + ser(`<c:spPr><a:ln><a:noFill/></a:ln></c:spPr>`+sales) + `</c:lineChart>` + axes,
		"有一條是看不見的":   `<c:barChart>` + ser(`<c:dPt><c:idx val="0"/><c:spPr><a:noFill/></c:spPr></c:dPt>`+sales) + `</c:barChart>` + axes,
		"全部都看不見":     `<c:barChart>` + ser(`<c:spPr><a:noFill/></c:spPr>`+sales) + `</c:barChart>` + axes,
		"九組都沒有顏色":    `<c:barChart>` + strings.Repeat(ser(sales), 9) + `</c:barChart>` + axes,
		"五十一組":       `<c:barChart>` + strings.Repeat(ser(fill("112233")+sales), maxSeries+1) + `</c:barChart>` + axes,
		"圓餅有負的":      `<c:pieChart>` + ser(sales) + `</c:pieChart>`,
		"圓餅全是零":      `<c:pieChart>` + ser(numbers("General", "0", "0")) + `</c:pieChart>`,
		"圓餅九塊都沒有顏色":  `<c:pieChart>` + ser(numbers("General", "1", "1", "1", "1", "1", "1", "1", "1", "1")) + `</c:pieChart>`,
		"日期軸上間隔不一樣長": dates("46387", "46388", "46400"),
		"日期軸倒著走":     dates("46388", "46387"),
		"日期軸沒有日期":    `<c:barChart>` + ser(sales) + `</c:barChart>` + strings.ReplaceAll(axes, "catAx", "dateAx"),
	} {
		if got, _ := chartOf(t, chartXMLOf(plot, "")); got != "" {
			t.Errorf("%s：不該畫 %s", name, got)
		}
	}
	// 對照：差一點點就可以畫。
	for name, plot := range map[string]string{
		"八組都沒有顏色":   `<c:barChart>` + strings.Repeat(ser(sales), 8) + `</c:barChart>` + axes,
		"五十組都有顏色":   `<c:barChart>` + strings.Repeat(ser(fill("112233")+sales), maxSeries) + `</c:barChart>` + axes,
		"日期軸每月一個":   dates("46023", "46054", "46082", "46113"),
		"數值軸有寫沒寫方向": in(`<c:valAx><c:scaling><c:orientation val="minMax"/>`, `<c:valAx><c:scaling>`),
	} {
		if got, _ := chartOf(t, chartXMLOf(plot, "")); got == "" {
			t.Errorf("%s：應該畫得出來", name)
		}
	}
}

// 圖表自己沒存數字、只寫在哪幾格的，讀那幾格存好的值：公式的結果照用，隱藏的列不算，後面全空的列不算。
func TestChartsReadTheirCells(t *testing.T) {
	at := func(kind, ref string) string { return `<c:` + kind + `><c:f>` + ref + `</c:f></c:` + kind + `>` }
	column := func(ref string) string {
		return `<c:val><c:numRef><c:f>` + ref + `</c:f><c:numCache/></c:numRef></c:val>`
	}
	plot := `<c:barChart>` + ser(`<c:tx>`+at("strRef", `'數字 ''A'''!$B$1`)+`</c:tx><c:cat>`+at("strRef", `'數字 ''A'''!$A$2:$A$9`)+`</c:cat>`+column(`'數字 ''A'''!$B$2:$B$9`)) +
		ser(`<c:tx><c:v>另一組</c:v></c:tx>`+column(`'數字 ''A'''!$C$2:$C$9`)) + `</c:barChart>` + axes
	parts := func(cells string) []string {
		return []string{
			"xl/workbook.xml", `<workbook><sheets><sheet name="圖" id="a"/><sheet name="數字 'A'" id="b"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="a" Target="worksheets/sheet1.xml"/><Relationship Id="b" Target="worksheets/sheet2.xml"/></Relationships>`,
			"xl/styles.xml", `<styleSheet><cellXfs><xf/><xf numFmtId="14"/><xf numFmtId="9"/></cellXfs></styleSheet>`,
			"xl/worksheets/sheet2.xml", `<worksheet>` + cells + `</worksheet>`,
		}
	}
	const cells = `<sheetData><row r="1"><c r="B1" t="str"><v>完成率</v></c></row>
<row r="2"><c r="A2" s="1"><v>46387</v></c><c r="B2" s="2"><f>1/4</f><v>0.25</v></c><c r="C2" s="2"><v>1</v></c></row>
<row r="3" hidden="1"><c r="A3" s="1"><v>46388</v></c><c r="B3" s="2"><v>0.9</v></c></row>
<row r="4"><c r="A4" t="str"><v>合計</v></c><c r="B4" t="e"><v>#REF!</v></c><c r="C4" s="2"><v>0.5</v></c></row>
<row r="8"><c r="D8"><v>7</v></c></row></sheetData>`
	const want = `{"kind":"column","percent":true,"categories":["2026/12/31","合計"],"series":[{"name":"完成率","values":[0.25,null]},{"name":"另一組","values":[1,0.5]}]}`
	if got, _ := chartOf(t, chartXMLOf(plot, ""), parts(cells)...); got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	all := strings.Replace(chartXMLOf(plot, ""), `<c:plotVisOnly val="1"/>`, `<c:plotVisOnly val="0"/>`, 1)
	if got, _ := chartOf(t, all, parts(cells)...); !strings.Contains(got, `"values":[0.25,0.9,null]`) || !strings.Contains(got, `"2027/1/1"`) {
		t.Errorf("說隱藏的也要畫：%s", got)
	}
	across := chartXMLOf(`<c:barChart>`+ser(column(`'數字 ''A'''!$B$2:$D$2`))+`</c:barChart>`+axes, "")
	if got, _ := chartOf(t, across, parts(`<cols><col min="3" max="3" hidden="1"/></cols><c r="B2"><v>1</v></c><c r="C2"><v>2</v></c><c r="D2"><v>3</v></c>`)...); !strings.Contains(got, `"values":[1,3]`) {
		t.Errorf("橫著的一排、中間一欄隱藏：%s", got)
	}
	for name, ref := range map[string]string{
		"一整塊": `'數字 ''A'''!$B$2:$C$9`, "沒有這張表": `別張!$B$2:$B$9`, "整欄": `'數字 ''A'''!$B:$B`, "好幾段": `('數字 ''A'''!$B$2,'數字 ''A'''!$B$4)`,
		"名稱": `Sales`, "倒過來": `'數字 ''A'''!$B$9:$B$2`, "太長": `'數字 ''A'''!$B$1:$B$5001`, "那裡是空的": `'數字 ''A'''!$F$2:$F$9`, "那裡沒有數字": `'數字 ''A'''!$B$1`,
	} {
		if got, _ := chartOf(t, chartXMLOf(`<c:barChart>`+ser(column(ref))+`</c:barChart>`+axes, ""), parts(cells)...); got != "" {
			t.Errorf("%s：不該畫 %s", name, got)
		}
	}
}
