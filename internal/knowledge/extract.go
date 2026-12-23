package knowledge

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const MaxBytes = 8 << 20
const maxExpanded = 24 << 20

// ErrUnsupported: Extract does not read this kind of file.
var ErrUnsupported = errors.New("unsupported type")

var supportedPart = regexp.MustCompile("^(ppt/slides/slide[0-9]+|xl/(worksheets/sheet[0-9]+|sharedStrings))\\.xml$")

// Extract is for explicitly granted local fixtures only. Hidden sheets and
// slides may be indexed. Never evaluate embedded code, formulas or external links.
func Extract(name string, raw []byte) (Version, error) {
	v := Version{Name: filepath.Base(name), Raw: raw}
	if len(raw) == 0 || len(raw) > MaxBytes {
		return Version{}, errors.New("expected 1 byte to 8 MiB")
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".txt", ".md", ".csv":
		if !utf8.Valid(raw) || bytes.Contains(raw, []byte{0}) {
			return Version{}, errors.New("expected UTF-8 text")
		}
		v.Text = strings.TrimPrefix(string(raw), "\ufeff")
		if ext == ".md" {
			v.Text = markdownText(v.Text)
		}
	case ".xlsx", ".pptx":
		z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return Version{}, err
		}
		if len(z.File) > 4096 {
			return Version{}, errors.New("too many archive entries")
		}
		budget := int64(maxExpanded)
		var b strings.Builder
		var pool []string
		for pass := 0; pass < 2; pass++ {
			for _, f := range z.File {
				shared := f.Name == "xl/sharedStrings.xml"
				if shared != (pass == 0) || !supportedPart.MatchString(f.Name) || (ext == ".pptx") != strings.HasPrefix(f.Name, "ppt/") {
					continue
				}
				r, err := f.Open()
				if err != nil {
					return Version{}, err
				}
				content, err := io.ReadAll(io.LimitReader(r, budget+1))
				r.Close()
				if err != nil {
					return Version{}, err
				}
				budget -= int64(len(content))
				if budget < 0 {
					return Version{}, errors.New("expanded XML exceeds limit")
				}
				if shared {
					pool, err = sharedStrings(content)
				} else {
					err = appendPart(&b, f.Name, content, pool, ext == ".xlsx")
				}
				if err != nil {
					return Version{}, fmt.Errorf("%s: %w", f.Name, err)
				}
			}
		}
		if b.Len() == 0 {
			return Version{}, errors.New("no searchable text")
		}
		v.Text = b.String()
	default:
		return Version{}, fmt.Errorf("%w %s", ErrUnsupported, ext)
	}
	return v, nil
}

var (
	imageData   = regexp.MustCompile(`(?m)^[ \t]*\[[^\]\n]+\]:[ \t]*<?data:image/[^\n]*\n?`)
	imageInline = regexp.MustCompile(`!\[([^\]\n]*)\]\((?:<data:image/[^>\n]*>|data:image/[^)\n]*)\)`)
	imageRef    = regexp.MustCompile(`!\[([^\]\n]*)\]\[[^\]\n]*\]`)
	codeSpan    = regexp.MustCompile("(`+)[^`\n]+(`+)")
	escaped     = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
)

// markdownText is what people read and search in a Markdown file; the file
// itself is kept as it is. Google Docs exports escape punctuation ("hero\_07")
// and carry every picture as megabytes of base64: the escapes are undone, as
// Markdown defines them, and a picture becomes a short mark. Code is left alone.
func markdownText(s string) string {
	s = imageData.ReplaceAllString(s, "")
	lines := strings.SplitAfter(s, "\n")
	fence := ""
	for i, line := range lines {
		mark := strings.TrimLeft(line, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(mark, fence) {
				fence = ""
			}
			continue
		case strings.HasPrefix(mark, "```"), strings.HasPrefix(mark, "~~~"):
			fence = mark[:3]
			continue
		}
		line = imageRef.ReplaceAllStringFunc(imageInline.ReplaceAllStringFunc(line, pictureMark), pictureMark)
		var b strings.Builder
		at := 0
		for _, c := range codeSpan.FindAllStringIndex(line, -1) {
			b.WriteString(escaped.ReplaceAllString(line[at:c[0]], "$1"))
			b.WriteString(line[c[0]:c[1]])
			at = c[1]
		}
		b.WriteString(escaped.ReplaceAllString(line[at:], "$1"))
		lines[i] = b.String()
	}
	return strings.Join(lines, "")
}

// pictureMark keeps what the author wrote about a picture (its alt text).
func pictureMark(ref string) string {
	if alt := strings.TrimSpace(ref[2:strings.IndexByte(ref, ']')]); alt != "" {
		return "（圖片：" + alt + "）"
	}
	return "（圖片）"
}

func sharedStrings(data []byte) ([]string, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var pool []string
	var item strings.Builder
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return pool, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				var s string
				if err = d.DecodeElement(&s, &t); err != nil {
					return nil, err
				}
				item.WriteString(s)
			}
		case xml.EndElement:
			if t.Name.Local == "si" {
				pool = append(pool, item.String())
				item.Reset()
			}
		}
	}
}
func appendPart(b *strings.Builder, name string, data []byte, pool []string, sheet bool) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	kind, cell := "", ""
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		t, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if sheet && t.Name.Local == "c" {
			cell, kind = "", ""
			for _, a := range t.Attr {
				switch a.Name.Local {
				case "r":
					cell = a.Value
				case "t":
					kind = a.Value
				}
			}
		}
		if t.Name.Local != "t" && !(sheet && t.Name.Local == "v") {
			continue
		}
		var value string
		if err = d.DecodeElement(&value, &t); err != nil {
			return err
		}
		if kind == "s" && t.Name.Local == "v" {
			index, err := strconv.Atoi(value)
			if err != nil || index < 0 || index >= len(pool) {
				return errors.New("invalid shared string")
			}
			value = pool[index]
		}
		if value == "" {
			continue
		}
		if len(cell) > 32 || len(name) > 128 || b.Len()+len(value)+len(cell)+len(name)+6 > maxExpanded {
			return errors.New("too much extracted text")
		}
		fmt.Fprintf(b, "[%s %s] %s\n", name, cell, value)
	}
}
