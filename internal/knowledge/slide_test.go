package knowledge

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// 放映順序由 presentation.xml 決定，和檔名的號碼無關；作者刪掉、只剩檔案的那一張不算。
func TestSlides(t *testing.T) {
	const ns = `xmlns:p="p" xmlns:a="a" xmlns:r="r" xmlns:mc="mc"`
	para := func(runs string) string { return `<a:p>` + runs + `</a:p>` }
	run := func(text string) string { return `<a:r><a:rPr/><a:t>` + text + `</a:t></a:r>` }
	sld := func(attr, body string) string { return `<p:sld ` + ns + attr + `>` + body + `</p:sld>` }
	parts := []string{
		"ppt/slides/slide1.xml", sld(` show="0"`, para(run("藏起來的"))),
		"ppt/slides/slide2.xml", sld("", `<p:pic/>`),
		"ppt/slides/slide10.xml", sld(` show="1"`, para(run("升星需要 ")+run("8")+run(" 枚碎片"))+para(run("第一行")+`<a:br/>`+run("第二行"))+para(`<a:endParaRPr/>`)+
			`<mc:AlternateContent><mc:Choice>`+para(run("圖形"))+`</mc:Choice><mc:Fallback>`+para(run("圖形"))+`</mc:Fallback></mc:AlternateContent>`+
			para(`<a:fld type="slidenum"><a:t>1</a:t></a:fld>`)+para(`<a:fld type="datetime1"><a:t>12/29</a:t></a:fld>`)),
		"ppt/slides/slide3.xml", sld("", para(run("刪掉的"))),
		"ppt/notesSlides/notesSlide1.xml", `<p:notes ` + ns + `>` + para(run("講稿")) + `</p:notes>`,
		"ppt/presentation.xml", `<p:presentation ` + ns + `><p:sldIdLst><p:sldId id="256" r:id="rId9"/><p:sldId r:id="rId2" id="257"/><p:sldId id="258" r:id="rId3"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels", `<Relationships><Relationship Id="rId2" Target="slides/slide2.xml"/><Relationship Id="rId3" Target="/ppt/slides/slide1.xml"/><Relationship Id="rId9" Target="slides/slide10.xml"/><Relationship Id="256" Target="slides/slide3.xml"/></Relationships>`,
	}
	want := []Slide{{Text: "升星需要 8 枚碎片\n第一行\n第二行\n圖形\n12/29"}, {}, {Text: "藏起來的", Hidden: true}}
	raw := office(t, parts...)
	if got, err := Slides("企劃.PPTX", raw); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Slides: %v\n got %+v\nwant %+v", err, got, want)
	}
	text := "[第 1 張]\n升星需要 8 枚碎片\n第一行\n第二行\n圖形\n12/29\n[第 2 張]\n[第 3 張]\n藏起來的\n"
	if v, err := Extract("企劃.PPTX", raw); err != nil || v.Text != text {
		t.Fatalf("Extract: %q %v", v.Text, err)
	}

	// 沒有放映順序的檔案，照檔名的號碼全部讀，2 在 10 前面。
	if got, err := Slides("a.pptx", office(t, parts[2:6]...)); err != nil || len(got) != 2 || got[0].Text != "" || got[1].Text != want[0].Text {
		t.Fatalf("沒有順序：%+v %v", got, err)
	}
	if _, err := Slides("a.xlsx", raw); !errors.Is(err, ErrUnsupported) {
		t.Errorf("不是簡報：%v", err)
	}
	for name, raw := range map[string][]byte{
		"一張都沒有": office(t, "ppt/presentation.xml", "<p/>"),
		"壞掉的一張": office(t, "ppt/slides/slide1.xml", "<sld>"),
		"張數太多":  office(t, "ppt/presentation.xml", `<p xmlns:r="r"><sldIdLst>`+strings.Repeat(`<sldId r:id="a"/>`, maxSlides+1)+`</sldIdLst></p>`),
	} {
		if v, err := Extract("a.pptx", raw); err == nil {
			t.Errorf("%s 收下了：%.40q", name, v.Text)
		}
	}
}

// 搜尋結果說在第幾張；以前收的版本文字裡沒有張數，就不說。
func TestSearchSaysWhichSlide(t *testing.T) {
	lib := NewLibrary(NewMemoryRepository())
	v := Viewer{Subject: "u", Name: "小芳", Groups: []string{"g"}}
	text := "[第 1 張]\n春季改版\n[第 2 張]\n[第 3 張]\n掉落表\nHERO_07 碎片\n[第 12 張]\n碎片合計\n"
	for name, text := range map[string]string{"新.pptx": text, "舊.pptx": "[ppt/slides/slide3.xml ] 碎片\n", "筆記.md": text} {
		if _, err := lib.Upload(context.Background(), v, Upload{At: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
			Title: name, Name: name, Text: text, Raw: []byte(name),
			Sharing: Sharing{Group: "g", Source: "other", SharedBy: "小芳", SharedOn: "2026-12-29"}}); err != nil {
			t.Fatal(err)
		}
	}
	page := func(name string, terms ...string) int {
		t.Helper()
		r, err := lib.Search(context.Background(), v, Query{Terms: strings.Join(append(terms, name), " ")})
		if err != nil || len(r.Docs) != 1 {
			t.Fatalf("%s %q：%+v %v", name, terms, r, err)
		}
		return r.Docs[0].Matches[0].Page
	}
	for _, c := range []struct {
		name  string
		terms []string
		want  int
	}{
		{"新.pptx", []string{"改版"}, 1}, {"新.pptx", []string{"hero_07"}, 3}, {"新.pptx", []string{"合計", "改版"}, 12},
		{"新.pptx", nil, 0}, {"舊.pptx", []string{"碎片"}, 0}, {"筆記.md", []string{"改版"}, 0},
	} {
		if got := page(c.name, c.terms...); got != c.want {
			t.Errorf("%s 找 %q：第 %d 張，應為 %d", c.name, c.terms, got, c.want)
		}
	}
}
