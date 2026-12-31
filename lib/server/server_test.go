package server_test

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/go-kt/httpc"
	"github.com/katbyte/pandorest/client"
	"github.com/katbyte/pbs-exporter/lib/pbstest"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/server"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
)

const (
	gib = int64(1) << 30
	tib = int64(1) << 40
	day = 24 * time.Hour
)

// now is when the stand-in's answers were taken.
var now = pbstest.Now

// ago is a while before the stand-in's answers were taken.
func ago(d time.Duration) time.Time { return now.Add(-d) }

// stood is a server asked through the client, of the stand-in, at the time its answers were taken.
func stood(t *testing.T, s *pbstest.Server) *server.Server {
	t.Helper()

	return server.New(asking(t, s), server.Options{TokenID: pbstest.TokenID, Now: func() time.Time { return now }})
}

// asking is pbs-mcp's client of the stand-in, which knows it by its fingerprint.
func asking(t *testing.T, s *pbstest.Server) *pbs.Client {
	t.Helper()

	trust, err := httpc.Certificate{Fingerprint: s.Fingerprint()}.TLS()
	if err != nil {
		t.Fatal(err)
	}

	c, err := pbs.Connect(s.URL, pbstest.TokenID+":"+pbstest.Secret, client.WithTLS(trust))
	if err != nil {
		t.Fatal(err)
	}

	return c
}

// watching is a server asked through a client whose transport watches the stand-in's certificate, as the program's own does.
func watching(t *testing.T, s *pbstest.Server) *server.Server {
	t.Helper()

	trust, err := httpc.Certificate{Fingerprint: s.Fingerprint()}.TLS()
	if err != nil {
		t.Fatal(err)
	}

	certificate := server.WatchCertificate(httpc.NewBaseTransport(httpc.Options{TLS: trust}))
	c, err := pbs.Connect(s.URL, pbstest.TokenID+":"+pbstest.Secret, client.WithTransport(certificate))
	if err != nil {
		t.Fatal(err)
	}

	return server.New(c, server.Options{Certificate: certificate, Now: func() time.Time { return now }})
}

// same fails the test when got is not want.
func same[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: %v, not %v", what, got, want)
	}
}

// size is a size as a test compares it: the number, or none.
func size(n *int64) string {
	if n == nil {
		return "none"
	}

	return strconv.FormatInt(*n, 10)
}

// The server's version, and when its certificate runs out as the transport under the client saw it: never, with nothing watching.
func TestSystem(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).System(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "version", got.Version, "4.2.8")
	same(t, "with nothing watching the certificate", got.CertificateExpires.IsZero(), true)

	got, err = watching(t, s).System(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "when the certificate runs out", got.CertificateExpires, s.Certificate().NotAfter.UTC())
	same(t, "before any answer", server.WatchCertificate(http.DefaultTransport).Expires().IsZero(), true)
}

// How many updates wait to be installed, none among them.
func TestUpdates(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).Updates(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "updates", got, 2)
	same(t, "asked", strings.Join(s.Paths(), " "), "nodes/localhost/apt/update")

	s.Answer("nodes/localhost/apt/update", `{"data":[]}`)
	got, err = stood(t, s).Updates(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "updates when there are none", got, 0)
}

// Each datastore, with how full it is: one not mounted cannot say, and one whose estimate is past is not filling.
func TestDatastores(t *testing.T) {
	t.Parallel()

	got, err := stood(t, pbstest.New(t)).Datastores(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 3 {
		t.Fatalf("%d datastores: %+v", len(got), got)
	}

	backups, usb, archive := got[0], got[1], got[2]

	same(t, "the first", backups.Name, "backups")
	same(t, "its backend", backups.Backend, "filesystem")
	same(t, "its mount status", backups.MountStatus, "nonremovable")
	same(t, "its maintenance", backups.Maintenance, poll.NoMaintenance)
	same(t, "its size", size(backups.Size), strconv.FormatInt(16*tib, 10))
	same(t, "when it is full", backups.FullAt, now.Add(400*day))
	same(t, "it is readable", backups.Unreadable, false)
	if g := backups.GC; g == nil || g.IndexBytes != 31*tib || g.RemovedBytes != 48*gib || g.PendingBytes != 3*gib || g.BadChunks != 2 || g.DiskChunks != 1650211 {
		t.Errorf("its garbage collection: %+v", g)
	}

	if g := backups.GC; g == nil || g.IndexFiles != 412 || g.RemovedChunks != 18233 || g.PendingChunks != 1201 || g.RemovedBad != 0 {
		t.Errorf("its garbage collection, in files and chunks: %+v", g)
	}

	if g := backups.GC; g == nil || g.Cache == nil || g.Cache.Hits != 1200000 || g.Cache.Misses != 450211 {
		t.Errorf("its garbage collection's memory of chunks already marked: %+v", g)
	}

	same(t, "a datastore not mounted", usb.MountStatus, "notmounted")
	same(t, "it cannot say how full it is", usb.Unreadable, true)
	same(t, "so it has no size", size(usb.Size)+size(usb.Used)+size(usb.Available), "nonenonenone")
	same(t, "and no garbage collection", usb.GC == nil, true)

	same(t, "a datastore in maintenance", archive.Maintenance, "read-only")
	same(t, "its free space", size(archive.Available), strconv.FormatInt(tib, 10))
	same(t, "an estimate in the past", archive.FullAt.IsZero(), true)
	same(t, "a garbage collection never run", archive.GC == nil, true)
}

// A datastore the usage names and the list does not is a datastore all the same, and one the usage leaves out has no size.
func TestDatastoresTheTwoAnswersDisagreeOn(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	s.Answer("admin/datastore", `{"data":[{"store":"backups"},{"store":"new"}]}`)
	s.Answer("status/datastore-usage", `{"data":[{"store":"backups","total":10,"used":4,"avail":6,"mount-status":"nonremovable","backend-type":"filesystem"},{"store":"hidden","total":1,"used":1,"avail":0}]}`)

	got, err := stood(t, s).Datastores(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(got))
	for _, d := range got {
		names = append(names, d.Name+":"+size(d.Size)+":"+d.Backend+":"+d.MountStatus)
	}

	if want := []string{"backups:10:filesystem:nonremovable", "new:none::", "hidden:1::"}; !slices.Equal(names, want) {
		t.Errorf("datastores %v, not %v", names, want)
	}
}

// Every backup group in every namespace of every datastore that can be read, named by the newest note on it. One on a disk not plugged in is not
// asked about.
func TestGroups(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).Groups(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(got))
	for _, g := range got {
		names = append(names, g.Datastore+":"+g.Namespace+":"+g.Type+"/"+g.ID+":"+g.Name)
	}

	want := []string{"backups::ct/200:dns", "backups::host/laptop:", "backups::vm/100:web", "backups::vm/101:files", "backups:lab:vm/100:lab-web", "archive::vm/300:old-mail"}
	if !slices.Equal(names, want) {
		t.Fatalf("groups\n%v\nnot\n%v", names, want)
	}

	for _, path := range s.Paths() {
		if path == "admin/datastore/usb/namespace" || path == "admin/datastore/usb/snapshots" {
			t.Errorf("a datastore not mounted was asked about: %s", path)
		}
	}

	web := got[2]
	same(t, "snapshots verified", web.Snapshots[poll.VerifiedOK], 2)
	same(t, "snapshots never verified", web.Snapshots[poll.NotVerified], 1)
	same(t, "snapshots", web.Count(), 3)
	same(t, "protected", web.Protected, 1)
	same(t, "the newest", web.Newest.At, ago(10*time.Hour))
	same(t, "its size", size(web.Newest.Size), strconv.FormatInt(34*gib, 10))
	same(t, "its verification", web.Newest.Verification, poll.NotVerified)
	same(t, "so it has no time", web.Newest.Verified.IsZero(), true)
	same(t, "it is not encrypted", web.Newest.Encrypted, false)
	same(t, "the oldest", web.Oldest, ago(58*time.Hour))

	files := got[3]
	same(t, "a newest snapshot that failed its verify", files.Newest.Verification, poll.VerifyFailed)
	same(t, "when that verify started", files.Newest.Verified, time.Unix(0x6B1F93F0, 0).UTC())
	same(t, "snapshots that failed", files.Snapshots[poll.VerifyFailed], 1)

	same(t, "an encrypted snapshot", got[5].Newest.Encrypted, true)

	laptop := got[1]
	same(t, "a snapshot with no size given", size(laptop.Newest.Size), "none")
	same(t, "a group with one snapshot", laptop.Oldest, laptop.Newest.At)
}

// A snapshot is encrypted only when every archive in it is. The list of what is in it is only ever signed, so it does not count.
func TestASnapshotIsEncryptedOnlyWhenEveryArchiveIs(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	s.Answer("admin/datastore/archive/snapshots", `{"data":[{"backup-type":"vm","backup-id":"1","backup-time":1,"files":[{"filename":"index.json.blob","crypt-mode":"sign-only"},{"filename":"a.fidx","crypt-mode":"encrypt"},{"filename":"b.pxar.didx","crypt-mode":"encrypt"}]},{"backup-type":"vm","backup-id":"2","backup-time":1,"files":[{"filename":"index.json.blob","crypt-mode":"sign-only"},{"filename":"a.fidx","crypt-mode":"encrypt"},{"filename":"b.fidx","crypt-mode":"none"}]},{"backup-type":"vm","backup-id":"3","backup-time":1,"files":[{"filename":"index.json.blob","crypt-mode":"sign-only"},{"filename":"a.fidx","crypt-mode":"sign-only"}]},{"backup-type":"vm","backup-id":"4","backup-time":1,"files":[{"filename":"index.json.blob","crypt-mode":"sign-only"}]},{"backup-type":"vm","backup-id":"5","backup-time":1,"files":[]}]}`)

	got, err := stood(t, s).Groups(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	encrypted := map[string]bool{}
	for _, g := range got {
		if g.Datastore == "archive" {
			encrypted[g.ID] = g.Newest.Encrypted
		}
	}

	if want := map[string]bool{"1": true, "2": false, "3": false, "4": false, "5": false}; !maps.Equal(encrypted, want) {
		t.Errorf("encrypted %v, not %v", encrypted, want)
	}
}

// A backup still being written is listed as a snapshot with no manifest. It is counted, and the last one that finished stays the group's newest; a
// group with nothing finished has no newest and no oldest.
func TestABackupStillBeingWrittenIsCountedAndIsNotTheNewest(t *testing.T) {
	t.Parallel()

	// the server lists a backup still being written as a snapshot with no files: vm/1 has one over a finished snapshot, and vm/2 nothing else
	s := pbstest.New(t)
	s.Answer("admin/datastore/archive/snapshots", `{"data":[{"backup-type":"vm","backup-id":"1","backup-time":200,"files":[]},{"backup-type":"vm","backup-id":"1","backup-time":100,"comment":"mail","size":5,"files":[{"filename":"index.json.blob","crypt-mode":"sign-only"},{"filename":"a.fidx","crypt-mode":"encrypt"}]},{"backup-type":"vm","backup-id":"2","backup-time":200,"files":[]}]}`)

	got, err := stood(t, s).Groups(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	groups := map[string]poll.Group{}
	for _, g := range got {
		if g.Datastore == "archive" {
			groups[g.ID] = g
		}
	}

	one := groups["1"]
	same(t, "snapshots, the one being written counted", one.Count(), 2)
	same(t, "of which not finished", one.Unfinished, 1)
	same(t, "the newest is the finished one", one.Newest.At, time.Unix(100, 0).UTC())
	same(t, "which is encrypted", one.Newest.Encrypted, true)
	same(t, "the oldest", one.Oldest, time.Unix(100, 0).UTC())
	same(t, "its name", one.Name, "mail")

	two := groups["2"]
	same(t, "snapshots of a group with none finished", two.Count(), 1)
	same(t, "of which not finished", two.Unfinished, 1)
	same(t, "it has no newest", two.Newest.At.IsZero(), true)
	same(t, "and no oldest", two.Oldest.IsZero(), true)
}

// A datastore that cannot be read costs only its own groups: the rest are kept, and the error says which one it was.
func TestADatastoreThatCannotBeReadCostsOnlyItsOwnGroups(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	s.Fail("admin/datastore/archive/snapshots", http.StatusInternalServerError)

	got, err := stood(t, s).Groups(t.Context())
	if err == nil {
		t.Fatal("no error said")
	}

	same(t, "groups kept", len(got), 5)
	for _, g := range got {
		if g.Datastore == "archive" {
			t.Errorf("a group of the datastore that failed: %+v", g)
		}
	}

	if !strings.Contains(err.Error(), "datastore archive") || !strings.Contains(err.Error(), "500") {
		t.Errorf("the error does not say which datastore failed, or how: %v", err)
	}
}

// A datastore in a maintenance mode that cannot be read is not asked about.
func TestADatastoreOfflineIsNotAskedAbout(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	s.Answer("admin/datastore", `{"data":[{"store":"archive","maintenance":"type=offline"}]}`)

	got, err := stood(t, s).Groups(t.Context())
	if err != nil || len(got) != 0 {
		t.Errorf("%v: %v", got, err)
	}

	if paths := s.Paths(); len(paths) != 1 {
		t.Errorf("asked %v", paths)
	}
}

// Every job of every kind, how it last went and when it runs next.
func TestJobs(t *testing.T) {
	t.Parallel()

	got, err := stood(t, pbstest.New(t)).Jobs(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(got))
	for _, j := range got {
		names = append(names, string(j.Kind)+":"+j.ID+":"+j.Datastore)
	}

	want := []string{"gc:backups:backups", "gc:usb:usb", "gc:archive:archive", "verify:verify-weekly:backups", "verify:verify-lab:backups", "prune:prune-daily:backups", "prune:prune-archive:archive", "sync:copy-to-usb:usb"}
	if !slices.Equal(names, want) {
		t.Fatalf("jobs\n%v\nnot\n%v", names, want)
	}

	run := func(j poll.Job) poll.Run {
		if j.LastRun == nil {
			return poll.Run{Result: "never"}
		}

		return *j.LastRun
	}

	gc := got[0]
	same(t, "a scheduled gc", gc.Scheduled, true)
	same(t, "runs next", gc.Next, now.Add(15*time.Hour))
	same(t, "last ran", run(gc), poll.Run{Result: poll.ResultOK, Ended: ago(9*time.Hour - 312*time.Second), Took: 312 * time.Second, Timed: true})

	same(t, "a gc with no schedule", got[1].Scheduled, false)
	same(t, "has never run", run(got[1]).Result, "never")
	same(t, "and has no next run", got[1].Next.IsZero(), true)

	same(t, "a gc that failed", run(got[2]).Result, poll.ResultError)
	same(t, "and failed at once", run(got[2]).Took, time.Duration(0))
	same(t, "which the server said", run(got[2]).Timed, true)

	same(t, "a verify", run(got[3]), poll.Run{Result: poll.ResultOK, Ended: ago(2*day - 2*time.Hour - 15*time.Minute), Took: 2*time.Hour + 15*time.Minute, Timed: true})
	same(t, "a verify running for the first time", got[4].Running, true)
	same(t, "has no last run", run(got[4]).Result, "never")
	same(t, "and is not scheduled", got[4].Scheduled, false)

	same(t, "a prune with warnings", run(got[5]), poll.Run{Result: poll.ResultWarning, Warnings: 2, Ended: ago(8*time.Hour - 40*time.Second), Took: 40 * time.Second, Timed: true})
	same(t, "a prune turned off", got[6].Scheduled, false)
	same(t, "is said to run never", got[6].Next.IsZero(), true)

	same(t, "a sync that failed", run(got[7]).Result, poll.ResultError)
	same(t, "and failed in a second", run(got[7]).Took, time.Second)
	same(t, "it is not running", got[7].Running, false)
}

// A job running again keeps the last run it was seen to finish: an alert on one that failed does not stop while the next run tries.
func TestAJobRunningAgainKeepsItsLastRun(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	srv := stood(t, s)

	if _, err := srv.Jobs(t.Context()); err != nil {
		t.Fatal(err)
	}

	s.Answer("admin/sync", `{"data":[{"id":"copy-to-usb","store":"usb","schedule":"hourly","last-run-upid":"UPID:pbs:00001100:002A3B4C:00000000:6B1D3740:syncjob:usb\\x3abackups\\x3acopy\\x2dto\\x2dusb:root@pam:"}]}`)
	got, err := srv.Jobs(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	sync := got[len(got)-1]
	same(t, "running", sync.Running, true)
	if sync.LastRun == nil || sync.LastRun.Result != poll.ResultError {
		t.Errorf("the last run of a job running again: %+v", sync.LastRun)
	}
}

// Tasks running now and those that ended in the window, and the newest backup of each group that ended in it, whether it failed or not.
func TestTasks(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).Tasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if since := s.Asked()[0].Query.Get("since"); since != strconv.FormatInt(now.Add(-server.DefaultTaskWindow).Unix(), 10) {
		t.Errorf("the tasks were asked for since %s", since)
	}

	same(t, "backups running", got.Running["backup"], 1)
	same(t, "verifies running", got.Running["verificationjob"], 1)
	same(t, "kinds running", len(got.Running), 2)

	for kind, want := range map[string]map[string]int{
		"backup":             {poll.ResultOK: 3, poll.ResultError: 3},
		"syncjob":            {poll.ResultError: 1},
		"prunejob":           {poll.ResultWarning: 1},
		"garbage_collection": {poll.ResultOK: 1},
		"verify":             {poll.ResultUnknown: 1},
		"reader":             {poll.ResultOK: 1},
	} {
		for result, n := range want {
			same(t, kind+" "+result, got.Ended[kind][result], n)
		}
	}

	want := []string{"backups::vm/102:error", "backups::vm/100:ok", "backups::vm/101:error", "backups::ct/200:ok", "backups:lab:vm/100:ok"}
	if !slices.Equal(backupsOf(got), want) {
		t.Errorf("backups\n%v\nnot\n%v", backupsOf(got), want)
	}

	same(t, "when the newest backup of a group ended", got.Backups[1].Ended, ago(10*time.Hour-600*time.Second))
	same(t, "how long it took", got.Backups[1].Took, 600*time.Second)
	same(t, "how long one that failed took", got.Backups[0].Took, 20*time.Second)
}

// backupsOf is each backup a round of tasks found, as datastore:namespace:type/id:result.
func backupsOf(got poll.Tasks) []string {
	out := make([]string, 0, len(got.Backups))
	for _, b := range got.Backups {
		out = append(out, b.Datastore+":"+b.Namespace+":"+b.Type+"/"+b.ID+":"+b.Result)
	}

	return out
}

// logsRead is the UPID of each task whose log the stand-in was asked for.
func logsRead(s *pbstest.Server) []string {
	var read []string
	for _, p := range s.Paths() {
		if upid, ok := strings.CutSuffix(strings.TrimPrefix(p, "nodes/localhost/tasks/"), "/log"); ok {
			read = append(read, upid)
		}
	}

	return read
}

// labBackup is the path to the log of the one backup the stand-in has in the namespace lab.
func labBackup(t *testing.T, s *pbstest.Server) string {
	t.Helper()

	tasks, err := asking(t, s).GetNodesByNodeTasks(t.Context(), pbs.Node)
	if err != nil {
		t.Fatal(err)
	}

	startedSec := ago(3 * day).Unix()
	for _, task := range tasks.Answer {
		if task.WorkerId == "backups:vm/100" && task.Starttime == startedSec {
			return "nodes/localhost/tasks/" + task.Upid + "/log"
		}
	}

	t.Fatal("the stand-in has no backup in lab")

	return ""
}

// tasksOf asks a server for its tasks, failing the test when it cannot.
func tasksOf(t *testing.T, srv *server.Server) poll.Tasks {
	t.Helper()

	got, err := srv.Tasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return got
}

// A backup task does not say which namespace it wrote to. In a datastore with namespaces its log does, and is read once.
func TestABackupsNamespaceIsReadFromItsLogOnce(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	srv := stood(t, s)
	tasksOf(t, srv)
	got := tasksOf(t, srv)

	if !slices.Contains(backupsOf(got), "backups:lab:vm/100:ok") {
		t.Errorf("no backup in lab in %v", backupsOf(got))
	}

	read := logsRead(s)
	same(t, "logs read, one for each backup that ended", len(read), 6)
	same(t, "each once", len(slices.Compact(slices.Sorted(slices.Values(read)))), 6)
}

// A datastore with no namespaces has every backup in its own, with no log read.
func TestADatastoreWithoutNamespacesHasNoLogsRead(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	s.Answer("admin/datastore/backups/namespace", `{"data":[{"ns":""}]}`)
	got := tasksOf(t, stood(t, s))

	same(t, "logs read", len(logsRead(s)), 0)
	if want := []string{"backups::vm/102:error", "backups::vm/100:ok", "backups::vm/101:error", "backups::ct/200:ok"}; !slices.Equal(backupsOf(got), want) {
		t.Errorf("backups\n%v\nnot\n%v", backupsOf(got), want)
	}
}

// A datastore that cannot list its namespaces has its backups' logs read.
func TestADatastoreThatCannotSayItsNamespacesHasLogsRead(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	s.Fail("admin/datastore/backups/namespace", http.StatusInternalServerError)
	got := tasksOf(t, stood(t, s))

	same(t, "logs read", len(logsRead(s)), 6)
	if !slices.Contains(backupsOf(got), "backups:lab:vm/100:ok") {
		t.Errorf("no backup in lab in %v", backupsOf(got))
	}
}

// A backup whose log cannot be read is left out until it can be: put in the wrong namespace, it would be another guest's.
func TestABackupWhoseLogCannotBeReadIsLeftOutUntilItCanBe(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	lab := labBackup(t, s)
	s.Fail(lab, http.StatusBadRequest)
	srv := stood(t, s)

	if got := backupsOf(tasksOf(t, srv)); slices.ContainsFunc(got, func(b string) bool { return strings.Contains(b, ":lab:") }) {
		t.Errorf("a backup in lab with its log unread: %v", got)
	}

	s.Fail(lab, 0)
	if got := backupsOf(tasksOf(t, srv)); !slices.Contains(got, "backups:lab:vm/100:ok") {
		t.Errorf("no backup in lab once its log could be read: %v", got)
	}
}

// A backup whose log does not say where it wrote is left out, and its log is not read again.
func TestABackupWhoseLogDoesNotSayIsLeftOut(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	lab := labBackup(t, s)
	s.Answer(lab, `{"data":[{"n":1,"t":"2026-12-11T12:00:00+00:00: something else"}],"total":1}`)
	srv := stood(t, s)
	tasksOf(t, srv)
	got := tasksOf(t, srv)

	if slices.ContainsFunc(backupsOf(got), func(b string) bool { return strings.Contains(b, ":lab:") }) {
		t.Errorf("a backup in lab from a log that does not say: %v", backupsOf(got))
	}

	same(t, "times its log was read", strings.Count(strings.Join(s.Paths(), "\n"), lab), 1)
}

// The task window is how far back the tasks are asked for.
func TestTheTaskWindowIsHowFarBackTasksAreRead(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	if _, err := server.New(asking(t, s), server.Options{TaskWindow: time.Hour, Now: func() time.Time { return now }}).Tasks(t.Context()); err != nil {
		t.Fatal(err)
	}

	same(t, "since", s.Asked()[0].Query.Get("since"), strconv.FormatInt(ago(time.Hour).Unix(), 10))
}

// A question that cannot be asked fails, and says which.
func TestAQuestionThatFailsSaysSo(t *testing.T) {
	t.Parallel()

	for path, ask := range map[string]func(context.Context, *server.Server) error{
		"version":                    func(ctx context.Context, s *server.Server) error { _, err := s.System(ctx); return err },
		"status/datastore-usage":     func(ctx context.Context, s *server.Server) error { _, err := s.Datastores(ctx); return err },
		"admin/prune":                func(ctx context.Context, s *server.Server) error { _, err := s.Jobs(ctx); return err },
		"nodes/localhost/tasks":      func(ctx context.Context, s *server.Server) error { _, err := s.Tasks(ctx); return err },
		"nodes/localhost/apt/update": func(ctx context.Context, s *server.Server) error { _, err := s.Updates(ctx); return err },

		"nodes/localhost/subscription":            func(ctx context.Context, s *server.Server) error { _, err := s.Subscription(ctx); return err },
		"admin/datastore/usb/active-operations":   func(ctx context.Context, s *server.Server) error { _, err := s.Operations(ctx); return err },
		"access/users/metrics@pbs/token/exporter": func(ctx context.Context, s *server.Server) error { _, err := s.Token(ctx); return err },
		"access/users/metrics@pbs":                func(ctx context.Context, s *server.Server) error { _, err := s.Token(ctx); return err },
		"admin/traffic-control":                   func(ctx context.Context, s *server.Server) error { _, err := s.Traffic(ctx); return err },
	} {
		s := pbstest.New(t)
		s.Fail(path, http.StatusForbidden)

		if err := ask(t.Context(), stood(t, s)); err == nil {
			t.Errorf("%s failed and nothing was said", path)
		}
	}
}

// How the subscription stands, when it is next due and when the server last checked it. A server with none says so, and gives no day.
func TestSubscription(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).Subscription(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "the subscription", got, poll.Subscription{Status: "active", NextDue: time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC), Checked: ago(5 * time.Hour)})
	same(t, "asked", strings.Join(s.Paths(), " "), "nodes/localhost/subscription")

	s.Answer("nodes/localhost/subscription", `{"data":{"message":"There is no subscription key","serverid":"00000000000000000000000000000000","status":"notfound","url":"https://www.proxmox.com/en/proxmox-backup-server/pricing"}}`)
	got, err = stood(t, s).Subscription(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "a server with none", got, poll.Subscription{Status: "notfound"})
}

// What is going on in every datastore now. One that cannot say costs only its own, and the error says which it was.
func TestOperations(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).Operations(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 3 {
		t.Fatalf("%d datastores: %+v", len(got), got)
	}

	same(t, "one in use", got[0], poll.Operations{Datastore: "backups", Read: 1, Write: 2})
	same(t, "one idle", got[2], poll.Operations{Datastore: "archive"})

	s.Fail("admin/datastore/usb/active-operations", http.StatusInternalServerError)
	got, err = stood(t, s).Operations(t.Context())
	if err == nil {
		t.Fatal("no error said")
	}

	same(t, "datastores kept", len(got), 2)
	if !strings.Contains(err.Error(), "datastore usb") || !strings.Contains(err.Error(), "500") {
		t.Errorf("the error does not say which datastore failed, or how: %v", err)
	}
}

// The token stops working when it expires or when its user does, whichever is first, and never when neither does.
func TestWhenTheTokenStopsWorking(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	got, err := stood(t, s).Token(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "its user expires first", got.Expires, now.Add(30*day))
	same(t, "asked", strings.Join(s.Paths(), " "), "access/users/metrics@pbs/token/exporter access/users/metrics@pbs")

	s.Answer("access/users/metrics@pbs", `{"data":{"userid":"metrics@pbs"}}`)
	got, err = stood(t, s).Token(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "only the token expires", got.Expires, now.Add(90*day))

	s.Answer("access/users/metrics@pbs/token/exporter", `{"data":{"tokenid":"metrics@pbs!exporter"}}`)
	got, err = stood(t, s).Token(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	same(t, "neither expires", got.Expires.IsZero(), true)
}

// A token named without its user cannot be asked about, and the error does not repeat the name.
func TestATokenNamedWithoutItsUserCannotBeAskedAbout(t *testing.T) {
	t.Parallel()

	s := pbstest.New(t)
	_, err := server.New(asking(t, s), server.Options{TokenID: "exporter"}).Token(t.Context())
	if err == nil || strings.Contains(err.Error(), "exporter") {
		t.Errorf("the error: %v", err)
	}

	same(t, "asked", len(s.Paths()), 0)
}

// Every traffic control rule: how fast data moves under it now, and its limits in bytes, whichever units it was set in.
func TestTrafficControl(t *testing.T) {
	t.Parallel()

	got, err := stood(t, pbstest.New(t)).Traffic(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 2 {
		t.Fatalf("%d rules: %+v", len(got), got)
	}

	offsite := got[0]
	same(t, "the first", offsite.Name, "offsite")
	same(t, "coming in now", offsite.In, 20_000_000)
	same(t, "going out now", offsite.Out, 3_000_000)
	same(t, "its limit in", size(offsite.LimitIn), "100000000")
	same(t, "its limit out", size(offsite.LimitOut), strconv.FormatInt(50<<20, 10))
	same(t, "its burst in", size(offsite.BurstIn), "200000000")
	same(t, "it sets no burst out", size(offsite.BurstOut), "none")

	watched := got[1]
	same(t, "a rule that only watches", size(watched.LimitIn)+size(watched.LimitOut)+size(watched.BurstIn)+size(watched.BurstOut), "nonenonenonenone")
}
