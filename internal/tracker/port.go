// Package tracker is Team Tracker: bug reports and work items that move
// through a fixed flow and are finished only after somebody else checked them.
//
// It shares the program, the database and the login with the rest of
// Guildhall and nothing else: it never imports internal/knowledge, nor the
// other way round, so it can be moved out with its own folder and the tables
// whose names start with tracker_. The two refer to each other by URL.
package tracker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// This file is the contract of the module. The package
// internal/tracker/trackertest checks any Service against an independent
// model of these rules, and any Repository against one suite;
// implementations must not change this file. The numbers are those the plan
// (docs/tracker.md) and the tasks refer to.
//
// Who may use it
//
//  1. Members of the configured groups and administrators of the site. The
//     HTTP layer decides that, as it decides who is an administrator; to
//     everybody else, and on a site without the module, every path is 404.
//  2. A person's record is made at their first request: role member, or admin
//     for an administrator of the site. From then on the role changes only
//     through SetPerson. The account name follows the login; LastSeen is
//     accurate to the hour, so that reading does not write each time.
//     SetPerson is for role admin and for administrators of the site
//     (ErrForbidden); nobody can deactivate themselves (ErrForbidden). It adds
//     one to the person's Rev and names the Rev it was based on; if that is no
//     longer current it is ErrConflict and nothing changes. So it is when
//     whoever makes the change was changed at the same moment: two
//     administrators cannot deactivate each other.
//  3. Somebody who never logged in has no record and cannot be given a ticket.
//  4. A deactivated person gets ErrInactive from everything but Me. They
//     cannot be given a ticket; tickets they already have keep their name.
//     Leaving the configured groups deactivates nobody: until an administrator
//     does it, their tickets go on waiting for them (rule 20). LastSeen is
//     there to find them.
//  5. Everyone else sees every ticket.
//  6. Managers are the roles pm, producer and admin. Being an administrator
//     of the site does not make one a manager; the role does.
//
// Opening and changing tickets
//
//  7. A title is required. A bug starts waiting for QA to confirm it; one
//     opened by QA starts confirmed and therefore needs an assignee and a
//     rank. The flow file says so (initial, initialByRole). Opening a ticket
//     counts as moving it into its first state.
//  8. Only QA and managers set a bug's rank. Rank is how bad it is; priority
//     is how soon it is wanted.
//  9. The assignee and the reviewer are set by the reporter, the assignee and
//     managers. While a bug is waiting to be confirmed or for more
//     information (category todo with the turn at QA or the reporter), only QA
//     and managers set them.
//  10. Every other field is changed by the reporter, the assignee and
//     managers, and on a bug by QA as well.
//     Each kind has its own fields, see FieldsOf; nobody can set the others.
//     What can be filled in when opening a ticket is what its reporter could
//     change in the state it starts in, less fixedVersion.
//  11. Every edit carries a note saying why. An edit that changes nothing
//     succeeds and records nothing.
//  12. In a state of category review the assignee, acceptance and fixedVersion
//     cannot change; the ticket has to be sent back first. There only managers
//     change the reviewer, so that a ticket does not get stuck when its
//     reviewer leaves.
//  13. A closed ticket takes comments and its own actions, nothing else:
//     editing it, adding files to it and removing files from it are
//     ErrForbidden, also when it is closed at the same moment.
//  14. Nobody reviews their own work. The reviewer is never the assignee; this
//     is checked on the outcome of every opening, edit and action
//     (ErrSelfReview). From the action that takes a ticket to a state of
//     category review until it leaves that category, the reviewer is not
//     whoever did that action either, nor whoever was the assignee right
//     before it: who says the work is done, in their own name or for somebody
//     else, needs another person to agree. A ticket that is opened in such a
//     state was sent there by its reporter. The history says who it was.
//     A person must exist and be active when they are put on a ticket, and a
//     reviewer must have one of the kind's reviewerRoles, else the field is
//     invalid; people already on the ticket are not checked again.
//
// Moving tickets
//
//  15. Every state belongs to one of five categories. The program knows only
//     the categories; names, buttons, who may press them and what they need
//     are in the flow file.
//  16. Only an action of the flow moves a ticket. An action can bring fields:
//     they are applied first, then what the action needs is checked. A field
//     it brings must be one this person can change now, or one the action
//     needs.
//  17. Nothing is done without a review. An action into a state with outcome
//     done starts only from states of category review and belongs to the
//     reviewer alone. A flow file that says otherwise is refused at startup,
//     so changing the flow is no way around it; so is one that closes a state
//     open tickets are in, or opens one closed tickets are in.
//  18. The flow file is checked at startup: names are unique, every state can
//     be reached and can reach a closed one, and whoever's turn it is has an
//     action that leads out of the state. No ticket gets stuck when everybody
//     but the managers has left (rule 20): from every open state they can
//     still bring it to a closed one, by actions every managing role has or
//     those of an assignee or a reviewer they put on the ticket, as far as
//     rule 12 lets them. A state some ticket is in cannot be removed from the
//     file, only marked retired: no longer entered, but still left.
//  19. Entering a closed state records when; reopening clears it.
//
// Whose turn it is
//
//  20. Every open state says whose turn it is: the reporter, the assignee, the
//     reviewer, or all of QA. When that seat is empty, its person is
//     deactivated, or no active person has role qa, it is the turn of all
//     managers.
//  21. Home has three lists and a ticket is in at most one. Review: it is my
//     turn as the reviewer. Mine: it is my turn for any other reason.
//     Waiting: I am its reporter, assignee or reviewer and it is somebody
//     else's turn. The order is rank V, S, A, B, C, none; then priority high,
//     normal, low, none; then the earliest due date, none last; then the one
//     updated longest ago; then the lower number.
//
// Several people at once
//
//  22. Every edit and action adds one to Rev and names the Rev it was based
//     on; if that is no longer current it is ErrConflict and nothing changes.
//     Comments and files neither look at Rev nor change it.
//  23. Checks come in this order: ErrInactive, ErrNotFound, ErrConflict,
//     ErrUnavailable, ErrForbidden, ErrInvalid, ErrSelfReview, ErrMissing.
//     The first that fails is the answer, and nothing changes.
//  24. A ticket, its event and the notices are stored together or not at all,
//     and an error means not at all. Whoever opens a ticket can name the
//     request with a key; the same key from the same reporter again opens
//     nothing and answers with the ticket the first one opened. So an answer
//     that got lost can be asked for again.
//
// History, files and notices
//
//  25. History is only ever added to. Comments, edits, moves and files are all
//     in the one timeline; an edit, and a move that brought fields, records
//     each changed field before and after.
//  26. Text is plain text and keeps its line breaks. Every string given to a
//     Service has to be valid UTF-8 without NUL, which the database cannot
//     keep; a field that is not is invalid, and any other string is ErrInvalid.
//  27. A file's type is what its content says, never its name. Accepted are
//     FileTypes, up to MaxFileBytes each and MaxFiles on a ticket, removed
//     ones not counted. Its name loses control characters and those that turn
//     the direction of text, which can make it look like another type.
//     Whoever added a file and managers can remove it; then nobody can open it
//     any more, and its bytes are kept.
//  28. When a ticket moves, those whose turn it is now get a turn notice and
//     the other participants a watch notice; on a comment the participants get
//     a comment notice. Participants are the reporter, the assignee and the
//     reviewer. Whoever did it gets none, deactivated people get none, and
//     one event gives a person at most one: turn comes first.
//
// Time
//
//  29. Times are UTC in whole microseconds, which is what the database keeps.
//     Due is a date; people read it, and every time, in Asia/Taipei. Updated
//     is the time of the ticket's latest event of any kind.
//
// Home and the list, continued
//
//  30. On Home a ticket in a state of category review or returned comes with
//     its handoff: the note of the move that brought it there, on one line and
//     cut to MaxHandoff. It says what was delivered or what did not pass.
//  31. A ticket is unread to me while I have an unread notice of it. Opening
//     its page reads the notices of that ticket up to the latest event the
//     page showed; those of other tickets, and of what happened since, stay
//     unread.
//  32. A scope narrows the list to open tickets: all of them, those whose due
//     date is before today in Asia/Taipei (late), or those of rank V or S
//     (severe). It holds for a ticket found by its number, too. Counts says
//     how many tickets there are in each scope and in category review, of all
//     tickets, whatever else the list is narrowed to.
//  33. The list can be ordered by one of Sorts, up or down: kind, in the order
//     of Kinds; number; state, by category as in Categories, then kind, then
//     its place in the flow; assignee and reviewer, by name as in People;
//     priority, the most urgent first; due date. Tickets without a value come
//     last both ways, and those with the same one keep the usual order: the
//     latest Updated first, then the higher number. The order is that of the
//     whole list, not of one page.
//  34. The list can be narrowed to the open tickets one person holds, or Nobody,
//     as rule 52 counts them. Together with a category, or the scopes late and
//     soon (those due soon, rule 51), it finds as many as the team overview
//     says there are.
//
// Mentions, formatting and linked tickets
//
//  35. A comment and the note of an action can mention people. The text stays
//     what it is, "@" and a name; which part of it means whom is kept beside
//     it (Mention). So somebody with the same name, or with another name since,
//     is not taken for them, and an "@name" that was only typed is text. A
//     mention starts at an "@", stays on its line, overlaps no other and is of
//     an active person; a text has at most MaxMentions, in the order they are
//     in it. Anything else is ErrInvalid and names no field. It is shown with
//     the name the person has now.
//  36. Whoever is mentioned gets a mention notice, also if they do not take
//     part in the ticket, and in place of the comment or watch notice rule 28
//     would give them. A turn notice still comes first, and the rest of rule 28
//     holds: none for whoever wrote it or for deactivated people, and one for
//     each event however often it mentions them.
//  37. The marks people type to format a text (bold, lists, links, code,
//     quotes) are part of the plain text of rule 26. A Service neither reads
//     nor changes them; only the page that shows the text does.
//  38. Two tickets can be linked, and then each is linked to the other. Whoever
//     can change some field of a ticket can link it and take a link away
//     (ErrForbidden), so nobody can while it is closed, also when it is closed
//     at the same moment. Nothing is asked of the other ticket: it can be
//     closed, and somebody else's. A ticket is not linked to itself
//     (ErrInvalid). Linking twice, and taking away a link that is not there,
//     succeed and record nothing. Neither ticket can have more than MaxLinks
//     (ErrTooManyLinks).
//  39. Both histories record a link and its end. Like a comment that changes
//     neither ticket's Rev nor its state; nobody gets a notice.
//
// Rules 40 to 49 are those of the daily reports, in daily_port.go.
//
// Team overview (the interfaces are in overview.go)
//
//  50. Whoever may use the module sees the overview, deactivated people
//     excepted (rule 4). It only reads tickets; a first visit still makes the
//     person's record (rule 2).
//  51. Days are calendar dates in Asia/Taipei. A ticket has been in its state
//     for today's date less the date of its latest created or moved event;
//     comments, edits and files do not count. An open ticket is overdue when
//     Due is before today and due soon when Due is today or one of the three
//     days after it. A closed ticket is neither.
//  52. Progress by person counts every open ticket exactly once: in a state of
//     category review for its reviewer, else for its assignee, and on the row
//     of nobody when that seat is empty. A row has the number in each open
//     category, the number due soon and overdue, and of its tickets the one
//     longest in its state, the lowest number of equals. Everybody who holds a
//     ticket has a row, deactivated people too; active people who hold none
//     are only named. Both are by name, the row of nobody last: the overview
//     ranks no one.
//  53. Quality is about bugs only. It counts the open ones by rank, and for
//     each open category how many are in it, the median number of days they
//     have been in their state (the lower of the two middle ones) and the most.
//  54. It also counts, for each of the last four weeks, Monday to Sunday in
//     Asia/Taipei and this one included, the bugs opened then and the closed
//     bugs whose Closed is then: a reopened bug is not among them. And it lists
//     up to MaxSentBack bugs, open or closed, that have been moved into a state
//     of category returned, the most often first, then the lower number.

// Kind is what a ticket is about. The set is fixed; the flow file says how
// each one moves.
type Kind string

const (
	Bug         Kind = "bug"
	Improvement Kind = "improvement"
	Task        Kind = "task"
)

// Kinds lists every kind, in the order people choose from.
func Kinds() []Kind { return []Kind{Bug, Improvement, Task} }

// Category is what the program knows about a state.
type Category string

const (
	Todo     Category = "todo"
	Doing    Category = "doing"
	Review   Category = "review"
	Returned Category = "returned"
	Closed   Category = "closed"
)

// Categories lists every category, in the order work passes through them.
func Categories() []Category { return []Category{Todo, Doing, Review, Returned, Closed} }

// Role is what a person does in the team.
type Role string

const (
	Member   Role = "member"
	QA       Role = "qa"
	PM       Role = "pm"
	Producer Role = "producer"
	Admin    Role = "admin"
)

// Roles lists every role.
func Roles() []Role { return []Role{Member, QA, PM, Producer, Admin} }

// Manager reports whether r is one of the managing roles (rule 6).
func (r Role) Manager() bool { return r == PM || r == Producer || r == Admin }

// Seat is a part a person can have in a ticket, or a group whose turn it can be.
type Seat string

const (
	SeatReporter Seat = "reporter"
	SeatAssignee Seat = "assignee"
	SeatReviewer Seat = "reviewer"
	SeatQA       Seat = "qa"      // everybody with role qa
	SeatManager  Seat = "manager" // everybody with a managing role
)

// Seats lists every seat.
func Seats() []Seat {
	return []Seat{SeatReporter, SeatAssignee, SeatReviewer, SeatQA, SeatManager}
}

// Field names a value of a ticket that people fill in.
type Field string

const (
	Title        Field = "title"
	Body         Field = "body"
	Steps        Field = "steps"
	Actual       Field = "actual"
	Expected     Field = "expected"
	Acceptance   Field = "acceptance"
	Rank         Field = "rank"
	Priority     Field = "priority"
	Project      Field = "project"
	Milestone    Field = "milestone"
	FoundVersion Field = "foundVersion"
	FixedVersion Field = "fixedVersion"
	Due          Field = "due"
	Assignee     Field = "assignee"
	Reviewer     Field = "reviewer"
)

// Fields lists every field, in the order a ticket shows them.
func Fields() []Field {
	return []Field{Title, Body, Steps, Actual, Expected, Acceptance, Rank, Priority,
		Project, Milestone, FoundVersion, FixedVersion, Due, Assignee, Reviewer}
}

// FieldsOf lists the fields tickets of kind k have, in the order of Fields.
func FieldsOf(k Kind) []Field {
	return slices.DeleteFunc(Fields(), func(f Field) bool {
		switch f {
		case Steps, Actual, Expected, Rank, FoundVersion, FixedVersion:
			return k != Bug
		case Acceptance:
			return k == Bug
		}
		return false
	})
}

// MaxLen is the most characters f can hold; 0 for a field whose values are
// not free text (rank, priority, due).
func (f Field) MaxLen() int {
	switch f {
	case Title, Assignee, Reviewer:
		return 200
	case Body:
		return 20000
	case Steps, Actual, Expected, Acceptance:
		return 5000
	case Project, Milestone, FoundVersion, FixedVersion:
		return 100
	}
	return 0
}

// Ranks and Priorities list the values of those fields, most urgent first.
// Both can also be empty.
func Ranks() []string      { return []string{"V", "S", "A", "B", "C"} }
func Priorities() []string { return []string{"high", "normal", "low"} }

// Need is something an action, or opening a ticket, cannot do without: a
// Field, or Note.
type Need string

// Note is the need for a sentence that goes into the timeline.
const Note Need = "note"

// Needs lists everything a flow file can ask for.
func Needs() []Need {
	return []Need{Need(Assignee), Need(Reviewer), Need(Rank), Need(FixedVersion), Need(Acceptance), Note}
}

const (
	MaxNote        = 5000    // characters of a note or comment
	MaxDisplayName = 60      // characters
	MaxFileBytes   = 8 << 20 // one file
	MaxFiles       = 20      // on one ticket, removed ones not counted
	MaxFileName    = 200     // characters; a longer one is cut, keeping its extension
	MaxKey         = 64      // characters of the key of Create
	MaxHome        = 100     // tickets in one list of Home
	PageSize       = 50      // tickets in one TicketPage
	MaxNotices     = 50      // notices NoticeList holds
	MaxHandoff     = 200     // characters of a HomeRow's Handoff
	MaxMentions    = 20      // in one comment or note
	MaxLinks       = 20      // of one ticket
)

// FileTypes lists the accepted types of a file.
func FileTypes() []string {
	return []string{"image/png", "image/jpeg", "image/gif", "image/webp", "video/mp4", "video/webm"}
}

// Errors. Those with a reason in the API contract say so.
var (
	// ErrNotFound: no such ticket, file or person.
	ErrNotFound = errors.New("not found")
	// ErrInactive (reason inactive): this person has been deactivated.
	ErrInactive = errors.New("deactivated")
	// ErrConflict (reason conflict): the ticket or person changed since the Rev given.
	ErrConflict = errors.New("changed by somebody else")
	// ErrUnavailable (reason unavailable_action): the ticket's state has no such action.
	ErrUnavailable = errors.New("no such action in this state")
	// ErrForbidden (reason forbidden): this person may not do this.
	ErrForbidden = errors.New("not allowed")
	// ErrInvalid (reason invalid) is what every *InvalidError is.
	ErrInvalid = errors.New("invalid value")
	// ErrSelfReview (reason self_review): the reviewer would be the assignee,
	// or whoever sent the ticket to review (rule 14).
	ErrSelfReview = errors.New("nobody reviews their own work")
	// ErrMissing (reason missing) is what every *MissingError is.
	ErrMissing = errors.New("something has to be filled in")
	// ErrFileTooLarge: more than MaxFileBytes.
	ErrFileTooLarge = errors.New("file too large")
	// ErrFileType: the content is none of FileTypes, whatever the name says.
	ErrFileType = errors.New("file type not accepted")
	// ErrTooManyFiles: the ticket has MaxFiles files.
	ErrTooManyFiles = errors.New("too many files on this ticket")
	// ErrTooManyLinks: one of the two tickets has MaxLinks links.
	ErrTooManyLinks = errors.New("too many links on this ticket")
)

// InvalidError names the fields whose value is not allowed, in the order of
// Fields. It names none when the value is not a field's: a list's filter or
// cursor, a role, a display name.
type InvalidError struct{ Fields []Field }

func (e *InvalidError) Error() string {
	return ErrInvalid.Error() + ": " + joined(e.Fields)
}
func (e *InvalidError) Is(target error) bool { return target == ErrInvalid }

// MissingError names what has to be filled in, in the order of Needs.
type MissingError struct{ Needs []Need }

func (e *MissingError) Error() string {
	return ErrMissing.Error() + ": " + joined(e.Needs)
}
func (e *MissingError) Is(target error) bool { return target == ErrMissing }

func joined[T ~string](list []T) string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}
	return strings.Join(out, ", ")
}

// Visitor is who is asking, as the login says.
type Visitor struct {
	Subject string // the identity provider's stable ID
	Account string // account name; people cannot change it themselves
	Admin   bool   // administrator of the site
}

// Person is somebody who has used Team Tracker.
type Person struct {
	Rev         int64 // 1 at first; see rule 2
	Subject     string
	Account     string
	DisplayName string // set in SetPerson; empty shows Account
	Role        Role
	Active      bool
	FirstSeen   time.Time
	LastSeen    time.Time
}

// Name is what to show.
func (p Person) Name() string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Account
}

// Changes are new values of fields. A field that is not in it stays as it is;
// "" clears one. Due is YYYY-MM-DD, Assignee and Reviewer are subjects.
type Changes map[Field]string

// Values are a ticket's fields. "" is an empty field.
type Values struct {
	Title, Body, Steps, Actual, Expected, Acceptance    string
	Rank, Priority                                      string
	Project, Milestone, FoundVersion, FixedVersion, Due string
	Assignee, Reviewer                                  string
}

func (v *Values) at(f Field) *string {
	switch f {
	case Title:
		return &v.Title
	case Body:
		return &v.Body
	case Steps:
		return &v.Steps
	case Actual:
		return &v.Actual
	case Expected:
		return &v.Expected
	case Acceptance:
		return &v.Acceptance
	case Rank:
		return &v.Rank
	case Priority:
		return &v.Priority
	case Project:
		return &v.Project
	case Milestone:
		return &v.Milestone
	case FoundVersion:
		return &v.FoundVersion
	case FixedVersion:
		return &v.FixedVersion
	case Due:
		return &v.Due
	case Assignee:
		return &v.Assignee
	case Reviewer:
		return &v.Reviewer
	}
	panic("tracker: unknown field " + string(f))
}

// Get returns the value of f. It panics on a field that is not in Fields.
func (v Values) Get(f Field) string { return *v.at(f) }

// Set changes the value of f. It panics on a field that is not in Fields.
func (v *Values) Set(f Field, value string) { *v.at(f) = value }

// Ticket is what a Repository stores about one ticket, besides its events and files.
type Ticket struct {
	ID    int64
	Rev   int64 // 1 when opened; see rule 22
	Kind  Kind
	State string // key of a state in the flow
	Values
	Reporter  string // subject
	Source    string // empty when opened here, else where it was imported from
	SourceRef string
	Created   time.Time
	Updated   time.Time
	Closed    time.Time // zero while open
}

// EventKind is the kind of an Event.
type EventKind string

const (
	Created     EventKind = "created"
	Commented   EventKind = "commented"
	Moved       EventKind = "moved"
	Edited      EventKind = "edited"
	FileAdded   EventKind = "file_added"
	FileRemoved EventKind = "file_removed"
	Linked      EventKind = "linked"
	Unlinked    EventKind = "unlinked"
)

// EventKinds lists every kind of event.
func EventKinds() []EventKind {
	return []EventKind{Created, Commented, Moved, Edited, FileAdded, FileRemoved, Linked, Unlinked}
}

// Event is one entry of a ticket's timeline.
type Event struct {
	ID     int64 // set by the Repository; later events have higher ones
	Ticket int64
	At     time.Time
	Actor  string // subject
	Kind   EventKind
	// Action, From and To are keys of the flow. Action and From are set only
	// when Kind is Moved, To also when it is Created.
	Action, From, To string
	// Note is the comment, the reason given for an edit or a move, the name
	// of the file added or removed, or the title the other ticket had when it
	// was linked or unlinked.
	Note string
	// Changes holds each changed field's value before and after, as stored.
	Changes map[Field][2]string
	// Mentions are the people Note mentions, in the order they are in it (rule 35).
	Mentions []Mention
	// Link is the other ticket when Kind is Linked or Unlinked, else 0.
	Link int64
}

// Mention says that the Len characters of a text from the one at At (the
// first is 0) mean Person. A character is a Unicode code point, as in MaxNote.
type Mention struct {
	At, Len int
	Person  string // subject
}

// File is an attachment, without its bytes.
type File struct {
	ID      string // 22 characters of base64url, random
	Ticket  int64
	Name    string // base name as uploaded, no control characters
	Type    string // one of FileTypes, from the content
	Size    int
	AddedBy string // subject
	Added   time.Time
	Removed time.Time // zero while it can be opened
}

// Reason is why somebody got a notice.
type Reason string

const (
	ReasonTurn    Reason = "turn"
	ReasonComment Reason = "comment"
	ReasonWatch   Reason = "watch"
	ReasonMention Reason = "mention"
	ReasonHelp    Reason = "help" // about a daily report (rule 47), the others about an event
)

// Reasons lists every reason.
func Reasons() []Reason {
	return []Reason{ReasonTurn, ReasonComment, ReasonWatch, ReasonMention, ReasonHelp}
}

// What a Service returns: tickets as one person sees them.

// Who is a person as shown on a ticket. The zero Who is nobody.
type Who struct{ Subject, Name string }

// State is a state as shown. Retired ones are included where a ticket or an
// old event is in one.
type State struct {
	Key, Name string
	Category  Category
}

// Turn is whose turn it is (rule 20).
type Turn struct {
	Seat Seat
	Who  Who  // the person in that seat; nobody for qa and manager
	Mine bool // it is the asking person's turn
}

// Row is a ticket in a list.
type Row struct {
	// Ticket comes without its long texts (Body, Steps, Actual, Expected,
	// Acceptance) in a list, and whole in a Detail.
	Ticket                       Ticket
	State                        State
	Turn                         *Turn // nil when closed
	Reporter, Assignee, Reviewer Who
}

// Detail is a whole ticket.
type Detail struct {
	Row
	Sender   Who         // who sent it to the review it is in (rule 14), nobody outside one
	Editable []Field     // what this person can change with Edit now, in the order of Fields
	Actions  []Action    // what this person can do now, in the order of the flow
	Files    []FileView  // removed ones left out, oldest first
	Events   []EventView // oldest first
	Links    []Link      // the tickets linked to it, by number
}

// Link is a linked ticket as shown.
type Link struct {
	ID    int64
	Kind  Kind
	Title string
	State State
}

// Action is something this person can do with a ticket now.
type Action struct {
	Key, Name string
	To        State
	// Needs is what is still missing on the ticket, in the order of Needs;
	// Note is there whenever the action asks for one, and Reviewer when this
	// person is it and could not be once they do this (rule 14).
	Needs []Need
}

// FileView is a File as shown.
type FileView struct {
	File
	By        Who
	Removable bool // by this person, now
}

// EventView is an Event as shown: Action, From and To are names from the flow
// (the key itself when the flow no longer has it), and a person in Changes is
// their name.
type EventView struct {
	Event
	By        Who
	Mentioned []Who // who Mentions are of, in the same order
}

// Me is the asking person.
type Me struct {
	Person          Person
	CanManagePeople bool
	Unread          int
}

// KindInfo is what this person needs to know to open a ticket of a kind and
// to filter by its states.
type KindInfo struct {
	Kind          Kind
	Name          string
	States        []State // in the order of the flow, retired ones left out
	ReviewerRoles []Role
	CreateFields  []Field // what I can fill in when opening one, in the order of Fields
	CreateNeeds   []Need  // what I have to; the title always, which is not a Need
}

// HomeRow is a ticket on Home.
type HomeRow struct {
	Row
	Handoff string // rule 30; empty when there is none
	Unread  bool   // rule 31
}

// Home is rule 21. A list holds the first MaxHome.
type Home struct{ Mine, Review, Waiting []HomeRow }

// Scope is a choice of open tickets (rule 32).
type Scope string

const (
	ScopeOpen   Scope = "open"
	ScopeLate   Scope = "late"
	ScopeSevere Scope = "severe"
	ScopeSoon   Scope = "soon"
)

// Scopes lists every scope.
func Scopes() []Scope { return []Scope{ScopeOpen, ScopeLate, ScopeSevere, ScopeSoon} }

// Counts is how many tickets there are in each scope and in category review.
type Counts struct{ Open, Review, Late, Severe int }

// Sort is what a list is ordered by (rule 33).
type Sort string

const (
	SortKind     Sort = "kind"
	SortNumber   Sort = "number"
	SortState    Sort = "state"
	SortAssignee Sort = "assignee"
	SortReviewer Sort = "reviewer"
	SortPriority Sort = "priority"
	SortDue      Sort = "due"
)

// Sorts lists every sort, in the order of the list's columns.
func Sorts() []Sort {
	return []Sort{SortKind, SortNumber, SortState, SortAssignee, SortReviewer, SortPriority, SortDue}
}

// Query selects tickets. Empty fields do not filter, except that without a
// Category and a State closed tickets are left out.
type Query struct {
	// Text is words, every one of which has to occur in the title or the
	// body, whatever its case. A number, with or without a leading #, also
	// finds the ticket with that number, closed or not.
	Text      string
	Kind      Kind
	Category  Category
	State     string // key; of whichever kinds have it
	Rank      string
	Assignee  string // subject
	Holder    string // subject, or Nobody (rule 34)
	Reporter  string // subject
	Milestone string // the same, exactly
	Scope     Scope
	Sort      Sort   // empty: latest Updated first, then the higher number
	Desc      bool   // the other way round; only with a Sort
	After     string // Next of the previous page, which had the same Sort and Desc
}

// Nobody is the Holder of a Query for tickets that no one holds. No subject is
// this.
const Nobody = "-"

// TicketPage is the next PageSize tickets in the order the Query asks for.
type TicketPage struct {
	Tickets []Row
	Next    string // empty on the last page
}

// PersonChange is the whole new setting of a person, based on their Rev.
type PersonChange struct {
	Rev         int64
	Subject     string
	Role        Role
	DisplayName string
	Active      bool
}

// Notice tells a person about an event, or, when Daily is set, about a daily
// report; Title and Event are then empty.
type Notice struct {
	ID     int64
	Reason Reason
	Read   bool
	Title  string // of the ticket, now
	Event  EventView
	Daily  *DailyNotice
	By     Who // Daily's Author
}

// NoticeList is a person's latest MaxNotices, newest first. Unread counts all of them.
type NoticeList struct {
	Notices []Notice
	Unread  int
}

// Service is what the HTTP API uses. Every method can return ErrInactive
// (except Me) and the Repository's own errors; the ones listed are those of
// the rules. A Visitor without a Subject is a programming error.
type Service interface {
	Me(ctx context.Context, v Visitor) (Me, error)
	Flow(ctx context.Context, v Visitor) ([]KindInfo, error)
	// People lists everybody with a record, by name, deactivated ones included.
	People(ctx context.Context, v Visitor) ([]Person, error)
	// SetPerson: ErrNotFound, ErrConflict, ErrForbidden, ErrInvalid.
	SetPerson(ctx context.Context, v Visitor, c PersonChange) (Person, error)

	Home(ctx context.Context, v Visitor) (Home, error)
	// Tickets: ErrInvalid for a filter or cursor that cannot be.
	Tickets(ctx context.Context, v Visitor, q Query) (TicketPage, error)
	Counts(ctx context.Context, v Visitor) (Counts, error)
	// Ticket: ErrNotFound.
	Ticket(ctx context.Context, v Visitor, id int64) (Detail, error)
	// Create opens a ticket whose reporter is v. key names the request (rule
	// 24), up to MaxKey of a-z, A-Z, 0-9, - and _; it can be empty.
	// ErrForbidden, ErrInvalid (a missing title is an invalid title),
	// ErrSelfReview, ErrMissing.
	Create(ctx context.Context, v Visitor, k Kind, c Changes, key string) (Detail, error)
	// Edit changes fields and leaves the state. The errors of rule 23.
	Edit(ctx context.Context, v Visitor, id, rev int64, c Changes, note string) (Detail, error)
	// Act moves the ticket with one of its actions. mentions are those of note.
	// The errors of rule 23.
	Act(ctx context.Context, v Visitor, id, rev int64, action string, c Changes, note string, mentions []Mention) (Detail, error)
	// Comment: ErrNotFound, ErrInvalid, ErrMissing (Note) when text is blank.
	Comment(ctx context.Context, v Visitor, id int64, text string, mentions []Mention) (EventView, error)

	// Link links the ticket id to other, and Unlink takes that away (rule 38).
	// Both answer with the ticket id as it is then. ErrNotFound when either is
	// not there, ErrForbidden, ErrInvalid; Link also ErrTooManyLinks.
	Link(ctx context.Context, v Visitor, id, other int64) (Detail, error)
	Unlink(ctx context.Context, v Visitor, id, other int64) (Detail, error)

	// AddFile: ErrNotFound, ErrForbidden (rule 13), ErrFileTooLarge,
	// ErrFileType, ErrTooManyFiles.
	AddFile(ctx context.Context, v Visitor, id int64, name string, raw []byte) (FileView, error)
	// RemoveFile: ErrNotFound, also when it is already removed; ErrForbidden.
	RemoveFile(ctx context.Context, v Visitor, file string) error
	// OpenFile returns a file and its bytes. ErrNotFound, also when removed.
	OpenFile(ctx context.Context, v Visitor, file string) (File, []byte, error)

	Notices(ctx context.Context, v Visitor) (NoticeList, error)
	// ReadNotices marks v's notices with an ID of from up to and including upTo
	// as read: a single one when the two are equal, all up to upTo when from is 0.
	ReadNotices(ctx context.Context, v Visitor, from, upTo int64) error
	// ReadTicket marks v's notices of a ticket's events with an ID up to and
	// including upTo as read (rule 31). ErrNotFound.
	ReadTicket(ctx context.Context, v Visitor, id, upTo int64) error
}

// StateRef names a state of the flow: keys are unique only within a kind.
type StateRef struct {
	Kind  Kind
	State string
}

// StateUse is a state some tickets are in. Closed says whether those are
// closed (Ticket.Closed is set); a state can be in use both ways.
type StateUse struct {
	StateRef
	Closed bool
}

// Record is a ticket with its events and files, read at one moment.
type Record struct {
	Ticket Ticket
	Events []Event  // oldest first
	Files  []File   // removed ones left out, oldest first
	Links  []Ticket // the tickets linked to it, by ID, without long texts
}

// Filter selects tickets for Repository.List; all of it has to hold. Empty
// fields do not filter.
type Filter struct {
	// Words each occur in the title or the body, literally, ASCII letters
	// whatever their case.
	Words []string
	// Number makes the ticket with this ID match too, whatever Words and
	// States say; the other conditions still hold.
	Number                              int64
	Kind                                Kind
	States                              []StateRef // nil is every state, empty is none
	Rank, Assignee, Reporter, Milestone string
	Open                                bool     // only those that are not closed
	DueFrom                             string   // YYYY-MM-DD: only those with this due date or a later one
	DueBefore                           string   // YYYY-MM-DD: only those with an earlier due date
	Holder                              *Holder  // only those it holds; nil is any
	Ranks                               []string // only those with one of these ranks; nil is any
	Order                               *Order   // nil is latest Updated first, then the higher ID
	After                               *Cursor  // only what comes after it in the order of List
	Limit                               int
}

// Holder is who holds a ticket: its reviewer while it is in one of the states
// Reviewing, else its assignee. An empty Person is that nobody has that seat.
type Holder struct {
	Person    string
	Reviewing []StateRef
}

// Order is what List goes by before the latest Updated and the higher ID.
type Order struct {
	By Sort
	// Values are those of By in the order wanted; a ticket with another one, or
	// with none, comes after all of these. A state is written as StateRef.String.
	// Not for number and due date, which have an order of their own.
	Values []string
	Desc   bool // only for number and due date; a ticket without a due date comes last all the same
}

// String is kind/state.
func (r StateRef) String() string { return string(r.Kind) + "/" + r.State }

// Cursor is the place of a ticket in the order of Repository.List.
type Cursor struct {
	Updated time.Time
	ID      int64
	Value   string // the ticket's value of Order.By, empty without an Order and by number
}

// Inbox selects tickets for Repository.Inbox; it is enough that one holds.
type Inbox struct {
	// Person is the reporter, assignee or reviewer, in one of these states.
	Person string
	States []StateRef
	// Any ticket in one of these states.
	All []StateRef
	// Tickets in one of these states whose seat (reporter, assignee or
	// reviewer) is empty or held by a deactivated person.
	Vacant []SeatRef
}

// SeatRef is a seat of the tickets in a state.
type SeatRef struct {
	StateRef
	Seat Seat
}

// Recipient is somebody to notify of an event.
type Recipient struct {
	Person string
	Reason Reason
}

// StoredNotice is a Notice as stored.
type StoredNotice struct {
	ID     int64
	Reason Reason
	Read   bool
	Kind   Kind   // of the ticket
	Title  string // of the ticket, now
	Event  Event
	Daily  *DailyNotice // set when it is about a daily report; Kind, Title and Event are then empty
}

// Repository stores tickets; it holds no rules. Every write is stored whole
// or not at all, and what it returns shares no memory with what it keeps.
// "Without long texts" means Body, Steps, Actual, Expected and Acceptance are
// empty: lists do not read them, and nothing but FileBytes reads the bytes of
// a file.
type Repository interface {
	// Person: ErrNotFound.
	Person(ctx context.Context, subject string) (Person, error)
	// People lists everybody, by Subject in byte order.
	People(ctx context.Context) ([]Person, error)
	// SeePerson stores p, with Rev 1, if the subject has no record. If it has
	// one, only Account and LastSeen are updated. It returns what is stored now.
	SeePerson(ctx context.Context, p Person) (Person, error)
	// SetPerson changes a record's role, display name and active flag and adds
	// one to its Rev, only if that still equals c.Rev and the record of by, who
	// makes the change, still has by's Rev; otherwise it is ErrConflict and
	// nothing is stored. ErrNotFound when either has no record.
	SetPerson(ctx context.Context, c PersonChange, by Person) (Person, error)

	// StatesInUse lists every state some ticket is in, once for open and once
	// for closed tickets.
	StatesInUse(ctx context.Context) ([]StateUse, error)
	// Ticket: ErrNotFound.
	Ticket(ctx context.Context, id int64) (Ticket, error)
	// Load: ErrNotFound.
	Load(ctx context.Context, id int64) (Record, error)
	// List returns the first f.Limit matching tickets in f.Order, then latest
	// Updated first, then the higher ID, without long texts.
	List(ctx context.Context, f Filter) ([]Ticket, error)
	// Counts returns how many tickets match each filter, all counted at one
	// moment. Order, After and Limit do not matter.
	Counts(ctx context.Context, filters []Filter) ([]int, error)
	// Inbox returns every matching ticket once, in any order, without long texts.
	Inbox(ctx context.Context, q Inbox) ([]Ticket, error)
	// LastMoves returns the latest event of kind Moved of each of tickets that
	// has one, in any order.
	LastMoves(ctx context.Context, tickets []int64) ([]Event, error)

	// Create stores a new ticket with Rev 1, its first event and the notices
	// of it, and returns it as Load would. IDs and Event.Ticket are assigned
	// here. If key is not empty and t.Reporter opened a ticket with it before,
	// nothing is stored and it returns that ticket as it is now.
	Create(ctx context.Context, t Ticket, key string, e Event, to []Recipient) (Record, error)
	// Update stores t over the ticket with that ID only if the stored Rev
	// still equals t.Rev, and makes it t.Rev+1; otherwise it is ErrConflict
	// and nothing is stored, the event and notices included. ErrNotFound. It
	// returns the ticket as Load would.
	// Kind, Reporter, Source, SourceRef and Created never change. Updated
	// never goes back: a comment stored since t was read may be later.
	Update(ctx context.Context, t Ticket, e Event, to []Recipient) (Record, error)
	// Comment stores e on the ticket e.Ticket and the notices of it, sets the
	// ticket's Updated to e.At unless it is later already, and leaves Rev
	// alone. It returns e with its ID. ErrNotFound.
	Comment(ctx context.Context, e Event, to []Recipient) (Event, error)
	// AddFile stores f, its bytes and e, and sets Updated as Comment does. If
	// the ticket is closed it is ErrForbidden, if it has max files that are
	// not removed ErrTooManyFiles, and nothing is stored; of several at once
	// only as many as fit succeed. ErrNotFound when there is no such ticket.
	AddFile(ctx context.Context, f File, raw []byte, max int, e Event) error
	// RemoveFile sets Removed to e.At, stores e and sets Updated as Comment
	// does. ErrNotFound when there is no such file or it is removed already;
	// ErrForbidden, and nothing is stored, when its ticket is closed.
	RemoveFile(ctx context.Context, id string, e Event) error
	// Link links e.Ticket and back.Ticket, two different ones, stores each event in the history of
	// its ticket and sets both tickets' Updated as Comment does. It returns
	// e.Ticket as Load would. ErrNotFound when either is not there;
	// ErrForbidden when e.Ticket is closed. If they are linked already nothing
	// is stored, and that is no error; else it is ErrTooManyLinks if either has
	// max links, and of several at once only as many as fit succeed.
	Link(ctx context.Context, e, back Event, max int) (Record, error)
	// Unlink takes the link away and otherwise does as Link. If there is none
	// nothing is stored, and that is no error.
	Unlink(ctx context.Context, e, back Event) (Record, error)

	// File returns a file, removed or not. ErrNotFound.
	File(ctx context.Context, id string) (File, error)
	// FileBytes returns the bytes of a file, removed or not. ErrNotFound.
	FileBytes(ctx context.Context, id string) ([]byte, error)

	// Notices returns person's latest limit notices, highest ID first.
	Notices(ctx context.Context, person string, limit int) ([]StoredNotice, error)
	// Unread counts person's unread notices.
	Unread(ctx context.Context, person string) (int, error)
	// ReadNotices marks person's unread notices with an ID of from up to and
	// including upTo as read at at.
	ReadNotices(ctx context.Context, person string, from, upTo int64, at time.Time) error
	// UnreadTickets returns those of tickets person has an unread notice of,
	// each once, in any order.
	UnreadTickets(ctx context.Context, person string, tickets []int64) ([]int64, error)
	// ReadTicket marks person's unread notices of the events of ticket with an
	// ID up to and including upTo as read at at.
	ReadTicket(ctx context.Context, person string, ticket, upTo int64, at time.Time) error
}
