package knowledge

import (
	"encoding/xml"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Chart is a chart as the file last stored it: its numbers are the ones the
// spreadsheet program kept beside it, or else those in the cells it points to
// (see lender). They are never worked out again.
//
// Only what can be drawn faithfully is here. Other kinds, several kinds in one
// chart, logarithmic or upside-down scales, dates at uneven distances and the
// like are left out and counted. Trend lines, error bars and labels on single
// points are dropped, for the chart is right without them.
type Chart struct {
	Kind          string   `json:"kind"`            // column, bar, line, area or pie
	Stack         string   `json:"stack,omitempty"` // sum: series on top of each other; share: as parts of a whole
	Title         string   `json:"title,omitempty"`
	CategoryTitle string   `json:"categoryTitle,omitempty"`
	ValueTitle    string   `json:"valueTitle,omitempty"`
	Backwards     bool     `json:"backwards,omitempty"` // the first category and series stand at the right, or at the bottom
	Percent       bool     `json:"percent,omitempty"`   // 0.25 reads 25%
	Min           *float64 `json:"min,omitempty"`       // of the scale, when the file sets it
	Max           *float64 `json:"max,omitempty"`
	Categories    []string `json:"categories"`
	Series        []Series `json:"series"` // a pie has one
}

// Series has one value for each category, nil where the file has none.
type Series struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
	Color  string     `json:"color,omitempty"`  // #rrggbb; all visible series have one, or none
	Colors []string   `json:"colors,omitempty"` // of single values, empty for those like the series; in a pie all have one, or there are none
	Hidden bool       `json:"hidden,omitempty"` // takes its place but is not to be seen, as under the bars of a Gantt chart
}

const (
	maxSeries = 50
	maxLong   = 5000   // values in one series
	maxPoints = 50_000 // values in all charts of a workbook
	maxValue  = 1e15   // beyond it a sheet no longer keeps every digit
	ownColors = 8      // how many series a page can tell apart with colours of its own
)

type value struct {
	Value string `xml:"val,attr"`
}

type chartXML struct {
	Date1904 *toggle `xml:"date1904"`
	Chart    struct {
		Title   *words  `xml:"title"`
		Untitle *toggle `xml:"autoTitleDeleted"`
		Plot    struct {
			Parts []plotXML `xml:",any"`
		} `xml:"plotArea"`
		Blanks  value   `xml:"dispBlanksAs"`
		Visible *toggle `xml:"plotVisOnly"`
	} `xml:"chart"`
}

// plotXML is a set of series drawn in one way, or an axis.
type plotXML struct {
	XMLName   xml.Name
	Direction value       `xml:"barDir"`
	Grouping  value       `xml:"grouping"`
	Series    []seriesXML `xml:"ser"`

	Title *words `xml:"title"`
	Scale struct {
		Log   *value `xml:"logBase"`
		Order value  `xml:"orientation"`
		Min   *value `xml:"min"`
		Max   *value `xml:"max"`
	} `xml:"scaling"`
}

type words struct {
	Lines []struct {
		Runs []string `xml:"r>t"`
	} `xml:"tx>rich>p"`
	Cell []string `xml:"tx>strRef>strCache>pt>v"`
}

func (w *words) text() string {
	if w == nil {
		return ""
	}
	var lines []string
	for _, l := range w.Lines {
		lines = append(lines, strings.Join(l.Runs, ""))
	}
	return clean(append(lines, w.Cell...)...)
}

func clean(parts ...string) string {
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

type seriesXML struct {
	Order value `xml:"order"`
	Name  struct {
		Cell  []string `xml:"strRef>strCache>pt>v"`
		At    string   `xml:"strRef>f"`
		Plain string   `xml:"v"`
	} `xml:"tx"`
	Look   paint `xml:"spPr"`
	Points []struct {
		Index value `xml:"idx"`
		Look  paint `xml:"spPr"`
	} `xml:"dPt"`
	Categories source `xml:"cat"`
	Values     source `xml:"val"`
}

type source struct {
	Words     *cached   `xml:"strRef>strCache"`
	PlainWord *cached   `xml:"strLit"`
	Numbers   *cached   `xml:"numRef>numCache"`
	PlainNum  *cached   `xml:"numLit"`
	Levels    *struct{} `xml:"multiLvlStrRef"`
	WordsAt   string    `xml:"strRef>f"`
	NumbersAt string    `xml:"numRef>f"`
}

type cached struct {
	Format string `xml:"formatCode"`
	Count  struct {
		Value int `xml:"val,attr"`
	} `xml:"ptCount"`
	Points []kept `xml:"pt"`

	as format // for numbers from cells, which need no Format
}

type kept struct {
	Index  int    `xml:"idx,attr"`
	Format string `xml:"formatCode,attr"`
	Value  string `xml:"v"`
}

type paint struct {
	None  *struct{} `xml:"noFill"`
	Solid *ink      `xml:"solidFill"`
	Line  struct {
		None  *struct{} `xml:"noFill"`
		Solid *ink      `xml:"solidFill"`
	} `xml:"ln"`
}

type ink struct {
	RGB    *shade `xml:"srgbClr"`
	Scheme *shade `xml:"schemeClr"`
}

type shade struct {
	Name  string `xml:"val,attr"`
	Times *share `xml:"lumMod"`
	Plus  *share `xml:"lumOff"`
	Alpha *share `xml:"alpha"`
}

type share struct {
	Value float64 `xml:"val,attr"` // 100000 is all of it
}

func (s *share) or(usual float64) float64 {
	if s == nil {
		return usual
	}
	return min(max(s.Value/100_000, 0), 1)
}

// scheme gives a colour's place in the theme, in the order styles count.
var scheme = map[string]int{"lt1": 0, "bg1": 0, "dk1": 1, "tx1": 1, "lt2": 2, "bg2": 2, "dk2": 3, "tx2": 3,
	"accent1": 4, "accent2": 5, "accent3": 6, "accent4": 7, "accent5": 8, "accent6": 9}

// in is the colour as #rrggbb, empty when there is none to tell; clear is true
// when nothing of it is to be seen.
func (i *ink) in(theme []string) (color string, clear bool) {
	if i == nil {
		return "", false
	}
	from, c := i.RGB, colorRef{}
	if from != nil {
		c.RGB = from.Name
	} else if from = i.Scheme; from != nil {
		n, ok := scheme[from.Name]
		if !ok {
			return "", false
		}
		c.Theme = &n
	} else {
		return "", false
	}
	if color = c.in(theme); color == "" {
		return "", from.Alpha.or(1) == 0
	}
	out := "#"
	for n := 1; n < len(color); n += 2 {
		v, _ := strconv.ParseUint(color[n:n+2], 16, 8)
		out += fmt.Sprintf("%02x", int(math.Round(min(float64(v)*from.Times.or(1)+255*from.Plus.or(0), 255))))
	}
	return out, from.Alpha.or(1) == 0
}

// chart reads one chart, nil when it cannot be read.
func (t *tables) chart(part string) *chartXML {
	var in *chartXML
	if err := t.extra.read(part, func(data []byte) error {
		in = &chartXML{}
		return shallowXML(data).Decode(in)
	}); err != nil {
		return nil
	}
	return in
}

// drawn is the chart to be drawn. It is nil when that would not look as it does
// in the spreadsheet; the caller then counts it.
func (in *chartXML) drawn(theme []string) *Chart {
	var plot, across, up *plotXML
	dates := false
	for i := range in.Chart.Plot.Parts {
		p := &in.Chart.Plot.Parts[i]
		var into **plotXML
		switch name := p.XMLName.Local; {
		case strings.HasSuffix(name, "Chart"):
			into = &plot
		case name == "valAx":
			into = &up
		case name == "catAx", name == "dateAx":
			into, dates = &across, name == "dateAx"
		default:
			continue
		}
		if *into != nil {
			return nil // several kinds, or a second scale
		}
		*into = p
	}
	if plot == nil || len(plot.Series) == 0 || len(plot.Series) > maxSeries {
		return nil
	}
	slices.SortStableFunc(plot.Series, func(a, b seriesXML) int {
		x, _ := strconv.Atoi(a.Order.Value)
		y, _ := strconv.Atoi(b.Order.Value)
		return x - y
	})
	out := &Chart{Title: in.Chart.Title.text(), Series: []Series{}}
	switch plot.XMLName.Local {
	case "barChart":
		out.Kind = "column"
		if plot.Direction.Value == "bar" {
			out.Kind = "bar"
		}
	case "lineChart":
		out.Kind = "line"
	case "areaChart":
		out.Kind = "area"
	case "pieChart":
		out.Kind = "pie"
		plot.Series = plot.Series[:1] // the only one a pie shows
	default:
		return nil
	}
	if out.Kind != "pie" {
		if across == nil || up == nil || up.Scale.Log != nil || up.Scale.Order.Value == "maxMin" {
			return nil
		}
		out.CategoryTitle, out.ValueTitle = across.Title.text(), up.Title.text()
		// Bars start at the bottom, as every scale does.
		out.Backwards = (across.Scale.Order.Value == "maxMin") != (out.Kind == "bar")
		switch plot.Grouping.Value {
		case "stacked":
			out.Stack = "sum"
		case "percentStacked":
			out.Stack = "share"
		}
		var ok bool
		if out.Min, ok = up.Scale.Min.number(); !ok {
			return nil
		}
		if out.Max, ok = up.Scale.Max.number(); !ok || out.Min != nil && out.Max != nil && *out.Min >= *out.Max {
			return nil
		}
	}

	out.Percent = true
	long := 0
	for _, s := range plot.Series {
		values, as, ok := s.Values.numbers()
		if !ok || as == moment || as == elapsed {
			return nil
		}
		out.Percent = out.Percent && as == percent
		long = max(long, len(values))
		one := Series{Name: clean(append(s.Name.Cell, s.Name.Plain)...), Values: values}
		if !one.look(s, out.Kind, theme) {
			return nil
		}
		out.Series = append(out.Series, one)
	}
	if long == 0 || !out.fill(in.Chart.Blanks.Value, long) || !out.categories(plot.Series, long, in.Date1904.on(), dates) || !out.settle() {
		return nil
	}
	if out.Title == "" && len(out.Series) == 1 && !in.Chart.Untitle.on() {
		out.Title = out.Series[0].Name
	}
	return out
}

func (v *value) number() (*float64, bool) {
	if v == nil {
		return nil, true
	}
	x, err := strconv.ParseFloat(v.Value, 64)
	return &x, err == nil && math.Abs(x) < maxValue
}

// numbers are the values of a series. It is false when the file stores none.
func (s source) numbers() ([]*float64, format, bool) {
	c := s.Numbers
	if c == nil {
		c = s.PlainNum
	}
	if c == nil || c.Count.Value < 0 || c.Count.Value > maxLong {
		return nil, plain, false
	}
	out := make([]*float64, c.Count.Value)
	for _, p := range c.Points {
		if p.Index < 0 || p.Index >= len(out) {
			return nil, plain, false
		}
		x, err := strconv.ParseFloat(strings.TrimSpace(p.Value), 64)
		switch {
		case err != nil || math.IsNaN(x): // #N/A and the like: no value
			continue
		case math.Abs(x) >= maxValue:
			return nil, plain, false
		}
		out[p.Index] = &x
	}
	if c.as != plain {
		return out, c.as, true
	}
	return out, formatOf(c.Format), true
}

// look takes over a series' colours. It is false when they mean something that
// would come out wrong.
func (s *Series) look(from seriesXML, kind string, theme []string) bool {
	if kind == "line" {
		if from.Look.Line.None != nil {
			return false // only its markers are to be seen
		}
		s.Color, s.Hidden = from.Look.Line.Solid.in(theme)
		return true
	}
	s.Color, s.Hidden = from.Look.Solid.in(theme)
	s.Hidden = s.Hidden || from.Look.None != nil
	if kind == "area" {
		return true
	}
	colors := make([]string, len(s.Values))
	own := false
	for _, p := range from.Points {
		i, err := strconv.Atoi(p.Index.Value)
		if err != nil || i < 0 || i >= len(colors) {
			continue
		}
		color, clear := p.Look.Solid.in(theme)
		if clear || p.Look.None != nil {
			return false
		}
		colors[i], own = color, own || color != ""
	}
	if own {
		s.Colors = colors
	}
	return true
}

// fill makes all series equally long and puts zeros where the chart shows a
// missing value as one.
func (c *Chart) fill(blanks string, long int) bool {
	for i := range c.Series {
		s := &c.Series[i]
		s.Values = append(s.Values, make([]*float64, long-len(s.Values))...)
		if s.Colors != nil {
			s.Colors = append(s.Colors, make([]string, long-len(s.Colors))...)
		}
		if c.Kind != "line" && c.Kind != "area" {
			continue
		}
		for n, v := range s.Values {
			switch {
			case v != nil:
			case blanks == "zero", c.Kind == "area":
				s.Values[n] = new(float64)
			case blanks == "span":
				return false
			}
		}
	}
	return true
}

// categories names the values. Without names they are numbered, as in the
// spreadsheet. It is false when the names say more than one line can.
func (c *Chart) categories(series []seriesXML, long int, from1904, dates bool) bool {
	c.Categories = make([]string, long)
	for i := range c.Categories {
		c.Categories[i] = strconv.Itoa(i + 1)
	}
	for _, s := range series {
		in, numbers := s.Categories.Words, false
		if in == nil {
			in = s.Categories.PlainWord
		}
		if in == nil {
			in, numbers = s.Categories.Numbers, true
		}
		if in == nil {
			in = s.Categories.PlainNum
		}
		if s.Categories.Levels != nil {
			return false
		}
		if in == nil {
			continue
		}
		clear(c.Categories)
		var places []float64
		for _, p := range in.Points {
			if p.Index < 0 || p.Index >= long {
				continue
			}
			text := clean(p.Value)
			if x, err := strconv.ParseFloat(text, 64); numbers && err == nil {
				places = append(places, x)
				as := formatOf(in.Format)
				if p.Format != "" {
					as = formatOf(p.Format)
				}
				if from1904 && as == moment && x >= 1 {
					x += 1462
				}
				if shown := as.show(x); shown != "" {
					text = shown
				}
			}
			c.Categories[p.Index] = text
		}
		return !dates || len(places) == long && even(places)
	}
	return !dates
}

// even tells whether dates go up in steps as alike as months are. An axis of
// dates leaves room for the days between them, which a page does not.
func even(days []float64) bool {
	least, most := math.Inf(1), 0.0
	for i := 1; i < len(days); i++ {
		step := days[i] - days[i-1]
		if step <= 0 {
			return false
		}
		least, most = min(least, step), max(most, step)
	}
	return len(days) < 2 || most <= least*1.2
}

// settle makes sure that there is something to see, and that a page can tell
// the series apart: with the file's colours for all, or its own for a few.
func (c *Chart) settle() bool {
	if c.Kind == "pie" {
		s := &c.Series[0]
		sum := 0.0
		for _, v := range s.Values {
			if v != nil && *v < 0 {
				return false
			}
			if v != nil {
				sum += *v
			}
		}
		if s.Color = ""; slices.Contains(s.Colors, "") {
			s.Colors = nil
		}
		return sum > 0 && !s.Hidden && (s.Colors != nil || len(s.Values) <= ownColors)
	}
	seen, colored := 0, 0
	for _, s := range c.Series {
		if s.Hidden {
			continue
		}
		if seen++; s.Color != "" {
			colored++
		}
	}
	if seen > 0 && colored < seen {
		for i := range c.Series {
			c.Series[i].Color = ""
		}
		return seen <= ownColors
	}
	return seen > 0
}
