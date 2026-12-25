package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/prometheus/metrics"
	"github.com/katbyte/go-kt/prometheus/poller"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-exporter/lib/readings"
	"github.com/katbyte/pbs-exporter/lib/server"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// toolName is what the program is called, on the page's front and in its help.
const toolName = "pbs-exporter"

// defaultListen is where the page is served unless the settings say otherwise: next to the other exporters' pages, on a port none of them uses.
const defaultListen = ":9097"

type FlagData struct {
	Server               string        `mapstructure:"server"`
	TokenID              string        `mapstructure:"token-id"`
	TokenSecret          string        `mapstructure:"token-secret"`
	Fingerprint          string        `mapstructure:"fingerprint"`
	CAFile               string        `mapstructure:"ca-file"`
	SkipCertificateCheck bool          `mapstructure:"skip-certificate-check"`
	Listen               string        `mapstructure:"listen"`
	Labels               string        `mapstructure:"labels"`
	Metrics              string        `mapstructure:"metrics"`
	Skip                 string        `mapstructure:"skip"`
	Intervals            string        `mapstructure:"intervals"`
	TaskWindow           time.Duration `mapstructure:"task-window"`
}

// envNames binds each flag to its environment variable.
var envNames = map[string]string{ //nolint:gosec // G101: these are the names of environment variables, not credentials
	"server":                 "PBS_EXPORTER_SERVER",
	"token-id":               "PBS_EXPORTER_TOKEN_ID",
	"token-secret":           "PBS_EXPORTER_TOKEN_SECRET",
	"fingerprint":            "PBS_EXPORTER_FINGERPRINT",
	"ca-file":                "PBS_EXPORTER_CA_FILE",
	"skip-certificate-check": "PBS_EXPORTER_SKIP_CERTIFICATE_CHECK",
	"listen":                 "PBS_EXPORTER_LISTEN",
	"labels":                 "PBS_EXPORTER_LABELS",
	"metrics":                "PBS_EXPORTER_METRICS",
	"skip":                   "PBS_EXPORTER_SKIP",
	"intervals":              "PBS_EXPORTER_INTERVALS",
	"task-window":            "PBS_EXPORTER_TASK_WINDOW",
}

// pollReadings is how the asking goes, the pbs_poll_* readings, as --metrics and --skip name it beside the parts of the server. Nothing is asked of
// the server for it.
const pollReadings poll.Area = "poll"

// groups is every group of readings --metrics and --skip can name: the parts of the server, then how the asking goes.
var groups = append(slices.Clone(poll.Areas), pollReadings)

// persistent is the flag set configureFlags bound, for the one setting that has to be read before viper is: where the settings file is.
var persistent *pflag.FlagSet

func configureFlags(root *cobra.Command) error {
	pflags := root.PersistentFlags()

	pflags.String("server", "", "the backup server's name or address, e.g. pbs.example.net or https://192.0.2.10:8007; it is only ever reached over https, on port 8007 unless another is given")
	pflags.String("token-id", "", "the API token's whole name as the server lists it, user@realm!token, e.g. metrics@pbs!exporter")
	pflags.String("token-secret", "", "the API token's secret (consider exporting to PBS_EXPORTER_TOKEN_SECRET instead)")
	pflags.String("fingerprint", "", "the SHA-256 fingerprint of the server's own certificate, as its dashboard shows it: only a server showing that certificate is spoken to, whatever name is on it, which is what fits the certificate a server makes itself")
	pflags.String("ca-file", "", "trust the certificates in this PEM file as well as the system's, for a server given a certificate with its own name on it")
	pflags.Bool("skip-certificate-check", false, "take whatever certificate the server shows: nothing then says it is the server that answers, and the token is handed to whatever does")
	pflags.String("listen", defaultListen, "serve the metrics page on this address")
	pflags.String("labels", "", "labels to put on every reading, as name=value,name=value: hostname=pbs say, when whatever scrapes the page adds none of its own")
	pflags.String("metrics", "", "the parts of the server to ask about and no others, with commas between them: "+areaNames(poll.Areas)+", and poll for the readings of how the asking goes; every one unless set, and the server itself always")
	pflags.String("skip", "", "leave these out of those --metrics names, named as for it: tasks say, or poll; nothing of them is on the page")
	pflags.String("intervals", "", "how often to ask about some parts of the server, as part=duration with commas between them: snapshots=15m,jobs=5m say; unset, "+defaultsSaid())
	pflags.Duration("task-window", server.DefaultTaskWindow, "how far back the server's list of tasks is read: how long a backup that failed is reported as failed when none has been taken since")
	pflags.String("config", "", "read settings from this file and no other, in place of ./.pbs-exporter or ~/.pbs-exporter (or export PBS_EXPORTER_CONFIG)")

	persistent = pflags

	for name, env := range envNames {
		if err := viper.BindPFlag(name, pflags.Lookup(name)); err != nil {
			return fmt.Errorf("error binding '%s' flag: %w", name, err)
		}

		if err := viper.BindEnv(name, env); err != nil {
			return fmt.Errorf("error binding '%s' to env '%s' : %w", name, env, err)
		}
	}

	return nil
}

// configEnv names the settings file from the environment, as --config does on the command line.
const configEnv = "PBS_EXPORTER_CONFIG"

// configPath is the settings file a run was told to read, "" for none: the flag's, then the environment's. A leading ~/ is the home directory, for
// whatever starts the program without a shell to expand it.
func configPath() string {
	path := os.Getenv(configEnv)
	if persistent != nil {
		if fl := persistent.Lookup("config"); fl != nil && fl.Changed {
			path = fl.Value.String()
		}
	}

	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, rest)
		}
	}

	return path
}

// loadConfig reads the settings file, once the flags are parsed: the one --config or PBS_EXPORTER_CONFIG names and no other, or else the first
// .pbs-exporter found in the working directory and then in $HOME. A file that was named and cannot be read is an error; one merely absent from the
// usual places is not.
func loadConfig() error {
	viper.SetConfigType("env")
	if path := configPath(); path != "" {
		viper.SetConfigFile(path)
		if err := viper.ReadInConfig(); err != nil {
			return fmt.Errorf("reading the settings file %s (--config / %s): %w", path, configEnv, err)
		}
	} else {
		viper.SetConfigName("." + toolName)
		// viper reads the first file it finds, so the working directory comes first
		viper.AddConfigPath(".")
		if home, err := os.UserHomeDir(); err == nil {
			viper.AddConfigPath(home)
		}

		if err := viper.ReadInConfig(); err != nil {
			if _, ok := errors.AsType[viper.ConfigFileNotFoundError](err); !ok {
				clog.Log.Errorf("Error reading config file: %v", err)
			}
		}
	}

	// a settings file spells a setting the way the environment does, less the prefix (TOKEN_SECRET for --token-secret), and viper only matches a key
	// spelled as the flag is. Carried across as defaults, they still lose to a flag or the environment.
	for name := range envNames {
		if alt := strings.ReplaceAll(name, "-", "_"); alt != name && viper.InConfig(alt) {
			viper.SetDefault(name, viper.Get(alt))
		}
	}

	return nil
}

// GetFlags returns the fully populated FlagData. It is read from viper rather than from the flags themselves, since viper is what lays the
// environment and the settings file under the command line.
func GetFlags() *FlagData {
	var f FlagData
	if err := viper.Unmarshal(&f); err != nil {
		clog.Log.Fatalf("failed to unmarshal configuration: %v", err)
	}

	return &f
}

// connection is what it takes to reach a server and log in to it.
type connection struct {
	server  string
	tokenID string
	secret  string
	// fingerprint is the server's certificate's, caFile a file of certificates to trust beside the system's own, and skipCheck takes any
	// certificate at all. At most one of the three is set.
	fingerprint string
	caFile      string
	skipCheck   bool
	// taskWindow is how far back the list of tasks is read.
	taskWindow time.Duration
}

// connector makes what asks the server its questions. Nothing is sent until the first question.
type connector func(c connection) (poll.PBS, error)

// connection is how the settings say to reach the server. A setting left out is a mistake said now, naming the variable to set, rather than a page
// that only ever says the server is down.
func (f *FlagData) connection() (connection, error) {
	for _, need := range []struct{ flag, value, what string }{{"server", f.Server, "no backup server to report on"}, {"token-id", f.TokenID, "no API token to log in with"}, {"token-secret", f.TokenSecret, "no secret for the API token"}} {
		if need.value == "" {
			return connection{}, fmt.Errorf("%s: set --%s (%s)", need.what, need.flag, envNames[need.flag])
		}
	}

	var trusting int
	for _, set := range []bool{f.Fingerprint != "", f.CAFile != "", f.SkipCertificateCheck} {
		if set {
			trusting++
		}
	}

	if trusting > 1 {
		return connection{}, fmt.Errorf("--fingerprint, --ca-file and --skip-certificate-check (%s, %s, %s) are three ways of doing one thing: set one of them", envNames["fingerprint"], envNames["ca-file"], envNames["skip-certificate-check"])
	}

	if f.TaskWindow <= 0 {
		return connection{}, fmt.Errorf("--task-window (%s) has to be more than nothing, not %s", envNames["task-window"], f.TaskWindow)
	}

	return connection{server: f.Server, tokenID: f.TokenID, secret: f.TokenSecret, fingerprint: f.Fingerprint, caFile: f.CAFile, skipCheck: f.SkipCertificateCheck, taskWindow: f.TaskWindow}, nil
}

// skipped is the groups of readings the settings leave off the page: those --metrics does not name, when it names any, and those --skip names. A
// word that names no group is a mistake said now, since a page quietly missing what was asked for reads as a server with none of it.
func (f *FlagData) skipped() ([]poll.Area, error) {
	named, err := areas("metrics", f.Metrics)
	if err != nil {
		return nil, err
	}

	skip, err := areas("skip", f.Skip)
	if err != nil {
		return nil, err
	}

	if len(named) == 0 {
		named = groups
	}

	var out []poll.Area
	for _, area := range groups {
		if !slices.Contains(named, area) || slices.Contains(skip, area) {
			out = append(out, area)
		}
	}

	return out, nil
}

// areas is the groups of readings one setting names.
func areas(flag, list string) ([]poll.Area, error) {
	var out []poll.Area
	for word := range strings.SplitSeq(list, ",") {
		area := poll.Area(strings.ToLower(strings.TrimSpace(word)))
		switch {
		case area == "":
		case slices.Contains(groups, area):
			out = append(out, area)
		default:
			return nil, fmt.Errorf("--%s (%s) takes %s, with commas between them, and not %q", flag, envNames[flag], areaNames(groups), strings.TrimSpace(word))
		}
	}

	return out, nil
}

// areaNames is areas as a list to read.
func areaNames(areas []poll.Area) string {
	names := make([]string, len(areas))
	for i, area := range areas {
		names[i] = string(area)
	}

	return strings.Join(names, ", ")
}

// intervals is how often the settings say to ask about each part of the server: as often as it is by default, but for the parts --intervals names.
// A part or a length of time that cannot be read is a mistake said now.
func (f *FlagData) intervals() (poll.Intervals, error) {
	defaults := map[string]time.Duration{}
	for area, every := range poll.DefaultIntervals() {
		defaults[string(area)] = every
	}

	given, err := poller.ParseIntervals(f.Intervals, defaults)
	if err != nil {
		return nil, fmt.Errorf("--intervals (%s): %w", envNames["intervals"], err)
	}

	every := poll.Intervals{}
	for name, length := range given {
		every[poll.Area(name)] = length
	}

	return every, nil
}

// defaultsSaid is how often each part of the server is asked about by default, as the help says it.
func defaultsSaid() string {
	every := poll.DefaultIntervals()

	var lengths []time.Duration
	for _, area := range poll.Every {
		if !slices.Contains(lengths, every[area]) {
			lengths = append(lengths, every[area])
		}
	}

	said := make([]string, 0, len(lengths))
	for _, length := range lengths {
		areas := slices.DeleteFunc(slices.Clone(poll.Every), func(a poll.Area) bool { return every[a] != length })
		said = append(said, areaNames(areas)+" every "+short(length))
	}

	return strings.Join(said, "; ")
}

// short is a length of time as a person writes it: 5m, not 5m0s.
func short(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}

	return s
}

// poller is a poller for the server the settings name, not yet started.
func (f *FlagData) poller(connect connector) (*poll.Poller, error) {
	c, err := f.connection()
	if err != nil {
		return nil, err
	}

	skip, err := f.skipped()
	if err != nil {
		return nil, err
	}

	// how the asking goes is not asked of the server, so only the parts of it are left unasked
	unasked := slices.DeleteFunc(slices.Clone(skip), func(a poll.Area) bool { return a == pollReadings })

	every, err := f.intervals()
	if err != nil {
		return nil, err
	}

	pbs, err := connect(c)
	if err != nil {
		return nil, err
	}

	p, err := poll.New(pbs, every, unasked...)
	if err != nil {
		return nil, fmt.Errorf("--intervals (%s): %w", envNames["intervals"], err)
	}

	// the address and the token's name are logged and its secret never is
	clog.Log.Infof("reporting on the backup server at %s with the token %s", f.Server, f.TokenID)
	if f.Intervals != "" {
		clog.Log.Infof("asking about %s as often as --intervals says", f.Intervals)
	}
	if len(unasked) > 0 {
		clog.Log.Infof("not asking about %s", areaNames(unasked))
	}
	if len(unasked) < len(skip) {
		clog.Log.Info("leaving the readings of how the asking goes off the page")
	}
	if f.SkipCertificateCheck {
		clog.Log.Warn("the server's certificate is not being checked, so whatever answers at its address is handed the token: --fingerprint checks it")
	}

	return p, nil
}

// page is the metrics page of this poller's readings, and of how its asking goes unless the settings leave that off, with the labels the settings
// ask for on every one. A label that cannot be used is said here, before the server is asked anything: one written wrongly, or one named as a
// reading's own label is, datastore say.
func (f *FlagData) page(p *poll.Poller) (*metrics.Page, error) {
	labels, err := metrics.ParseLabels(f.Labels)
	if err != nil {
		return nil, fmt.Errorf("--labels (%s): %w", envNames["labels"], err)
	}

	skip, err := f.skipped()
	if err != nil {
		return nil, err
	}

	collectors := []prometheus.Collector{readings.New(p)}
	if !slices.Contains(skip, pollReadings) {
		collectors = append(collectors, p)
	}

	page, err := metrics.New(metrics.Options{Name: toolName, Labels: labels}, collectors...)
	if err != nil {
		return nil, fmt.Errorf("--labels (%s): %w", envNames["labels"], err)
	}

	return page, nil
}
