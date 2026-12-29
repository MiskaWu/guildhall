package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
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
//   - Every Grant or Revoke that changes the state increments Epoch. A source's
//     Capture and Missing carry the epoch the work was scheduled under and are
//     refused with ErrDenied unless the document is granted and that epoch is
//     current.
//   - A Capture records a Sharing (who shared it, where, when, for which group)
//     pinned to the version it captured. Content identical to the latest
//     version (bytes, title and author) adds no version and the sharing pins
//     the latest one; content identical to an older version adds a new
//     version. For Upload, "the latest version" is the highest version the
//     uploader can open (the latest of all for administrators), so a receipt
//     never tells an uploader whether a version they cannot open has the same
//     content. An identical sharing (every field but Recorded) is recorded once.
//   - The library sets Sharing.RecordedBy, whatever the caller put there: the
//     viewer for Upload, Change.Recorder for Apply. SharedBy is what the
//     caller says about who originally shared it; RecordedBy is who recorded it.
//   - SharedBy can be corrected afterwards (SetSharedBy) by the person who
//     recorded the sharing and by administrators, while they see it. Nothing
//     else changes, RecordedBy, Recorded and Checked included. A sharing the
//     viewer does not see and one that does not exist, or no longer does under
//     that ID because somebody corrected it first, are ErrNotFound alike; one
//     they see but did not record is ErrForbidden; a blank name is ErrInvalid.
//     A sharing that a correction makes identical to another one is merged
//     into it, and the earlier Recorded stays.
//   - A viewer sees a sharing when the document is granted and the sharing's
//     group is one of the viewer's groups; administrators see every sharing of
//     a granted document. A viewer can open exactly the versions pinned by the
//     sharings they see; Latest is the highest of them. Version numbers count
//     every version of the document, so a gap tells a viewer that versions
//     shared with other groups exist; this is accepted.
//   - A logged-in viewer uploads with Upload, never Apply; an empty
//     Viewer.Subject is ErrInvalid. The sharing's group must be one of the
//     viewer's groups (any group for administrators), else ErrForbidden.
//     Uploading to an existing document requires that the viewer sees it
//     (administrators see every granted document); a document that does not
//     exist, is revoked or is not visible is ErrNotFound alike, and nothing
//     changes. Uploading without a document ID creates a new document,
//     granted and captured in one step, whose ID the library assigns.
//   - A connector that captures because a person asked it to (the Discord bot)
//     acts for that person: it calls Upload with that person's Viewer, never
//     Apply and never an identity of its own, so every rule of Upload holds and
//     RecordedBy is the person. The Viewer, groups included, must have been
//     confirmed with the identity provider for this request; when it cannot be
//     confirmed, nothing is captured and nothing about any document is told.
//   - Search matches one sharing at a time: the filters apply to that sharing
//     and the terms to the version that sharing pinned, never to another
//     sharing or to a later version. It returns at most Query.Limit documents.
//   - Missing marks that the source reported the document gone; the last
//     successful copy stays readable. Restored marks that the document was
//     granted again after a revoke while it had versions, so its retained
//     history awaits reconfirmation. A successful Capture clears both.
//   - Checked is the time of the last successful Capture or Missing.
//     Missing, Restored and Checked describe the document as a whole and are
//     the same for every viewer who sees it, so they reveal when the source
//     was last captured or reported for any group; this is accepted.
//   - Open and Raw report ErrNotFound alike for a document or version that does
//     not exist and for one the viewer may not see, and return nothing else. A
//     malformed document ID is ErrNotFound there and ErrInvalid in writes.
//     Search, Open and Raw never return ErrForbidden.
//   - A sharing's Source is one of Sources(), else ErrInvalid; a Query.Source
//     must be empty or one of them, compared case-insensitively.
//   - Every string in a Change, Upload or Query must be valid UTF-8 without NUL
//     characters, else ErrInvalid. Malformed input is ErrInvalid before any
//     other check, and nothing changes.

// Action is the kind of a Change.
type Action string

const (
	Grant   Action = "grant"
	Revoke  Action = "revoke"
	Capture Action = "capture"
	Missing Action = "missing"
)

const (
	// MaxText bounds the searchable text of one version, in bytes.
	MaxText = 24 << 20
	// MaxResults bounds the documents one search returns.
	MaxResults = 100
)

var (
	// ErrNotFound: the document or version does not exist or is not visible to the viewer.
	ErrNotFound = errors.New("not found")
	// ErrForbidden: the viewer may not do this whatever the document, e.g. upload for a group they are not in.
	ErrForbidden = errors.New("forbidden")
	// ErrConflict: a Repository.Save lost a race with another writer.
	ErrConflict = errors.New("concurrent update")
	// ErrInvalid wraps every rejection of a malformed Change, Upload or Query.
	ErrInvalid = errors.New("invalid input")
)

// ErrDenied (declared in library.go) refuses a source's Capture or Missing
// whose document is not granted or whose epoch is stale.

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~:-]{0,199}$`)

// ValidID reports whether id is a well-formed document ID. It is the only
// definition; the API contract repeats it as DocID.
func ValidID(id string) bool { return idPattern.MatchString(id) }

var sources = []string{"discord", "nas", "drive", "other"}

// Sources lists the places a document can have been shared, in this order. It
// is the only definition; the API contract repeats it as Source. other is for
// places Guildhall does not capture from.
func Sources() []string { return append([]string(nil), sources...) }

// ValidSource reports whether s is one of Sources(), exactly.
func ValidSource(s string) bool {
	for _, o := range sources {
		if s == o {
			return true
		}
	}
	return false
}

// Change is one event a source reports about a document: the command line and,
// later, synchronization. People use Upload.
type Change struct {
	Doc    string
	Action Action
	// Epoch is required for Capture and Missing: the grant epoch the work was scheduled under.
	Epoch uint64
	// At is when the event is applied; it becomes Checked, Recorded and Captured.
	At time.Time

	// Capture only. Title, Raw, Sharing.Group, a valid Sharing.Source, a valid
	// Sharing.SharedOn and Recorder.Subject are required; violations wrap
	// ErrInvalid.
	Title, Author, Name string
	Raw                 []byte // original bytes, at most MaxBytes
	Text                string // searchable text extracted from Raw, at most MaxText
	Sharing             Sharing
	// Recorder is who records this capture on the source's side, e.g. the
	// command line's operator. A connector acting for a person uses Upload.
	Recorder Recorder
}

// Recorder is who recorded a sharing.
type Recorder struct {
	Subject string // stable ID: the login subject, or a source's own identity
	Name    string // display name at the time of recording
}

// Upload is a capture made by a logged-in viewer. Fields mean what they mean
// in Change; Doc is an existing document, or empty to create one.
type Upload struct {
	Doc                 string
	At                  time.Time
	Title, Author, Name string
	Raw                 []byte
	Text                string
	Sharing             Sharing
}

// Receipt tells an uploader where their sharing landed.
type Receipt struct {
	Doc     string
	Version int  // the version the sharing pinned
	Created bool // a new version was stored
}

// Sharing is one occasion on which a document was shared.
type Sharing struct {
	Group      string // audience: only members of this group (and administrators) see it
	Source     string // where it was shared: one of Sources()
	Channel    string
	SharedBy   string // who originally shared it, as the recorder states
	SharedOn   string // YYYY-MM-DD
	URL        string
	Version    int       // set by the library: the version this sharing pinned
	Recorded   time.Time // set by the library: when this sharing was first recorded
	RecordedBy Recorder  // set by the library: who recorded it
}

// ID names s among the sharings of its document. It is derived from every field
// but Recorded, which is what makes two sharings identical, so it is unique in
// a document and changes when SharedBy is corrected: a correction based on an
// outdated page finds nothing instead of overwriting the newer one.
func (s Sharing) ID() string {
	// A JSON array keeps the boundaries between fields; strings and a number always encode.
	b, _ := json.Marshal([]any{s.Group, s.Source, s.Channel, s.SharedBy, s.SharedOn, s.URL, s.Version, s.RecordedBy.Subject, s.RecordedBy.Name})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// Version is one retained copy of a document.
type Version struct {
	N        int    // 1-based
	Digest   string // lowercase hex SHA-256 of the original bytes
	Title    string
	Author   string
	Name     string // original file name
	Text     string // empty when loaded by Repository.Load; see Repository.Text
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
	Name    string // display name; recorded as RecordedBy.Name, never used for access
	Groups  []string
	Admin   bool
}

// Query selects sharings. Empty fields do not filter.
type Query struct {
	Terms    string // whitespace-separated; every term must occur, case-insensitive, in the pinned version's document ID, title, author, name or text
	Source   string // equal, case-insensitive
	Channel  string // equal, case-insensitive
	SharedBy string // equal, case-insensitive
	URL      string // equal, exactly
	From, To string // YYYY-MM-DD, inclusive bounds on SharedOn
	Limit    int    // documents to return; 0 or more than MaxResults means MaxResults
}

// Results is one page of search results.
type Results struct {
	Docs      []Result // the first Limit matching documents, ordered by Doc
	Truncated bool     // more documents matched
}

// Result is one document with the sharings that matched.
type Result struct {
	Doc      string
	Latest   int // highest version this viewer can open
	Missing  bool
	Restored bool
	Checked  time.Time
	// Matches are ordered by SharedOn descending, then Version descending, then
	// Group, Source, Channel, SharedBy, URL and RecordedBy.Subject ascending.
	Matches []Match
}

// Match is one sharing that satisfied the query.
type Match struct {
	Sharing Sharing
	Title   string // of the pinned version
	Author  string // of the pinned version
	// Snippet is at most 96 characters of the pinned version's text with
	// whitespace collapsed, starting up to 24 characters before the first
	// occurrence of the first term (in query order) found in the text, or at
	// the start when no term occurs in the text.
	Snippet string
	// Sheet and Cell ("甘特圖", "B3") say where in a spreadsheet that first
	// occurrence is. Both are empty for other files and when there is none.
	Sheet, Cell string
	// Page is the slide that occurrence is on, from 1 in show order; 0 for
	// other files and when there is none.
	Page int
}

// Page is what a viewer gets when opening a document.
type Page struct {
	Doc      string
	Version  Version   // the opened version with its Text, Raw nil
	Versions []int     // versions this viewer can open, ascending
	Sharings []Sharing // sharings this viewer sees, in Match order
	Missing  bool
	Restored bool
	Checked  time.Time
}

// Library is what the HTTP API and the command line use.
type Library interface {
	// Apply records a source's change. It re-reads and retries when the
	// repository reports ErrConflict.
	Apply(ctx context.Context, c Change) error
	// Upload records a viewer's capture; see the rules above. It reads the
	// current epoch itself, in the same attempt that saves.
	Upload(ctx context.Context, v Viewer, u Upload) (Receipt, error)
	// SetAccess grants or revokes an existing document. Only administrators
	// may (ErrForbidden); a document that was never stored is ErrNotFound. A
	// revoked document can be granted again by ID.
	SetAccess(ctx context.Context, v Viewer, doc string, allowed bool) error
	// SetSharedBy corrects who originally shared one sharing (a Sharing.ID of
	// doc); see the rules above. Repeating the current name changes nothing.
	SetSharedBy(ctx context.Context, v Viewer, doc, sharing, name string) error
	Search(ctx context.Context, v Viewer, q Query) (Results, error)
	// Open returns the given version, or Latest when version is 0.
	Open(ctx context.Context, v Viewer, doc string, version int) (Page, error)
	// Raw returns a version the viewer can open (0 means Latest): its metadata,
	// with Text empty and Raw nil, and its original bytes. It checks visibility
	// again after reading the bytes, so a revoke saved before Raw returns is
	// honored.
	Raw(ctx context.Context, v Viewer, doc string, version int) (Version, []byte, error)
}

// Repository stores documents; it holds no rules.
type Repository interface {
	// Load returns the stored document without version texts or bytes. A
	// document never saved comes back with ID set, Rev 0 and nothing else.
	Load(ctx context.Context, id string) (Document, error)
	// Text returns the stored text of version n.
	Text(ctx context.Context, id string, n int) (string, error)
	// Save stores d only if the stored Rev still equals d.Rev, then makes the
	// stored Rev d.Rev+1; otherwise it returns ErrConflict and stores nothing.
	// Rev 0 therefore creates a document and fails if one exists. Versions
	// whose Raw is non-nil are new: their text and bytes are stored too.
	Save(ctx context.Context, d Document) error
	// Candidates returns, in ascending ID order, at most limit stored
	// documents whose ID sorts after `after` (byte order), with Raw nil and
	// Text loaded for every version pinned by a sharing v sees; other
	// versions' Text may be empty, so search cost follows what v can read.
	// Every document holding a match for q visible to v whose ID lies after
	// `after` and up to the last returned ID is among them; when fewer than
	// limit are returned, that holds for every ID after `after`. Extra
	// documents are allowed.
	Candidates(ctx context.Context, v Viewer, q Query, after string, limit int) ([]Document, error)
	// Raw returns the stored bytes of version n.
	Raw(ctx context.Context, id string, n int) ([]byte, error)
}
