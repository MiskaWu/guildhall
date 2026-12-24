package knowledge

import (
	"archive/zip"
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

var sheetPart = regexp.MustCompile(`^xl/worksheets/sheet[0-9]+\.xml$`)

// workbookText is what people read and search in a spreadsheet, one line per
// cell: "[甘特圖 B3] 2026/12/31". Sheets go by the name on their tab, in tab
// order, and a value reads the way the sheet shows it: the file stores a date
// as a day count and 2% as 0.02, and only the cell's format tells them apart.
func workbookText(z *zip.Reader) (string, error) {
	budget := int64(maxExpanded)
	read := func(name string, into func([]byte) error) error {
		i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == name })
		if i < 0 {
			return nil
		}
		data, err := readPart(z.File[i], &budget)
		if err == nil {
			err = into(data)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}

	var c cells
	var book struct {
		Properties struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"id,attr"` // r:id; sheetId is another number
		} `xml:"sheets>sheet"`
	}
	var links struct {
		Links []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := errors.Join(
		read("xl/sharedStrings.xml", func(b []byte) (err error) { c.pool, err = sharedStrings(b); return }),
		read("xl/styles.xml", func(b []byte) (err error) { c.formats, err = cellFormats(b); return }),
		read("xl/workbook.xml", func(b []byte) error { return xml.Unmarshal(b, &book) }),
		read("xl/_rels/workbook.xml.rels", func(b []byte) error { return xml.Unmarshal(b, &links) }),
	); err != nil {
		return "", err
	}
	c.date1904 = book.Properties.Date1904 == "1" || book.Properties.Date1904 == "true"

	type sheet struct{ part, name string }
	var sheets []sheet
	for _, s := range book.Sheets {
		for _, l := range links.Links {
			if l.ID != s.ID {
				continue
			}
			part := path.Join("xl", l.Target)
			if strings.HasPrefix(l.Target, "/") {
				part = l.Target[1:]
			}
			name := []rune(strings.Join(strings.Fields(s.Name), " "))
			if sheetPart.MatchString(part) && len(name) > 0 {
				sheets = append(sheets, sheet{part, string(name[:min(len(name), 100)])})
			}
		}
	}
	// A sheet the workbook does not name is still read, under its file name.
	for _, f := range z.File {
		if sheetPart.MatchString(f.Name) && !slices.ContainsFunc(sheets, func(s sheet) bool { return s.part == f.Name }) {
			sheets = append(sheets, sheet{f.Name, f.Name})
		}
	}

	var b strings.Builder
	for _, s := range sheets {
		if err := read(s.part, func(data []byte) error { return appendPart(&b, s.name, data, &c) }); err != nil {
			return "", err
		}
	}
	return b.String(), nil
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
