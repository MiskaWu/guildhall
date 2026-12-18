package main

import (
	"bytes"
	"context"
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

// The command line acts as an administrator: it sees every group.
var operator = knowledge.Viewer{Subject: "operator", Admin: true}

// storeFormat tags the local file, so a file from an older layout is refused
// instead of being read as an empty catalog.
const storeFormat = 3

// store is the private local file: the changes the library accepted, in order.
// Replaying them through the library rebuilds the catalog, rules included.
type store struct {
	Format  int
	Changes []knowledge.Change
}

// event is one line of a reviewed manifest.
type event struct {
	ID, Action                                                       string
	Epoch                                                            uint64
	Title, Author, Group, Source, SharedBy, Channel, Date, URL, File string
}

func main() {
	db := flag.String("db", ".local/catalog.json", "private local catalog")
	flag.Parse()
	if err := run(*db, flag.Args(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func load(path string) (*store, error) {
	st := &store{Format: storeFormat}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err = dec.Decode(st); err != nil || st.Format != storeFormat {
		return nil, errors.New("invalid local catalog")
	}
	return st, nil
}

func run(db string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: guildhall [-db path] apply -recorder-subject ID [-recorder-name NAME] manifest.json | search [filters] | read id [version] | export id version newfile")
	}
	ctx := context.Background()
	st, err := load(db)
	if err != nil {
		return err
	}
	lib := knowledge.NewLibrary(knowledge.NewMemoryRepository())
	for i, c := range st.Changes {
		if err = lib.Apply(ctx, c); err != nil {
			return fmt.Errorf("invalid local catalog: change %d: %w", i+1, err)
		}
	}
	switch args[0] {
	case "apply":
		set := flag.NewFlagSet("apply", flag.ContinueOnError)
		var rec knowledge.Recorder
		set.StringVar(&rec.Subject, "recorder-subject", "", "who records this batch (required): a stable ID")
		set.StringVar(&rec.Name, "recorder-name", "", "display name of the recorder")
		if err = set.Parse(args[1:]); err != nil {
			return err
		}
		if set.NArg() != 1 {
			return errors.New("usage: apply -recorder-subject ID [-recorder-name NAME] manifest.json")
		}
		if rec.Subject == "" {
			return fmt.Errorf("%w: apply needs -recorder-subject: every capture records who recorded it", knowledge.ErrInvalid)
		}
		// The catalog is rewritten only when the whole batch is accepted.
		if err = apply(ctx, lib, st, set.Arg(0), rec); err != nil {
			return err
		}
		if err = save(db, st); err != nil {
			return err
		}
		fmt.Fprintln(out, "batch saved")
		return nil
	case "search":
		set := flag.NewFlagSet("search", flag.ContinueOnError)
		var q knowledge.Query
		set.StringVar(&q.Terms, "q", "", "all terms")
		set.StringVar(&q.SharedBy, "by", "", "sharer")
		set.StringVar(&q.Channel, "channel", "", "channel")
		set.StringVar(&q.Source, "source", "", "source")
		set.StringVar(&q.From, "from", "", "YYYY-MM-DD")
		set.StringVar(&q.To, "to", "", "YYYY-MM-DD")
		set.IntVar(&q.Limit, "limit", 0, "documents to return (0 = at most 100)")
		if err = set.Parse(args[1:]); err != nil {
			return err
		}
		if set.NArg() != 0 {
			return errors.New("use -q for query")
		}
		results, err := lib.Search(ctx, operator, q)
		if err != nil {
			return err
		}
		if results.Docs == nil {
			results.Docs = []knowledge.Result{}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(results)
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
		if !export {
			page, err := lib.Open(ctx, operator, args[1], n)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, page.Version.Text)
			return err
		}
		_, raw, err := lib.Raw(ctx, operator, args[1], n)
		if err != nil {
			return err
		}
		file, err := os.OpenFile(args[3], os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(raw)
		closeErr := file.Close()
		return errors.Join(err, closeErr)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// Only import manifests reviewed by the operator. Paths stay under their directory.
func apply(ctx context.Context, lib knowledge.Library, st *store, path string, rec knowledge.Recorder) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	dec.DisallowUnknownFields()
	var events []event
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
		c := knowledge.Change{Doc: e.ID, Action: knowledge.Action(e.Action), Epoch: e.Epoch, At: time.Now().UTC(), Recorder: rec}
		if c.Action == knowledge.Capture {
			v, err := readSource(root, e.File)
			if err != nil {
				return fmt.Errorf("event %d: %w", i+1, err)
			}
			c.Title, c.Author, c.Name, c.Raw, c.Text = e.Title, e.Author, v.Name, v.Raw, v.Text
			c.Sharing = knowledge.Sharing{Group: e.Group, Source: e.Source, Channel: e.Channel,
				SharedBy: e.SharedBy, SharedOn: e.Date, URL: e.URL}
		}
		if err = lib.Apply(ctx, c); err != nil {
			return fmt.Errorf("event %d: %w", i+1, err)
		}
		st.Changes = append(st.Changes, c)
	}
	return nil
}

func readSource(root *os.Root, name string) (knowledge.Version, error) {
	f, err := root.Open(name)
	if err != nil {
		return knowledge.Version{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return knowledge.Version{}, errors.New("expected a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, knowledge.MaxBytes+1))
	if err != nil {
		return knowledge.Version{}, err
	}
	return knowledge.Extract(name, raw)
}

func save(path string, st *store) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "guildhall-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(st)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(f.Name(), path)
}
