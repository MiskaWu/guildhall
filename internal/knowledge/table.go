package knowledge

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Workbook is a spreadsheet laid out the way it looks: what stands in which
// cell, and in what colour. Its text is the text Extract gives, so whatever
// search finds is somewhere in it.
//
// For that reason hidden sheets, rows and columns are shown. Formulas show
// their stored result. Left out, but counted so that readers can be told:
// pictures, charts, filters, and colours that depend on a rule (conditional
// formatting).
type Workbook struct {
	Sheets   []Sheet `json:"sheets"`
	Styles   []Style `json:"styles"` // Cell.Style is an index; the first is the plain one
	Pictures int     `json:"pictures"`
	Charts   int     `json:"charts"`
	Filters  int     `json:"filters"` // sheets that have one
	Rules    int     `json:"rules"`
}

// Sheet holds the cells that show something: text or a fill.
type Sheet struct {
	Name       string  `json:"name"`
	FrozenRows int     `json:"frozenRows"` // from the top, kept in sight
	FrozenCols int     `json:"frozenCols"` // from the left
	Widths     []int   `json:"widths"`     // in pixels, one for each column from A to the last used
	Rows       []Row   `json:"rows"`       // ascending; empty rows are left out
	Merges     []Merge `json:"merges"`
	Cut        bool    `json:"cut"` // too large: some of it is missing, at the bottom or at the right
}

type Row struct {
	N     int    `json:"n"` // as the sheet numbers it, from 1
	Cells []Cell `json:"cells"`
}

type Cell struct {
	Col   int    `json:"c"` // A is 0
	Text  string `json:"t,omitempty"`
	Style int    `json:"s,omitempty"`
}

// Merge is a cell that covers its neighbours; Row counts from 1, Col from 0.
type Merge struct {
	Row  int `json:"row"`
	Col  int `json:"col"`
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

// Style leaves out what is ordinary: a white fill, black text, left aligned.
type Style struct {
	Fill   string `json:"fill,omitempty"` // #rrggbb
	Color  string `json:"color,omitempty"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	Strike bool   `json:"strike,omitempty"`
	Align  string `json:"align,omitempty"` // center or right
}

const (
	maxCells = 100_000 // that show something, in one workbook
	maxShown = 1000    // columns, in one sheet
)

var drawingPart = regexp.MustCompile(`^xl/drawings/drawing[0-9]+\.xml$`)

// Table reads a stored spreadsheet. It is ErrUnsupported for any other file.
func Table(name string, raw []byte) (Workbook, error) {
	if !strings.EqualFold(filepath.Ext(name), ".xlsx") {
		return Workbook{}, ErrUnsupported
	}
	z, err := openOffice(raw)
	if err != nil {
		return Workbook{}, err
	}
	b, err := openBook(z)
	if err != nil {
		return Workbook{}, err
	}
	t := tables{book: b, seen: map[Style]int{{}: 0}, cells: maxCells, text: maxExpanded,
		out: Workbook{Sheets: []Sheet{}, Styles: []Style{{}}}}
	if t.looks, err = b.looks(); err != nil {
		return Workbook{}, err
	}
	for _, s := range b.sheets {
		if err := b.read(s.part, func(data []byte) error { return t.add(s.name, data) }); err != nil {
			return Workbook{}, err
		}
	}
	for _, f := range z.File {
		if drawingPart.MatchString(f.Name) {
			if err := b.read(f.Name, t.count); err != nil {
				return Workbook{}, err
			}
		}
	}
	return t.out, nil
}

// tables builds a Workbook.
type tables struct {
	*book
	looks       []Style // by the style number a cell carries
	seen        map[Style]int
	cells, text int // how many cells and how much text may still be added
	out         Workbook
}

// count counts what a sheet's drawing holds.
func (t *tables) count(data []byte) error {
	return elements(data, func(e xml.StartElement) {
		switch e.Name.Local {
		case "pic":
			t.out.Pictures++
		case "graphicFrame":
			t.out.Charts++
		}
	})
}

func elements(data []byte, each func(xml.StartElement)) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if e, ok := tok.(xml.StartElement); ok {
			each(e)
		}
	}
}

// add reads one sheet.
func (t *tables) add(name string, data []byte) error {
	s := Sheet{Name: name, Widths: []int{}, Rows: []Row{}, Merges: []Merge{}}
	type span struct{ from, to, width int }
	var spans []span
	usual := pixels(8.43) // what a file that says nothing means
	last, filtered := -1, false

	err := t.book.cells.each(data, func(c rawCell) error {
		look := t.look(c.kind, c.style, c.text)
		if c.text == "" && look.Fill == "" {
			return nil
		}
		if c.col >= maxShown || t.cells == 0 || t.text < len(c.text) {
			s.Cut = true
			return nil
		}
		t.cells, t.text = t.cells-1, t.text-len(c.text)
		if n := len(s.Rows); n == 0 || s.Rows[n-1].N < c.row {
			s.Rows = append(s.Rows, Row{N: c.row})
		}
		r := &s.Rows[len(s.Rows)-1]
		if n := len(r.Cells); r.N != c.row || n > 0 && r.Cells[n-1].Col >= c.col {
			return fmt.Errorf("cell %.20q out of order", c.ref)
		}
		r.Cells = append(r.Cells, Cell{Col: c.col, Text: c.text, Style: t.number(look)})
		last = max(last, c.col)
		return nil
	}, func(e xml.StartElement) {
		number := func(name string) float64 {
			x, _ := strconv.ParseFloat(attrOf(e, name), 64)
			return min(max(x, 0), maxRow)
		}
		switch e.Name.Local {
		case "pane":
			if strings.HasPrefix(attrOf(e, "state"), "frozen") {
				s.FrozenRows, s.FrozenCols = int(number("ySplit")), int(number("xSplit"))
			}
		case "sheetFormatPr":
			if w := number("defaultColWidth"); w > 0 {
				usual = pixels(w)
			}
		case "col":
			if w := number("width"); w > 0 {
				spans = append(spans, span{int(number("min")) - 1, int(number("max")) - 1, pixels(w)})
			}
		case "mergeCell":
			from, to, _ := strings.Cut(attrOf(e, "ref"), ":")
			r1, c1, ok1 := cellAt(from)
			r2, c2, ok2 := cellAt(to)
			if ok1 && ok2 && r2 >= r1 && c2 >= c1 {
				s.Merges = append(s.Merges, Merge{r1, c1, r2 - r1 + 1, c2 - c1 + 1})
			}
		case "cfRule":
			t.out.Rules++
		case "autoFilter":
			filtered = true
		}
	})
	if err != nil {
		return err
	}
	if filtered {
		t.out.Filters++
	}

	bottom := 0
	if n := len(s.Rows); n > 0 {
		bottom = s.Rows[n-1].N
	}
	s.Widths = slices.Repeat([]int{usual}, last+1)
	for _, p := range spans {
		for c := max(p.from, 0); c <= min(p.to, last); c++ {
			s.Widths[c] = p.width
		}
	}
	s.FrozenRows, s.FrozenCols = min(s.FrozenRows, bottom), min(s.FrozenCols, last+1)
	// A merge reaches no further than the cells there are.
	merges := s.Merges[:0]
	for _, m := range s.Merges {
		m.Rows, m.Cols = min(m.Rows, bottom-m.Row+1), min(m.Cols, last-m.Col+1)
		if m.Rows > 0 && m.Cols > 0 && m.Rows*m.Cols > 1 {
			merges = append(merges, m)
		}
	}
	s.Merges = merges
	t.out.Sheets = append(t.out.Sheets, s)
	return nil
}

// look is how a cell appears. Without an alignment of its own, a number stands
// on the right and TRUE or FALSE in the middle.
func (t *tables) look(kind, style, text string) Style {
	var l Style
	if i, err := strconv.Atoi(style); err == nil && i >= 0 && i < len(t.looks) {
		l = t.looks[i]
	}
	if text == "" {
		return Style{Fill: l.Fill}
	}
	switch {
	case l.Align == "" && (kind == "" || kind == "n"):
		l.Align = "right"
	case l.Align == "" && kind == "b":
		l.Align = "center"
	case l.Align == "left":
		l.Align = ""
	}
	return l
}

func (t *tables) number(l Style) int {
	n, ok := t.seen[l]
	if !ok {
		n = len(t.out.Styles)
		t.seen[l] = n
		t.out.Styles = append(t.out.Styles, l)
	}
	return n
}

// pixels is the width of a column that holds w digits.
func pixels(w float64) int { return int(min(max(math.Round(w*7)+5, 24), 600)) }

// looks reads the styles that cells refer to by number.
func (b *book) looks() ([]Style, error) {
	var theme []string
	var out []Style
	if err := b.read("xl/theme/theme1.xml", func(data []byte) (err error) { theme, err = themeColors(data); return }); err != nil {
		return nil, err
	}
	err := b.read(stylesPart, func(data []byte) error {
		var s struct {
			Fonts []struct {
				Bold   *toggle   `xml:"b"`
				Italic *toggle   `xml:"i"`
				Strike *toggle   `xml:"strike"`
				Color  *colorRef `xml:"color"`
			} `xml:"fonts>font"`
			Fills []struct {
				Kind  string    `xml:"patternType,attr"`
				Color *colorRef `xml:"fgColor"`
			} `xml:"fills>fill>patternFill"`
			Cells []struct {
				Font  int `xml:"fontId,attr"`
				Fill  int `xml:"fillId,attr"`
				Align struct {
					Across string `xml:"horizontal,attr"`
				} `xml:"alignment"`
			} `xml:"cellXfs>xf"`
		}
		if err := xml.Unmarshal(data, &s); err != nil {
			return err
		}
		for _, c := range s.Cells {
			var l Style
			if 0 <= c.Font && c.Font < len(s.Fonts) {
				f := s.Fonts[c.Font]
				l = Style{Bold: f.Bold.on(), Italic: f.Italic.on(), Strike: f.Strike.on(), Color: f.Color.in(theme)}
			}
			if 0 <= c.Fill && c.Fill < len(s.Fills) && s.Fills[c.Fill].Kind == "solid" {
				l.Fill = s.Fills[c.Fill].Color.in(theme)
			}
			if l.Color == "#000000" {
				l.Color = ""
			}
			if l.Fill == "#ffffff" {
				l.Fill = ""
			}
			switch c.Align.Across {
			case "left", "right", "center":
				l.Align = c.Align.Across
			case "centerContinuous":
				l.Align = "center"
			}
			out = append(out, l)
		}
		return nil
	})
	return out, err
}

type toggle struct {
	Value string `xml:"val,attr"`
}

func (t *toggle) on() bool { return t != nil && t.Value != "0" && t.Value != "false" }

// colorRef is a colour as a style writes it: itself, or a number in the theme
// or in the old fixed palette.
type colorRef struct {
	RGB     string  `xml:"rgb,attr"`
	Theme   *int    `xml:"theme,attr"`
	Tint    float64 `xml:"tint,attr"`
	Indexed *int    `xml:"indexed,attr"`
}

var hexColor = regexp.MustCompile(`^(?:[0-9a-f]{2})?([0-9a-f]{6})$`)

// in is the colour as #rrggbb, empty when there is none to tell.
func (c *colorRef) in(theme []string) string {
	if c == nil {
		return ""
	}
	code := c.RGB
	switch {
	case c.Theme != nil && 0 <= *c.Theme && *c.Theme < len(theme):
		code = theme[*c.Theme]
	case c.Indexed != nil && 0 <= *c.Indexed && *c.Indexed < 64:
		i := *c.Indexed
		if i >= 8 { // the first eight come twice
			i -= 8
		}
		code = palette[i*6 : i*6+6]
	}
	m := hexColor.FindStringSubmatch(strings.ToLower(code))
	if m == nil {
		return ""
	}
	out := "#"
	for i := 0; i < 6; i += 2 {
		v, _ := strconv.ParseUint(m[1][i:i+2], 16, 8)
		x := float64(v)
		switch tint := min(max(c.Tint, -1), 1); {
		case tint < 0:
			x *= 1 + tint
		case tint > 0:
			x += (255 - x) * tint
		}
		out += fmt.Sprintf("%02x", int(math.Round(x)))
	}
	return out
}

// themeColors lists a theme's colours in the order styles count them, which
// swaps the first two pairs of the order the theme writes them in.
func themeColors(data []byte) ([]string, error) {
	var out []string
	inside := false
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch e := tok.(type) {
		case xml.EndElement:
			inside = inside && e.Name.Local != "clrScheme"
		case xml.StartElement:
			switch e.Name.Local {
			case "clrScheme":
				inside = true
			case "srgbClr":
				if inside {
					out = append(out, attrOf(e, "val"))
				}
			case "sysClr":
				if inside {
					out = append(out, attrOf(e, "lastClr"))
				}
			}
		}
	}
	if len(out) >= 4 {
		out[0], out[1], out[2], out[3] = out[1], out[0], out[3], out[2]
	}
	return out, nil
}

// palette is the fixed one (ECMA-376 part 1, 18.8.27), from number 8 on.
const palette = "000000ffffffff000000ff000000ffffff00ff00ff00ffff" +
	"800000008000000080808000800080008080c0c0c0808080" +
	"9999ff993366ffffccccffff660066ff80800066ccccccff" +
	"000080ff00ffffff0000ffff8000808000000080800000ff" +
	"00ccffccffffccffccffff9999ccffff99cccc99ffffcc99" +
	"3366ff33cccc99cc00ffcc00ff9900ff6600666699969696" +
	"003366339966003300333300993300993366333399333333"
