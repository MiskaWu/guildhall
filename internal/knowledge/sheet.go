package knowledge

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const stylesPart = "xl/styles.xml"

var sheetPart = regexp.MustCompile(`^xl/worksheets/sheet[0-9]+\.xml$`)

// book is an opened spreadsheet: its sheets in tab order, and what their cells
// refer to by number.
type book struct {
	archive
	cells  cells
	sheets []sheetRef
	theme  []string // colours, once looks has read them
}

// sheetRef is one sheet: its part of the file and the name on its tab.
type sheetRef struct{ part, name string }

// archive is an Office file: parts that refer to each other.
type archive struct {
	z      *zip.Reader
	budget int64 // bytes that may still be expanded
}

// read hands the content of one part to into. A part that is not there is skipped.
func (a *archive) read(name string, into func([]byte) error) error {
	i := slices.IndexFunc(a.z.File, func(f *zip.File) bool { return f.Name == name })
	if i < 0 {
		return nil
	}
	data, err := readPart(a.z.File[i], &a.budget)
	if err == nil {
		err = into(data)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// targets lists what a part refers to, by the id it uses: other parts, or
// addresses outside the file.
func (a *archive) targets(part string) (map[string]string, error) {
	var in struct {
		Links []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	dir, file := path.Split(part)
	err := a.read(dir+"_rels/"+file+".rels", func(d []byte) error { return xml.Unmarshal(d, &in) })
	out := map[string]string{}
	for _, l := range in.Links {
		out[l.ID] = l.Target
	}
	return out, err
}

// tabName is what a sheet goes by here: one line, and not a long one.
func tabName(name string) string {
	r := []rune(strings.Join(strings.Fields(name), " "))
	return string(r[:min(len(r), 100)])
}

// partAt is the part that target names, seen from dir.
func partAt(dir, target string) string {
	if strings.HasPrefix(target, "/") {
		return target[1:]
	}
	return path.Join(dir, target)
}

func openBook(z *zip.Reader) (*book, error) {
	b := &book{archive: archive{z: z, budget: maxExpanded}}
	var index struct {
		Properties struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"id,attr"` // r:id; sheetId is another number
		} `xml:"sheets>sheet"`
	}
	var targets map[string]string
	if err := errors.Join(
		b.read("xl/sharedStrings.xml", func(d []byte) (err error) { b.cells.pool, err = sharedStrings(d); return }),
		b.read(stylesPart, func(d []byte) (err error) { b.cells.formats, err = cellFormats(d); return }),
		b.read("xl/workbook.xml", func(d []byte) error { return xml.Unmarshal(d, &index) }),
		func() (err error) { targets, err = b.targets("xl/workbook.xml"); return }(),
	); err != nil {
		return nil, err
	}
	b.cells.date1904 = index.Properties.Date1904 == "1" || index.Properties.Date1904 == "true"

	for _, s := range index.Sheets {
		part := partAt("xl", targets[s.ID])
		if name := tabName(s.Name); sheetPart.MatchString(part) && name != "" {
			b.sheets = append(b.sheets, sheetRef{part, name})
		}
	}
	// A sheet the workbook does not name is still read, under its file name.
	for _, f := range z.File {
		if sheetPart.MatchString(f.Name) && !slices.ContainsFunc(b.sheets, func(s sheetRef) bool { return s.part == f.Name }) {
			b.sheets = append(b.sheets, sheetRef{f.Name, f.Name})
		}
	}
	return b, nil
}

// workbookText is what people read and search in a spreadsheet, one line per
// cell: "[甘特圖 B3] 2026/12/31". Sheets go by the name on their tab, in tab
// order, and a value reads the way the sheet shows it: the file stores a date
// as a day count and 2% as 0.02, and only the cell's format tells them apart.
func workbookText(z *zip.Reader) (string, error) {
	b, err := openBook(z)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, s := range b.sheets {
		if err := b.read(s.part, func(data []byte) error {
			return b.cells.each(data, func(c rawCell) error { return appendText(&out, s.name, c.ref, c.text) }, nil)
		}); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

// textLine is the start of a line workbookText wrote.
var textLine = regexp.MustCompile(`^\[(.+?) ([A-Z]{1,3}[1-9][0-9]*)\] `)

// cellOf finds the cell whose line of workbookText holds line number n; a
// cell's own line breaks make it several lines.
func cellOf(text string, n int) (sheet, cell string) {
	lines := strings.SplitN(text, "\n", n+2)
	for i := min(n, len(lines)-1); i >= 0; i-- {
		if m := textLine.FindStringSubmatch(lines[i]); m != nil {
			return m[1], m[2]
		}
	}
	return "", ""
}

func readPart(f *zip.File, budget *int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	content, err := io.ReadAll(io.LimitReader(r, *budget+1))
	if err != nil {
		return nil, err
	}
	if *budget -= int64(len(content)); *budget < 0 {
		return nil, errors.New("expanded XML exceeds limit")
	}
	return content, nil
}

// cells is what a sheet's cells refer to by number.
type cells struct {
	pool     []string
	formats  []format // by style number
	date1904 bool
}

// rawCell is a cell as the file has it, with the text the sheet shows in it.
type rawCell struct {
	row, col          int // the first row is 1, the first column 0
	ref               string
	kind, style, text string
	value, formula    string // as stored
}

// each reads a sheet. Every cell goes to cell, and what stands around the
// cells to other, when that is given.
func (c *cells) each(data []byte, cell func(rawCell) error, other func(xml.StartElement)) error {
	row, col := 0, -1
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		e, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if e.Name.Local == "row" {
			row, col = row+1, -1
			if n, err := strconv.Atoi(attrOf(e, "r")); err == nil {
				row = n
			}
		}
		if e.Name.Local != "c" {
			if other != nil {
				other(e)
			}
			continue
		}
		var in struct {
			Formula string   `xml:"f"`
			Value   *string  `xml:"v"`
			Inline  []string `xml:"is>t"`
			Runs    []string `xml:"is>r>t"`
		}
		if err := d.DecodeElement(&in, &e); err != nil {
			return err
		}
		// Files may leave out where a cell is; it then follows the one before it.
		r := rawCell{row: max(row, 1), col: col + 1, ref: attrOf(e, "r"), kind: attrOf(e, "t"), style: attrOf(e, "s"), formula: in.Formula}
		if at, across, ok := cellAt(r.ref); ok {
			r.row, r.col = at, across
		} else if r.ref == "" {
			r.ref = cellName(r.row, r.col)
		}
		row, col = r.row, r.col
		if in.Value != nil {
			r.value = *in.Value
			r.text, err = c.text(r.kind, r.style, r.value)
		} else {
			r.text = strings.Join(append(in.Inline, in.Runs...), "")
		}
		if err == nil {
			err = cell(r)
		}
		if err != nil {
			return err
		}
	}
}

func attrOf(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

const (
	maxRow = 1 << 20 // what a sheet can hold
	maxCol = 1 << 14
)

// cellAt reads "BC12" as row 12, column 54.
func cellAt(ref string) (row, col int, ok bool) {
	i := 0
	for ; i < len(ref) && 'A' <= ref[i] && ref[i] <= 'Z' && col <= maxCol; i++ {
		col = col*26 + int(ref[i]-'A') + 1
	}
	row, err := strconv.Atoi(ref[i:])
	return row, col - 1, err == nil && 0 < col && col <= maxCol && 0 < row && row <= maxRow
}

// cellName is the reverse of cellAt.
func cellName(row, col int) string {
	name := strconv.Itoa(row)
	for col++; col > 0; col = (col - 1) / 26 {
		name = string(rune('A'+(col-1)%26)) + name
	}
	return name
}

// text is what the sheet shows for a stored value; kind is the cell's type.
func (c *cells) text(kind, style, value string) (string, error) {
	switch kind {
	case "s":
		i, err := strconv.Atoi(value)
		if err != nil || i < 0 || i >= len(c.pool) {
			return "", errors.New("invalid shared string")
		}
		return c.pool[i], nil
	case "b":
		switch value {
		case "1":
			return "TRUE", nil
		case "0":
			return "FALSE", nil
		}
	case "", "n":
		x, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return value, nil
		}
		as := plain
		if i, err := strconv.Atoi(style); err == nil && i >= 0 && i < len(c.formats) {
			as = c.formats[i]
		}
		if c.date1904 && as == moment && x >= 1 { // those days start in 1904
			x += 1462
		}
		if s := as.show(x); s != "" {
			return s, nil
		}
	}
	return value, nil
}

// format is how a number is meant to be read.
type format int

const (
	plain format = iota
	percent
	moment  // a date, a time of day, or both
	elapsed // hours, minutes and seconds that may pass 24 hours
)

func cellFormats(styles []byte) ([]format, error) {
	var s struct {
		Codes []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Cells []struct {
			ID int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	if err := xml.Unmarshal(styles, &s); err != nil {
		return nil, err
	}
	custom := map[int]format{}
	for _, c := range s.Codes {
		custom[c.ID] = formatOf(c.Code)
	}
	out := make([]format, len(s.Cells))
	for i, c := range s.Cells {
		f, ok := custom[c.ID]
		if !ok {
			f = builtin(c.ID)
		}
		out[i] = f
	}
	return out, nil
}

// builtin is the meaning of the format numbers a file does not spell out
// (ECMA-376 part 1, 18.8.30, with the ones kept for Chinese and Japanese).
func builtin(id int) format {
	switch {
	case id == 9, id == 10:
		return percent
	case id == 46:
		return elapsed
	case 14 <= id && id <= 22, 27 <= id && id <= 36, 45 <= id && id <= 47, 50 <= id && id <= 58:
		return moment
	}
	return plain
}

var (
	formatQuoted  = regexp.MustCompile(`"[^"]*"|\\.|_.|\*.`)
	formatElapsed = regexp.MustCompile(`\[(h+|m+|s+)\]`)
	formatBracket = regexp.MustCompile(`\[[^\]]*\]`)
)

func formatOf(code string) format {
	code = formatQuoted.ReplaceAllString(strings.ToLower(code), "")
	code, _, _ = strings.Cut(code, ";") // the rest is for negative numbers, zero and text
	if formatElapsed.MatchString(code) {
		return elapsed
	}
	code = formatBracket.ReplaceAllString(code, "")
	switch {
	case strings.ContainsAny(code, "ymdhs"):
		return moment
	case strings.Contains(code, "%"):
		return percent
	}
	return plain
}

// show writes x out in full, whatever the format rounds or leaves out. It is
// empty when x cannot be read that way; the stored value is shown instead.
func (f format) show(x float64) string {
	const day = 24 * 60 * 60
	switch f {
	case percent:
		if s := decimal(x * 100); s != "" {
			return s + "%"
		}
		return ""
	case moment:
		if x < 0 || x >= 2958466 { // 9999/12/31 is the last day a sheet has
			break
		}
		seconds := int(math.Round(x * day))
		t := time.Date(1899, 12, 30, 0, 0, seconds%day, 0, time.UTC).AddDate(0, 0, seconds/day)
		clock := t.Format("15:04")
		if t.Second() != 0 {
			clock = t.Format("15:04:05")
		}
		switch {
		case seconds < day:
			return clock
		case seconds%day == 0:
			return t.Format("2006/1/2")
		}
		return t.Format("2006/1/2 ") + clock
	case elapsed:
		if x < 0 || x >= 2958466 {
			break
		}
		seconds := int(math.Round(x * day))
		s := fmt.Sprintf("%d:%02d", seconds/3600, seconds/60%60)
		if seconds%60 != 0 {
			s += fmt.Sprintf(":%02d", seconds%60)
		}
		return s
	}
	return decimal(x)
}

// decimal keeps the 15 digits a sheet keeps: 7.0 is 7, 1.0E7 is 10000000, and
// 0.30000000000000004 is 0.3. It is empty for numbers too large or too small
// to be worth writing out.
func decimal(x float64) string {
	if size := math.Abs(x); x != 0 && !(size >= 1e-6 && size < 1e15) {
		return ""
	}
	x, _ = strconv.ParseFloat(strconv.FormatFloat(x, 'g', 15, 64), 64)
	return strconv.FormatFloat(x, 'f', -1, 64)
}
