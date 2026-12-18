package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"guildhall/internal/knowledge"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	db := flag.String("db", ".local/catalog.json", "private local catalog")
	flag.Parse()
	if err := run(*db, flag.Args(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(db string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: guildhall [-db path] apply manifest.json | search [filters] | read id [version] | export id version newfile")
	}
	c := knowledge.Catalog{}
	data, err := os.ReadFile(db)
	if err == nil {
		if err = json.Unmarshal(data, &c); err != nil || c == nil {
			return errors.New("invalid local catalog")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	switch args[0] {
	case "apply":
		if len(args) != 2 {
			return errors.New("expected manifest path")
		}
		if err = apply(c, args[1]); err != nil {
			return err
		}
		if err = save(db, c); err != nil {
			return err
		}
		fmt.Fprintln(out, "batch saved")
		return nil
	case "search":
		set := flag.NewFlagSet("search", flag.ContinueOnError)
		var f knowledge.Filter
		set.StringVar(&f.Q, "q", "", "all terms")
		set.StringVar(&f.SharedBy, "by", "", "sharer")
		set.StringVar(&f.Channel, "channel", "", "channel")
		set.StringVar(&f.Source, "source", "", "source")
		set.StringVar(&f.From, "from", "", "YYYY-MM-DD")
		set.StringVar(&f.To, "to", "", "YYYY-MM-DD")
		if err = set.Parse(args[1:]); err != nil {
			return err
		}
		if set.NArg() != 0 {
			return errors.New("use -q for query")
		}
		for _, date := range []string{f.From, f.To} {
			if date != "" {
				if _, err = time.Parse(time.DateOnly, date); err != nil {
					return err
				}
			}
		}
		if f.To != "" && f.From > f.To {
			return errors.New("invalid date interval")
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(c.Search(f))
	case "read", "export":
		export := args[0] == "export"
		if (export && len(args) != 4) || (!export && (len(args) < 2 || len(args) > 3)) {
			return errors.New("read id [version] | export id version newfile")
		}
		n := 0
		if len(args) > 2 {
			n, err = strconv.Atoi(args[2])
			if err != nil || n < 1 {
				return errors.New("version must be positive")
			}
		}
		v, ok := c.Read(args[1], n)
		if !ok {
			return knowledge.ErrDenied
		}
		if !export {
			_, err = fmt.Fprintln(out, v.Text)
			return err
		}
		file, err := os.OpenFile(args[3], os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(v.Raw)
		closeErr := file.Close()
		return errors.Join(err, closeErr)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// Only import manifests reviewed by the operator. Paths stay under their directory.
func apply(c knowledge.Catalog, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	dec.DisallowUnknownFields()
	var events []knowledge.Event
	if err = dec.Decode(&events); err != nil {
		return err
	}
	if len(events) == 0 || dec.Decode(new(any)) != io.EOF {
		return errors.New("expected one nonempty array")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	for i, e := range events {
		var v knowledge.Revision
		if e.Action == "capture" {
			if !c[e.ID].Allowed || e.Epoch != c[e.ID].Epoch {
				return knowledge.ErrDenied
			}
			f, err := root.Open(e.File)
			if err != nil {
				return err
			}
			info, statErr := f.Stat()
			if statErr != nil || !info.Mode().IsRegular() {
				f.Close()
				return errors.New("expected a regular file")
			}
			raw, err := io.ReadAll(io.LimitReader(f, knowledge.MaxBytes+1))
			f.Close()
			if err != nil {
				return err
			}
			v, err = knowledge.Extract(e.File, raw)
			if err != nil {
				return fmt.Errorf("event %d: %w", i+1, err)
			}
		}
		if err = c.Apply(e, v, time.Now()); err != nil {
			return fmt.Errorf("event %d: %w", i+1, err)
		}
	}
	return nil
}
func save(path string, c knowledge.Catalog) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "guildhall-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(c)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(f.Name(), path)
}
