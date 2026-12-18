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
