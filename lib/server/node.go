package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/katbyte/go-kt/prometheus/poller"
	"github.com/katbyte/pandorest/client"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
)

// Subscription asks how the server's subscription stands. The key and the server's ID come back too, and are not read.
func (s *Server) Subscription(ctx context.Context) (poll.Subscription, error) {
	sub, err := client.Record(s.api.GetNodesByNodeSubscription(ctx, pbs.Node))
	if err != nil {
		return poll.Subscription{}, err
	}

	return poll.Subscription{Status: strings.ToLower(sub.Status), NextDue: date(sub.Nextduedate), Checked: at(sub.Checktime)}, nil
}

// Operations asks every datastore how many reads and writes of it are going on now. One that cannot say is left out and said in the error, and the
// rest are kept.
func (s *Server) Operations(ctx context.Context) ([]poll.Operations, error) {
	stores, err := s.api.GetAdminDatastore(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]poll.Operations, 0, len(stores.Answer))
	var failed []error
	for i := range stores.Answer {
		store := stores.Answer[i].Store

		active, err := client.Record(s.api.GetAdminDatastoreByStoreActiveOperations(ctx, store))
		if err != nil {
			failed = append(failed, fmt.Errorf("datastore %s: %w", store, err))

			continue
		}
		out = append(out, poll.Operations{Datastore: store, Read: active.Read, Write: active.Write})
	}

	if len(failed) > 0 {
		return out, poller.Partial(errors.Join(failed...))
	}

	return out, nil
}

// Token asks when the token the server is asked with stops working. A token stops with the user it belongs to, so both are asked.
func (s *Server) Token(ctx context.Context) (poll.Token, error) {
	user, name, ok := strings.Cut(s.o.TokenID, "!")
	if !ok {
		return poll.Token{}, errors.New("the token is not named as user@realm!name, so the server cannot be asked about it")
	}

	token, err := client.Record(s.api.GetAccessUsersByUseridTokenByTokenName(ctx, user, name))
	if err != nil {
		return poll.Token{}, err
	}

	owner, err := client.Record(s.api.GetAccessUsersByUserid(ctx, user))
	if err != nil {
		return poll.Token{}, err
	}

	return poll.Token{Expires: first(at(token.Expire), at(owner.Expire))}, nil
}

// first is the earlier of two times either of which may not be set, and the zero time when neither is.
func first(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero() || a.Before(b):
		return a
	}

	return b
}

// Traffic asks for every rule that limits how fast the server sends and takes data, and how fast data moves under each now. Which networks and
// which users a rule is for come back too, and are not read.
func (s *Server) Traffic(ctx context.Context) ([]poll.TrafficRule, error) {
	rules, err := s.api.GetAdminTrafficControl(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]poll.TrafficRule, 0, len(rules.Answer))
	for i := range rules.Answer {
		r := &rules.Answer[i]
		out = append(out, poll.TrafficRule{Name: r.Name, In: r.CurRateIn, Out: r.CurRateOut, LimitIn: byteSize(r.RateIn), LimitOut: byteSize(r.RateOut), BurstIn: byteSize(r.BurstIn), BurstOut: byteSize(r.BurstOut)})
	}

	return out, nil
}
