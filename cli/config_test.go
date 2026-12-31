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

	"github.com/katbyte/go-kt/settings"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/poll/polltest"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	testUse     = "pbs-exporter"
	testServer  = "pbs.example.net"
	testTokenID = "metrics@pbs!exporter" //nolint:gosec // G101: made up, for tests
	testSecret  = "5f0c7c2e-s3cret"      //nolint:gosec // G101: made up, for tests
)

// alone cuts a test that runs the program whole off from the settings of whoever runs it: an empty home, which it gives back, and none of the
// program's variables set. It changes the process's environment, so such a test cannot run beside another.
func alone(t *testing.T) (home string) {
	t.Helper()

	home = t.TempDir()
	t.Setenv("HOME", home)

	root := &cobra.Command{Use: testUse}
	configureFlags(root, settingsFrom)
	root.PersistentFlags().VisitAll(func(fl *pflag.Flag) { t.Setenv(envName(fl.Name), "") })

	return home
}

// load reads a command line as the program does and fills the rest of the settings from the environment given and the settings file in home.
// Reading the settings is go-kt's and tested there; what is tested here is that every setting of this program is read that way.
func load(t *testing.T, home string, env map[string]string, args ...string) (*FlagData, error) {
	t.Helper()

	from := settingsFrom
	from.Home = home
	from.Getenv = func(name string) (string, bool) {
		value, set := env[name]

		return value, set
	}

	root := &cobra.Command{Use: testUse}
	f, fill := configureFlags(root, from)
	if err := root.ParseFlags(args); err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}

	return f, fill()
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
func TestDefaults(t *testing.T) {
	t.Parallel()

	f, err := load(t, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}

	every, err := f.intervals()
	if err != nil || f.Listen != ":9097" || every[poll.AreaSystem] != 30*time.Second || every[poll.AreaJobs] != time.Minute || every[poll.AreaSnapshots] != 5*time.Minute || f.TaskWindow != 8*24*time.Hour {
		t.Errorf("defaults = %s, every %s, %s and %s (%v), tasks read %s back; want :9097, 30s, 1m, 5m and 192h", f.Listen, every[poll.AreaSystem], every[poll.AreaJobs], every[poll.AreaSnapshots], err, f.TaskWindow)
	}

	if f.Server != "" || f.TokenID != "" || f.TokenSecret != "" || f.Fingerprint != "" || f.CAFile != "" || f.SkipCertificateCheck || f.Labels != "" || f.Metrics != "" || f.Skip != "" || f.Intervals != "" {
		t.Errorf("a server, a token, a certificate, a label, a part of the server to leave out or an interval is set with nothing given: %+v", f)
	}
}

// Every setting is read from a flag, from the environment, which is how a container is given it, and from the settings file in the home folder.
// A flag beats the environment, and the environment the file.
func TestEverySettingIsReadFromAFlagTheEnvironmentAndTheHomeFile(t *testing.T) {
	t.Parallel()

	given := map[string]string{"server": testServer, "token-id": testTokenID, "token-secret": testSecret, "fingerprint": "AB:CD", "ca-file": "/etc/authority.pem", "skip-certificate-check": "true", "listen": "127.0.0.1:9000", "labels": "hostname=pbs", "metrics": "datastores,jobs", "skip": "jobs", "intervals": "snapshots=30m", "task-window": "48h"}
	want := FlagData{Server: testServer, TokenID: testTokenID, TokenSecret: testSecret, Fingerprint: "AB:CD", CAFile: "/etc/authority.pem", SkipCertificateCheck: true, Listen: "127.0.0.1:9000", Labels: "hostname=pbs", Metrics: "datastores,jobs", Skip: "jobs", Intervals: "snapshots=30m", TaskWindow: 48 * time.Hour}

	// a setting added to the program and not here would go untested; --config and --log are go-kt's own, and tested there
	root := &cobra.Command{Use: testUse}
	configureFlags(root, settingsFrom)
	root.PersistentFlags().VisitAll(func(fl *pflag.Flag) {
		if _, ok := given[fl.Name]; !ok && fl.Name != settings.ConfigFlag && fl.Name != settings.LogFlag {
			t.Errorf("--%s is not among the settings read here", fl.Name)
		}
	})

	args, lines := make([]string, 0, len(given)), make([]string, 0, len(given))
	env := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		args = append(args, "--"+name+"="+given[name])
		env[envName(name)] = given[name]
		lines = append(lines, strings.TrimPrefix(envName(name), settingsFrom.Prefix+"_")+"="+given[name])
	}

	home := t.TempDir()
	write(t, home, ".pbs-exporter", strings.Join(lines, "\n")+"\n")

	for way, from := range map[string]struct {
		home string
		env  map[string]string
		args []string
	}{
		"flags":           {t.TempDir(), nil, args},
		"the environment": {t.TempDir(), env, nil},
		"the home file":   {home, nil, nil},
	} {
		if got, err := load(t, from.home, from.env, from.args...); err != nil || *got != want {
			t.Errorf("from %s = %+v (%v), want %+v", way, got, err, want)
		}
	}

	f, err := load(t, home, map[string]string{"PBS_EXPORTER_SERVER": "from-env", "PBS_EXPORTER_LISTEN": ":1"}, "--server", "from-flag")
	if err != nil || f.Server != "from-flag" || f.Listen != ":1" || f.TokenID != testTokenID {
		t.Errorf("with all three = %+v (%v), want the flag over the environment, and the environment over the file", f, err)
	}
}

// A name in the settings file that is no setting stops the start, naming it and the file and never a value: a setting misnamed would otherwise
// do nothing and say nothing.
func TestANameInTheSettingsFileThatIsNoSettingStopsTheStart(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	path := write(t, home, ".pbs-exporter", "SERVER="+testServer+"\nTOKEN_PASSWORD="+testSecret+"\n")

	_, err := load(t, home, nil)
	if err == nil || !strings.Contains(err.Error(), "TOKEN_PASSWORD in "+path+" names no setting") || strings.Contains(err.Error(), testSecret) {
		t.Errorf("a file holding TOKEN_PASSWORD = %v, want the start stopped naming it and the file, and not the secret", err)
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

	if got, want := defaultsSaid(), "system, datastores, operations, traffic every 30s; snapshots every 5m; jobs, tasks every 1m; updates, subscription, token every 1h"; got != want {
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
