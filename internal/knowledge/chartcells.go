package knowledge

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

// Some programs write a chart without the numbers it shows, only where they
// stand. Those cells hold their stored results like all others, so they are
// read from there; formulas are not worked out for this either.

// stretch is a run of cells in one row or one column.
type stretch struct {
	sheet    string
	row, col int
	n        int
	down     bool
}

func (s stretch) at(i int) spotted {
	if s.down {
		return spotted{s.row + i, s.col}
	}
	return spotted{s.row, s.col + i}
}

type spotted struct{ row, col int }

var stretchRef = regexp.MustCompile(`^(?:'((?:[^']|'')+)'|([^'!(),:]+))!\$?([A-Z]{1,3})\$?([0-9]{1,7})(?::\$?([A-Z]{1,3})\$?([0-9]{1,7}))?$`)

// stretchOf reads "'排程 2'!$B$2:$B$9". It is false for a block of cells and
// for anything more involved.
func stretchOf(ref string) (stretch, bool) {
	m := stretchRef.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return stretch{}, false
	}
	row, col, ok := cellAt(m[3] + m[4])
	toRow, toCol := row, col
	if ok && m[5] != "" {
		toRow, toCol, ok = cellAt(m[5] + m[6])
	}
	if !ok || toRow < row || toCol < col || toRow > row && toCol > col {
		return stretch{}, false
	}
	s := stretch{sheet: tabName(strings.ReplaceAll(m[1], "''", "'") + m[2]), row: row, col: col, n: toCol - col + 1}
	if toRow > row {
		s.n, s.down = toRow-row+1, true
	}
	return s, s.n <= maxLong
}

// lender hands out the cells that charts point to.
type lender struct {
	left   int // how many cells may still be asked for
	sheets map[string]*lent
}

type lent struct {
	cells      map[spotted]*rawCell // nil until the sheet has been read
	rows, cols map[int]bool         // hidden ones
}

// ask notes what a chart needs. It is false when the chart keeps too little,
// and does not say where the rest is either.
func (l *lender) ask(in *chartXML) bool {
	want := func(kept bool, ref string) bool {
		if kept {
			return true
		}
		s, ok := stretchOf(ref)
		if l.left -= s.n; !ok || l.left < 0 {
			return false
		}
		if l.sheets[s.sheet] == nil {
			l.sheets[s.sheet] = &lent{map[spotted]*rawCell{}, map[int]bool{}, map[int]bool{}}
		}
		for i := range s.n {
			l.sheets[s.sheet].cells[s.at(i)] = nil
		}
		return true
	}
	for i := range in.Chart.Plot.Parts {
		for _, s := range in.Chart.Plot.Parts[i].Series {
			if !want(s.Values.kept(), s.Values.NumbersAt) ||
				!want(s.Categories.kept() || s.Categories.ref() == "", s.Categories.ref()) ||
				!want(len(s.Name.Cell) > 0 || s.Name.At == "", s.Name.At) {
				return false
			}
		}
	}
	return true
}

func (s source) ref() string { return s.WordsAt + s.NumbersAt }

func (s source) kept() bool {
	for _, c := range []*cached{s.Words, s.PlainWord, s.Numbers, s.PlainNum} {
		if c != nil && (c.Count.Value > 0 || len(c.Points) > 0) {
			return true
		}
	}
	return s.Levels != nil
}

// fetch reads the cells that were asked for.
func (l *lender) fetch(b *book) error {
	for _, ref := range b.sheets {
		sheet := l.sheets[ref.name]
		if sheet == nil {
			continue
		}
		row := 0
		if err := b.read(ref.part, func(data []byte) error {
			return b.cells.each(data, func(c rawCell) error {
				at := spotted{c.row, c.col}
				if _, wanted := sheet.cells[at]; wanted {
					sheet.cells[at] = &c
				}
				return nil
			}, func(e xml.StartElement) {
				number := func(name string) int { n, _ := strconv.Atoi(attrOf(e, name)); return n }
				hidden := isOn(attrOf(e, "hidden"))
				switch e.Name.Local {
				case "row":
					row++
					if n := number("r"); n > 0 {
						row = n
					}
					sheet.rows[row] = hidden
				case "col":
					for c := max(number("min"), 1); hidden && c <= min(number("max"), maxCol); c++ {
						sheet.cols[c-1] = true
					}
				}
			})
		}); err != nil {
			return err
		}
	}
	return nil
}

// lend gives a chart what it asked for, as if the file had kept it there.
func (l *lender) lend(in *chartXML, formats []format) {
	shown := in.Chart.Visible == nil || in.Chart.Visible.on() // hidden rows are not in the chart
	cells := func(ref string) []*rawCell {
		s, _ := stretchOf(ref)
		sheet := l.sheets[s.sheet]
		if sheet == nil {
			return nil
		}
		var out []*rawCell
		for i := range s.n {
			if at := s.at(i); !shown || !(s.down && sheet.rows[at.row] || !s.down && sheet.cols[at.col]) {
				out = append(out, sheet.cells[at])
			}
		}
		return out
	}
	for i := range in.Chart.Plot.Parts {
		series := in.Chart.Plot.Parts[i].Series
		used := 0 // rows after the last one with a name or a number are not in the chart
		var lent []*cached
		for n := range series {
			s := &series[n]
			if len(s.Name.Cell) == 0 && s.Name.At != "" {
				if c := cells(s.Name.At); len(c) > 0 && c[0] != nil {
					s.Name.Cell = []string{c[0].text}
				}
			}
			if !s.Categories.kept() && s.Categories.ref() != "" {
				names := &cached{}
				for i, c := range cells(s.Categories.ref()) {
					if names.Count.Value++; c != nil && c.text != "" {
						names.Points = append(names.Points, kept{Index: i, Value: c.text})
						used = max(used, i+1)
					}
				}
				s.Categories.Words, lent = names, append(lent, names)
			}
			if !s.Values.kept() {
				numbers := &cached{}
				for i, c := range cells(s.Values.NumbersAt) {
					if numbers.Count.Value++; c != nil && (c.kind == "" || c.kind == "n") && c.value != "" {
						numbers.Points = append(numbers.Points, kept{Index: i, Value: c.value})
						used = max(used, i+1)
						if style, err := strconv.Atoi(c.style); err == nil && style >= 0 && style < len(formats) && len(numbers.Points) == 1 {
							numbers.as = formats[style]
						}
					}
				}
				s.Values.Numbers, lent = numbers, append(lent, numbers)
			}
		}
		for _, c := range lent {
			c.Count.Value = min(c.Count.Value, used)
		}
	}
}
