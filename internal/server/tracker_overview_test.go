package server

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"guildhall/internal/tracker"
)

// 總覽的兩條路由：fakeTracker 也照劇本回答 tracker.Overview。

var _ tracker.Overview = (*fakeTracker)(nil)

func (f *fakeTracker) Progress(_ context.Context, v tracker.Visitor) (tracker.Progress, error) {
	if err := f.called("Progress", v); err != nil {
		return tracker.Progress{}, err
	}
	held := tracker.Held{Subject: "u-bob", Todo: 1, Doing: 2, Review: 3, Returned: 4, DueSoon: 5, Overdue: 6}
	held.Longest.ID, held.Longest.Title, held.Longest.Days = 7, "標題", 8
	nobody := tracker.Held{Todo: 1}
	nobody.Longest.ID = 9
	return tracker.Progress{
		People: []tracker.PersonProgress{{Held: held, Who: fakeBob, Inactive: true}, {Held: nobody}},
		Idle:   []tracker.Who{fakeAlice},
	}, nil
}

func (f *fakeTracker) Quality(_ context.Context, v tracker.Visitor) (tracker.Quality, error) {
	if err := f.called("Quality", v); err != nil {
		return tracker.Quality{}, err
	}
	return tracker.Quality{
		Ranks: map[string]int{"V": 1, "S": 2, "A": 3, "B": 4, "C": 5, "": 6},
		Stays: []tracker.Stay{{Category: tracker.Todo, Count: 3, Median: 1, Worst: 9}},
		// 台北週一零點，是 UTC 的週日；寫出去要是週一。
		Weeks:    []tracker.Week{{Start: time.Date(2026, 3, 1, 16, 0, 0, 0, time.UTC), Opened: 2, Closed: 1}},
		SentBack: []tracker.SentBackBug{{ID: 7, Title: "標題", State: fakeDoing, Times: 3}},
	}, nil
}

func TestTrackerOverviewIsPassedOn(t *testing.T) {
	f, fake := withFake(t)
	client := f.loginClient(t, trackerMember, nil)
	for path, want := range map[string]string{
		"/api/tracker/overview/people": `{"people":[{"who":{"subject":"u-bob","name":"Bob"},"inactive":true,"todo":1,"doing":2,"review":3,"returned":4,"dueSoon":5,"overdue":6,"longest":{"id":7,"title":"標題","days":8}},` +
			`{"who":null,"inactive":false,"todo":1,"doing":0,"review":0,"returned":0,"dueSoon":0,"overdue":0,"longest":{"id":9,"title":"","days":0}}],"idle":[{"subject":"u-alice","name":"Alice"}]}`,
		"/api/tracker/overview/quality": `{"ranks":{"A":3,"B":4,"C":5,"S":2,"V":1,"none":6},"stays":[{"category":"todo","count":3,"median":1,"worst":9}],` +
			`"weeks":[{"start":"2026-03-02","opened":2,"closed":1}],"sentBack":[{"id":7,"title":"標題","state":{"key":"fixing","name":"修正中","category":"doing"},"times":3}]}`,
	} {
		resp, body := f.get(t, client, "GET", path)
		if resp.StatusCode != http.StatusOK || body != want+"\n" {
			t.Errorf("%s: %d\ngot  %s\nwant %s", path, resp.StatusCode, body, want)
		}
		calls := fake.take()
		if len(calls) != 1 || calls[0].Args[0].(tracker.Visitor).Subject != "u-m" {
			t.Errorf("%s: %+v", path, calls)
		}
		fake.failWith(errors.New("broken"))
		if resp, _ := f.get(t, client, "GET", path); resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("%s: a failure is %d", path, resp.StatusCode)
		}
		fake.failWith(nil)
		fake.take()
	}
}
