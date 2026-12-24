package tracker

import (
	"context"
	"errors"
	"time"
)

// errUnbuilt is what the parts of this module that do not exist yet answer.
var errUnbuilt = errors.New("tracker: not built yet")

// service implements the rules of port.go on any Repository.
type service struct {
	repo Repository
	flow *Flow
	now  func() time.Time
}

var _ Service = (*service)(nil)

// Option configures NewService.
type Option func(*service)

// WithClock replaces the clock, for tests.
func WithClock(now func() time.Time) Option { return func(s *service) { s.now = now } }

// NewService returns the Service that keeps its tickets in repo and moves
// them by flow. It refuses a flow that lacks a state some ticket is in (rule
// 18), which is why it reads repo.
//
// TODO(task 1): the check and every method.
func NewService(_ context.Context, repo Repository, flow *Flow, opts ...Option) (Service, error) {
	s := &service{repo: repo, flow: flow, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

func (*service) Me(ctx context.Context, v Visitor) (Me, error) {
	return Me{}, errUnbuilt
}
func (*service) Flow(ctx context.Context, v Visitor) ([]KindInfo, error) {
	return nil, errUnbuilt
}
func (*service) People(ctx context.Context, v Visitor) ([]Person, error) {
	return nil, errUnbuilt
}
func (*service) SetPerson(ctx context.Context, v Visitor, c PersonChange) (Person, error) {
	return Person{}, errUnbuilt
}
func (*service) Home(ctx context.Context, v Visitor) (Home, error) {
	return Home{}, errUnbuilt
}
func (*service) Tickets(ctx context.Context, v Visitor, q Query) (TicketPage, error) {
	return TicketPage{}, errUnbuilt
}
func (*service) Ticket(ctx context.Context, v Visitor, id int64) (Detail, error) {
	return Detail{}, errUnbuilt
}
func (*service) Create(ctx context.Context, v Visitor, k Kind, c Changes) (Detail, error) {
	return Detail{}, errUnbuilt
}
func (*service) Edit(ctx context.Context, v Visitor, id, rev int64, c Changes, note string) (Detail, error) {
	return Detail{}, errUnbuilt
}
func (*service) Act(ctx context.Context, v Visitor, id, rev int64, action string, c Changes, note string) (Detail, error) {
	return Detail{}, errUnbuilt
}
func (*service) Comment(ctx context.Context, v Visitor, id int64, text string) (EventView, error) {
	return EventView{}, errUnbuilt
}
func (*service) AddFile(ctx context.Context, v Visitor, id int64, name string, raw []byte) (FileView, error) {
	return FileView{}, errUnbuilt
}
func (*service) RemoveFile(ctx context.Context, v Visitor, file string) error {
	return errUnbuilt
}
func (*service) OpenFile(ctx context.Context, v Visitor, file string) (File, []byte, error) {
	return File{}, nil, errUnbuilt
}
func (*service) Notices(ctx context.Context, v Visitor) (NoticeList, error) {
	return NoticeList{}, errUnbuilt
}
func (*service) ReadNotices(ctx context.Context, v Visitor, upTo int64) error {
	return errUnbuilt
}
