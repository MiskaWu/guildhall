package knowledge

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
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
// pictures and charts that a page cannot show (see pictureType and Chart),
// filters, colours that depend on a rule (conditional formatting), and links
// to anything but a web address.
type Workbook struct {
	Sheets   []Sheet `json:"sheets"`
	Styles   []Style `json:"styles"`   // Cell.Style is an index; the first is the plain one
	Pictures int     `json:"pictures"` // left out, as are Charts; the others are on their sheets
	Charts   int     `json:"charts"`
	Filters  int     `json:"filters"` // sheets that have one
	Rules    int     `json:"rules"`
	Links    int     `json:"links"` // left out; the others are on their cells
}

// Sheet holds the cells that show something: text or a fill.
type Sheet struct {
	Name       string    `json:"name"`
	FrozenRows int       `json:"frozenRows"` // from the top, kept in sight
	FrozenCols int       `json:"frozenCols"` // from the left
	Widths     []int     `json:"widths"`     // in pixels, one for each column from A to the last used, by a drawing too
	Rows       []Row     `json:"rows"`       // ascending; empty rows are left out
	Merges     []Merge   `json:"merges"`
	Drawings   []Drawing `json:"drawings"` // the last one is on top
	Cut        bool      `json:"cut"`      // too large: some of it is missing, at the bottom or at the right
}

type Row struct {
	N     int    `json:"n"` // as the sheet numbers it, from 1
	Cells []Cell `json:"cells"`
}

type Cell struct {
	Col   int    `json:"c"` // A is 0
	Text  string `json:"t,omitempty"`
	Style int    `json:"s,omitempty"`
	Link  string `json:"l,omitempty"` // a web address, http or https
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
	t := tables{book: b, seen: map[Style]int{{}: 0}, cells: maxCells, text: maxExpanded, steps: 4 * maxCells,
		extra: &archive{z: z, budget: maxDrawn}, placed: map[string]bool{}, media: map[string]int{},
		out: Workbook{Sheets: []Sheet{}, Styles: []Style{{}}}}
	if t.looks, err = b.looks(); err != nil {
		return Workbook{}, err
	}
	for _, s := range b.sheets {
		if err := b.read(s.part, func(data []byte) error { return t.add(s, data) }); err != nil {
			return Workbook{}, err
		}
	}
	t.draw(t.refs)
	for _, f := range z.File {
		// What belongs to no sheet above is on a sheet of its own kind, for one chart.
		if drawingPart.MatchString(f.Name) && !t.placed[f.Name] {
			t.leaveOut(t.drawings(f.Name))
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
	steps       int // how many cells may still be looked at to place links
	out         Workbook

	// Drawings are read on a budget of their own: whatever they hold, the cells are shown.
	extra  *archive
	placed map[string]bool // drawing parts that have been read
	media  map[string]int  // pictures by their part; see picture
	drawn  int
	refs   []drawingRef
}

func elements(d *xml.Decoder, each func(xml.StartElement)) error {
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
func (t *tables) add(ref sheetRef, data []byte) error {
	s := Sheet{Name: ref.name, Widths: []int{}, Rows: []Row{}, Merges: []Merge{}, Drawings: []Drawing{}}
	type span struct{ from, to, width int }
	var spans []span
	usual := pixels(8.43) // what a file that says nothing means
	last, filtered := -1, false
	var links []hyperlink
	// How large everything is in the file; the page has rows of one height and shows hidden ones.
	cols, rows := ruler{exact(8.43), map[int]float64{}}, ruler{20, map[int]float64{}}
	row, drawing := 0, ""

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
		link := ""
		if c.text != "" {
			link = linkFormula(c.formula)
		}
		r.Cells = append(r.Cells, Cell{Col: c.col, Text: c.text, Style: t.number(look), Link: link})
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
				usual, cols.usual = pixels(w), exact(w)
			}
			if h := number("defaultRowHeight"); h > 0 {
				rows.usual = h * point
			}
		case "col":
			w, hidden := number("width"), isOn(attrOf(e, "hidden"))
			first, end := int(number("min"))-1, int(number("max"))-1
			if w > 0 {
				spans = append(spans, span{first, end, pixels(w)})
			}
			for c := max(first, 0); c <= min(end, maxShown) && (w > 0 || hidden); c++ {
				if cols.sizes[c] = exact(w); hidden {
					cols.sizes[c] = 0
				}
			}
		case "row":
			row++
			if n := int(number("r")); n > 0 {
				row = n
			}
			if h := number("ht"); h > 0 {
				rows.sizes[row] = h * point
			}
			if isOn(attrOf(e, "hidden")) {
				rows.sizes[row] = 0
			}
		case "drawing":
			drawing = attrOf(e, "id")
		case "mergeCell":
			from, to, _ := strings.Cut(attrOf(e, "ref"), ":")
			r1, c1, ok1 := cellAt(from)
			r2, c2, ok2 := cellAt(to)
			if ok1 && ok2 && r2 >= r1 && c2 >= c1 {
				s.Merges = append(s.Merges, Merge{r1, c1, r2 - r1 + 1, c2 - c1 + 1})
			}
		case "hyperlink":
			links = append(links, hyperlink{ref: attrOf(e, "ref"), id: attrOf(e, "id"), place: attrOf(e, "location")})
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
	if err := t.link(ref.part, &s, links); err != nil {
		return err
	}
	widths := func(last int) []int {
		out := slices.Repeat([]int{usual}, last+1)
		for _, p := range spans {
			for c := max(p.from, 0); c <= min(p.to, last); c++ {
				out[c] = p.width
			}
		}
		return out
	}
	s.Widths = widths(last)
	if drawing != "" {
		if targets, err := t.extra.targets(ref.part); err == nil && targets[drawing] != "" {
			t.refs = append(t.refs, drawingRef{len(t.out.Sheets), partAt(path.Dir(ref.part), targets[drawing]), cols, rows, widths})
		}
	}

	bottom := 0
	if n := len(s.Rows); n > 0 {
		bottom = s.Rows[n-1].N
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

// hyperlink is a link as a sheet writes it, apart from the cells it is on. An
// address is found by id, and its part after the # may stand in place; without
// an id, place is somewhere in the workbook.
type hyperlink struct{ ref, id, place string }

// unread marks a cell whose link leads nowhere a page could go.
const unread = "?"

// link puts a sheet's links on its cells, and counts those it leaves out:
// where they lead is not a web address, or they are on no cell with text.
func (t *tables) link(part string, s *Sheet, links []hyperlink) error {
	if len(links) > 0 {
		targets, err := t.targets(part)
		if err != nil {
			return err
		}
		for _, l := range links {
			address := targets[l.id]
			if l.place != "" && !strings.Contains(address, "#") {
				address += "#" + l.place
			}
			if address = webAddress(address); address == "" || !t.put(s.Rows, l.ref, address) {
				t.out.Links++
			}
		}
	}
	for _, r := range s.Rows {
		for i := range r.Cells {
			if r.Cells[i].Link == unread {
				r.Cells[i].Link = ""
				t.out.Links++
			}
		}
	}
	return nil
}

// put sets the link of every cell with text in ref, "B3" or "B3:C9". It is
// false when there is none, or when there was no room for all of them.
func (t *tables) put(rows []Row, ref, link string) bool {
	from, to, _ := strings.Cut(ref, ":")
	top, left, ok := cellAt(from)
	if !ok {
		return false
	}
	bottom, right, ok := cellAt(to)
	if !ok {
		bottom, right = top, left
	}
	placed := false
	first, _ := slices.BinarySearchFunc(rows, top, func(r Row, n int) int { return r.N - n })
	for _, r := range rows[first:] {
		if r.N > bottom {
			break
		}
		if t.steps--; t.steps < 0 {
			return false
		}
		first, _ := slices.BinarySearchFunc(r.Cells, left, func(c Cell, col int) int { return c.Col - col })
		for i := first; i < len(r.Cells) && r.Cells[i].Col <= right; i++ {
			if t.steps--; r.Cells[i].Text == "" {
				continue
			}
			if t.text < len(link) {
				return false
			}
			t.text -= len(link)
			r.Cells[i].Link, placed = link, true
		}
	}
	return placed
}

// webAddress is s when a page can link to it, otherwise empty.
func webAddress(s string) string {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.Scheme + s[len(u.Scheme):]
}

var linkCall = regexp.MustCompile(`(?i)^\s*HYPERLINK\(\s*(?:"((?:[^"]|"")*)"\s*[,)])?`)

// linkFormula is where =HYPERLINK("https://…","text") leads: empty for other
// formulas, and unread for an address that is worked out or not on the web.
func linkFormula(formula string) string {
	m := linkCall.FindStringSubmatch(formula)
	if m == nil {
		return ""
	}
	if link := webAddress(strings.ReplaceAll(m[1], `""`, `"`)); link != "" {
		return link
	}
	return unread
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

// pixels is the width a page gives to a column that holds w digits; exact is
// the one it has in the spreadsheet.
func pixels(w float64) int { return int(min(max(math.Round(w*7)+5, 24), 600)) }

func exact(w float64) float64 { return w*7 + 5 }

const point = 96.0 / 72 // in pixels

// looks reads the styles that cells refer to by number.
func (b *book) looks() ([]Style, error) {
	var out []Style
	if err := b.read("xl/theme/theme1.xml", func(data []byte) (err error) { b.theme, err = themeColors(data); return }); err != nil {
		return nil, err
	}
	theme := b.theme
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

func isOn(attr string) bool { return attr == "1" || attr == "true" }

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
