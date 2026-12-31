package poll

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/katbyte/go-kt/prometheus/poller"
	"github.com/prometheus/client_golang/prometheus"
)

// Namespace starts the name of every reading on the page, the poller's own of how the asking goes among them.
const Namespace = "pbs"

// Area is one part of the server, asked about on a schedule of its own: its jobs, say.
type Area string

// The areas, as the settings name them.
const (
	// AreaSystem is the server itself. It is always asked about, since it is what says the server is answering at all.
	AreaSystem       Area = "system"
	AreaDatastores   Area = "datastores"
	AreaSnapshots    Area = "snapshots"
	AreaJobs         Area = "jobs"
	AreaTasks        Area = "tasks"
	AreaUpdates      Area = "updates"
	AreaSubscription Area = "subscription"
	// AreaOperations is the reads and writes going on in each datastore now.
	AreaOperations Area = "operations"
	// AreaToken is the token the server is asked with, and AreaTraffic the rules that limit how fast it sends and takes data.
	AreaToken   Area = "token"
	AreaTraffic Area = "traffic"
)

// Areas is every area the settings may leave out, in the order the settings list them.
var Areas = []Area{AreaDatastores, AreaSnapshots, AreaJobs, AreaTasks, AreaUpdates, AreaSubscription, AreaOperations, AreaToken, AreaTraffic}

// Every is every area, the server itself first, in the order the page lists them.
var Every = append([]Area{AreaSystem}, Areas...)

// Intervals is how often each area is asked about. A poll is also given that long to finish, so one never overlaps the next.
type Intervals map[Area]time.Duration

// DefaultIntervals is how often each area is asked about unless the settings say otherwise. How full a datastore is changes by the minute and is
// cheap to ask, so it is asked as often as a scrape every 30 seconds reads. Jobs and tasks change when one runs. Listing snapshots has the server
// read every one of them, and a backup is taken a few times a day at most, so they are asked about less. The server looks for updates once a day.
// What is going on in a datastore and how fast data moves change by the second, and a subscription and a token run out on a day known long before.
func DefaultIntervals() Intervals {
	return Intervals{AreaSystem: 30 * time.Second, AreaDatastores: 30 * time.Second, AreaJobs: time.Minute, AreaTasks: time.Minute, AreaSnapshots: 5 * time.Minute, AreaUpdates: time.Hour, AreaSubscription: time.Hour, AreaOperations: 30 * time.Second, AreaToken: time.Hour, AreaTraffic: 30 * time.Second}
}

// State is what is known of the server: the last good answer to each question, and how the last poll of each area went.
type State struct {
	System     poller.Answer[System]
	Datastores poller.Answer[[]Datastore]
	Groups     poller.Answer[[]Group]
	Jobs       poller.Answer[[]Job]
	Tasks      poller.Answer[Tasks]
	Updates    poller.Answer[int]

	Subscription poller.Answer[Subscription]
	Operations   poller.Answer[[]Operations]
	Token        poller.Answer[Token]
	Traffic      poller.Answer[[]TrafficRule]

	// Rounds is how the last poll of each area asked about went. An area left out has none.
	Rounds map[Area]poller.Round
}

// Up says whether the server answered the last time it was asked about itself. One area failing says a read went wrong, not that the server is gone.
func (s *State) Up() bool { return s.Rounds[AreaSystem].OK }

// Poller asks one server about each area on that area's own schedule, keeps the last good answer to each question, and writes how the asking goes
// as readings of its own: pbs_poll_duration_seconds and the rest.
type Poller struct {
	asks *poller.Poller[struct{}]
	// areas is the areas asked about, in the order of Every.
	areas []Area

	system     *poller.Kept[System]
	datastores *poller.Kept[[]Datastore]
	groups     *poller.Kept[[]Group]
	jobs       *poller.Kept[[]Job]
	tasks      *poller.Kept[Tasks]
	updates    *poller.Kept[int]

	subscription *poller.Kept[Subscription]
	operations   *poller.Kept[[]Operations]
	token        *poller.Kept[Token]
	traffic      *poller.Kept[[]TrafficRule]
}

// New is a poller for one server that asks about every area but those in skip, each as often as every says. It asks nothing until Run or Poll.
func New(pbs PBS, every Intervals, skip ...Area) (*Poller, error) {
	asks, err := poller.New(poller.Options[struct{}]{Namespace: Namespace, Kind: "backup server"})
	if err != nil {
		return nil, err
	}

	p := &Poller{asks: asks, areas: slices.DeleteFunc(slices.Clone(Every), func(a Area) bool { return a != AreaSystem && slices.Contains(skip, a) })}
	for _, area := range p.areas {
		if every[area] <= 0 {
			return nil, fmt.Errorf("%s has to be asked about every so often, and not every %s", area, every[area])
		}

		p.ask(pbs, area, asks.Schedule(string(area), every[area]))
	}

	return p, nil
}

// ask puts the question about one area on its schedule.
func (p *Poller) ask(pbs PBS, area Area, s *poller.Schedule[struct{}]) {
	switch area {
	case AreaSystem:
		p.system = poller.AskOne(s, "system", pbs.System)
	case AreaDatastores:
		p.datastores = poller.AskOne(s, "datastores", pbs.Datastores)
	case AreaSnapshots:
		p.groups = poller.AskOne(s, "snapshots", pbs.Groups)
	case AreaJobs:
		p.jobs = poller.AskOne(s, "jobs", pbs.Jobs)
	case AreaTasks:
		p.tasks = poller.AskOne(s, "tasks", pbs.Tasks)
	case AreaUpdates:
		p.updates = poller.AskOne(s, "updates", pbs.Updates)
	case AreaSubscription:
		p.subscription = poller.AskOne(s, "subscription", pbs.Subscription)
	case AreaOperations:
		p.operations = poller.AskOne(s, "operations", pbs.Operations)
	case AreaToken:
		p.token = poller.AskOne(s, "token", pbs.Token)
	case AreaTraffic:
		p.traffic = poller.AskOne(s, "traffic", pbs.Traffic)
	}
}

// Run polls until the context ends: every area at once on start, then each on its own interval.
func (p *Poller) Run(ctx context.Context) { p.asks.Run(ctx) }

// PollAll polls every area once, all at once, as Run does on start, and says which failed. Why each did is in the log.
func (p *Poller) PollAll(ctx context.Context) error { return p.asks.PollAll(ctx) }

// Poll asks about one area now, records how it went, and says what failed and why. A question that fails leaves its last good answer where it was.
// An area left out is not asked about.
func (p *Poller) Poll(ctx context.Context, area Area) error { return p.asks.Poll(ctx, string(area)) }

// Describe names the poller's readings of how the asking goes.
func (p *Poller) Describe(ch chan<- *prometheus.Desc) { p.asks.Describe(ch) }

// Collect writes how the asking goes: how often each area is asked about, how long its last poll took, how many have failed and when one last
// succeeded.
func (p *Poller) Collect(ch chan<- prometheus.Metric) { p.asks.Collect(ch) }

// State is what is known of the server now, without asking it anything. An answer older than three of its area's intervals is left out: the server
// has stopped answering, and what it last said is no longer worth showing as current. An area left out has no answer.
func (p *Poller) State() State {
	rounds := make(map[Area]poller.Round, len(p.areas))
	for _, area := range p.areas {
		rounds[area] = p.asks.Round("", string(area))
	}

	return State{System: p.system.Answer(), Datastores: p.datastores.Answer(), Groups: p.groups.Answer(), Jobs: p.jobs.Answer(), Tasks: p.tasks.Answer(), Updates: p.updates.Answer(), Subscription: p.subscription.Answer(), Operations: p.operations.Answer(), Token: p.token.Answer(), Traffic: p.traffic.Answer(), Rounds: rounds}
}
