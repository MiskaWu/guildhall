package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"guildhall/internal/tracker"
)

// TrackerStore keeps Team Tracker in PostgreSQL (the tables whose names start
// with tracker_). Like Repository it holds no rules.
//
// TODO(task 2): every method.
type TrackerStore struct{ pool *pgxpool.Pool }

var _ tracker.Repository = (*TrackerStore)(nil)

// Tracker is the TrackerStore on the Repository's pool.
func (r *Repository) Tracker() *TrackerStore { return &TrackerStore{pool: r.pool} }

var errUnbuilt = errors.New("store: tracker: not built yet")

func (*TrackerStore) Person(ctx context.Context, subject string) (tracker.Person, error) {
	return tracker.Person{}, errUnbuilt
}
func (*TrackerStore) People(ctx context.Context) ([]tracker.Person, error) {
	return nil, errUnbuilt
}
func (*TrackerStore) SeePerson(ctx context.Context, p tracker.Person) (tracker.Person, error) {
	return tracker.Person{}, errUnbuilt
}
func (*TrackerStore) SetPerson(ctx context.Context, c tracker.PersonChange) (tracker.Person, error) {
	return tracker.Person{}, errUnbuilt
}
func (*TrackerStore) StatesInUse(ctx context.Context) ([]tracker.StateRef, error) {
	return nil, errUnbuilt
}
func (*TrackerStore) Ticket(ctx context.Context, id int64) (tracker.Ticket, error) {
	return tracker.Ticket{}, errUnbuilt
}
func (*TrackerStore) Load(ctx context.Context, id int64) (tracker.Record, error) {
	return tracker.Record{}, errUnbuilt
}
func (*TrackerStore) List(ctx context.Context, f tracker.Filter) ([]tracker.Ticket, error) {
	return nil, errUnbuilt
}
func (*TrackerStore) Inbox(ctx context.Context, q tracker.Inbox) ([]tracker.Ticket, error) {
	return nil, errUnbuilt
}
func (*TrackerStore) Create(ctx context.Context, t tracker.Ticket, e tracker.Event, to []tracker.Recipient) (int64, error) {
	return 0, errUnbuilt
}
func (*TrackerStore) Update(ctx context.Context, t tracker.Ticket, e tracker.Event, to []tracker.Recipient) error {
	return errUnbuilt
}
func (*TrackerStore) Comment(ctx context.Context, e tracker.Event, to []tracker.Recipient) (tracker.Event, error) {
	return tracker.Event{}, errUnbuilt
}
func (*TrackerStore) AddFile(ctx context.Context, f tracker.File, raw []byte, max int, e tracker.Event) error {
	return errUnbuilt
}
func (*TrackerStore) RemoveFile(ctx context.Context, id string, e tracker.Event) error {
	return errUnbuilt
}
func (*TrackerStore) File(ctx context.Context, id string) (tracker.File, error) {
	return tracker.File{}, errUnbuilt
}
func (*TrackerStore) FileBytes(ctx context.Context, id string) ([]byte, error) {
	return nil, errUnbuilt
}
func (*TrackerStore) Notices(ctx context.Context, person string, limit int) ([]tracker.StoredNotice, error) {
	return nil, errUnbuilt
}
func (*TrackerStore) Unread(ctx context.Context, person string) (int, error) {
	return 0, errUnbuilt
}
func (*TrackerStore) ReadNotices(ctx context.Context, person string, upTo int64, at time.Time) error {
	return errUnbuilt
}
