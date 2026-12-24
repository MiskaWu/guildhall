package tracker

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The module can be moved out as long as neither side imports the other: it
// knows nothing of this program, and the knowledge module nothing of it.
func TestModuleBoundary(t *testing.T) {
	imports := func(dir string) (out []string) {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, i := range f.Imports {
				p, _ := strconv.Unquote(i.Path.Value)
				out = append(out, p)
			}
			return nil
		})
		if err != nil || len(out) == 0 {
			t.Fatalf("%s: %d imports, %v", dir, len(out), err)
		}
		return out
	}
	for _, p := range imports(".") {
		if strings.HasPrefix(p, "guildhall/") && !strings.HasPrefix(p, "guildhall/internal/tracker") {
			t.Errorf("internal/tracker imports %s", p)
		}
	}
	for _, p := range imports("../knowledge") {
		if strings.HasPrefix(p, "guildhall/internal/tracker") {
			t.Errorf("internal/knowledge imports %s", p)
		}
	}
}

func TestEveryFieldHasItsOwnValue(t *testing.T) {
	var v Values
	for _, f := range Fields() {
		v.Set(f, string(f))
	}
	for _, f := range Fields() {
		if v.Get(f) != string(f) {
			t.Errorf("%s holds %q", f, v.Get(f))
		}
	}
	if !slices.Contains(FieldsOf(Bug), Steps) || slices.Contains(FieldsOf(Task), Steps) || !slices.Contains(FieldsOf(Task), Acceptance) {
		t.Errorf("fields of a bug %v, of a task %v", FieldsOf(Bug), FieldsOf(Task))
	}
}

func TestErrorsWithDetailsAreTheirReason(t *testing.T) {
	var err error = &MissingError{[]Need{Need(Rank), Note}}
	if !errors.Is(err, ErrMissing) || errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "rank, note") {
		t.Errorf("%v", err)
	}
	err = &InvalidError{[]Field{Due}}
	if !errors.Is(err, ErrInvalid) || errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "due") {
		t.Errorf("%v", err)
	}
}

func TestDefaultFlowIsRead(t *testing.T) {
	f := DefaultFlow().file
	if len(f.Kinds) != len(Kinds()) || f.Kinds[Improvement].SameAs != Task || len(f.Kinds[Bug].States) == 0 {
		t.Errorf("read as %+v", f)
	}
	for _, bad := range []string{``, `{}`, `{"kinds": {"bug": {}, "task": {}}}`, `{"kinds": {"bug": {"nmae": ""}, "task": {}, "improvement": {}}}`, string(defaultFlow) + `{}`} {
		if _, err := ParseFlow([]byte(bad)); err == nil {
			t.Errorf("%.40q was accepted", bad)
		}
	}
}
