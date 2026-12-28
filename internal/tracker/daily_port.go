package tracker

import (
	"context"
	"errors"
	"slices"
	"time"
)

// This file is the contract of the daily reports, as port.go is that of the
// tickets: the package trackertest checks any DailyService against an
// independent model of these rules (RunDaily) and any DailyRepository against
// one suite (RunDailyRepository). Rules 1 to 6, 26 and 29 hold here as well.
//
//  40. A report belongs to one person and one day, and there is at most one of
//     each. Days are those of Asia/Taipei; today is the day there at the
//     moment of the request.
//  41. A report says how the author attends and how the work goes. Whoever is
//     present or only misses the meeting has to say what came of yesterday
//     and what the plan is; on leave both can be empty. When the work is at
//     risk or blocked, on leave as well, the blockers have to be filled in and
//     one colleague can be named to help; when it goes normally there is
//     neither. Each text has at most MaxDailyText characters.
//  42. A draft is a report that was only saved. It can lack what rule 41 asks
//     for, not contradict it. Nobody but its author can tell it from no report
//     at all, and it notifies nobody. A submitted report never becomes a draft
//     again (ErrUnavailable).
//  43. A submitted report can still be changed, and submitting it is how. It
//     keeps the time it was submitted first; Updated is the time of its latest
//     change. Saving one the way it already is succeeds and records nothing.
//  44. Only today's report can be written (ErrNotToday), and only by its
//     author; those of other days can be read. A request that names a day and
//     arrives after midnight is therefore refused, not moved to the next day.
//  45. Every save adds one to Rev and names the Rev it was based on, 0 when
//     there was no report; if that is no longer current it is ErrConflict and
//     nothing changes.
//  46. Checks come in this order: ErrInactive, ErrInvalid for a day that is
//     none, ErrNotToday, ErrConflict, ErrUnavailable, ErrInvalid, ErrMissing.
//     The first that fails is the answer, and nothing changes. A draft is
//     never ErrMissing.
//  47. The helper has a record, is active, and is not the author. A helper who
//     is already on the submitted report is not checked again. Submitting a
//     report notifies its helper (reason help), a person at most once for one
//     report: submitting it again tells nobody, naming somebody else tells
//     only them. The report and the notice are stored together or not at all.
//  48. A report can link up to MaxDailyTickets tickets, any the author can
//     see, which is all of them (rule 5). One named twice counts once. Neither
//     the ticket nor its history changes.
//  49. Everybody sees the submitted reports of any day up to today. Those
//     expected to report on a day are the active people whose record was made
//     by the end of it; deactivated people are not expected, and are listed
//     only when they did report. The order is blocked, at risk, normal, then
//     those without a report, and by name within each.

// Attendance is how somebody takes part in a day.
type Attendance string

const (
	Present   Attendance = "present"
	NoMeeting Attendance = "no_meeting" // working, but not at the morning meeting
	OnLeave   Attendance = "leave"
)

// Attendances lists every attendance, in the order people choose from.
func Attendances() []Attendance { return []Attendance{Present, NoMeeting, OnLeave} }

// Health is how the work goes.
type Health string

const (
	Normal  Health = "normal"
	AtRisk  Health = "risk"
	Blocked Health = "blocked"
)

// Healths lists every health, in the order people choose from.
func Healths() []Health { return []Health{Normal, AtRisk, Blocked} }

// DailyField names a part of a report.
type DailyField string

const (
	DailyDay        DailyField = "day"
	DailyAttendance DailyField = "attendance"
	DailyHealth     DailyField = "health"
	DailyYesterday  DailyField = "yesterday"
	DailyPlan       DailyField = "plan"
	DailyBlockers   DailyField = "blockers"
	DailyHelper     DailyField = "helper"
	DailyTickets    DailyField = "tickets"
)

// DailyFields lists every part, in the order a report shows them.
func DailyFields() []DailyField {
	return []DailyField{DailyDay, DailyAttendance, DailyHealth, DailyYesterday, DailyPlan, DailyBlockers, DailyHelper, DailyTickets}
}

const (
	MaxDailyText    = 2000 // characters of each text
	MaxDailyTickets = 20   // linked tickets
	DailyPageSize   = 20   // past reports in one MyDaily
)

// ErrNotToday (reason not_today): only today's report can be written.
var ErrNotToday = errors.New("not today's report")

// DailyError names the parts of a report that Err, which is ErrInvalid or
// ErrMissing, is about, in the order of DailyFields.
type DailyError struct {
	Err    error
	Fields []DailyField
}

func (e *DailyError) Error() string        { return e.Err.Error() + ": " + joined(e.Fields) }
func (e *DailyError) Is(target error) bool { return target == e.Err }

// DailyValues is what somebody fills in.
type DailyValues struct {
	Attendance                Attendance
	Health                    Health
	Yesterday, Plan, Blockers string
	Helper                    string  // subject, "" is nobody
	Tickets                   []int64 // in the order chosen
}

func (v DailyValues) equal(w DailyValues) bool {
	return v.Attendance == w.Attendance && v.Health == w.Health && v.Yesterday == w.Yesterday && v.Plan == w.Plan &&
		v.Blockers == w.Blockers && v.Helper == w.Helper && slices.Equal(v.Tickets, w.Tickets)
}

// Daily is what a DailyRepository stores about one report.
type Daily struct {
	ID     int64
	Rev    int64 // see rule 45
	Author string
	Day    string // YYYY-MM-DD
	DailyValues
	Submitted time.Time // the first time; zero is a draft
	Updated   time.Time
}

// DailyView is a report as shown.
type DailyView struct {
	Daily
	Helping Who         // Helper
	Linked  []TicketRef // Tickets, in the same order
}

// TicketRef is a ticket as a report links it: its title and state now.
type TicketRef struct {
	ID    int64
	Kind  Kind
	Title string
	State State
}

// MyDaily is my page: today's report and the next DailyPageSize earlier ones,
// latest day first, my drafts included.
type MyDaily struct {
	Today string
	Mine  *DailyView // nil when there is none yet
	Past  []DailyView
	Next  string // the before that continues Past; empty on the last page
}

// DailySave is a whole report for a day, based on its Rev.
type DailySave struct {
	Day    string
	Rev    int64 // 0 when there was none
	Submit bool  // false saves a draft
	DailyValues
}

// TeamDaily is one day of everybody (rule 49).
type TeamDaily struct {
	Day, Today string
	People     []TeamDailyEntry
}

// TeamDailyEntry is one person on that day.
type TeamDailyEntry struct {
	Who
	Expected bool
	Daily    *DailyView // nil when nothing was submitted
}

// DailyService is what the HTTP API uses for the reports. Every method can
// return ErrInactive and the repository's own errors.
type DailyService interface {
	// MyDaily: before, if not empty, is a day; Past then starts before it.
	// ErrInvalid when it is none.
	MyDaily(ctx context.Context, v Visitor, before string) (MyDaily, error)
	// SaveDaily: the errors of rule 46.
	SaveDaily(ctx context.Context, v Visitor, s DailySave) (DailyView, error)
	// TeamDaily: an empty day is today. ErrInvalid for one that is none or is
	// still to come.
	TeamDaily(ctx context.Context, v Visitor, day string) (TeamDaily, error)
}

// DailyNotice says which report a notice is about.
type DailyNotice struct {
	Author string // subject
	Day    string
	At     time.Time // when the notice was sent
}

// DailyRepository stores reports; like Repository it holds no rules, stores
// every write whole or not at all, and shares no memory with its callers.
type DailyRepository interface {
	// Daily: ErrNotFound.
	Daily(ctx context.Context, author, day string) (Daily, error)
	// Dailies returns author's latest limit reports of days before before,
	// latest first, drafts included.
	Dailies(ctx context.Context, author, before string, limit int) ([]Daily, error)
	// Submitted returns the submitted reports of a day, by Author in byte order.
	Submitted(ctx context.Context, day string) ([]Daily, error)
	// SaveDaily stores d and returns it. Rev 0 stores a new one with Rev 1 and
	// an ID assigned here, and is ErrConflict when the author has one for that
	// day; any other Rev has to equal the stored one, which becomes one more,
	// or it is ErrConflict. If notify is not empty that person gets a notice
	// with reason help sent at d.Updated, unless they have one about this
	// report already.
	SaveDaily(ctx context.Context, d Daily, notify string) (Daily, error)
	// TicketsByID returns those tickets that exist, by ID, without long texts.
	TicketsByID(ctx context.Context, ids []int64) ([]Ticket, error)
}
