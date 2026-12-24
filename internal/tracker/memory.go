package tracker

import (
	"context"
	"time"
)

// Memory is a Repository in memory, for development and tests: everything is
// gone after a restart.
//
// TODO(task 1): every method.
type Memory struct{}

var _ Repository = (*Memory)(nil)

// NewMemory returns an empty one.
func NewMemory() *Memory { return &Memory{} }

func (*Memory) Person(ctx context.Context, subject string) (Person, error) {
	return Person{}, errUnbuilt
}
func (*Memory) People(ctx context.Context) ([]Person, error) {
	return nil, errUnbuilt
}
func (*Memory) SeePerson(ctx context.Context, p Person) (Person, error) {
	return Person{}, errUnbuilt
}
func (*Memory) SetPerson(ctx context.Context, c PersonChange) (Person, error) {
	return Person{}, errUnbuilt
}
func (*Memory) StatesInUse(ctx context.Context) ([]StateRef, error) {
	return nil, errUnbuilt
}
func (*Memory) Ticket(ctx context.Context, id int64) (Ticket, error) {
	return Ticket{}, errUnbuilt
}
func (*Memory) Load(ctx context.Context, id int64) (Record, error) {
	return Record{}, errUnbuilt
}
func (*Memory) List(ctx context.Context, f Filter) ([]Ticket, error) {
	return nil, errUnbuilt
}
func (*Memory) Inbox(ctx context.Context, q Inbox) ([]Ticket, error) {
	return nil, errUnbuilt
}
func (*Memory) Create(ctx context.Context, t Ticket, e Event, to []Recipient) (int64, error) {
	return 0, errUnbuilt
}
func (*Memory) Update(ctx context.Context, t Ticket, e Event, to []Recipient) error {
	return errUnbuilt
}
func (*Memory) Comment(ctx context.Context, e Event, to []Recipient) (Event, error) {
	return Event{}, errUnbuilt
}
func (*Memory) AddFile(ctx context.Context, f File, raw []byte, max int, e Event) error {
	return errUnbuilt
}
func (*Memory) RemoveFile(ctx context.Context, id string, e Event) error {
	return errUnbuilt
}
func (*Memory) File(ctx context.Context, id string) (File, error) {
	return File{}, errUnbuilt
}
func (*Memory) FileBytes(ctx context.Context, id string) ([]byte, error) {
	return nil, errUnbuilt
}
func (*Memory) Notices(ctx context.Context, person string, limit int) ([]StoredNotice, error) {
	return nil, errUnbuilt
}
func (*Memory) Unread(ctx context.Context, person string) (int, error) {
	return 0, errUnbuilt
}
func (*Memory) ReadNotices(ctx context.Context, person string, upTo int64, at time.Time) error {
	return errUnbuilt
}
