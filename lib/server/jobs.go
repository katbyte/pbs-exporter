package server

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
)

// Jobs asks for every scheduled job of every kind and how each last went.
func (s *Server) Jobs(ctx context.Context) ([]poll.Job, error) {
	gcs, err := s.api.GetAdminGc(ctx)
	if err != nil {
		return nil, err
	}

	verifies, err := s.api.GetAdminVerify(ctx)
	if err != nil {
		return nil, err
	}

	prunes, err := s.api.GetAdminPrune(ctx)
	if err != nil {
		return nil, err
	}

	syncs, err := s.api.GetAdminSync(ctx, pbs.GetAdminSyncOptions{SyncDirection: "all"})
	if err != nil {
		return nil, err
	}

	out := make([]poll.Job, 0, len(gcs.Answer)+len(verifies.Answer)+len(prunes.Answer)+len(syncs.Answer))
	for i := range gcs.Answer {
		j := &gcs.Answer[i]

		// a garbage collection that has run says how long it took, and 0 for one that failed at once
		took := new(time.Duration(j.Duration) * time.Second)

		// the server does not say of a garbage collection whether it is running
		out = append(out, s.job(poll.GCJob, j.Store, j.Store, j.Schedule != "", false, j.NextRun, ran(j.LastRunState, j.LastRunEndtime, took)))
	}

	for i := range verifies.Answer {
		j := &verifies.Answer[i]
		out = append(out, s.scheduled(poll.VerifyJob, j.Id, j.Store, j.Schedule != "", lastRun{j.LastRunState, j.LastRunUpid, j.LastRunEndtime, j.NextRun}))
	}

	for i := range prunes.Answer {
		j := &prunes.Answer[i]
		out = append(out, s.scheduled(poll.PruneJob, j.Id, j.Store, j.Schedule != "" && !j.Disable, lastRun{j.LastRunState, j.LastRunUpid, j.LastRunEndtime, j.NextRun}))
	}

	for i := range syncs.Answer {
		j := &syncs.Answer[i]
		out = append(out, s.scheduled(poll.SyncJob, j.Id, j.Store, j.Schedule != "", lastRun{j.LastRunState, j.LastRunUpid, j.LastRunEndtime, j.NextRun}))
	}

	return out, nil
}

// lastRun is how a verify, prune or sync job last went and when it runs next, as the server says of each. Times are in seconds since 1970, and 0
// for none.
type lastRun struct {
	// state is how the last run ended, as a task's status is written: OK, WARNINGS: 2, or what went wrong. Empty for a job never run or running now.
	state string
	// upid is the task of the last run, the one running now included.
	upid        string
	ended, next int64
}

// scheduled is a verify, prune or sync job: one whose last run is a task the server names, which says when the run started.
func (s *Server) scheduled(kind poll.JobKind, id, store string, scheduled bool, last lastRun) poll.Job {
	var took *time.Duration
	if started, err := taskStart(last.upid); err == nil && last.ended > 0 {
		took = new(max(at(last.ended).Sub(started), 0))
	}

	// a task named with nothing said of how it ended is running
	running := last.upid != "" && last.state == ""

	return s.job(kind, id, store, scheduled, running, last.next, ran(last.state, last.ended, took))
}

// job is one job in the poller's words. A job running again has its last run as it was last seen to end.
func (s *Server) job(kind poll.JobKind, id, store string, scheduled, running bool, next int64, last *poll.Run) poll.Job {
	key := string(kind) + "/" + id

	// the server still says when a job it has turned off would have run
	if !scheduled {
		next = 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case last != nil:
		s.lastRuns[key] = last
	case running:
		last = s.lastRuns[key]
	}

	return poll.Job{Kind: kind, ID: id, Datastore: store, Scheduled: scheduled, Running: running, Next: at(next), LastRun: last}
}

// ran is how a run ended, from the server's word on it, and nil for a job never run or running now. took is nil when the server does not say how
// long it ran.
func ran(state string, ended int64, took *time.Duration) *poll.Run {
	res, warnings, ok := result(state)
	if !ok {
		return nil
	}

	r := &poll.Run{Result: res, Warnings: warnings, Ended: at(ended)}
	if took != nil {
		r.Took, r.Timed = *took, true
	}

	return r
}

// Tasks asks for the tasks of the last while: what is running now, how many of each kind ended and how, and how the newest backup of each group
// went.
func (s *Server) Tasks(ctx context.Context) (poll.Tasks, error) {
	// a limit of 0 is none: the server lists 50 unless told otherwise
	sinceSec, all := s.o.Now().Add(-s.o.TaskWindow).Unix(), int64(0)
	tasks, err := s.api.GetNodesByNodeTasks(ctx, pbs.Node, pbs.GetNodesByNodeTasksOptions{Since: &sinceSec, Limit: &all})
	if err != nil {
		return poll.Tasks{}, err
	}

	out := poll.Tasks{Running: map[string]int{}, Ended: map[string]map[string]int{}}
	newest := map[[4]string]int{}
	nested := map[string]bool{}
	for i := range tasks.Answer {
		t := &tasks.Answer[i]

		res, _, ended := result(t.Status)
		if !ended || t.Endtime == 0 {
			out.Running[t.WorkerType]++

			continue
		}

		if out.Ended[t.WorkerType] == nil {
			out.Ended[t.WorkerType] = map[string]int{}
		}
		out.Ended[t.WorkerType][res]++

		if t.WorkerType != taskBackup {
			continue
		}

		store, kind, id, ok := backupOf(t.WorkerId)
		if !ok {
			continue
		}

		ns, placed, err := s.namespaceOf(ctx, store, t.Upid, nested)
		if err != nil {
			return poll.Tasks{}, err
		}

		if !placed {
			continue
		}

		b := poll.BackupTask{Datastore: store, Namespace: ns, Type: kind, ID: id, Result: res, Ended: at(t.Endtime), Took: max(time.Duration(t.Endtime-t.Starttime)*time.Second, 0)}
		key := [4]string{store, ns, kind, id}
		if n, seen := newest[key]; !seen {
			newest[key] = len(out.Backups)
			out.Backups = append(out.Backups, b)
		} else if b.Ended.After(out.Backups[n].Ended) {
			out.Backups[n] = b
		}
	}

	s.forget(tasks.Answer)

	return out, nil
}

// namespaceOf is the namespace a backup task wrote to, and false when that cannot be told. A task does not say, so in a datastore with namespaces
// its log is read for it, once. nested is which datastores have namespaces, as learned in this round.
func (s *Server) namespaceOf(ctx context.Context, store, upid string, nested map[string]bool) (ns string, known bool, err error) {
	has, asked := nested[store]
	if !asked {
		namespaces, unlisted := s.api.GetAdminDatastoreByStoreNamespace(ctx, store)
		if unlisted != nil && ctx.Err() != nil {
			return "", false, unlisted
		}

		// a datastore that cannot say has its tasks' logs read
		has = unlisted != nil || slices.ContainsFunc(namespaces.Answer, func(n pbs.GetAdminDatastoreByStoreNamespaceAnswer) bool { return n.Ns != "" })
		nested[store] = has
	}

	if !has {
		return "", true, nil
	}

	s.mu.Lock()
	w, seen := s.wrote[upid]
	s.mu.Unlock()
	if seen {
		return w.ns, w.known, nil
	}

	log, err := s.api.ReadTaskLog(ctx, upid, 0, 1)
	if err != nil {
		if ctx.Err() != nil {
			return "", false, err
		}

		// a log that cannot be read now is tried again next round
		return "", false, nil
	}

	if len(log.Lines) > 0 {
		w.ns, w.known = backupNamespace(log.Lines[0].T)
	}

	s.mu.Lock()
	s.wrote[upid] = w
	s.mu.Unlock()

	return w.ns, w.known, nil
}

// forget drops what was read of each task no longer listed, so what is kept stays as long as the task window.
func (s *Server) forget(tasks []pbs.GetNodesByNodeTasksAnswer) {
	listed := make(map[string]bool, len(tasks))
	for i := range tasks {
		listed[tasks[i].Upid] = true
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	maps.DeleteFunc(s.wrote, func(upid string, _ written) bool { return !listed[upid] })
}
