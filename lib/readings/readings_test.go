package readings_test

import (
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/katbyte/go-kt/prometheus/metrics"
	"github.com/katbyte/go-kt/prometheus/metricstest"
	"github.com/katbyte/go-kt/prometheus/poller"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/readings"
)

// saved is where the page is kept as it was last agreed.
const saved = "testdata/page.txt"

const (
	mb  = int64(1000 * 1000)
	gib = int64(1) << 30
	tib = int64(1) << 40
	day = 24 * time.Hour
)

// fixed is a server whose state is whatever the test says.
type fixed poll.State

func (f *fixed) State() poll.State { return poll.State(*f) }

// answered is an answer given now.
func answered[T any](value T) poller.Answer[T] {
	return poller.Answer[T]{Value: value, At: time.Now()}
}

// ran is every area polled and answering.
func ran() map[poll.Area]poller.Round {
	rounds := map[poll.Area]poller.Round{}
	for _, area := range poll.Every {
		rounds[area] = poller.Round{Ran: true, OK: true, Took: time.Second, LastSuccess: time.Now()}
	}

	return rounds
}

// pbs is a server that has answered everything. It has a datastore in use and filling, one on a disk not plugged in, and one in read-only
// maintenance. Its groups have snapshots verified, failed and never checked, one is in a namespace, one is protected and one encrypted. It has a job
// of every kind, one running, one with warnings and one failed, a backup that failed for a guest with no snapshot at all, and two updates waiting.
// It has a subscription, a datastore being read and written, a token that expires, and two traffic control rules.
func pbs() *fixed {
	now := time.Now()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	return &fixed{
		System: answered(poll.System{Version: "4.2.8", CertificateExpires: now.Add(300 * day)}),
		Datastores: answered([]poll.Datastore{
			{Name: "backups", Backend: "filesystem", MountStatus: "nonremovable", Maintenance: poll.NoMaintenance, Size: new(16 * tib), Used: new(2 * tib), Available: new(14 * tib), FullAt: now.Add(400 * day), GC: &poll.GC{DiskBytes: 2 * tib, IndexBytes: 31 * tib, DiskChunks: 1650211, IndexFiles: 412, RemovedBytes: 48 * gib, PendingBytes: 3 * gib, RemovedChunks: 18233, PendingChunks: 1201, BadChunks: 2, RemovedBad: 1, Cache: &poll.GCCache{Hits: 1200000, Misses: 450211}}},
			{Name: "usb", Backend: "filesystem", MountStatus: "notmounted", Maintenance: poll.NoMaintenance, Unreadable: true},
			{Name: "archive", Backend: "filesystem", MountStatus: "nonremovable", Maintenance: "read-only", Size: new(4 * tib), Used: new(3 * tib), Available: new(tib)},
		}),
		Groups: answered([]poll.Group{
			{Datastore: "backups", Type: "vm", ID: "100", Name: "web", Snapshots: map[string]int{poll.VerifiedOK: 2, poll.NotVerified: 1}, Protected: 1, Newest: poll.Snapshot{At: ago(10 * time.Hour), Size: new(34 * gib), Verification: poll.NotVerified}, Oldest: ago(58 * time.Hour)},
			{Datastore: "backups", Type: "vm", ID: "101", Name: "files", Snapshots: map[string]int{poll.VerifyFailed: 1, poll.VerifiedOK: 1}, Newest: poll.Snapshot{At: ago(11 * time.Hour), Size: new(120 * gib), Verification: poll.VerifyFailed, Verified: ago(10*time.Hour + 30*time.Minute)}, Oldest: ago(35 * time.Hour)},
			{Datastore: "backups", Type: "ct", ID: "200", Name: "dns", Snapshots: map[string]int{poll.VerifiedOK: 1, poll.NotVerified: 1}, Newest: poll.Snapshot{At: ago(12 * time.Hour), Size: new(2 * gib), Verification: poll.NotVerified}, Oldest: ago(36 * time.Hour)},
			{Datastore: "backups", Namespace: "lab", Type: "vm", ID: "100", Name: "lab-web", Snapshots: map[string]int{poll.NotVerified: 1}, Newest: poll.Snapshot{At: ago(3 * day), Size: new(8 * gib), Verification: poll.NotVerified}, Oldest: ago(3 * day)},
			{Datastore: "archive", Type: "vm", ID: "300", Name: "old-mail", Snapshots: map[string]int{poll.VerifiedOK: 1}, Newest: poll.Snapshot{At: ago(200 * day), Size: new(60 * gib), Verification: poll.VerifiedOK, Verified: ago(199 * day), Encrypted: true}, Oldest: ago(200 * day)},
		}),
		Jobs: answered([]poll.Job{
			{Kind: poll.GCJob, ID: "backups", Datastore: "backups", Scheduled: true, Next: now.Add(15 * time.Hour), LastRun: &poll.Run{Result: poll.ResultOK, Ended: ago(9 * time.Hour), Took: 312 * time.Second, Timed: true}},
			{Kind: poll.GCJob, ID: "usb", Datastore: "usb"},
			{Kind: poll.VerifyJob, ID: "verify-weekly", Datastore: "backups", Scheduled: true, Next: now.Add(5 * day), LastRun: &poll.Run{Result: poll.ResultOK, Ended: ago(2 * day), Took: 135 * time.Minute, Timed: true}},
			{Kind: poll.VerifyJob, ID: "verify-lab", Datastore: "backups", Running: true},
			{Kind: poll.PruneJob, ID: "prune-daily", Datastore: "backups", Scheduled: true, Next: now.Add(16 * time.Hour), LastRun: &poll.Run{Result: poll.ResultWarning, Warnings: 2, Ended: ago(8 * time.Hour), Took: 40 * time.Second, Timed: true}},
			{Kind: poll.SyncJob, ID: "copy-to-usb", Datastore: "usb", Scheduled: true, Next: now.Add(5 * time.Minute), LastRun: &poll.Run{Result: poll.ResultError, Ended: ago(time.Hour), Took: time.Second, Timed: true}},
		}),
		Tasks: answered(poll.Tasks{
			Running: map[string]int{"backup": 1, "verificationjob": 1},
			Ended:   map[string]map[string]int{"backup": {poll.ResultOK: 3, poll.ResultError: 2}, "syncjob": {poll.ResultError: 1}, "reader": {poll.ResultOK: 1}, "verify": {poll.ResultUnknown: 1}},
			Backups: []poll.BackupTask{
				{Datastore: "backups", Type: "vm", ID: "102", Result: poll.ResultError, Ended: ago(6 * time.Hour), Took: 20 * time.Second},
				{Datastore: "backups", Type: "vm", ID: "100", Result: poll.ResultOK, Ended: ago(10 * time.Hour), Took: 10 * time.Minute},
				{Datastore: "backups", Type: "vm", ID: "101", Result: poll.ResultUnknown, Ended: ago(11 * time.Hour), Took: 25 * time.Minute},
			},
		}),
		Updates: answered(2),

		Subscription: answered(poll.Subscription{Status: "active", NextDue: now.Add(200 * day), Checked: ago(5 * time.Hour)}),
		Operations:   answered([]poll.Operations{{Datastore: "backups", Read: 1, Write: 2}, {Datastore: "archive"}}),
		Token:        answered(poll.Token{Expires: now.Add(90 * day)}),
		Traffic:      answered([]poll.TrafficRule{{Name: "offsite", In: 20 * mb, Out: 3 * mb, LimitIn: new(100 * mb), LimitOut: new(50 * mb), BurstIn: new(200 * mb)}, {Name: "watched"}}),

		Rounds: ran(),
	}
}

// down is a server that has been asked once about itself and did not answer.
func down() *fixed {
	return &fixed{Rounds: map[poll.Area]poller.Round{poll.AreaSystem: {Ran: true, Took: 30 * time.Second, Failures: 1}}}
}

// page is the page of this server's readings, with the labels on every one.
func page(t *testing.T, source readings.Source, labels map[string]string) string {
	t.Helper()

	p, err := metrics.New(metrics.Options{Name: "pbs-exporter", Labels: labels}, readings.New(source))
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := p.Write(&out); err != nil {
		t.Fatal(err)
	}

	return out.String()
}

// write is the page as a scrape reads it with the settings left alone.
func write(t *testing.T, source readings.Source) string {
	t.Helper()

	return page(t, source, nil)
}

// lines is the page's readings without the comments above each, and without the one line that changes with the Go it was built by.
func lines(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "pbs_exporter_build_info") {
			out = append(out, line)
		}
	}

	return out
}

// has says whether the page holds a reading that starts as given: its name, or its name and labels.
func has(text, start string) bool {
	for _, line := range lines(text) {
		if strings.HasPrefix(line, start) {
			return true
		}
	}

	return false
}

// absent fails the test for each of these readings the page holds.
func absent(t *testing.T, got string, not ...string) {
	t.Helper()

	for _, n := range not {
		if has(got, n) {
			t.Errorf("the page has %s, which there is nothing to say of:\n%s", n, strings.Join(lines(got), "\n"))
		}
	}
}

// is fails the test unless the page has one reading of this name with these labels, of this value.
func is(t *testing.T, got, name string, labels map[string]string, want float64) {
	t.Helper()

	v, ok := metricstest.One(t, got, name, labels)
	if !ok {
		t.Errorf("the page has no one %s%v", name, labels)

		return
	}

	if v != want {
		t.Errorf("%s%v is %v, not %v", name, labels, v, want)
	}
}

// The page is what dashboards and alerts are written against, so the whole of it is kept in testdata/page.txt and any change to a name, a label
// or a help text shows up as a difference there. It is written at the start of the year 2000, where the test's clock begins.
func TestThePageIsWhatWasSaved(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		metricstest.Saved(t, write(t, pbs()), saved)
	})
}

// The names follow the conventions Prometheus checks for: a unit at the end, _total on what only goes up, help on everything.
func TestThePageFollowsTheNamingConventions(t *testing.T) {
	t.Parallel()

	metricstest.Lint(t, write(t, pbs()))
}

// No label whoever runs the program is likely to want is one a reading already has, so the page can still be made with them on it.
func TestTheLabelsAnyoneWouldSetCanBeSet(t *testing.T) {
	t.Parallel()

	got := page(t, pbs(), map[string]string{"hostname": "pbs", "host": "pbs", "job": "pbs", "instance": "pbs", "site": "home", "server": "pbs", "cluster": "home"})

	for _, line := range lines(got) {
		if !strings.Contains(line, `hostname="pbs"`) {
			t.Errorf("a reading without the labels: %s", line)
		}
	}
}

// A server that has never been asked has no readings at all, and one that was asked and did not answer has only that it is down: a datastore
// reported with room to spare, or a backup reported fine, would say something nobody knows.
func TestAServerThatNeverAnsweredHasNoReadingsOfItsState(t *testing.T) {
	t.Parallel()

	if got := lines(write(t, &fixed{})); len(got) != 0 {
		t.Errorf("a server never asked has readings: %v", got)
	}

	if got := lines(write(t, down())); len(got) != 1 || got[0] != "pbs_up 0" {
		t.Errorf("a server that did not answer has %v, not only pbs_up 0", got)
	}
}

// Each datastore: how full it is when it can say, its mount status and maintenance as one of each set, and when it will be full only while it is
// filling.
func TestDatastores(t *testing.T) {
	t.Parallel()

	got := write(t, pbs())

	is(t, got, "pbs_datastore_info", map[string]string{"datastore": "backups", "backend": "filesystem"}, 1)
	is(t, got, "pbs_datastore_available_bytes", map[string]string{"datastore": "backups"}, float64(14*tib))
	is(t, got, "pbs_datastore_gc_bad_chunks", map[string]string{"datastore": "backups"}, 2)
	is(t, got, "pbs_datastore_gc_removed_bad_chunks", map[string]string{"datastore": "backups"}, 1)
	is(t, got, "pbs_datastore_gc_index_files", map[string]string{"datastore": "backups"}, 412)
	is(t, got, "pbs_datastore_gc_removed_chunks", map[string]string{"datastore": "backups"}, 18233)
	is(t, got, "pbs_datastore_gc_pending_chunks", map[string]string{"datastore": "backups"}, 1201)
	is(t, got, "pbs_datastore_gc_cache_hits", map[string]string{"datastore": "backups"}, 1200000)
	is(t, got, "pbs_datastore_gc_cache_misses", map[string]string{"datastore": "backups"}, 450211)
	is(t, got, "pbs_datastore_mount_status", map[string]string{"datastore": "usb", "status": "notmounted"}, 1)
	is(t, got, "pbs_datastore_mount_status", map[string]string{"datastore": "usb", "status": "mounted"}, 0)
	is(t, got, "pbs_datastore_unreadable", map[string]string{"datastore": "usb"}, 1)
	is(t, got, "pbs_datastore_unreadable", map[string]string{"datastore": "backups"}, 0)
	is(t, got, "pbs_datastore_maintenance", map[string]string{"datastore": "archive", "mode": "read-only"}, 1)
	is(t, got, "pbs_datastore_maintenance", map[string]string{"datastore": "archive", "mode": "none"}, 0)
	is(t, got, "pbs_datastore_maintenance", map[string]string{"datastore": "backups", "mode": "none"}, 1)

	absent(t, got, `pbs_datastore_size_bytes{datastore="usb"}`, `pbs_datastore_full_timestamp_seconds{datastore="archive"}`, `pbs_datastore_gc_disk_bytes{datastore="archive"}`)
	if !has(got, `pbs_datastore_full_timestamp_seconds{datastore="backups"}`) {
		t.Error("a datastore filling has no date it will be full")
	}

	s := pbs()
	s.Datastores = answered([]poll.Datastore{{Name: "new", Maintenance: poll.NoMaintenance}})
	absent(t, write(t, s), "pbs_datastore_mount_status")

	// an older server says nothing of what its garbage collection remembered, and the rest of what it found is still written
	s = pbs()
	s.Datastores.Value[0].GC.Cache = nil
	got = write(t, s)
	absent(t, got, "pbs_datastore_gc_cache_hits", "pbs_datastore_gc_cache_misses")
	is(t, got, "pbs_datastore_gc_removed_chunks", map[string]string{"datastore": "backups"}, 18233)
}

// How many groups and snapshots each datastore keeps, every namespace counted, at 0 for a type it has none of and for a datastore with none at all.
// A datastore that cannot be read, as a disk not plugged in, is not said to be empty.
func TestGroupsAndSnapshotsAreCountedByDatastore(t *testing.T) {
	t.Parallel()

	got := write(t, pbs())

	for _, want := range []struct {
		store, kind      string
		groups, snapshot float64
	}{{"backups", "vm", 3, 6}, {"backups", "ct", 1, 2}, {"backups", "host", 0, 0}, {"archive", "vm", 1, 1}} {
		is(t, got, "pbs_datastore_groups", map[string]string{"datastore": want.store, "type": want.kind}, want.groups)
		is(t, got, "pbs_datastore_snapshots", map[string]string{"datastore": want.store, "type": want.kind}, want.snapshot)
	}
	absent(t, got, `pbs_datastore_groups{datastore="usb"`, `pbs_datastore_snapshots{datastore="usb"`)

	// the same disk plugged in, with nothing on it
	s := pbs()
	for i := range s.Datastores.Value {
		if s.Datastores.Value[i].Name == "usb" {
			s.Datastores.Value[i].Unreadable = false
		}
	}
	got = write(t, s)
	is(t, got, "pbs_datastore_groups", map[string]string{"datastore": "usb", "type": "vm"}, 0)
	is(t, got, "pbs_datastore_snapshots", map[string]string{"datastore": "usb", "type": "vm"}, 0)

	// without the list of datastores, those with groups are still counted
	s = pbs()
	s.Datastores = poller.Answer[[]poll.Datastore]{}
	got = write(t, s)
	is(t, got, "pbs_datastore_groups", map[string]string{"datastore": "backups", "type": "vm"}, 3)
	absent(t, got, `pbs_datastore_groups{datastore="usb"`)
}

// Each group's snapshots by how they verified, and its newest snapshot: when, how big, whether it is encrypted, and how and when its verify went.
func TestEachGroupAndItsNewestSnapshot(t *testing.T) {
	t.Parallel()

	got := write(t, pbs())
	web := map[string]string{"datastore": "backups", "namespace": "", "type": "vm", "id": "100", "name": "web"}
	with := func(labels map[string]string, name, value string) map[string]string {
		out := map[string]string{name: value}
		maps.Copy(out, labels)

		return out
	}

	is(t, got, "pbs_group_snapshots", with(web, "verification", "ok"), 2)
	is(t, got, "pbs_group_snapshots", with(web, "verification", "none"), 1)
	is(t, got, "pbs_group_snapshots", with(web, "verification", "failed"), 0)
	is(t, got, "pbs_group_protected_snapshots", web, 1)
	is(t, got, "pbs_group_unfinished_snapshots", web, 0)
	is(t, got, "pbs_group_last_backup_size_bytes", web, float64(34*gib))
	is(t, got, "pbs_group_last_backup_verification", with(web, "state", "none"), 1)
	is(t, got, "pbs_group_last_backup_verification", with(web, "state", "ok"), 0)

	is(t, got, "pbs_group_last_backup_encrypted", web, 0)
	absent(t, got, `pbs_group_last_backup_verified_timestamp_seconds{datastore="backups",id="100",name="web",namespace=""`)

	files := map[string]string{"datastore": "backups", "id": "101", "name": "files"}
	is(t, got, "pbs_group_last_backup_verification", with(files, "state", "failed"), 1)

	s := pbs()
	old := s.Groups.Value[4].Newest
	got = write(t, s)
	is(t, got, "pbs_group_last_backup_encrypted", map[string]string{"datastore": "archive", "id": "300"}, 1)
	is(t, got, "pbs_group_last_backup_verified_timestamp_seconds", map[string]string{"datastore": "archive", "id": "300"}, seconds(old.Verified))

	lab := map[string]string{"datastore": "backups", "namespace": "lab", "id": "100"}
	is(t, got, "pbs_group_last_backup_size_bytes", lab, float64(8*gib))
}

// A group whose only backup is still being written is counted, and nothing is said of a newest snapshot it does not have.
func TestAGroupWithNoFinishedSnapshotSaysNothingOfANewest(t *testing.T) {
	t.Parallel()

	s := pbs()
	s.Groups.Value = append(s.Groups.Value, poll.Group{Datastore: "backups", Type: "vm", ID: "103", Snapshots: map[string]int{poll.NotVerified: 1}, Unfinished: 1})

	got := write(t, s)
	is(t, got, "pbs_group_snapshots", map[string]string{"datastore": "backups", "id": "103", "verification": "none"}, 1)
	is(t, got, "pbs_group_unfinished_snapshots", map[string]string{"datastore": "backups", "id": "103"}, 1)
	is(t, got, "pbs_group_protected_snapshots", map[string]string{"datastore": "backups", "id": "103"}, 0)

	for _, name := range []string{"last_backup_timestamp_seconds", "first_backup_timestamp_seconds", "last_backup_size_bytes", "last_backup_verification", "last_backup_verified_timestamp_seconds", "last_backup_encrypted"} {
		absent(t, got, `pbs_group_`+name+`{datastore="backups",id="103"`)
	}
}

// The newest backup of each group says whether it failed and how long it took, under the group's name when it has snapshots: one that failed for a
// guest never backed up has no name to give, and is on the page all the same.
func TestAFailedBackupShowsOnItsGroup(t *testing.T) {
	t.Parallel()

	got := write(t, pbs())

	is(t, got, "pbs_group_last_backup_task_failed", map[string]string{"id": "102", "name": ""}, 1)
	is(t, got, "pbs_group_last_backup_task_failed", map[string]string{"id": "100", "namespace": "", "name": "web"}, 0)
	is(t, got, "pbs_group_last_backup_task_failed", map[string]string{"id": "101", "name": "files"}, 1)
	is(t, got, "pbs_group_last_backup_task_duration_seconds", map[string]string{"id": "100", "namespace": "", "name": "web"}, 600)
	is(t, got, "pbs_group_last_backup_task_duration_seconds", map[string]string{"id": "102"}, 20)

	// without the groups, the backups are still on the page, with no names
	s := pbs()
	s.Groups = poller.Answer[[]poll.Group]{}
	is(t, write(t, s), "pbs_group_last_backup_task_failed", map[string]string{"id": "100", "name": ""}, 0)
}

// Each job: whether it is scheduled and running, how its last run went, and how many of each kind there are and have failed, at 0 for a kind with
// none.
func TestJobs(t *testing.T) {
	t.Parallel()

	got := write(t, pbs())
	gc := map[string]string{"kind": "gc", "id": "backups", "datastore": "backups"}
	lab := map[string]string{"kind": "verify", "id": "verify-lab"}
	sync := map[string]string{"kind": "sync", "id": "copy-to-usb"}

	is(t, got, "pbs_jobs", map[string]string{"kind": "gc"}, 2)
	is(t, got, "pbs_jobs", map[string]string{"kind": "prune"}, 1)
	is(t, got, "pbs_jobs_failed", map[string]string{"kind": "sync"}, 1)
	is(t, got, "pbs_jobs_failed", map[string]string{"kind": "gc"}, 0)
	is(t, got, "pbs_job_scheduled", gc, 1)
	is(t, got, "pbs_job_last_run_duration_seconds", gc, 312)
	is(t, got, "pbs_job_running", lab, 1)
	is(t, got, "pbs_job_scheduled", lab, 0)
	is(t, got, "pbs_job_last_run_failed", sync, 1)
	is(t, got, "pbs_job_running", sync, 0)
	is(t, got, "pbs_job_last_run_warnings", map[string]string{"id": "prune-daily"}, 2)

	absent(t, got, `pbs_job_running{datastore="backups",id="backups",kind="gc"}`, `pbs_job_last_run_failed{datastore="backups",id="verify-lab"`, `pbs_job_next_run_timestamp_seconds{datastore="usb",id="usb"`, `pbs_job_last_run_timestamp_seconds{datastore="usb",id="usb"`)
}

// A run that took under a second took 0 seconds, which is not the same as a run the server gave no time for.
func TestARunUnderASecondTookNoTime(t *testing.T) {
	t.Parallel()

	s := pbs()
	ended := time.Now().Add(-time.Hour)
	s.Jobs = answered([]poll.Job{
		{Kind: poll.PruneJob, ID: "quick", Datastore: "backups", LastRun: &poll.Run{Result: poll.ResultOK, Ended: ended, Timed: true}},
		{Kind: poll.PruneJob, ID: "untimed", Datastore: "backups", LastRun: &poll.Run{Result: poll.ResultOK, Ended: ended}},
	})

	got := write(t, s)
	is(t, got, "pbs_job_last_run_duration_seconds", map[string]string{"id": "quick"}, 0)
	absent(t, got, `pbs_job_last_run_duration_seconds{datastore="backups",id="untimed"`)
}

// Tasks running and ended, by kind and result: the kinds a server always has at 0 when there were none, and any other kind there turns out to be.
func TestTasks(t *testing.T) {
	t.Parallel()

	got := write(t, pbs())

	is(t, got, "pbs_tasks_running", map[string]string{"type": "backup"}, 1)
	is(t, got, "pbs_tasks_running", map[string]string{"type": "garbage_collection"}, 0)
	is(t, got, "pbs_tasks", map[string]string{"type": "backup", "result": "error"}, 2)
	is(t, got, "pbs_tasks", map[string]string{"type": "backup", "result": "warning"}, 0)
	is(t, got, "pbs_tasks", map[string]string{"type": "prunejob", "result": "ok"}, 0)
	is(t, got, "pbs_tasks", map[string]string{"type": "reader", "result": "ok"}, 1)
	is(t, got, "pbs_tasks", map[string]string{"type": "reader", "result": "error"}, 0)
	is(t, got, "pbs_tasks", map[string]string{"type": "verify", "result": "unknown"}, 1)
}

// A server with nothing yet has every kind on the page at 0, so a dashboard has a line for each from the start.
func TestEveryKindIsWrittenWhenThereIsNoneOfIt(t *testing.T) {
	t.Parallel()

	got := write(t, &fixed{System: answered(poll.System{Version: "4.2.8"}), Datastores: answered([]poll.Datastore{{Name: "empty", Maintenance: poll.NoMaintenance}}), Groups: answered([]poll.Group{}), Jobs: answered([]poll.Job{}), Tasks: answered(poll.Tasks{}), Rounds: ran()})

	for _, kind := range poll.JobKinds {
		is(t, got, "pbs_jobs", map[string]string{"kind": string(kind)}, 0)
		is(t, got, "pbs_jobs_failed", map[string]string{"kind": string(kind)}, 0)
	}

	for _, kind := range []string{"vm", "ct", "host"} {
		is(t, got, "pbs_datastore_groups", map[string]string{"datastore": "empty", "type": kind}, 0)
	}

	for _, kind := range []string{"backup", "garbage_collection", "verificationjob", "prunejob", "syncjob"} {
		is(t, got, "pbs_tasks_running", map[string]string{"type": kind}, 0)
		for _, result := range poll.Results {
			is(t, got, "pbs_tasks", map[string]string{"type": kind, "result": result}, 0)
		}
	}
}

// pbs_up is written once the server has been asked about itself, with what version it is and when its certificate runs out when it said.
func TestUpTheVersionAndTheCertificate(t *testing.T) {
	t.Parallel()

	s := pbs()
	got := write(t, s)
	is(t, got, "pbs_up", nil, 1)
	is(t, got, "pbs_server_info", map[string]string{"version": "4.2.8"}, 1)
	is(t, got, "pbs_certificate_expiry_timestamp_seconds", nil, seconds(s.System.Value.CertificateExpires))

	s.System.Value.CertificateExpires = time.Time{}
	absent(t, write(t, s), "pbs_certificate_expiry_timestamp_seconds")
}

// How many updates wait, 0 among them, and nothing when the server has not said.
func TestUpdates(t *testing.T) {
	t.Parallel()

	s := pbs()
	is(t, write(t, s), "pbs_updates_pending", nil, 2)

	s.Updates = answered(0)
	is(t, write(t, s), "pbs_updates_pending", nil, 0)

	s.Updates = poller.Answer[int]{}
	absent(t, write(t, s), "pbs_updates_pending")
}

// How the subscription stands, as one of every state it can be in, and when it is next due and was last checked when the server said.
func TestTheSubscription(t *testing.T) {
	t.Parallel()

	s := pbs()
	got := write(t, s)
	is(t, got, "pbs_subscription_status", map[string]string{"status": "active"}, 1)
	is(t, got, "pbs_subscription_status", map[string]string{"status": "notfound"}, 0)
	is(t, got, "pbs_subscription_status", map[string]string{"status": "expired"}, 0)
	is(t, got, "pbs_subscription_next_due_timestamp_seconds", nil, seconds(s.Subscription.Value.NextDue))
	is(t, got, "pbs_subscription_checked_timestamp_seconds", nil, seconds(s.Subscription.Value.Checked))

	// a server with no subscription says so, and has no day one is due
	s.Subscription = answered(poll.Subscription{Status: "notfound"})
	got = write(t, s)
	is(t, got, "pbs_subscription_status", map[string]string{"status": "notfound"}, 1)
	is(t, got, "pbs_subscription_status", map[string]string{"status": "active"}, 0)
	absent(t, got, "pbs_subscription_next_due_timestamp_seconds", "pbs_subscription_checked_timestamp_seconds")

	s.Subscription = poller.Answer[poll.Subscription]{}
	absent(t, write(t, s), "pbs_subscription_")
}

// The reads and writes going on in each datastore now, 0 among them.
func TestWhatIsGoingOnInEachDatastore(t *testing.T) {
	t.Parallel()

	s := pbs()
	got := write(t, s)
	is(t, got, "pbs_datastore_active_operations", map[string]string{"datastore": "backups", "operation": "read"}, 1)
	is(t, got, "pbs_datastore_active_operations", map[string]string{"datastore": "backups", "operation": "write"}, 2)
	is(t, got, "pbs_datastore_active_operations", map[string]string{"datastore": "archive", "operation": "read"}, 0)
	is(t, got, "pbs_datastore_active_operations", map[string]string{"datastore": "archive", "operation": "write"}, 0)

	s.Operations = poller.Answer[[]poll.Operations]{}
	absent(t, write(t, s), "pbs_datastore_active_operations")
}

// When the token stops working, and nothing for one that never does: an alert on a day that is not coming would never be right.
func TestWhenTheTokenStopsWorking(t *testing.T) {
	t.Parallel()

	s := pbs()
	is(t, write(t, s), "pbs_token_expiry_timestamp_seconds", nil, seconds(s.Token.Value.Expires))

	s.Token = answered(poll.Token{})
	absent(t, write(t, s), "pbs_token_expiry_timestamp_seconds")
}

// Each traffic control rule: how fast data moves under it now, and the limits it sets, with none for a limit it does not set.
func TestTrafficControl(t *testing.T) {
	t.Parallel()

	s := pbs()
	got := write(t, s)
	offsite := map[string]string{"rule": "offsite"}
	is(t, got, "pbs_traffic_control_in_bytes_per_second", offsite, float64(20*mb))
	is(t, got, "pbs_traffic_control_out_bytes_per_second", offsite, float64(3*mb))
	is(t, got, "pbs_traffic_control_limit_in_bytes_per_second", offsite, float64(100*mb))
	is(t, got, "pbs_traffic_control_limit_out_bytes_per_second", offsite, float64(50*mb))
	is(t, got, "pbs_traffic_control_burst_in_bytes", offsite, float64(200*mb))
	absent(t, got, `pbs_traffic_control_burst_out_bytes{rule="offsite"}`)

	// a rule that only watches limits nothing, and still says how fast data moves
	is(t, got, "pbs_traffic_control_in_bytes_per_second", map[string]string{"rule": "watched"}, 0)
	absent(t, got, `pbs_traffic_control_limit_in_bytes_per_second{rule="watched"}`, `pbs_traffic_control_limit_out_bytes_per_second{rule="watched"}`)

	s.Traffic = poller.Answer[[]poll.TrafficRule]{}
	absent(t, write(t, s), "pbs_traffic_control_")
}

// seconds is a moment as the page writes it.
func seconds(t time.Time) float64 {
	return float64(t.UnixMilli()) / 1000
}
