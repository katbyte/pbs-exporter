// Package polltest is a backup server for tests: one that answers what it is told to, fails when told to, and counts what it was asked.
package polltest

import (
	"context"
	"sync"
	"time"

	"github.com/katbyte/pbs-exporter/lib/poll"
)

// The questions a server is asked, as Fail and Asked name them.
const (
	System     = "system"
	Datastores = "datastores"
	Groups     = "groups"
	Jobs       = "jobs"
	Tasks      = "tasks"
	Updates    = "updates"

	Subscription = "subscription"
	Operations   = "operations"
	Token        = "token"
	Traffic      = "traffic"
)

// Questions is the questions put about each area.
var Questions = map[poll.Area][]string{poll.AreaSystem: {System}, poll.AreaDatastores: {Datastores}, poll.AreaSnapshots: {Groups}, poll.AreaJobs: {Jobs}, poll.AreaTasks: {Tasks}, poll.AreaUpdates: {Updates}, poll.AreaSubscription: {Subscription}, poll.AreaOperations: {Operations}, poll.AreaToken: {Token}, poll.AreaTraffic: {Traffic}}

// PBS answers each question with the value set for it. The zero value is a server with nothing on it; set the fields before it is polled.
type PBS struct {
	SystemAnswer     poll.System
	DatastoresAnswer []poll.Datastore
	GroupsAnswer     []poll.Group
	JobsAnswer       []poll.Job
	TasksAnswer      poll.Tasks
	UpdatesAnswer    int

	SubscriptionAnswer poll.Subscription
	OperationsAnswer   []poll.Operations
	TokenAnswer        poll.Token
	TrafficAnswer      []poll.TrafficRule

	// Slow is how long every question takes to answer, or until the context ends if that is sooner.
	Slow time.Duration

	mu      sync.Mutex
	failing map[string]error
	asked   map[string]int
}

// Fail makes one question fail with err from now on, and every question when question is "". A nil err puts it right again.
func (s *PBS) Fail(question string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failing == nil {
		s.failing = map[string]error{}
	}
	s.failing[question] = err
}

// Asked is how many times a question has been put.
func (s *PBS) Asked(question string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.asked[question]
}

// answer counts the question, takes as long as Slow says, and gives the error it was told to fail with.
func (s *PBS) answer(ctx context.Context, question string) error {
	s.mu.Lock()
	if s.asked == nil {
		s.asked = map[string]int{}
	}
	s.asked[question]++
	err := s.failing[question]
	if err == nil {
		err = s.failing[""]
	}
	s.mu.Unlock()

	if s.Slow > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.Slow):
		}
	}

	return err
}

func (s *PBS) System(ctx context.Context) (poll.System, error) {
	return s.SystemAnswer, s.answer(ctx, System)
}

func (s *PBS) Datastores(ctx context.Context) ([]poll.Datastore, error) {
	return s.DatastoresAnswer, s.answer(ctx, Datastores)
}

func (s *PBS) Groups(ctx context.Context) ([]poll.Group, error) {
	return s.GroupsAnswer, s.answer(ctx, Groups)
}

func (s *PBS) Jobs(ctx context.Context) ([]poll.Job, error) {
	return s.JobsAnswer, s.answer(ctx, Jobs)
}

func (s *PBS) Tasks(ctx context.Context) (poll.Tasks, error) {
	return s.TasksAnswer, s.answer(ctx, Tasks)
}

func (s *PBS) Updates(ctx context.Context) (int, error) {
	return s.UpdatesAnswer, s.answer(ctx, Updates)
}

func (s *PBS) Subscription(ctx context.Context) (poll.Subscription, error) {
	return s.SubscriptionAnswer, s.answer(ctx, Subscription)
}

func (s *PBS) Operations(ctx context.Context) ([]poll.Operations, error) {
	return s.OperationsAnswer, s.answer(ctx, Operations)
}

func (s *PBS) Token(ctx context.Context) (poll.Token, error) {
	return s.TokenAnswer, s.answer(ctx, Token)
}

func (s *PBS) Traffic(ctx context.Context) ([]poll.TrafficRule, error) {
	return s.TrafficAnswer, s.answer(ctx, Traffic)
}
