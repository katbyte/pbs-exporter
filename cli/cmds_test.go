package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/prometheus/metrics"
	"github.com/katbyte/go-kt/version"
	"github.com/katbyte/pbs-exporter/lib/pbstest"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/poll/polltest"
	"github.com/spf13/cobra"
)

// stood is a connector that hands out this server whatever it is asked to connect to.
func stood(pbs *polltest.PBS) connector {
	return func(connection) (poll.PBS, error) { return pbs, nil }
}

// program is the program given these arguments and this server, not yet run, and where what it prints will go.
func program(t *testing.T, connect connector, args ...string) (*cobra.Command, *bytes.Buffer) {
	t.Helper()

	root := makeWith(connect)

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs(args)

	return root, &out
}

// run executes the program with these arguments against this server, and gives back what it printed.
func run(t *testing.T, connect connector, args ...string) (string, error) {
	t.Helper()

	root, out := program(t, connect, args...)
	err := root.ExecuteContext(t.Context())

	return out.String(), err
}

// to is the settings that name a server and a token, followed by any others.
func to(command string, more ...string) []string {
	return append([]string{command, "--server", testServer, "--token-id", testTokenID, "--token-secret", testSecret}, more...)
}

// some is a server with something in each part.
func some() *polltest.PBS {
	return &polltest.PBS{
		SystemAnswer:     poll.System{Version: "4.2.8"},
		DatastoresAnswer: []poll.Datastore{{Name: "backups", Backend: "filesystem", MountStatus: "nonremovable", Maintenance: poll.NoMaintenance}},
		GroupsAnswer:     []poll.Group{{Datastore: "backups", Type: "vm", ID: "100", Name: "web", Snapshots: map[string]int{poll.VerifiedOK: 1}, Newest: poll.Snapshot{At: time.Now(), Verification: poll.VerifiedOK}, Oldest: time.Now()}},
		JobsAnswer:       []poll.Job{{Kind: poll.GCJob, ID: "backups", Datastore: "backups", Scheduled: true}},
		TasksAnswer:      poll.Tasks{Running: map[string]int{"backup": 1}},

		SubscriptionAnswer: poll.Subscription{Status: "active"},
		OperationsAnswer:   []poll.Operations{{Datastore: "backups", Write: 1}},
		TokenAnswer:        poll.Token{Expires: time.Now().Add(time.Hour)},
		TrafficAnswer:      []poll.TrafficRule{{Name: "offsite"}},
	}
}

// A settings file with a name in it that is no setting stops print before the server is asked anything. version reads no setting, so it still
// runs beside that file.
//
//nolint:paralleltest // alone sets the process's environment
func TestAWrongSettingsFileStopsOnlyACommandThatReadsSettings(t *testing.T) {
	home := alone(t)
	write(t, home, ".pbs-exporter", "SEVER="+testServer+"\n")

	pbs := some()
	if _, err := run(t, stood(pbs), to("print")...); err == nil || !strings.Contains(err.Error(), "SEVER") || !strings.Contains(err.Error(), "names no setting") {
		t.Errorf("print beside a settings file holding SEVER = %v, want it stopped naming SEVER", err)
	}

	if n := pbs.Asked(polltest.System); n != 0 {
		t.Errorf("the server was asked about itself %d times, want it not asked at all", n)
	}

	if out, err := run(t, stood(pbs), "version"); err != nil || !strings.Contains(out, toolName) {
		t.Errorf("version beside that file = %q, %v; want it to run", out, err)
	}
}

//nolint:paralleltest // alone sets the process's environment
func TestMakeBuildsTheCommands(t *testing.T) {
	alone(t)

	root := Make()

	for _, name := range []string{"version", "print", "serve"} {
		if c, _, err := root.Find([]string{name}); err != nil || c.Name() != name {
			t.Errorf("no %s command: %v", name, err)
		}
	}

	// a setting is a flag on every command, so it can be given after whichever one is run
	for _, name := range []string{"server", "token-id", "token-secret", "fingerprint", "ca-file", "skip-certificate-check", "listen", "labels", "metrics", "skip", "intervals", "task-window", "config"} {
		if root.PersistentFlags().Lookup(name) == nil {
			t.Errorf("no --%s flag", name)
		}
	}
}

// version says a release's tag and the commit it was built from. A local build's version says how far past the tag it is and at which commit, so
// the commit is not said twice.
//
//nolint:paralleltest // alone sets the process's environment, and the version is set here
func TestVersionCommand(t *testing.T) {
	stamped, commit := version.Version, version.GitCommit
	t.Cleanup(func() { version.Version, version.GitCommit = stamped, commit })

	for _, c := range []struct{ version, commit, want string }{
		{"v0.1.0", "e9ab714", "pbs-exporter v0.1.0 (e9ab714)\n"},
		{"v0.1.0+2@gabc1234-dirty", "abc1234", "pbs-exporter v0.1.0+2@gabc1234-dirty\n"},
		{"dev", "", "pbs-exporter dev\n"},
	} {
		alone(t)
		version.Version, version.GitCommit = c.version, c.commit

		out, err := run(t, stood(&polltest.PBS{}), "version")
		if err != nil || out != c.want {
			t.Errorf("version %q at %q printed %q (%v), want %q", c.version, c.commit, out, err, c.want)
		}
	}
}

// print and serve say which version is running before anything else, so a log says what wrote it, even when the settings then turn out wrong.
//
//nolint:paralleltest // alone sets the process's environment, and the log is captured here
func TestStartingSaysTheVersion(t *testing.T) {
	var log bytes.Buffer
	level, out := clog.Log.GetLevel(), clog.Log.Out
	clog.Log.SetOutput(&log)
	clog.SetLevel("info")
	t.Cleanup(func() {
		clog.Log.SetOutput(out)
		clog.Log.SetLevel(level)
	})

	for _, args := range [][]string{to("print"), {"serve"}} {
		alone(t)
		log.Reset()

		// serve is given no server, so it stops at once, after saying its version
		_, _ = run(t, stood(&polltest.PBS{}), args...)
		if first, _, _ := strings.Cut(log.String(), "\n"); !strings.Contains(first, "starting pbs-exporter "+versionSaid()) {
			t.Errorf("%s: the log starts %q, want the version", args[0], first)
		}
	}
}

// With no command the program says where the help is rather than serving or failing.
//
//nolint:paralleltest // alone sets the process's environment
func TestNoCommandPointsAtHelp(t *testing.T) {
	alone(t)

	out, err := run(t, stood(&polltest.PBS{}))
	if err != nil || !strings.Contains(out, "pbs-exporter help") {
		t.Errorf("no command printed %q (%v), want a pointer to help", out, err)
	}
}

// print asks every question once and writes the page a scrape would read.
//
//nolint:paralleltest // alone sets the process's environment
func TestPrintWritesThePage(t *testing.T) {
	alone(t)

	pbs := some()
	out, err := run(t, stood(pbs), to("print")...)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`pbs_up 1`, `pbs_server_info{version="4.2.8"} 1`, `pbs_datastore_info{backend="filesystem",datastore="backups"} 1`, `pbs_group_snapshots{datastore="backups",id="100",name="web",namespace="",type="vm",verification="ok"} 1`, `pbs_job_scheduled{datastore="backups",id="backups",kind="gc"} 1`, `pbs_tasks_running{type="backup"} 1`, `pbs_poll_failures_total{poll="snapshots"} 0`} {
		if !strings.Contains(out, want) {
			t.Errorf("the page lacks %s:\n%s", want, out)
		}
	}

	if strings.Contains(out, testSecret) {
		t.Errorf("the page holds the secret:\n%s", out)
	}

	// once each, not on a schedule
	for _, question := range []string{polltest.System, polltest.Datastores, polltest.Groups, polltest.Jobs, polltest.Tasks, polltest.Updates, polltest.Subscription, polltest.Operations, polltest.Token, polltest.Traffic} {
		if pbs.Asked(question) != 1 {
			t.Errorf("print asked for %s %d times, want once", question, pbs.Asked(question))
		}
	}
}

// A part of the server left out is not asked about and has nothing on the page, while the rest is as it was. --skip takes from what --metrics names
// as it does from every part. Left out, how the asking goes has no readings on the page, and whether the server is up still has one. A word that
// names no group stops the program before it connects.
//
//nolint:paralleltest // alone sets the process's environment
func TestMetricsAndSkipSayWhatIsAsked(t *testing.T) {
	for _, c := range []struct {
		args    []string
		on, off []string
		unasked []string
	}{
		{[]string{"--skip", "snapshots,tasks"}, []string{`pbs_datastore_info{`, `pbs_job_scheduled{`, `pbs_poll_failures_total{poll="jobs"} 0`}, []string{"pbs_group_", "pbs_tasks", `poll="snapshots"`}, []string{polltest.Groups, polltest.Tasks}},
		{[]string{"--metrics", "datastores"}, []string{`pbs_datastore_info{`, "pbs_server_info"}, []string{"pbs_group_", "pbs_job", "pbs_tasks", "pbs_updates", "pbs_subscription", "pbs_datastore_active_operations", "pbs_token", "pbs_traffic", "pbs_poll_"}, []string{polltest.Groups, polltest.Jobs, polltest.Tasks, polltest.Updates, polltest.Subscription, polltest.Operations, polltest.Token, polltest.Traffic}},
		{[]string{"--skip", "updates"}, []string{`pbs_datastore_info{`, "pbs_job"}, []string{"pbs_updates_pending", `poll="updates"`}, []string{polltest.Updates}},
		{[]string{"--skip", "subscription,token"}, []string{`pbs_datastore_active_operations{`, `pbs_traffic_control_in_bytes_per_second{`}, []string{"pbs_subscription", "pbs_token", `poll="token"`}, []string{polltest.Subscription, polltest.Token}},
		{[]string{"--skip", "operations,traffic"}, []string{`pbs_subscription_status{`, "pbs_token_expiry_timestamp_seconds"}, []string{"pbs_datastore_active_operations", "pbs_traffic", `poll="traffic"`}, []string{polltest.Operations, polltest.Traffic}},
		{[]string{"--metrics", "datastores,jobs", "--skip", "jobs"}, []string{`pbs_datastore_info{`}, []string{"pbs_job"}, []string{polltest.Jobs}},
		{[]string{"--metrics", "datastores,poll"}, []string{`pbs_datastore_info{`, `pbs_poll_failures_total{poll="datastores"} 0`, `pbs_poll_failures_total{poll="system"} 0`}, []string{"pbs_job", `poll="jobs"`}, nil},
		{[]string{"--skip", "poll"}, []string{"pbs_up 1", `pbs_datastore_info{`, "pbs_job"}, []string{"pbs_poll_"}, nil},
	} {
		alone(t)

		pbs := some()
		out, err := run(t, stood(pbs), to("print", c.args...)...)
		if err != nil {
			t.Fatal(err)
		}

		for _, want := range c.on {
			if !strings.Contains(out, want) {
				t.Errorf("%v: the page lacks %s:\n%s", c.args, want, out)
			}
		}

		for _, unwanted := range c.off {
			if strings.Contains(out, unwanted) {
				t.Errorf("%v: the page holds %s:\n%s", c.args, unwanted, out)
			}
		}

		for _, question := range c.unasked {
			if pbs.Asked(question) != 0 {
				t.Errorf("%v: %s was asked %d times", c.args, question, pbs.Asked(question))
			}
		}
	}

	alone(t)

	var connected bool
	_, err := run(t, func(connection) (poll.PBS, error) { connected = true; return some(), nil }, to("print", "--skip", "disks")...)
	if err == nil || !strings.Contains(err.Error(), "PBS_EXPORTER_SKIP") || connected {
		t.Errorf("--skip disks = %v, connected %t; want it refused naming the setting, before connecting", err, connected)
	}
}

// Labels asked for are on every reading, the one that says which build wrote the page included, beside the labels a reading has of its own.
//
//nolint:paralleltest // alone sets the process's environment
func TestLabelsGoOnEveryReading(t *testing.T) {
	alone(t)

	out, err := run(t, stood(some()), to("print", "--labels", "hostname=pbs, site=home")...)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`pbs_up{hostname="pbs",site="home"} 1`, `pbs_datastore_info{backend="filesystem",datastore="backups",hostname="pbs",site="home"} 1`, `pbs_exporter_build_info{commit="",goversion="`} {
		if !strings.Contains(out, want) {
			t.Errorf("the page lacks %s:\n%s", want, out)
		}
	}

	for line := range strings.Lines(out) {
		if !strings.HasPrefix(line, "#") && strings.TrimSpace(line) != "" && !strings.Contains(line, `hostname="pbs"`) {
			t.Errorf("a reading has no hostname label: %s", line)
		}
	}
}

// A label that cannot be used stops both commands before the server is asked anything, and the error says which label and which setting: one not
// written name=value, one a store would not take, and one named as a reading's own label is.
//
//nolint:paralleltest // alone sets the process's environment
func TestALabelThatCannotBeUsed(t *testing.T) {
	for labels, want := range map[string]string{"hostname": "hostname", "9lives=cat": "9lives", "datastore=backups": "datastore", "hostname=": "hostname"} {
		for _, command := range []string{"print", "serve"} {
			alone(t)

			pbs := &polltest.PBS{}
			_, err := run(t, stood(pbs), to(command, "--listen", "127.0.0.1:0", "--labels", labels)...)
			if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "PBS_EXPORTER_LABELS") {
				t.Errorf("%s --labels %s = %v, want an error naming %q and the setting", command, labels, err, want)
			}

			if asked := pbs.Asked(polltest.System) + pbs.Asked(polltest.Datastores); asked != 0 {
				t.Errorf("%s --labels %s asked the server %d questions before refusing", command, labels, asked)
			}
		}
	}
}

// print is also the check that the address and the token work, so a server that does not answer makes it fail, with the page still printed to show
// what that looks like. One question refused is a failure too, with the rest of the page still there.
//
//nolint:paralleltest // alone sets the process's environment
func TestPrintFailsWhenTheServerDoesNotAnswer(t *testing.T) {
	alone(t)

	pbs := &polltest.PBS{}
	pbs.Fail("", errors.New("connection refused"))

	out, err := run(t, stood(pbs), to("print")...)
	if err == nil || !strings.Contains(err.Error(), "system") {
		t.Errorf("print with the server down = %v, want an error saying the server itself did not answer", err)
	}

	if !strings.Contains(out, "pbs_up 0") || strings.Contains(out, "pbs_datastore_") {
		t.Errorf("the page should show the server down and nothing of its datastores:\n%s", out)
	}

	alone(t)

	pbs = some()
	pbs.Fail(polltest.Tasks, errors.New("the token may not ask this"))

	out, err = run(t, stood(pbs), to("print")...)
	if err == nil || !strings.Contains(err.Error(), "tasks") {
		t.Errorf("print with one question refused = %v, want it to fail naming the tasks", err)
	}

	if !strings.Contains(out, "pbs_up 1") || !strings.Contains(out, `pbs_datastore_info{`) || !strings.Contains(out, `pbs_poll_failures_total{poll="tasks"} 1`) || strings.Contains(out, "pbs_tasks") {
		t.Errorf("the page should show the server up, its datastore, the poll of tasks failed and no tasks:\n%s", out)
	}
}

// With no server, token or secret named there is nothing to ask, and both commands say which variable names it rather than serve an empty page.
//
//nolint:paralleltest // alone sets the process's environment
func TestACommandNeedsAServerAndAToken(t *testing.T) {
	for _, command := range []string{"print", "serve"} {
		for given, missing := range map[string]string{ //nolint:gosec // G101: the names of settings, not credentials
			"":                                  "PBS_EXPORTER_SERVER",
			"--server pbs":                      "PBS_EXPORTER_TOKEN_ID",
			"--server pbs --token-id a@b!c":     "PBS_EXPORTER_TOKEN_SECRET",
			"--token-id a@b!c --token-secret s": "PBS_EXPORTER_SERVER",
		} {
			alone(t)

			_, err := run(t, stood(&polltest.PBS{}), append([]string{command}, strings.Fields(given)...)...)
			if err == nil || !strings.Contains(err.Error(), missing) {
				t.Errorf("%s %s = %v, want an error naming %s", command, given, err, missing)
			}
		}
	}
}

// freePort is an address on this machine nothing else is listening on: taken, noted and given back.
func freePort(t *testing.T) string {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	return ln.Addr().String()
}

// fetch reads a path from the program once it is serving, trying for a second while it starts.
func fetch(t *testing.T, addr, path string) string {
	t.Helper()

	for range 50 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			time.Sleep(20 * time.Millisecond)

			continue
		}

		body, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}

		return string(body)
	}
	t.Fatalf("nothing answered at %s%s", addr, path)

	return ""
}

// serving runs serve with these arguments until the test ends it, and gives back what stops it and where its result arrives.
func serving(t *testing.T, connect connector, args ...string) (stop context.CancelFunc, stopped <-chan error) {
	t.Helper()

	root, _ := program(t, connect, args...)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- root.ExecuteContext(ctx) }()

	return cancel, done
}

// served waits for the page to hold every one of these readings, for a second, and gives back the page as it last was.
func served(t *testing.T, addr string, want ...string) string {
	t.Helper()

	var body string
	for range 50 {
		body = fetch(t, addr, metrics.Path)

		missing := false
		for _, w := range want {
			missing = missing || !strings.Contains(body, w)
		}

		if !missing {
			return body
		}
		time.Sleep(20 * time.Millisecond)
	}

	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("the page lacks %s", w)
		}
	}
	t.Logf("the page:\n%s", body)

	return body
}

// serve is the whole program: it polls the server, serves what it said, and stops cleanly when told to.
//
//nolint:paralleltest // alone sets the process's environment
func TestServe(t *testing.T) {
	alone(t)

	pbs := some()
	pbs.Fail(polltest.Tasks, errors.New("the token may not ask this"))
	addr := freePort(t)

	stop, stopped := serving(t, stood(pbs), to("serve", "--listen", addr)...)

	if got := strings.TrimSpace(fetch(t, addr, metrics.HealthPath)); got != "ok" {
		t.Errorf("%s = %q, want ok", metrics.HealthPath, got)
	}

	// every part is asked about as the program starts, so they are on the page within moments: one question refused costs its own readings only
	body := served(t, addr, `pbs_up 1`, `pbs_datastore_info{`, `pbs_poll_failures_total{poll="tasks"} 1`, `pbs_jobs{kind="sync"} 0`)
	if strings.Contains(body, testSecret) || strings.Contains(body, "pbs_tasks") {
		t.Errorf("the page holds the secret, or tasks the server refused to list:\n%s", body)
	}

	stop()
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("serve stopped with %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop when told to")
	}
}

// A port that is already taken stops the program with the address in the error, and the polling it had started stops with it.
//
//nolint:paralleltest // alone sets the process's environment
func TestServeSaysWhenThePortIsTaken(t *testing.T) {
	alone(t)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()

	_, stopped := serving(t, stood(&polltest.PBS{}), to("serve", "--listen", addr)...)

	select {
	case err := <-stopped:
		if err == nil || !strings.Contains(err.Error(), addr) {
			t.Errorf("serve on a taken port = %v, want an error naming %s", err, addr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not give up on a port that was taken")
	}
}

// printed runs print as it is shipped with these settings, and gives back the page and how it ended.
func printed(t *testing.T, args ...string) (string, error) {
	t.Helper()

	root := Make()

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs(append([]string{"print"}, args...))

	err := root.ExecuteContext(t.Context())

	return out.String(), err
}

// The program as it is shipped, against a server that speaks the API: it sends the token over https, knowing the server by its certificate's
// fingerprint, asks only to read, and the page holds what the saved answers say and when the certificate runs out. The secret is on the page nowhere.
//
//nolint:paralleltest // alone sets the process's environment
func TestPrintAgainstAServerThatSpeaksTheAPI(t *testing.T) {
	alone(t)

	s := pbstest.New(t)
	page, err := printed(t, "--server", s.URL, "--token-id", pbstest.TokenID, "--token-secret", pbstest.Secret, "--fingerprint", s.Fingerprint())
	if err != nil {
		t.Fatalf("print: %v\n%s", err, page)
	}

	for _, want := range []string{
		`pbs_up 1`,
		`pbs_server_info{version="4.2.8"} 1`,
		`pbs_datastore_size_bytes{datastore="backups"} 1.7592186044416e+13`,
		`pbs_datastore_unreadable{datastore="usb"} 1`,
		`pbs_datastore_maintenance{datastore="archive",mode="read-only"} 1`,
		`pbs_datastore_gc_bad_chunks{datastore="backups"} 2`,
		`pbs_datastore_groups{datastore="backups",type="vm"} 3`,
		`pbs_group_snapshots{datastore="backups",id="100",name="web",namespace="",type="vm",verification="ok"} 2`,
		`pbs_group_last_backup_verification{datastore="backups",id="101",name="files",namespace="",state="failed",type="vm"} 1`,
		`pbs_group_protected_snapshots{datastore="backups",id="100",name="web",namespace="",type="vm"} 1`,
		`pbs_group_last_backup_task_failed{datastore="backups",id="102",name="",namespace="",type="vm"} 1`,
		`pbs_group_last_backup_task_failed{datastore="backups",id="100",name="lab-web",namespace="lab",type="vm"} 0`,
		`pbs_jobs{kind="gc"} 3`, `pbs_jobs_failed{kind="sync"} 1`,
		`pbs_job_running{datastore="backups",id="verify-lab",kind="verify"} 1`,
		`pbs_job_last_run_warnings{datastore="backups",id="prune-daily",kind="prune"} 2`,
		`pbs_job_last_run_duration_seconds{datastore="backups",id="verify-weekly",kind="verify"} 8100`,
		`pbs_tasks_running{type="backup"} 1`, `pbs_tasks{result="error",type="backup"} 3`, `pbs_tasks{result="unknown",type="verify"} 1`,
		`pbs_group_last_backup_verified_timestamp_seconds{datastore="backups",id="101",name="files",namespace="",type="vm"} 1.7972316e+09`,
		`pbs_group_last_backup_encrypted{datastore="archive",id="300",name="old-mail",namespace="",type="vm"} 1`,
		`pbs_group_last_backup_encrypted{datastore="backups",id="100",name="web",namespace="",type="vm"} 0`,
		`pbs_group_last_backup_task_duration_seconds{datastore="backups",id="100",name="web",namespace="",type="vm"} 600`,
		`pbs_updates_pending 2`,
		`pbs_datastore_gc_removed_chunks{datastore="backups"} 18233`,
		`pbs_subscription_status{status="active"} 1`,
		`pbs_datastore_active_operations{datastore="backups",operation="write"} 2`,
		`pbs_token_expiry_timestamp_seconds 1.7998416e+09`,
		`pbs_traffic_control_limit_out_bytes_per_second{rule="offsite"} 5.24288e+07`,
		"pbs_certificate_expiry_timestamp_seconds " + strconv.FormatFloat(float64(s.Certificate().NotAfter.Unix()), 'g', -1, 64),
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}

	if t.Failed() {
		t.Logf("the page:\n%s", page)
	}

	if strings.Contains(page, pbstest.Secret) {
		t.Error("the page holds the secret")
	}

	for _, q := range s.Asked() {
		if q.Method != http.MethodGet || !strings.HasPrefix(q.Header.Get("User-Agent"), "pbs-exporter/") {
			t.Errorf("%s was asked as %s by %q, not read by the exporter", q.Path, q.Method, q.Header.Get("User-Agent"))
		}
	}
}

// With the log turned all the way up every question and answer is written down, and the secret must not be in it.
//
//nolint:paralleltest // alone sets the process's environment, and the log is captured here
func TestATraceNeverShowsTheSecret(t *testing.T) {
	alone(t)

	s := pbstest.New(t)

	var log bytes.Buffer
	level, out := clog.Log.GetLevel(), clog.Log.Out
	clog.Log.SetOutput(&log)
	clog.SetLevel("trace")
	t.Cleanup(func() {
		clog.Log.SetOutput(out)
		clog.Log.SetLevel(level)
	})

	_, err := printed(t, "--server", s.URL, "--token-id", pbstest.TokenID, "--token-secret", pbstest.Secret, "--fingerprint", s.Fingerprint())

	// nothing more is written to the log from here, so it can be read
	clog.Log.SetOutput(out)
	if err != nil {
		t.Fatalf("print: %v", err)
	}

	if !strings.Contains(log.String(), "verify-weekly") {
		t.Fatalf("the log does not hold what the server said of its jobs, so it says nothing of what a trace shows:\n%s", log.String())
	}

	if strings.Contains(log.String(), pbstest.Secret) {
		t.Error("the log holds the token's secret")
	}
}

// A secret the server will not take, a certificate nobody vouched for, and a fingerprint that is some other server's: each way print fails, says the
// server is down on the page, and the secret is in neither what it printed nor what it said went wrong. A server not known to be the one named is
// never sent the token.
//
//nolint:paralleltest // alone sets the process's environment
func TestPrintAgainstAServerThatWillNotLetItIn(t *testing.T) {
	for name, args := range map[string]func(s, other *pbstest.Server) []string{
		"a wrong secret": func(s, _ *pbstest.Server) []string {
			return []string{"--token-secret", "wr0ng-s3cret", "--fingerprint", s.Fingerprint()}
		},
		"an unknown certificate": func(*pbstest.Server, *pbstest.Server) []string { return []string{"--token-secret", pbstest.Secret} },
		"another's fingerprint": func(_, other *pbstest.Server) []string {
			return []string{"--token-secret", pbstest.Secret, "--fingerprint", other.Fingerprint()}
		},
		"a fingerprint miswritten": func(*pbstest.Server, *pbstest.Server) []string {
			return []string{"--token-secret", pbstest.Secret, "--fingerprint", "AB:CD"}
		},
	} {
		alone(t)

		s, other := pbstest.New(t), pbstest.New(t)
		page, err := printed(t, append([]string{"--server", s.URL, "--token-id", pbstest.TokenID}, args(s, other)...)...)
		if err == nil {
			t.Errorf("%s: print succeeded, want it to fail", name)
		}

		if name != "a fingerprint miswritten" && (!strings.Contains(page, "pbs_up 0") || strings.Contains(page, "pbs_datastore_")) {
			t.Errorf("%s: the page should say the server is down and nothing else:\n%s", name, page)
		}

		for _, secret := range []string{"wr0ng-s3cret", pbstest.Secret} {
			if strings.Contains(page, secret) || (err != nil && strings.Contains(err.Error(), secret)) {
				t.Errorf("%s: the page or the error holds the secret: %v", name, err)
			}
		}

		if name != "a wrong secret" && len(s.Asked()) != 0 {
			t.Errorf("%s: the server was asked %d questions, want the token never sent", name, len(s.Asked()))
		}
	}
}
