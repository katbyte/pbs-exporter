package cli

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/poll/polltest"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// viper is global, so none of these can run in parallel and each resets it.
const (
	testUse     = "pbs-exporter"
	testServer  = "pbs.example.net"
	testTokenID = "metrics@pbs!exporter" //nolint:gosec // G101: made up, for tests
	testSecret  = "5f0c7c2e-s3cret"      //nolint:gosec // G101: made up, for tests
)

// alone cuts a test off from the settings of whoever runs it: viper as it starts, an empty home and working directory, and none of the program's
// variables set.
func alone(t *testing.T) (home, wd string) {
	t.Helper()

	viper.Reset()
	t.Cleanup(viper.Reset)

	home, wd = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(wd)
	t.Setenv(configEnv, "")
	for _, env := range envNames {
		t.Setenv(env, "")
	}

	return home, wd
}

// load drives the real flag wiring with these command-line arguments, after whatever the test put in the environment and the settings files.
func load(t *testing.T, args ...string) (*FlagData, error) {
	t.Helper()

	root := &cobra.Command{Use: testUse}
	if err := configureFlags(root); err != nil {
		t.Fatalf("configureFlags: %v", err)
	}

	if err := root.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}

	if err := loadConfig(); err != nil {
		return nil, err
	}

	return GetFlags(), nil
}

// must is load for a test that expects the settings to be read.
func must(t *testing.T, args ...string) *FlagData {
	t.Helper()

	f, err := load(t, args...)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}

	return f
}

func write(t *testing.T, dir, name, body string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

// With nothing set the page is served where the README says, the server is asked as often as it says, and the tasks of the last 8 days are read:
// these are what a dashboard's scrape interval and an example compose file are written against.
//
//nolint:paralleltest // viper is global state; these mutate it
func TestDefaults(t *testing.T) {
	alone(t)

	f := must(t)
	every, err := f.intervals()
	if err != nil || f.Listen != ":9097" || every[poll.AreaSystem] != 30*time.Second || every[poll.AreaJobs] != time.Minute || every[poll.AreaSnapshots] != 5*time.Minute || f.TaskWindow != 8*24*time.Hour {
		t.Errorf("defaults = %s, every %s, %s and %s (%v), tasks read %s back; want :9097, 30s, 1m, 5m and 192h", f.Listen, every[poll.AreaSystem], every[poll.AreaJobs], every[poll.AreaSnapshots], err, f.TaskWindow)
	}

	if f.Server != "" || f.TokenID != "" || f.TokenSecret != "" || f.Fingerprint != "" || f.CAFile != "" || f.SkipCertificateCheck || f.Labels != "" || f.Metrics != "" || f.Skip != "" || f.Intervals != "" {
		t.Errorf("a server, a token, a certificate, a label, a part of the server to leave out or an interval is set with nothing given: %+v", f)
	}
}

// Every setting has an environment variable, which is how a container is configured.
func TestEveryFlagHasAnEnvironmentVariable(t *testing.T) {
	alone(t)

	t.Setenv("PBS_EXPORTER_SERVER", testServer)
	t.Setenv("PBS_EXPORTER_TOKEN_ID", testTokenID)
	t.Setenv("PBS_EXPORTER_TOKEN_SECRET", testSecret)
	t.Setenv("PBS_EXPORTER_FINGERPRINT", "AB:CD")
	t.Setenv("PBS_EXPORTER_CA_FILE", "/etc/authority.pem")
	t.Setenv("PBS_EXPORTER_SKIP_CERTIFICATE_CHECK", "true")
	t.Setenv("PBS_EXPORTER_LISTEN", "127.0.0.1:9000")
	t.Setenv("PBS_EXPORTER_LABELS", "hostname=pbs")
	t.Setenv("PBS_EXPORTER_METRICS", "datastores,jobs")
	t.Setenv("PBS_EXPORTER_SKIP", "jobs")
	t.Setenv("PBS_EXPORTER_INTERVALS", "snapshots=30m")
	t.Setenv("PBS_EXPORTER_TASK_WINDOW", "48h")

	want := FlagData{Server: testServer, TokenID: testTokenID, TokenSecret: testSecret, Fingerprint: "AB:CD", CAFile: "/etc/authority.pem", SkipCertificateCheck: true, Listen: "127.0.0.1:9000", Labels: "hostname=pbs", Metrics: "datastores,jobs", Skip: "jobs", Intervals: "snapshots=30m", TaskWindow: 48 * time.Hour}
	if got := *must(t); got != want {
		t.Errorf("from the environment = %+v, want %+v", got, want)
	}

	root := &cobra.Command{Use: testUse}
	if err := configureFlags(root); err != nil {
		t.Fatal(err)
	}

	root.PersistentFlags().VisitAll(func(fl *pflag.Flag) {
		if _, ok := envNames[fl.Name]; !ok && fl.Name != "config" {
			t.Errorf("--%s has no environment variable", fl.Name)
		}
	})
}

// A flag beats the environment, which beats a settings file: a container overrides what an image holds, and a command line overrides both.
func TestFlagThenEnvironmentThenFile(t *testing.T) {
	home, _ := alone(t)
	write(t, home, ".pbs-exporter", "SERVER=from-file\nTOKEN_SECRET=from-file\nINTERVALS=snapshots=30m\nSKIP_CERTIFICATE_CHECK=true\nTASK_WINDOW=24h\nLISTEN=:9000\n")

	f := must(t)
	if f.Server != "from-file" || f.TokenSecret != "from-file" || f.Intervals != "snapshots=30m" || !f.SkipCertificateCheck || f.TaskWindow != 24*time.Hour || f.Listen != ":9000" {
		t.Errorf("from the file = %+v, want every setting it holds, the ones of several words included", f)
	}

	viper.Reset()
	t.Setenv("PBS_EXPORTER_SERVER", "from-env")
	t.Setenv("PBS_EXPORTER_INTERVALS", "jobs=5m")
	f = must(t)
	if f.Server != "from-env" || f.Intervals != "jobs=5m" || f.TokenSecret != "from-file" {
		t.Errorf("with the environment = %+v, want it over the file, and the file for the rest", f)
	}

	viper.Reset()
	f = must(t, "--server", "from-flag", "--intervals", "system=10s")
	if f.Server != "from-flag" || f.Intervals != "system=10s" {
		t.Errorf("with flags = %+v, want them over the environment", f)
	}
}

// A .pbs-exporter in the working directory is found before the one in $HOME, and neither being there is not an error.
//
//nolint:paralleltest // viper is global state; these mutate it
func TestSettingsFilePrecedence(t *testing.T) {
	home, wd := alone(t)

	if f := must(t); f.Server != "" {
		t.Errorf("server = %q with no settings file, want none", f.Server)
	}

	viper.Reset()
	write(t, home, ".pbs-exporter", "SERVER=from-home\n")
	if f := must(t); f.Server != "from-home" {
		t.Errorf("server = %q, want the one in $HOME", f.Server)
	}

	viper.Reset()
	write(t, wd, ".pbs-exporter", "SERVER=from-here\n")
	if f := must(t); f.Server != "from-here" {
		t.Errorf("server = %q, want the working directory's over $HOME's", f.Server)
	}
}

// A settings file that is named is the only one read, and one that cannot be read is an error: a run told where its settings are must not come
// up with someone else's, or with none.
func TestANamedSettingsFile(t *testing.T) {
	home, _ := alone(t)
	write(t, home, ".pbs-exporter", "SERVER=from-home\n")
	named := write(t, home, "other.env", "TOKEN_ID=from-named\n")

	f := must(t, "--config", named)
	if f.TokenID != "from-named" || f.Server != "" {
		t.Errorf("with --config = %+v, want the named file and nothing of $HOME's", f)
	}

	viper.Reset()
	t.Setenv(configEnv, "~/other.env")
	if f := must(t); f.TokenID != "from-named" {
		t.Errorf("with %s=~/other.env the token = %q, want the named file's", configEnv, f.TokenID)
	}

	viper.Reset()
	if _, err := load(t, "--config", filepath.Join(home, "missing.env")); err == nil || !strings.Contains(err.Error(), "missing.env") {
		t.Errorf("a named file that is not there = %v, want an error naming it", err)
	}
}

// The server, the token and its secret are all needed, and whichever is missing is a mistake that is said, naming the variable to set and never the
// secret. So is saying two ways to trust the server's certificate, since only one of them would be used, and a task window of nothing.
func TestConnection(t *testing.T) {
	t.Parallel()

	whole := FlagData{Server: testServer, TokenID: testTokenID, TokenSecret: testSecret, Fingerprint: "AB:CD", TaskWindow: time.Hour}

	got, err := whole.connection()
	if err != nil {
		t.Fatal(err)
	}

	if want := (connection{server: testServer, tokenID: testTokenID, secret: testSecret, fingerprint: "AB:CD", taskWindow: time.Hour}); got != want {
		t.Errorf("connection = %+v, want %+v", got, want)
	}

	for _, one := range []FlagData{{CAFile: "/etc/authority.pem"}, {SkipCertificateCheck: true}, {}} {
		one.Server, one.TokenID, one.TokenSecret, one.TaskWindow = testServer, testTokenID, testSecret, time.Hour

		got, err := one.connection()
		if err != nil || got.caFile != one.CAFile || got.skipCheck != one.SkipCertificateCheck || got.fingerprint != "" {
			t.Errorf("connection of %+v = %+v, %v; want the one way it names of trusting the certificate, or none", one, got, err)
		}
	}

	for name, c := range map[string]struct {
		change func(*FlagData)
		names  string
	}{
		"no server":                         {func(f *FlagData) { f.Server = "" }, "PBS_EXPORTER_SERVER"},
		"no token":                          {func(f *FlagData) { f.TokenID = "" }, "PBS_EXPORTER_TOKEN_ID"},
		"no secret":                         {func(f *FlagData) { f.TokenSecret = "" }, "PBS_EXPORTER_TOKEN_SECRET"},
		"a fingerprint and an authority":    {func(f *FlagData) { f.CAFile = "/etc/authority.pem" }, "PBS_EXPORTER_CA_FILE"},
		"a fingerprint and no check at all": {func(f *FlagData) { f.SkipCertificateCheck = true }, "PBS_EXPORTER_SKIP_CERTIFICATE_CHECK"},
		"a task window of nothing":          {func(f *FlagData) { f.TaskWindow = 0 }, "PBS_EXPORTER_TASK_WINDOW"},
	} {
		f := whole
		c.change(&f)

		_, err := f.connection()
		if err == nil || !strings.Contains(err.Error(), c.names) {
			t.Errorf("%s: connection = %v, want an error naming %s", name, err, c.names)
		}

		if err != nil && strings.Contains(err.Error(), testSecret) {
			t.Errorf("%s: the error holds the secret: %v", name, err)
		}
	}
}

// --metrics names the groups of readings to put on the page, every one when it names none, and --skip takes some away from them, in any case and
// with spaces about the commas. How the asking goes, poll, is one of them.
func TestSkipped(t *testing.T) {
	t.Parallel()

	allBut := func(kept ...poll.Area) []poll.Area {
		return slices.DeleteFunc(slices.Clone(groups), func(a poll.Area) bool { return slices.Contains(kept, a) })
	}

	for _, c := range []struct {
		metrics, skip string
		want          []poll.Area
	}{
		{"", "", nil},
		{"", "tasks, SNAPSHOTS", []poll.Area{poll.AreaSnapshots, poll.AreaTasks}},
		{"datastores,jobs", "", allBut(poll.AreaDatastores, poll.AreaJobs)},
		{"datastores, Jobs", "jobs", allBut(poll.AreaDatastores)},
		{"", "Poll", []poll.Area{pollReadings}},
		{"datastores,poll", "", allBut(poll.AreaDatastores, pollReadings)},
		{",", " , ", nil},
	} {
		f := FlagData{Metrics: c.metrics, Skip: c.skip}

		got, err := f.skipped()
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("--metrics %q --skip %q left out %v (%v), want %v", c.metrics, c.skip, got, err, c.want)
		}
	}
}

// A word that names no part of the server is refused, naming the setting it was in and the parts there are. The server itself is not one, since it
// is always asked, and a part is named as the page names it: jobs, not job.
func TestSkippedRefusesAWordThatNamesNoPart(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ metrics, skip, names, word string }{
		{"", "tasks,disks", "PBS_EXPORTER_SKIP", `"disks"`},
		{"system", "", "PBS_EXPORTER_METRICS", `"system"`},
		{"job,tasks", "", "PBS_EXPORTER_METRICS", `"job"`},
	} {
		f := FlagData{Metrics: c.metrics, Skip: c.skip}

		if _, err := f.skipped(); err == nil || !strings.Contains(err.Error(), c.names) || !strings.Contains(err.Error(), c.word) || !strings.Contains(err.Error(), "snapshots") {
			t.Errorf("--metrics %q --skip %q = %v, want an error naming %s, %s and the parts there are", c.metrics, c.skip, err, c.names, c.word)
		}
	}
}

// --intervals changes how often the parts it names are asked about, in any case and with spaces about the commas, and leaves the rest as they are by
// default. The server itself is one of them. A part, or a length of time, that cannot be read is refused, naming the setting.
func TestIntervals(t *testing.T) {
	t.Parallel()

	f := FlagData{Intervals: "snapshots=30m, Jobs = 5m,,system=10s"}

	got, err := f.intervals()
	if err != nil {
		t.Fatal(err)
	}

	want := poll.DefaultIntervals()
	want[poll.AreaSnapshots], want[poll.AreaJobs], want[poll.AreaSystem] = 30*time.Minute, 5*time.Minute, 10*time.Second
	if !maps.Equal(got, want) {
		t.Errorf("--intervals %q = %v, want %v", f.Intervals, got, want)
	}

	for _, bad := range []string{"disks=1m", "snapshots", "snapshots=soon", "snapshots=0s", "snapshots=-1m", "=1m", "snapshots=1m,snapshots=2m"} {
		f := FlagData{Intervals: bad}

		if _, err := f.intervals(); err == nil || !strings.Contains(err.Error(), "PBS_EXPORTER_INTERVALS") {
			t.Errorf("--intervals %q = %v, want an error naming the setting", bad, err)
		}
	}
}

// The help says how often each part is asked about by default, from the defaults themselves.
func TestTheHelpSaysTheDefaultIntervals(t *testing.T) {
	t.Parallel()

	if got, want := defaultsSaid(), "system, datastores every 30s; snapshots every 5m; jobs, tasks every 1m; updates every 1h"; got != want {
		t.Errorf("the help says %q, not %q", got, want)
	}
}

// The poller is made with the connection the settings describe. One that cannot be made is said, and an interval that cannot be used is refused
// before anything is connected to.
func TestPoller(t *testing.T) {
	t.Parallel()

	f := FlagData{Server: testServer, TokenID: testTokenID, TokenSecret: testSecret, TaskWindow: time.Hour}

	var made []connection
	connect := func(c connection) (poll.PBS, error) {
		made = append(made, c)

		return &polltest.PBS{}, nil
	}

	p, err := f.poller(connect)
	if err != nil || p == nil {
		t.Fatalf("poller = %v, %v", p, err)
	}

	if len(made) != 1 || made[0] != (connection{server: testServer, tokenID: testTokenID, secret: testSecret, taskWindow: time.Hour}) {
		t.Errorf("connected with %+v, want the settings' server and token once", made)
	}

	_, err = f.poller(func(connection) (poll.PBS, error) { return nil, errors.New("a token is named user@realm!token") })
	if err == nil || !strings.Contains(err.Error(), "user@realm!token") {
		t.Errorf("a connection that cannot be made = %v, want its error", err)
	}

	f.Intervals = "system=0s"
	if _, err := f.poller(connect); err == nil || !strings.Contains(err.Error(), "PBS_EXPORTER_INTERVALS") || len(made) != 1 {
		t.Errorf("an interval of nothing = %v after %d connections; want it refused naming the setting, before connecting", err, len(made))
	}
}
