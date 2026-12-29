package knowledge

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Drawing is a picture or a chart that floats over the cells of a sheet.
type Drawing struct {
	From    Spot   `json:"from"`
	To      Spot   `json:"to"` // in the last row and column it covers
	Alt     string `json:"alt,omitempty"`
	Picture int    `json:"picture,omitempty"` // the number to ask Picture for
	Chart   *Chart `json:"chart,omitempty"`
}

// Spot is a place in a cell. X and Y are 0 at its left and top edge and 1 at
// the other, since a page need not make cells as large as the file says.
type Spot struct {
	Row int     `json:"row"` // from 1
	Col int     `json:"col"` // A is 0
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
}

const (
	maxDrawings = 300       // shown, in one workbook
	maxDrawn    = 8 << 20   // bytes of XML that describe drawings, in one workbook
	maxDepth    = 100       // elements within each other in that XML
	maxSpan     = 1000      // rows that one drawing covers
	maxPixels   = 64 << 20  // in one picture
	maxHeader   = 256 << 10 // bytes before a picture says how large it is
)

var mediaPart = regexp.MustCompile(`^xl/media/[^/]+$`)

// media lists the pictures a spreadsheet holds, shown or not. Drawing.Picture
// is a place in this list, counted from 1.
func media(z *zip.Reader) []*zip.File {
	var out []*zip.File
	for _, f := range z.File {
		if mediaPart.MatchString(f.Name) {
			out = append(out, f)
		}
	}
	return out
}

// Picture is one picture of a stored spreadsheet and its media type.
// ErrNotFound: there is none with this number, or it is no kind that
// pictureType knows.
func Picture(name string, raw []byte, n int) (data []byte, mediaType string, err error) {
	if !strings.EqualFold(filepath.Ext(name), ".xlsx") {
		return nil, "", ErrNotFound
	}
	z, err := openOffice(raw)
	if err != nil {
		return nil, "", err
	}
	all := media(z)
	if n < 1 || n > len(all) {
		return nil, "", ErrNotFound
	}
	budget := int64(MaxBytes)
	if data, err = readPart(all[n-1], &budget); err != nil {
		return nil, "", err
	}
	if mediaType = pictureType(bytes.NewReader(data)); mediaType == "" {
		return nil, "", ErrNotFound
	}
	return data, mediaType, nil
}

// pictureType tells a PNG, JPEG, GIF or WebP by its first bytes, whatever the
// file is called. It is empty for everything else, SVG above all, which can
// carry scripts, and for pictures too large to put on a page.
func pictureType(r io.Reader) string {
	b := bufio.NewReader(io.LimitReader(r, maxHeader))
	head, _ := b.Peek(12)
	starts := func(s string) bool { return bytes.HasPrefix(head, []byte(s)) }
	var mediaType string
	var measure func(io.Reader) (image.Config, error)
	switch {
	case starts("\x89PNG\r\n\x1a\n"):
		mediaType, measure = "image/png", png.DecodeConfig
	case starts("\xff\xd8\xff"):
		mediaType, measure = "image/jpeg", jpeg.DecodeConfig
	case starts("GIF87a"), starts("GIF89a"):
		mediaType, measure = "image/gif", gif.DecodeConfig
	case starts("RIFF") && len(head) == 12 && string(head[8:]) == "WEBP":
		return "image/webp" // at most 16383 pixels each way
	default:
		return ""
	}
	if size, err := measure(b); err != nil || size.Width*size.Height > maxPixels {
		return ""
	}
	return mediaType
}

// shallow reads XML that does not nest deeper than drawings have reason to.
type shallow struct {
	raw   *xml.Decoder
	depth int
}

func (s *shallow) Token() (xml.Token, error) {
	tok, err := s.raw.RawToken()
	switch tok.(type) {
	case xml.StartElement:
		if s.depth++; s.depth > maxDepth {
			return nil, errors.New("XML nests too deeply")
		}
	case xml.EndElement:
		s.depth--
	}
	return tok, err
}

func shallowXML(data []byte) *xml.Decoder {
	return xml.NewTokenDecoder(&shallow{raw: xml.NewDecoder(bytes.NewReader(data))})
}

// ruler tells how large the rows or the columns of a sheet are, in pixels.
// Those that are hidden have no size.
type ruler struct {
	usual float64
	sizes map[int]float64
}

func (r ruler) at(i int) float64 {
	if size, ok := r.sizes[i]; ok {
		return size
	}
	return r.usual
}

// part is how far into i a place is that lies n pixels from its start.
func (r ruler) part(i int, n float64) float64 {
	size := r.at(i)
	if size <= 0 {
		return 0
	}
	return math.Round(min(max(n/size, 0), 1)*1000) / 1000
}

// walk goes n pixels on from the start of i, over at most maxSpan of them.
func (r ruler) walk(i int, n float64) (int, float64) {
	last := i + maxSpan - 1
	for ; i < last && n > r.at(i); i++ {
		n -= r.at(i)
	}
	return i, r.part(i, n)
}

const emu = 9525 // in one pixel

type corner struct {
	Col  int     `xml:"col"`
	Row  int     `xml:"row"`
	Left float64 `xml:"colOff"`
	Top  float64 `xml:"rowOff"`
}

type anchor struct {
	From corner  `xml:"from"`
	To   *corner `xml:"to"`
	Size struct {
		Width  float64 `xml:"cx,attr"`
		Height float64 `xml:"cy,attr"`
	} `xml:"ext"`
	Picture *struct {
		About about `xml:"nvPicPr>cNvPr"`
		Image struct {
			ID string `xml:"embed,attr"` // a picture in the file; r:link is one elsewhere
		} `xml:"blipFill>blip"`
	} `xml:"pic"`
	Frame *struct {
		About about `xml:"nvGraphicFramePr>cNvPr"`
		Chart struct {
			ID string `xml:"id,attr"`
		} `xml:"graphic>graphicData>chart"`
	} `xml:"graphicFrame"`
}

type about struct {
	Alt    string `xml:"descr,attr"`
	Hidden string `xml:"hidden,attr"`
}

// box is where an anchor puts what it holds. It is false when that is nowhere
// to be seen.
func (a anchor) box(cols, rows ruler) (from, to Spot, ok bool) {
	if a.From.Col < 0 || a.From.Col >= maxShown || a.From.Row < 0 || a.From.Row >= maxRow {
		return from, to, false
	}
	from = Spot{Row: a.From.Row + 1, Col: a.From.Col}
	from.X, from.Y = cols.part(from.Col, a.From.Left/emu), rows.part(from.Row, a.From.Top/emu)
	if a.To != nil {
		to = Spot{Row: min(a.To.Row+1, from.Row+maxSpan-1), Col: a.To.Col}
		to.X, to.Y = cols.part(to.Col, a.To.Left/emu), rows.part(to.Row, a.To.Top/emu)
	} else {
		to.Col, to.X = cols.walk(from.Col, (a.From.Left+a.Size.Width)/emu)
		to.Row, to.Y = rows.walk(from.Row, (a.From.Top+a.Size.Height)/emu)
	}
	// What ends at the very start of a cell ends in the one before.
	if to.X == 0 {
		to.Col, to.X = to.Col-1, 1
	}
	if to.Y == 0 {
		to.Row, to.Y = to.Row-1, 1
	}
	if to.Col >= maxShown {
		to.Col, to.X = maxShown-1, 1
	}
	wide := to.Col > from.Col || to.Col == from.Col && to.X > from.X
	tall := to.Row > from.Row || to.Row == from.Row && to.Y > from.Y
	return from, to, wide && tall
}

// drawingRef is where a sheet says its drawings are, and how large its cells are.
type drawingRef struct {
	sheet      int
	part       string
	cols, rows ruler
	widths     func(last int) []int // the columns' widths on the page
}

// floating is a drawing on its way to a sheet; its chart may still wait for cells.
type floating struct {
	Drawing
	sheet int
	chart *chartXML
}

// draw puts the pictures and charts on their sheets, and counts those it leaves
// out. Whatever is wrong with them, the cells are still shown.
func (t *tables) draw(refs []drawingRef) {
	cells := lender{left: 3 * maxPoints, sheets: map[string]*lent{}}
	var all []floating
	for _, r := range refs {
		all = append(all, t.floating(r, &cells)...)
	}
	// Every sheet is read at most once more.
	err := cells.fetch(&book{archive: archive{z: t.z, budget: maxExpanded}, cells: t.book.cells, sheets: t.sheets})
	points := maxPoints
	for _, f := range all {
		if f.chart != nil {
			if err == nil {
				cells.lend(f.chart, t.book.cells.formats)
				f.Chart = f.chart.drawn(t.theme)
			}
			if f.Chart == nil || len(f.Chart.Categories)*len(f.Chart.Series) > points {
				t.out.Charts++
				continue
			}
			points -= len(f.Chart.Categories) * len(f.Chart.Series)
		}
		s := &t.out.Sheets[f.sheet]
		s.Drawings = append(s.Drawings, f.Drawing)
	}
	for _, r := range refs {
		s := &t.out.Sheets[r.sheet]
		last := len(s.Widths) - 1
		for _, d := range s.Drawings {
			last = max(last, d.To.Col)
		}
		s.Widths = r.widths(last)
	}
}

// floating reads one drawing part.
func (t *tables) floating(r drawingRef, cells *lender) (out []floating) {
	seen := t.drawings(r.part)
	defer func() { t.leaveOut(seen) }()
	if !seen.whole {
		return nil
	}
	targets, err := t.extra.targets(r.part)
	if err != nil {
		return nil
	}
	dir := path.Dir(r.part)
	for _, a := range seen.anchors {
		if t.drawn == maxDrawings {
			break
		}
		f := floating{sheet: r.sheet}
		var ok bool
		if f.From, f.To, ok = a.box(r.cols, r.rows); !ok {
			continue
		}
		switch {
		case a.Picture != nil && !isOn(a.Picture.About.Hidden):
			f.Alt = clean(a.Picture.About.Alt)
			if f.Picture = t.picture(partAt(dir, targets[a.Picture.Image.ID])); f.Picture == 0 {
				continue
			}
			seen.pictures--
		case a.Frame != nil && !isOn(a.Frame.About.Hidden) && a.Frame.Chart.ID != "":
			f.Alt = clean(a.Frame.About.Alt)
			if f.chart = t.chart(partAt(dir, targets[a.Frame.Chart.ID])); f.chart == nil || !cells.ask(f.chart) {
				continue
			}
			seen.charts--
		default:
			continue
		}
		t.drawn++
		out = append(out, f)
	}
	return out
}

// drawn is what a drawing part holds: how many pictures and charts there are,
// and the ones that stand on the sheet by themselves, not within a group.
type drawn struct {
	pictures, charts int
	anchors          []anchor
	whole            bool // the part could be read to its end
}

func (t *tables) drawings(part string) (out drawn) {
	t.placed[part] = true
	err := t.extra.read(part, func(data []byte) error {
		count := func(e xml.StartElement) {
			switch e.Name.Local {
			case "pic":
				out.pictures++
			case "graphicFrame":
				out.charts++
			}
		}
		if err := elements(shallowXML(data), count); err != nil {
			return err
		}
		d := shallowXML(data)
		for {
			tok, err := d.Token()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if e, ok := tok.(xml.StartElement); ok && (e.Name.Local == "twoCellAnchor" || e.Name.Local == "oneCellAnchor") {
				var a anchor
				if err := d.DecodeElement(&a, &e); err != nil {
					return err
				}
				out.anchors = append(out.anchors, a)
			}
		}
	})
	if out.whole = err == nil; !out.whole && out.pictures+out.charts == 0 {
		out.pictures = 1 // something is there; what, the file does not let us tell
	}
	return out
}

func (t *tables) leaveOut(d drawn) {
	t.out.Pictures += d.pictures
	t.out.Charts += d.charts
}

// picture is the number of the picture in part, 0 when a page cannot show it.
func (t *tables) picture(part string) int {
	n, ok := t.media[part]
	if !ok {
		for i, f := range media(t.z) {
			if f.Name != part || f.UncompressedSize64 > MaxBytes {
				continue
			}
			if r, err := f.Open(); err == nil {
				if pictureType(r) != "" {
					n = i + 1
				}
				r.Close()
			}
			break
		}
		t.media[part] = n
	}
	return n
}
