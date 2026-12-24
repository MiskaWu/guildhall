package gdocs

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"io"
	"slices"
	"strconv"
	"strings"
)

// book 是試算表裡「用編號指過去」的東西。儲存格不直接寫字串與樣式，寫的是它們在另一個檔案裡排第幾個；
// Google 每次匯出時排的順序可能不同，所以比對時把編號換成它指到的內容。每一項都是內容的雜湊。
type book struct {
	strings []string
	formats map[string]string   // 數字格式的編號 → 格式
	styles  map[string][]string // styles.xml 裡的清單，例如 fonts、fills、cellXfs
	rest    string              // styles.xml 裡清單以外的部分
}

// styleLists 是 styles.xml 裡用編號取用的清單。後面的會用到前面的，規格規定的順序也是這樣。
var styleLists = []string{"numFmts", "fonts", "fills", "borders", "cellStyleXfs", "cellXfs", "dxfs"}

func newBook(sharedStrings, styles io.Reader) (*book, bool) {
	b := &book{formats: map[string]string{}, styles: map[string][]string{}}
	ok := sharedStrings == nil || b.walk(sharedStrings, io.Discard, func(depth int, _, name string) bool { return depth == 1 && name == "si" },
		func(_, content string, _ []xml.Attr) { b.strings = append(b.strings, content) })
	if !ok || styles == nil {
		return b, ok
	}
	rest := sha256.New()
	ok = b.walk(styles, rest, func(depth int, parent, _ string) bool { return depth == 2 && slices.Contains(styleLists, parent) },
		func(list, content string, attrs []xml.Attr) {
			b.styles[list] = append(b.styles[list], content)
			if list == "numFmts" {
				b.formats[attr(attrs, "numFmtId")] = attr(attrs, "formatCode")
			}
		})
	b.rest = hex.EncodeToString(rest.Sum(nil))
	return b, ok
}

// plain 把一個檔案寫成不含編號的樣子。
func (b *book) plain(r io.Reader, w io.Writer) bool {
	return b.walk(r, w, func(int, string, string) bool { return false }, nil)
}

// walk 照順序把 XML 寫進 w，編號換成內容。item 挑出來的元素不寫進 w，整個交給 take（所在的清單、內容的雜湊、屬性）。
func (b *book) walk(r io.Reader, w io.Writer, item func(depth int, parent, name string) bool, take func(list, content string, attrs []xml.Attr)) bool {
	d := xml.NewDecoder(r)
	var path []string
	kind := "" // 目前這一格的值是哪一種
	all, one := bufio.NewWriterSize(w, 64<<10), new(bytes.Buffer)
	out, list, at := io.StringWriter(all), "", -1
	// 每一段前面寫長度，不同的切法才不會湊成一樣。
	put := func(mark, s string) {
		out.WriteString(mark)
		out.WriteString(strconv.Itoa(len(s)))
		out.WriteString(":")
		out.WriteString(s)
	}
	var attrs []xml.Attr
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			return len(path) == 0 && all.Flush() == nil
		}
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name, parent := t.Name.Local, ""
			if len(path) > 0 {
				parent = path[len(path)-1]
			}
			if at < 0 && item(len(path), parent, name) {
				at, list, attrs = len(path), parent, slices.Clone(t.Attr)
				one.Reset()
				out = one
			}
			if name == "c" {
				kind = attr(t.Attr, "t")
			}
			path = append(path, name)
			if slices.Contains(styleLists, name) && len(path) == 2 {
				t.Attr = nil // 清單有幾項不算內容，用不到的項目多了少了也不算
			}
			put("<", t.Name.Space)
			put("", name)
			for _, a := range t.Attr {
				put(" ", a.Name.Space)
				put("", a.Name.Local)
				put("=", b.meaning(name, a.Name.Local, a.Value))
			}
		case xml.EndElement:
			if len(path) == 0 || path[len(path)-1] != t.Name.Local {
				return false
			}
			path = path[:len(path)-1]
			out.WriteString(">")
			if len(path) == at {
				take(list, hash(one.Bytes()), attrs)
				out, at = all, -1
			}
		case xml.CharData:
			text := string(t)
			if kind == "s" && len(path) > 0 && path[len(path)-1] == "v" {
				text = pick(b.strings, text)
			}
			put("t", text)
		}
	}
}

// meaning 是一個屬性的值；值是編號的話，換成編號指到的內容。
func (b *book) meaning(element, name, value string) string {
	switch {
	case name == "fontId":
		return pick(b.styles["fonts"], value)
	case name == "fillId":
		return pick(b.styles["fills"], value)
	case name == "borderId":
		return pick(b.styles["borders"], value)
	case name == "xfId":
		return pick(b.styles["cellStyleXfs"], value)
	case name == "numFmtId" && element != "numFmt":
		if code, ok := b.formats[value]; ok {
			return code
		}
	case name == "s" && (element == "c" || element == "row"), name == "style" && element == "col":
		return pick(b.styles["cellXfs"], value)
	case strings.EqualFold(name, "dxfId"), strings.HasSuffix(name, "DxfId"):
		return pick(b.styles["dxfs"], value)
	}
	return value
}

func pick(list []string, number string) string {
	if i, err := strconv.Atoi(number); err == nil && i >= 0 && i < len(list) {
		return list[i]
	}
	return number
}

func attr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
