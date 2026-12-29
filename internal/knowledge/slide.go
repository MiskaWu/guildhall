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
	"slices"
	"strconv"
	"strings"
)

const maxSlides = 5000

// Slide is what one slide of a presentation says.
type Slide struct {
	Text   string `json:"text"`   // one line per paragraph
	Hidden bool   `json:"hidden"` // left out when the deck is shown
}

// Slides reads a stored presentation, in show order. It is ErrUnsupported for
// any other file.
func Slides(name string, raw []byte) ([]Slide, error) {
	if !strings.EqualFold(filepath.Ext(name), ".pptx") {
		return nil, ErrUnsupported
	}
	z, err := openOffice(raw)
	if err != nil {
		return nil, err
	}
	return deck(z)
}

// deckText is what people read and search in a presentation: "[第 3 張]" and
// then what that slide says. Slides that say nothing keep their number, so a
// deck of pictures can be stored too.
func deckText(z *zip.Reader) (string, error) {
	slides, err := deck(z)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, s := range slides {
		fmt.Fprintf(&b, "[第 %d 張]\n", i+1)
		if s.Text != "" {
			b.WriteString(s.Text + "\n")
		}
	}
	return b.String(), nil
}

// slideLine is a line deckText starts a slide with.
var slideLine = regexp.MustCompile(`^\[第 ([1-9][0-9]*) 張\]$`)

// slideOf finds the slide that line number n of deckText belongs to.
func slideOf(text string, n int) int {
	lines := strings.SplitN(text, "\n", n+2)
	for i := min(n, len(lines)-1); i >= 0; i-- {
		if m := slideLine.FindStringSubmatch(lines[i]); m != nil {
			page, _ := strconv.Atoi(m[1])
			return page
		}
	}
	return 0
}

var slidePart = regexp.MustCompile(`^ppt/slides/slide([0-9]+)\.xml$`)

func deck(z *zip.Reader) ([]Slide, error) {
	a := archive{z: z, budget: maxExpanded}
	parts, err := a.slideParts()
	if err != nil {
		return nil, err
	}
	if len(parts) > maxSlides {
		return nil, errors.New("too many slides")
	}
	out := make([]Slide, len(parts))
	for i, part := range parts {
		if err := a.read(part, func(data []byte) (err error) { out[i], err = slide(data); return }); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// slideParts lists the slides in show order. A slide the deck no longer lists
// is one its author deleted; only a file without any list has them all read.
func (a *archive) slideParts() ([]string, error) {
	const index = "ppt/presentation.xml"
	var in struct {
		Slides []struct {
			// Both id="256" and r:id="rId2"; the second one names the part.
			Attrs []xml.Attr `xml:",any,attr"`
		} `xml:"sldIdLst>sldId"`
	}
	if err := a.read(index, func(d []byte) error { return xml.Unmarshal(d, &in) }); err != nil {
		return nil, err
	}
	targets, err := a.targets(index)
	if err != nil {
		return nil, err
	}
	var parts []string
	for _, s := range in.Slides {
		for _, at := range s.Attrs {
			if at.Name.Local == "id" && at.Name.Space != "" {
				parts = append(parts, partAt("ppt", targets[at.Value]))
			}
		}
	}
	if parts != nil {
		return parts, nil
	}
	number := func(part string) int {
		n, _ := strconv.Atoi(slidePart.FindStringSubmatch(part)[1])
		return n
	}
	for _, f := range a.z.File {
		if slidePart.MatchString(f.Name) {
			parts = append(parts, f.Name)
		}
	}
	slices.SortStableFunc(parts, func(x, y string) int { return number(x) - number(y) })
	return parts, nil
}

// slide reads one slide. A paragraph is one line however many pieces its
// formatting cuts it into. Speaker notes are another part and are not read.
func slide(data []byte) (Slide, error) {
	var s Slide
	var lines []string
	var line strings.Builder
	flush := func() {
		if t := strings.TrimSpace(line.String()); t != "" {
			lines = append(lines, t)
		}
		line.Reset()
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			flush()
			s.Text = strings.Join(lines, "\n")
			return s, nil
		}
		if err != nil {
			return Slide{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sld":
				show := attrOf(t, "show")
				s.Hidden = show == "0" || show == "false"
			case "t":
				var text string
				if err := d.DecodeElement(&text, &t); err != nil {
					return Slide{}, err
				}
				line.WriteString(text)
			case "br":
				line.WriteByte('\n')
			case "Fallback": // the same shape again, for programs that cannot draw it
				if err := d.Skip(); err != nil {
					return Slide{}, err
				}
			case "fld": // the slide's own number
				if attrOf(t, "type") == "slidenum" {
					if err := d.Skip(); err != nil {
						return Slide{}, err
					}
				}
			}
		case xml.EndElement:
			if t.Name.Local == "p" {
				flush()
			}
		}
	}
}
