package knowledge

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestOfficeParts(t *testing.T) {
	cases := []struct {
		name  string
		parts map[string]string
		want  string
	}{
		{"slides.pptx", map[string]string{"ppt/slides/slide7.xml": "<p:sld><a:p><a:r><a:t>升星條件</a:t></a:r></a:p></p:sld>", "ppt/notesSlides/notesSlide1.xml": "<a:t>private</a:t>"}, "升星條件"},
		{"data.xlsx", map[string]string{"xl/sharedStrings.xml": "<sst><si><r><t>武器</t></r><r><t>合成</t></r></si></sst>", "xl/worksheets/sheet2.xml": "<worksheet><c r=\"F5\" t=\"s\"><v>0</v></c><c r=\"G2\"><f>private</f><v>42</v></c></worksheet>"}, "F5] 武器合成"},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for name, data := range tc.parts {
			f, err := w.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := Extract(tc.name, buf.Bytes())
		if err != nil || !strings.Contains(got.Text, tc.want) || strings.Contains(got.Text, "private") || !bytes.Equal(got.Raw, buf.Bytes()) {
			t.Errorf("got %q err=%v", got.Text, err)
		}
	}
	for _, name := range []string{"empty.pptx", "bad.xlsx", "invalid.md", "script.exe"} {
		if _, err := Extract(name, []byte{255}); err == nil {
			t.Error(name)
		}
	}
}

// Google 匯出的 Markdown 會跳脫標點、把圖片整張塞進來；讀的、搜的是整理過的文字，原檔不動。
func TestMarkdownText(t *testing.T) {
	for in, want := range map[string]string{
		"hero\\_07 需要 8 枚\\!\\\\":             "hero_07 需要 8 枚!\\",
		"\ufeff標題":                            "標題",
		"C:\\temp\\new":                       "C:\\temp\\new",
		"`a\\_b` 和 a\\_b 和 ``c\\_d``":         "`a\\_b` 和 a_b 和 ``c\\_d``",
		"```\na\\_b\n![][image1]\n```\na\\_b": "```\na\\_b\n![][image1]\n```\na_b",
		"# ![][image1]\n文\n\n[image1]: <data:image/png;base64,AAAA+/=>\n尾":                  "# （圖片）\n文\n\n尾",
		"![流程圖][image2] ![](data:image/png;base64,AAAA) ![圖](<data:image/gif;base64,AA==>)": "（圖片：流程圖） （圖片） （圖片：圖）",
		"![圖](https://example.com/a.png) [連結][ref]\n[ref]: https://example.com":             "![圖](https://example.com/a.png) [連結][ref]\n[ref]: https://example.com",
	} {
		v, err := Extract("a.md", []byte(in))
		if err != nil || v.Text != want || string(v.Raw) != in {
			t.Errorf("%q\n got %q %v\nwant %q", in, v.Text, err, want)
		}
	}
	if v, err := Extract("a.txt", []byte("hero\\_07")); err != nil || v.Text != "hero\\_07" {
		t.Errorf("純文字不該動：%q %v", v.Text, err)
	}
}
