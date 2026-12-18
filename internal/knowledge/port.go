package knowledge

import (
	"context"
	"errors"
	"time"
)

// This file is the M1 contract of the Knowledge module. The package
// internal/knowledge/knowledgetest checks any Library against an independent
// model of these rules; implementations must not change this file.
//
// Rules
//
//   - A document is invisible to everyone until it is granted. Revoke hides the
//     document, its titles, snippets and every version from everyone,
//     administrators included. Captured bytes are retained.
//   - Every Grant or Revoke that changes the state increments Epoch. Capture
//     and Missing carry the epoch the work was scheduled under and are refused
//     with ErrDenied unless the document is granted and that epoch is current.
//   - A Capture records a Sharing (who shared it, where, when, for which group)
//     pinned to the version it captured. Content identical to the latest
//     version (bytes, title and author) adds no version and the sharing pins
//     the latest one; content identical to an older version adds a new
//     version. An identical sharing (every field but Recorded) is recorded once.
//   - A viewer sees a sharing when the document is granted and the sharing's
//     group is one of the viewer's groups; administrators see every sharing of
//     a granted document. A viewer can open exactly the versions pinned by the
//     sharings they see; Latest is the highest of them.
//   - Search matches one sharing at a time: the filters apply to that sharing
//     and the terms to the version that sharing pinned, never to another
//     sharing or to a later version.
//   - Missing marks that the source reported the document gone; the last
//     successful copy stays readable. Restored marks that the document was
//     granted again after a revoke while it had versions, so its retained
//     history awaits reconfirmation. A successful Capture clears both.
//   - Checked is the time of the last successful Capture or Missing.
//   - Open and Raw report ErrNotFound alike for a document or version that does
//     not exist and for one the viewer may not see, and return nothing else.

// Action is the kind of a Change.
type Action string

const (
	Grant   Action = "grant"
	Revoke  Action = "revoke"
	Capture Action = "capture"
	Missing Action = "missing"
)

var (
	// ErrNotFound: the document or version does not exist or is not visible to the viewer.
	ErrNotFound = errors.New("not found")
	// ErrConflict: a Repository.Save lost a race with another writer.
	ErrConflict = errors.New("concurrent update")
	// ErrInvalid wraps every rejection of a malformed Change or Query.
	ErrInvalid = errors.New("invalid input")
)

// ErrDenied (declared in catalog.go until M1 lands) refuses a Capture or
// Missing whose document is not granted or whose epoch is stale.

// Change is one event applied to a document.
type Change struct {
	Doc    string
	Action Action
	// Epoch is required for Capture and Missing: the grant epoch the work was scheduled under.
	Epoch uint64
	// At is when the event is applied; it becomes Checked, Recorded and Captured.
	At time.Time

	// Capture only. Title, Raw, Sharing.Group, Sharing.Source and a valid
	// Sharing.SharedOn are required; violations wrap ErrInvalid.
	Title, Author, Name string
	Raw                 []byte // original bytes, at most MaxBytes
	Text                string // searchable text extracted from Raw
	Sharing             Sharing
}

// Sharing is one occasion on which a document was shared.
type Sharing struct {
	Group    string // audience: only members of this group (and administrators) see it
	Source   string // where it was shared, e.g. discord, nas, upload
	Channel  string
	SharedBy string
	SharedOn string // YYYY-MM-DD
	URL      string
	Version  int       // set by the library: the version this sharing pinned
	Recorded time.Time // set by the library: when this sharing was first recorded
}

// Version is one retained copy of a document.
type Version struct {
	N        int    // 1-based
	Digest   string // lowercase hex SHA-256 of the original bytes
	Title    string
	Author   string
	Name     string // original file name
	Text     string
	Captured time.Time
	// Raw is set only on a version that has not been saved yet; Repository.Load
	// leaves it nil. Use Library.Raw or Repository.Raw for the bytes.
	Raw []byte
}

// Document is the aggregate a Repository stores.
type Document struct {
	ID       string
	Rev      uint64 // storage revision for optimistic concurrency, managed by the Repository
	Epoch    uint64
	Allowed  bool
	Missing  bool
	Restored bool
	Checked  time.Time
	Versions []Version
	Sharings []Sharing
}

// Viewer is who is asking. Groups come from the login token.
type Viewer struct {
	Subject string
	Groups  []string
	Admin   bool
}

// Query selects sharings. Empty fields do not filter.
type Query struct {
	Terms    string // whitespace-separated; every term must occur, case-insensitive, in the pinned version's document ID, title, author, name or text
	Source   string // equal, case-insensitive
	Channel  string // equal, case-insensitive
	SharedBy string // equal, case-insensitive
	From, To string // YYYY-MM-DD, inclusive bounds on SharedOn
}

// Result is one document with the sharings that matched, ordered by Doc.
type Result struct {
	Doc      string
	Latest   int // highest version this viewer can open
	Missing  bool
	Restored bool
	Checked  time.Time
	// Matches are ordered by SharedOn descending, then Version descending, then
	// Group, Source, Channel, SharedBy and URL ascending.
	Matches []Match
}

// Match is one sharing that satisfied the query.
type Match struct {
	Sharing Sharing
	Title   string // of the pinned version
	Author  string // of the pinned version
	// Snippet is at most 96 characters of the pinned version's text with
	// whitespace collapsed, starting up to 24 characters before the first
	// occurrence of the first term found in the text (at the start otherwise).
	Snippet string
}

// Page is what a viewer gets when opening a document.
type Page struct {
	Doc      string
	Version  Version   // the opened version, Raw nil
	Versions []int     // versions this viewer can open, ascending
	Sharings []Sharing // sharings this viewer sees, in Match order
	Missing  bool
	Restored bool
	Checked  time.Time
}

// Library is what the HTTP API and the command line use.
type Library interface {
	// Apply records a change. It re-reads and retries when the repository reports ErrConflict.
	Apply(ctx context.Context, c Change) error
	Search(ctx context.Context, v Viewer, q Query) ([]Result, error)
	// Open returns the given version, or Latest when version is 0.
	Open(ctx context.Context, v Viewer, doc string, version int) (Page, error)
	// Raw returns the original bytes of a version the viewer can open; 0 means Latest, as in Open.
	Raw(ctx context.Context, v Viewer, doc string, version int) ([]byte, error)
}

// Repository stores documents; it holds no rules.
type Repository interface {
	// Load returns the stored document. A document never saved comes back with
	// ID set, Rev 0 and nothing else.
	Load(ctx context.Context, id string) (Document, error)
	// Save stores d only if the stored Rev still equals d.Rev, then makes the
	// stored Rev d.Rev+1; otherwise it returns ErrConflict and stores nothing.
	// Versions whose Raw is non-nil are new and their bytes are stored too.
	Save(ctx context.Context, d Document) error
	// Candidates returns every stored document that could hold a match for q
	// visible to v. It may return more, never fewer; Raw is not loaded.
	Candidates(ctx context.Context, v Viewer, q Query) ([]Document, error)
	// Raw returns the stored bytes of version n.
	Raw(ctx context.Context, id string, n int) ([]byte, error)
}
