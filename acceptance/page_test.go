//go:build acceptance

package acceptance_test

import (
	"cmp"
	"crypto/tls"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/go-kt/httpc"
	"github.com/katbyte/go-kt/prometheus/metrics"
	"github.com/katbyte/go-kt/prometheus/metricstest"
	"github.com/katbyte/pandorest/client"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
	"github.com/prometheus/client_golang/prometheus/testutil/promlint"
)

// The first thing to know of a real server: asked every question once, it answers every one, with the token the program is meant to run with. A
// question that token may not ask, or an answer that cannot be read, shows up here.
func TestPrintAnswersEveryQuestion(t *testing.T) {
	live(t)

	page, err := printed(t)
	if strings.Contains(page, secret) {
		t.Fatal("the page holds the secret")
	}

	if err != nil {
		t.Errorf("print: %v; what went wrong is in the warnings above", err)
	}

	if got, ok := metricstest.One(t, page, "pbs_up", nil); !ok || got != 1 {
		t.Errorf("pbs_up = %v (one reading: %t), want 1", got, ok)
	}

	for _, area := range poll.Every {
		if got, ok := metricstest.One(t, page, "pbs_poll_failures_total", map[string]string{"poll": string(area)}); !ok || got != 0 {
			t.Errorf("asking about %s failed %v times (one reading: %t), want it answered in full the first time", area, got, ok)
		}
	}

	if info := metricstest.Readings(t, page, "pbs_server_info"); len(info) != 1 || info[0].Labels["version"] == "" {
		t.Errorf("pbs_server_info = %+v, want the one reading with the server's version", info)
	}

	// what is written whether or not there is anything to count
	for name, want := range map[string]int{"pbs_jobs": 4, "pbs_jobs_failed": 4, "pbs_tasks_running": 5, "pbs_tasks": 20} {
		if got := len(metricstest.Readings(t, page, name)); got < want {
			t.Errorf("%d readings of %s, want the %d that are always written", got, name, want)
		}
	}

	problems, err := promlint.New(strings.NewReader(page)).Lint()
	if err != nil {
		t.Fatalf("checking the page: %v", err)
	}

	for _, p := range problems {
		t.Errorf("%s: %s", p.Metric, p.Text)
	}

	if t.Failed() {
		t.Logf("the page:\n%s", page)
	}
}

// said is what the server says when asked directly, for the things the page is checked against. It is asked for before the page is made and again
// after, and the two compared, since a server in use changes under the suite: a backup finishes, a prune removes a snapshot.
type said struct {
	Version    string
	Datastores map[string]string
	Snapshots  map[string]map[string]int
	Jobs       map[string]int
	Updates    int
}

// ask is what the server says now.
func ask(t *testing.T, c *pbs.Client) said {
	t.Helper()

	ctx := t.Context()
	s := said{Datastores: map[string]string{}, Snapshots: map[string]map[string]int{}, Jobs: map[string]int{}}

	v, err := client.Record(c.GetVersion(ctx))
	if err != nil {
		t.Fatalf("asking the server under test for its version: %v", err)
	}
	s.Version = strings.TrimSuffix(v.Version+"."+v.Release, ".")

	stores, err := c.GetAdminDatastore(ctx)
	if err != nil {
		t.Fatalf("asking the server under test for its datastores: %v", err)
	}

	for _, d := range stores.Answer {
		s.Datastores[d.Store] = d.MountStatus
		if d.MountStatus == "notmounted" || unreadable(d.Maintenance) {
			continue
		}

		s.Snapshots[d.Store] = snapshotsIn(t, c, d.Store)
	}

	gcs, err := c.GetAdminGc(ctx)
	if err != nil {
		t.Fatalf("asking the server under test for its garbage collections: %v", err)
	}
	s.Jobs["gc"] = len(gcs.Answer)

	verifies, err := c.GetAdminVerify(ctx)
	if err != nil {
		t.Fatalf("asking the server under test for its verify jobs: %v", err)
	}
	s.Jobs["verify"] = len(verifies.Answer)

	prunes, err := c.GetAdminPrune(ctx)
	if err != nil {
		t.Fatalf("asking the server under test for its prune jobs: %v", err)
	}
	s.Jobs["prune"] = len(prunes.Answer)

	syncs, err := c.GetAdminSync(ctx, pbs.GetAdminSyncOptions{SyncDirection: "all"})
	if err != nil {
		t.Fatalf("asking the server under test for its sync jobs: %v", err)
	}
	s.Jobs["sync"] = len(syncs.Answer)

	updates, err := c.GetNodesByNodeAptUpdate(ctx, pbs.Node)
	if err != nil {
		t.Fatalf("asking the server under test for its updates: %v", err)
	}
	s.Updates = len(updates.Answer)

	return s
}

// certificate is the certificate the server under test answers with, as the suite sees it for itself.
func certificate(t *testing.T) time.Time {
	t.Helper()

	base, err := pbs.BaseURL(address)
	if err != nil {
		t.Fatalf("the address of the server under test: %v", err)
	}

	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("the address of the server under test: %v", err)
	}

	trust, err := httpc.Certificate{Fingerprint: fingerprint}.TLS()
	if err != nil {
		t.Fatalf("the fingerprint of the server under test: %v", err)
	}

	conn, err := (&tls.Dialer{Config: trust}).DialContext(t.Context(), "tcp", u.Host)
	if err != nil {
		t.Fatalf("reaching the server under test: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	tlsConn, ok := conn.(*tls.Conn)
	if !ok {
		t.Fatalf("the connection to the server under test is a %T", conn)
	}

	return tlsConn.ConnectionState().PeerCertificates[0].NotAfter
}

// unreadable is whether a datastore's maintenance keeps its backups from being read, as the server writes it: "offline", or "type=unmount,message=…".
func unreadable(maintenance string) bool {
	for part := range strings.SplitSeq(maintenance, ",") {
		key, value, named := strings.Cut(part, "=")
		if (!named || key == "type") && slices.Contains([]string{"offline", "unmount", "delete"}, cmp.Or(value, key)) {
			return true
		}
	}

	return false
}

// snapshotsIn is how many snapshots of each type one datastore keeps, every namespace counted.
func snapshotsIn(t *testing.T, c *pbs.Client, store string) map[string]int {
	t.Helper()

	namespaces, err := c.GetAdminDatastoreByStoreNamespace(t.Context(), store)
	if err != nil {
		t.Fatalf("asking the server under test for the namespaces of %s: %v", store, err)
	}

	counts := map[string]int{}
	seen := map[string]bool{}
	for _, ns := range append([]pbs.GetAdminDatastoreByStoreNamespaceAnswer{{}}, namespaces.Answer...) {
		if seen[ns.Ns] {
			continue
		}
		seen[ns.Ns] = true

		snaps, err := c.GetAdminDatastoreByStoreSnapshots(t.Context(), store, pbs.GetAdminDatastoreByStoreSnapshotsOptions{Ns: ns.Ns})
		if err != nil {
			t.Fatalf("asking the server under test for the snapshots of %s %q: %v", store, ns.Ns, err)
		}

		for _, snap := range snaps.Answer {
			counts[snap.BackupType]++
		}
	}

	return counts
}

// The page says what the server says of itself when asked directly: its version and certificate, every datastore it has and whether each is
// mounted, how many snapshots of each type each keeps, how many jobs of each kind it has, and how many updates wait. A server that changed while the
// page was made is asked again, a few times, before the suite gives up on comparing.
func TestThePageSaysWhatTheServerSays(t *testing.T) {
	live(t)

	c := asking(t)

	var page string
	var before said
	for try := range 3 {
		before = ask(t, c)

		var err error
		if page, err = printed(t); err != nil {
			t.Fatalf("print: %v", err)
		}

		if reflect.DeepEqual(before, ask(t, c)) {
			break
		}

		if try == 2 {
			t.Skip("the server changed every time the page was made, so there is nothing still to compare it with")
		}
	}

	if info := metricstest.Readings(t, page, "pbs_server_info"); len(info) != 1 || info[0].Labels["version"] != before.Version {
		t.Errorf("pbs_server_info = %+v, want version %s", info, before.Version)
	}

	if got := len(metricstest.Readings(t, page, "pbs_datastore_info")); got != len(before.Datastores) {
		t.Errorf("%d datastores on the page, want the server's %d", got, len(before.Datastores))
	}

	for store, mount := range before.Datastores {
		if _, ok := metricstest.One(t, page, "pbs_datastore_info", map[string]string{"datastore": store}); !ok {
			t.Errorf("the datastore %s is not on the page", store)
		}

		if got, ok := metricstest.One(t, page, "pbs_datastore_mount_status", map[string]string{"datastore": store, "status": mount}); mount != "" && (!ok || got != 1) {
			t.Errorf("the datastore %s is not said to be %s", store, mount)
		}
	}

	for store, counts := range before.Snapshots {
		for _, kind := range []string{"vm", "ct", "host"} {
			if got, ok := metricstest.One(t, page, "pbs_datastore_snapshots", map[string]string{"datastore": store, "type": kind}); !ok || got != float64(counts[kind]) {
				t.Errorf("the datastore %s keeps %v snapshots of type %s on the page, and %d by the server's own count", store, got, kind, counts[kind])
			}
		}
	}

	// a datastore that cannot be read is not said to be empty
	for store := range before.Datastores {
		counted := slices.ContainsFunc(metricstest.Readings(t, page, "pbs_datastore_snapshots"), func(r metricstest.Reading) bool { return r.Labels["datastore"] == store })
		if _, read := before.Snapshots[store]; !read && counted {
			t.Errorf("the datastore %s cannot be read, and the page counts its snapshots", store)
		}
	}

	for kind, n := range before.Jobs {
		if got, ok := metricstest.One(t, page, "pbs_jobs", map[string]string{"kind": kind}); !ok || got != float64(n) {
			t.Errorf("%v %s jobs on the page, want the server's %d", got, kind, n)
		}
	}

	if got, ok := metricstest.One(t, page, "pbs_updates_pending", nil); !ok || got != float64(before.Updates) {
		t.Errorf("%v updates waiting on the page (one reading: %t), want the server's %d", got, ok, before.Updates)
	}

	if got, ok := metricstest.One(t, page, "pbs_certificate_expiry_timestamp_seconds", nil); !ok || got != float64(certificate(t).Unix()) {
		t.Errorf("the certificate runs out at %v on the page (one reading: %t), and at %v by the suite's own look", got, ok, certificate(t))
	}

	// every group's newest snapshot is no newer than now
	now := float64(time.Now().Unix())
	for _, r := range metricstest.Readings(t, page, "pbs_group_last_backup_timestamp_seconds") {
		if r.Value > now+60 {
			t.Errorf("a group's newest backup is in the future: %v at %s", r.Labels, strconv.FormatFloat(r.Value, 'f', 0, 64))
		}
	}

	if t.Failed() {
		t.Logf("the page:\n%s", page)
	}
}

// A server with no backups proves little: nothing is equal to nothing. The throwaway one testpbs/furnish.sh fills has one of each thing the page
// reports on, and each has to be on the page as what it is.
func TestTheFurnishedServerIsOnThePage(t *testing.T) {
	live(t)
	if !furnished {
		t.Skip("the server under test is not said to be the furnished one: PBS_EXPORTER_TEST_FURNISHED is not 1")
	}

	page, err := printed(t)
	if err != nil {
		t.Fatalf("print: %v", err)
	}

	group := func(ns, kind, id string) map[string]string {
		return map[string]string{"datastore": "backups", "namespace": ns, "type": kind, "id": id}
	}
	web, lab, files, never, laptop := group("", "vm", "100"), group("lab", "vm", "100"), group("", "vm", "101"), group("", "vm", "102"), group("", "host", "laptop")
	encrypted := map[string]string{"datastore": "spare", "type": "host", "id": "fileserver"}
	job := func(kind, id string) map[string]string { return map[string]string{"kind": kind, "id": id} }
	with := func(labels map[string]string, name, value string) map[string]string {
		out := map[string]string{name: value}
		maps.Copy(out, labels)

		return out
	}

	for _, r := range []struct {
		name string
		with map[string]string
		want float64
	}{
		// one datastore read-only, which can still be read, and one offline, which cannot
		{"pbs_datastore_maintenance", map[string]string{"datastore": "spare", "mode": "read-only"}, 1},
		{"pbs_datastore_maintenance", map[string]string{"datastore": "parked", "mode": "offline"}, 1},
		{"pbs_datastore_maintenance", map[string]string{"datastore": "backups", "mode": "none"}, 1},
		{"pbs_datastore_unreadable", map[string]string{"datastore": "spare"}, 0},
		{"pbs_datastore_unreadable", map[string]string{"datastore": "parked"}, 1},
		{"pbs_datastore_snapshots", map[string]string{"datastore": "spare", "type": "host"}, 1},

		// a guest backed up three times, verified twice, one snapshot protected, its newest backup fine
		{"pbs_group_snapshots", with(web, "verification", "ok"), 2},
		{"pbs_group_snapshots", with(web, "verification", "none"), 1},
		{"pbs_group_protected_snapshots", web, 1},
		{"pbs_group_last_backup_verification", with(web, "state", "none"), 1},
		{"pbs_group_last_backup_task_failed", web, 0},
		{"pbs_group_last_backup_encrypted", web, 0},

		// a backup taken with a key of its own
		{"pbs_group_last_backup_encrypted", encrypted, 1},

		// the same guest in lab, whose newest backup was cut off: a backup task does not name its namespace, so this is where a mix-up shows
		{"pbs_group_snapshots", with(lab, "verification", "ok"), 1},
		{"pbs_group_last_backup_task_failed", lab, 1},

		// a guest whose newest snapshot was damaged, so its verify failed
		{"pbs_group_last_backup_verification", with(files, "state", "failed"), 1},

		// a host with a backup left unfinished since its one snapshot: counted, and the snapshot before it is still the newest
		{"pbs_group_snapshots", with(laptop, "verification", "ok"), 1},
		{"pbs_group_snapshots", with(laptop, "verification", "none"), 1},
		{"pbs_group_last_backup_verification", with(laptop, "state", "ok"), 1},
		{"pbs_group_unfinished_snapshots", laptop, 1},
		{"pbs_group_unfinished_snapshots", web, 0},

		// a guest never backed up: its one backup was cut off, so it has no snapshot and no name
		{"pbs_group_last_backup_task_failed", with(never, "name", ""), 1},

		// the verify that found the damage, scheduled; the one that found none, not scheduled
		{"pbs_job_last_run_failed", job("verify", "verify-all"), 1},
		{"pbs_job_scheduled", job("verify", "verify-all"), 1},
		{"pbs_job_last_run_failed", job("verify", "verify-lab"), 0},
		{"pbs_job_scheduled", job("verify", "verify-lab"), 0},

		// a prune that ran, and one turned off that never has
		{"pbs_job_last_run_failed", job("prune", "prune-daily"), 0},
		{"pbs_job_scheduled", job("prune", "prune-archive"), 0},

		// a sync within the server, and one from a server that is not there: on the page only with RemoteAudit, as the README grants
		{"pbs_job_last_run_failed", job("sync", "copy-to-archive"), 0},
		{"pbs_job_last_run_failed", job("sync", "copy-offsite"), 1},
		{"pbs_jobs_failed", map[string]string{"kind": "sync"}, 1},
	} {
		if got, ok := metricstest.One(t, page, r.name, r.with); !ok || got != r.want {
			t.Errorf("%s%v = %v (one reading: %t), want %v", r.name, r.with, got, ok, r.want)
		}
	}

	// the names are the notes on the snapshots
	for name, labels := range map[string]map[string]string{"web": web, "lab-web": lab, "files": files} {
		if _, ok := metricstest.One(t, page, "pbs_group_last_backup_timestamp_seconds", with(labels, "name", name)); !ok {
			t.Errorf("no group named %s with %v", name, labels)
		}
	}

	// the laptop's newest backup is the one of five days ago, not the one left unfinished an hour ago
	if got, ok := metricstest.One(t, page, "pbs_group_last_backup_timestamp_seconds", laptop); !ok || time.Since(time.Unix(int64(got), 0)) < 4*24*time.Hour {
		t.Errorf("pbs_group_last_backup_timestamp_seconds%v = %v (one reading: %t), want its finished backup of five days ago", laptop, got, ok)
	}

	// a run of under a second took 0 seconds, which is still a time
	if got, ok := metricstest.One(t, page, "pbs_job_last_run_duration_seconds", job("prune", "prune-daily")); !ok || got < 0 {
		t.Errorf("pbs_job_last_run_duration_seconds of prune-daily = %v (one reading: %t), want how long it took", got, ok)
	}

	// a verify that ran has a time, after the snapshot it checked was taken, and one never run has none
	for _, labels := range []map[string]string{files, lab} {
		verified, ok := metricstest.One(t, page, "pbs_group_last_backup_verified_timestamp_seconds", labels)
		taken, _ := metricstest.One(t, page, "pbs_group_last_backup_timestamp_seconds", labels)
		if !ok || verified < taken {
			t.Errorf("pbs_group_last_backup_verified_timestamp_seconds%v = %v (one reading: %t), want a time after the snapshot was taken at %v", labels, verified, ok, taken)
		}
	}

	if got, ok := metricstest.One(t, page, "pbs_group_last_backup_verified_timestamp_seconds", web); ok {
		t.Errorf("pbs_group_last_backup_verified_timestamp_seconds%v = %v, want none for a snapshot never verified", web, got)
	}

	// a backup that finished and one cut off both took a while, and not hours
	for _, labels := range []map[string]string{web, lab} {
		if got, ok := metricstest.One(t, page, "pbs_group_last_backup_task_duration_seconds", labels); !ok || got < 0 || got > 3600 {
			t.Errorf("pbs_group_last_backup_task_duration_seconds%v = %v (one reading: %t), want how long it took", labels, got, ok)
		}
	}

	// garbage collection warns of the chunks the damage left missing
	if got, ok := metricstest.One(t, page, "pbs_job_last_run_warnings", job("gc", "backups")); !ok || got < 1 {
		t.Errorf("pbs_job_last_run_warnings of the gc of backups = %v (one reading: %t), want its warnings", got, ok)
	}

	// it read the index files of the backups there, and says how many chunks it removed and left for next time, none included
	if got, ok := metricstest.One(t, page, "pbs_datastore_gc_index_files", map[string]string{"datastore": "backups"}); !ok || got < 1 {
		t.Errorf("pbs_datastore_gc_index_files of backups = %v (one reading: %t), want the index files it read", got, ok)
	}

	for _, name := range []string{"pbs_datastore_gc_removed_chunks", "pbs_datastore_gc_pending_chunks", "pbs_datastore_gc_removed_bad_chunks"} {
		if got, ok := metricstest.One(t, page, name, map[string]string{"datastore": "backups"}); !ok || got < 0 {
			t.Errorf("%s of backups = %v (one reading: %t), want a count", name, got, ok)
		}
	}

	// a job never run has no last run, and one turned off no next run
	for _, name := range []string{"pbs_job_last_run_failed", "pbs_job_last_run_timestamp_seconds", "pbs_job_next_run_timestamp_seconds"} {
		if got, ok := metricstest.One(t, page, name, job("prune", "prune-archive")); ok {
			t.Errorf("%s of prune-archive = %v, want none for a job turned off that never ran", name, got)
		}
	}

	if got, ok := metricstest.One(t, page, "pbs_tasks", map[string]string{"type": "backup", "result": "error"}); !ok || got < 2 {
		t.Errorf("%v failed backups on the page, want the two that were cut off", got)
	}

	offsite := map[string]string{"rule": "offsite"}
	for _, r := range []struct {
		name string
		with map[string]string
		want float64
	}{
		// a server with no subscription
		{"pbs_subscription_status", map[string]string{"status": "notfound"}, 1},
		{"pbs_subscription_status", map[string]string{"status": "active"}, 0},

		// the token was made to expire on the first day of 2099, and its user never
		{"pbs_token_expiry_timestamp_seconds", nil, 4070908800},

		// a rule set in units of a thousand and of 1024, with a burst one way only
		{"pbs_traffic_control_limit_in_bytes_per_second", offsite, 100_000_000},
		{"pbs_traffic_control_limit_out_bytes_per_second", offsite, 50 << 20},
		{"pbs_traffic_control_burst_in_bytes", offsite, 200_000_000},
		{"pbs_traffic_control_in_bytes_per_second", offsite, 0},
		{"pbs_traffic_control_out_bytes_per_second", offsite, 0},

		// nothing is being backed up or restored once the server is furnished
		{"pbs_datastore_active_operations", map[string]string{"datastore": "backups", "operation": "read"}, 0},
		{"pbs_datastore_active_operations", map[string]string{"datastore": "backups", "operation": "write"}, 0},
	} {
		if got, ok := metricstest.One(t, page, r.name, r.with); !ok || got != r.want {
			t.Errorf("%s%v = %v (one reading: %t), want %v", r.name, r.with, got, ok, r.want)
		}
	}

	for _, name := range []string{"pbs_subscription_next_due_timestamp_seconds", "pbs_traffic_control_burst_out_bytes"} {
		if got := metricstest.Readings(t, page, name); len(got) != 0 {
			t.Errorf("%s = %+v, want none: there is no subscription to be due, and the rule sets no burst out", name, got)
		}
	}

	if t.Failed() {
		t.Logf("the page:\n%s", page)
	}
}

// serve asks the server again on its schedule, so the page stays current, and keeps answering it while it does.
func TestServeKeepsThePageFresh(t *testing.T) {
	live(t)

	at := serving(t, "system=2s")

	if got := strings.TrimSpace(metricstest.Get(t, at+metrics.HealthPath)); got != "ok" {
		t.Errorf("%s = %q, want ok", metrics.HealthPath, got)
	}

	answered := func(page, area string) (float64, bool) {
		return metricstest.One(t, page, "pbs_poll_last_success_timestamp_seconds", map[string]string{"poll": area})
	}

	page, _ := metricstest.Until(t, at+metrics.Path, patience, func(page string) bool {
		up, _ := metricstest.One(t, page, "pbs_up", nil)
		_, system := answered(page, "system")
		_, snapshots := answered(page, "snapshots")

		return up == 1 && system && snapshots
	})
	if strings.Contains(page, secret) {
		t.Fatal("the page holds the secret")
	}

	first, ok := answered(page, "system")
	if up, _ := metricstest.One(t, page, "pbs_up", nil); up != 1 || !ok {
		t.Fatalf("the page never said the server was up with its snapshots answered:\n%s", page)
	}

	page, _ = metricstest.Until(t, at+metrics.Path, patience, func(page string) bool {
		again, _ := answered(page, "system")

		return again > first
	})
	if again, _ := answered(page, "system"); again <= first {
		t.Errorf("the server was not asked about itself again within %s of being answered", patience)
	}

	if failures, _ := metricstest.One(t, page, "pbs_poll_failures_total", map[string]string{"poll": "system"}); failures != 0 {
		t.Errorf("asking about the server itself failed %v times while serving", failures)
	}
}
