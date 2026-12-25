package poll_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/katbyte/go-kt/prometheus/poller"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/poll/polltest"
)

// every is how often the tests poll: the program's own defaults, every 30 seconds, a minute or 5 minutes by area.
var every = poll.DefaultIntervals()

// errDown is a server that is not there.
var errDown = errors.New("connection refused")

func newPoller(t *testing.T, pbs poll.PBS, skip ...poll.Area) *poll.Poller {
	t.Helper()

	p, err := poll.New(pbs, every, skip...)
	if err != nil {
		t.Fatal(err)
	}

	return p
}

// A poll keeps what the server said, and how long the asking took.
func TestAPollKeepsItsAnswers(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{Slow: 2 * time.Second, SystemAnswer: poll.System{Version: "4.2.8"}, DatastoresAnswer: []poll.Datastore{{Name: "backups"}}}
		p := newPoller(t, pbs)

		start := time.Now()
		if err := errors.Join(p.Poll(t.Context(), poll.AreaSystem), p.Poll(t.Context(), poll.AreaDatastores)); err != nil {
			t.Fatal(err)
		}
		s := p.State()

		if r := s.Rounds[poll.AreaDatastores]; !r.Ran || !r.OK || r.Took != 2*time.Second || !r.LastSuccess.Equal(start.Add(4*time.Second)) || r.Failures != 0 {
			t.Errorf("datastores = %+v, want a poll that ran, answered and took 2s", r)
		}

		if !s.System.Known() || s.System.Value.Version != "4.2.8" || !s.Up() {
			t.Errorf("system = %+v, up %t; want the server's version, and the server up", s.System, s.Up())
		}

		if !s.Datastores.Known() || len(s.Datastores.Value) != 1 || s.Groups.Known() {
			t.Errorf("datastores = %+v, groups known %t; want the one datastore and no groups, not asked for", s.Datastores, s.Groups.Known())
		}
	})
}

// A poll asks about its own area and nothing else.
func TestAPollAsksAboutItsOwnArea(t *testing.T) {
	t.Parallel()

	for area := range polltest.Questions {
		pbs := &polltest.PBS{}
		if err := newPoller(t, pbs).Poll(t.Context(), area); err != nil {
			t.Errorf("polling %s: %v", area, err)
		}

		for other, questions := range polltest.Questions {
			for _, question := range questions {
				if want := map[bool]int{true: 1, false: 0}[other == area]; pbs.Asked(question) != want {
					t.Errorf("polling %s asked %s %d times, want %d", area, question, pbs.Asked(question), want)
				}
			}
		}
	}
}

// A question that fails keeps the answer it last had: a server that cannot list its jobs for a minute is still reported on with the jobs it last
// listed.
func TestAFailedQuestionKeepsTheLastGoodAnswer(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{JobsAnswer: make([]poll.Job, 2)}
		p := newPoller(t, pbs)

		if err := p.Poll(t.Context(), poll.AreaJobs); err != nil {
			t.Fatal(err)
		}
		first := time.Now()

		time.Sleep(time.Minute)
		pbs.Fail(polltest.Jobs, errDown)
		_ = p.Poll(t.Context(), poll.AreaJobs)
		s := p.State()

		if r := s.Rounds[poll.AreaJobs]; r.OK || r.Failures != 1 || !r.LastSuccess.Equal(first) {
			t.Errorf("jobs = %+v, want one failure and the first poll as its last success", r)
		}

		if !s.Jobs.Known() || len(s.Jobs.Value) != 2 || !s.Jobs.At.Equal(first) {
			t.Errorf("jobs = %+v, want the two from the first poll", s.Jobs)
		}

		pbs.Fail(polltest.Jobs, nil)
		_ = p.Poll(t.Context(), poll.AreaJobs)
		if r := p.State().Rounds[poll.AreaJobs]; !r.OK || r.Failures != 1 {
			t.Errorf("jobs = %+v, want it answering again with the one failure still counted", r)
		}
	})
}

// Groups that come with an error about one datastore are kept, and the poll still fails: one disk unplugged does not cost the rest their readings,
// and the failure is still seen.
func TestGroupsFromTheDatastoresThatAnsweredAreKept(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{GroupsAnswer: make([]poll.Group, 3)}
		pbs.Fail(polltest.Groups, poller.Partial(errDown))
		p := newPoller(t, pbs)

		if err := p.Poll(t.Context(), poll.AreaSnapshots); err == nil {
			t.Error("a poll that could not read every datastore did not fail")
		}

		if s := p.State(); !s.Groups.Known() || len(s.Groups.Value) != 3 || s.Rounds[poll.AreaSnapshots].OK {
			t.Errorf("groups = %+v, poll %+v; want the three that were read, and a poll that failed", s.Groups, s.Rounds[poll.AreaSnapshots])
		}
	})
}

// Up is the server's own state: another area failing says a read went wrong, not that the server is gone.
func TestUpFollowsTheServersOwnState(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{}
		p := newPoller(t, pbs)

		if s := p.State(); s.Up() || s.Rounds[poll.AreaSystem].Ran {
			t.Error("a server never asked is up")
		}

		pbs.Fail(polltest.Groups, errDown)
		err := p.PollAll(t.Context())
		if s := p.State(); !s.Up() || s.Rounds[poll.AreaSnapshots].OK || err == nil {
			t.Error("a failed poll of snapshots took the server down, or did not fail")
		}

		pbs.Fail("", errDown)
		_ = p.Poll(t.Context(), poll.AreaSystem)
		if s := p.State(); s.Up() || s.Rounds[poll.AreaSystem].Failures != 1 {
			t.Errorf("system = %+v, want the server down after one failure", s.Rounds[poll.AreaSystem])
		}
	})
}

// An area left out is never asked about and has no answer, nor a poll to say how it went, and the rest go on without it. The server itself is asked
// about even with every area left out, so whether it answers is still known.
func TestAnAreaLeftOutIsNeverAsked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		left := []poll.Area{poll.AreaSnapshots, poll.AreaTasks}
		pbs := &polltest.PBS{}
		p := newPoller(t, pbs, left...)

		err := p.PollAll(t.Context())
		if p.Poll(t.Context(), poll.AreaTasks) == nil {
			t.Error("polling tasks, left out, did not say there is no such thing to ask")
		}
		s := p.State()

		for area, questions := range polltest.Questions {
			skipped := slices.Contains(left, area)
			for _, question := range questions {
				if want := map[bool]int{true: 0, false: 1}[skipped]; pbs.Asked(question) != want {
					t.Errorf("%s was asked %d times, want %d", question, pbs.Asked(question), want)
				}
			}

			if _, polled := s.Rounds[area]; polled == skipped {
				t.Errorf("%s has a poll %t, want %t", area, polled, !skipped)
			}
		}

		if s.Groups.Known() || s.Tasks.Known() {
			t.Error("an area left out has an answer")
		}

		if err != nil || !s.Up() || !s.Datastores.Known() || !s.Jobs.Known() {
			t.Errorf("polls %+v (%v); want every one answered, and the areas asked about known", s.Rounds, err)
		}

		pbs = &polltest.PBS{}
		p = newPoller(t, pbs, poll.Areas...)

		if err := p.PollAll(t.Context()); err != nil {
			t.Fatal(err)
		}

		if s := p.State(); pbs.Asked(polltest.System) != 1 || !s.System.Known() || !s.Up() || len(s.Rounds) != 1 {
			t.Errorf("with every area left out the server was asked about itself %d times, up is %t and %d areas were polled; want it asked once, up, and alone", pbs.Asked(polltest.System), s.Up(), len(s.Rounds))
		}
	})
}

// A server that has stopped answering is served from its last answers for three of each area's intervals and no longer: after that they are no
// longer worth showing as current.
func TestAnAnswerIsDroppedOnceStale(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{DatastoresAnswer: make([]poll.Datastore, 1), GroupsAnswer: make([]poll.Group, 3)}
		p := newPoller(t, pbs)
		if err := p.PollAll(t.Context()); err != nil {
			t.Fatal(err)
		}
		pbs.Fail("", errDown)

		time.Sleep(3 * 30 * time.Second)
		_ = p.Poll(t.Context(), poll.AreaSystem)
		if s := p.State(); !s.Datastores.Known() || !s.System.Known() || s.Up() {
			t.Errorf("after three intervals: datastores known %t, system known %t, up %t; want the last answers still served and the server down", s.Datastores.Known(), s.System.Known(), s.Up())
		}

		time.Sleep(time.Second)
		if s := p.State(); s.Datastores.Known() || s.System.Known() {
			t.Error("the answers asked for every 30 seconds outlived three intervals")
		}

		if s := p.State(); !s.Jobs.Known() || !s.Tasks.Known() {
			t.Error("the answers asked for every minute were dropped on another area's clock")
		}

		time.Sleep(3 * time.Minute)
		if s := p.State(); s.Jobs.Known() || s.Tasks.Known() {
			t.Error("the answers asked for every minute outlived three intervals")
		}

		if s := p.State(); !s.Groups.Known() {
			t.Error("the snapshots, asked for every 5 minutes, were dropped on another area's clock")
		}

		time.Sleep(3 * 5 * time.Minute)
		if s := p.State(); s.Groups.Known() {
			t.Error("the snapshots outlived three intervals")
		}
	})
}

// Run asks about everything at once, so the page has something on it as soon as it is served, and then about each area on its own interval until
// it is told to stop.
func TestRunPollsEachAreaOnItsOwnSchedule(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{}
		p := newPoller(t, pbs)

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			p.Run(ctx)
			close(done)
		}()

		synctest.Wait()
		for _, question := range []string{polltest.Datastores, polltest.Jobs, polltest.Groups} {
			if pbs.Asked(question) != 1 {
				t.Errorf("on start: %s asked %d times, want once", question, pbs.Asked(question))
			}
		}

		// ten minutes is 20 more polls every 30 seconds, 10 more every minute, and 2 more every 5 minutes
		time.Sleep(10*time.Minute + time.Second)
		synctest.Wait()
		for question, want := range map[string]int{polltest.Datastores: 21, polltest.Jobs: 11, polltest.Groups: 3} {
			if pbs.Asked(question) != want {
				t.Errorf("after ten minutes: %s asked %d times, want %d", question, pbs.Asked(question), want)
			}
		}

		cancel()
		<-done
	})
}

// A poll is given until the next is due and no longer, so a server that hangs is reported down rather than holding every later poll up behind it.
func TestAPollIsGivenItsInterval(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{Slow: time.Hour}
		p := newPoller(t, pbs)

		_ = p.Poll(t.Context(), poll.AreaSystem)
		_ = p.Poll(t.Context(), poll.AreaSnapshots)
		s := p.State()

		if r := s.Rounds[poll.AreaSystem]; !r.Ran || r.OK || r.Took != 30*time.Second || r.Failures != 1 {
			t.Errorf("system = %+v, want a poll that failed after its 30s", r)
		}

		if r := s.Rounds[poll.AreaSnapshots]; r.OK || r.Took != 5*time.Minute {
			t.Errorf("snapshots = %+v, want a poll that failed after its 5m", r)
		}
	})
}

// A poll cut short because the program is stopping says nothing about the server, and is not counted against it.
func TestStoppingIsNotAFailure(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pbs := &polltest.PBS{Slow: time.Minute}
		p := newPoller(t, pbs)

		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			time.Sleep(time.Second)
			cancel()
		}()
		_ = p.Poll(ctx, poll.AreaSystem)

		if r := p.State().Rounds[poll.AreaSystem]; r.Ran || r.Failures != 0 {
			t.Errorf("system = %+v, want nothing recorded for a poll that was stopped", r)
		}
	})
}

// An area with an interval of nothing, or none at all, would be asked about without pause. One left out needs none.
func TestNewRefusesAnIntervalOfNothing(t *testing.T) {
	t.Parallel()

	for _, area := range poll.Every {
		for _, bad := range []time.Duration{0, -time.Second} {
			intervals := poll.DefaultIntervals()
			intervals[area] = bad

			if _, err := poll.New(&polltest.PBS{}, intervals); err == nil {
				t.Errorf("New accepted %s every %s", area, bad)
			}
		}
	}

	intervals := poll.DefaultIntervals()
	delete(intervals, poll.AreaSnapshots)
	if _, err := poll.New(&polltest.PBS{}, intervals); err == nil {
		t.Error("New accepted snapshots with no interval")
	}

	if _, err := poll.New(&polltest.PBS{}, intervals, poll.AreaSnapshots); err != nil {
		t.Errorf("New refused snapshots left out with no interval: %v", err)
	}
}

// A group's count is every snapshot it keeps, however each was verified, and a run failed when it went wrong or was lost track of.
func TestAGroupsCountAndARunsFailure(t *testing.T) {
	t.Parallel()

	g := poll.Group{Snapshots: map[string]int{poll.VerifiedOK: 3, poll.VerifyFailed: 1, poll.NotVerified: 2}}
	if n := g.Count(); n != 6 {
		t.Errorf("a group of 6 snapshots counts %d", n)
	}

	for result, want := range map[string]bool{poll.ResultOK: false, poll.ResultWarning: false, poll.ResultError: true, poll.ResultUnknown: true} {
		if got := (&poll.Run{Result: result}).Failed(); got != want {
			t.Errorf("a run that ended %s failed %t", result, got)
		}
	}
}
