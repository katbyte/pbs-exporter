package cli

import (
	"os/signal"
	"syscall"

	"github.com/katbyte/go-kt/prometheus/exporter"
	"github.com/spf13/cobra"
)

// serveCmd is the command that serves the page, from the settings f once load has filled the ones not typed.
func serveCmd(connect connector, f *FlagData, load func() error) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Serve the metrics page",
		Long: `Asks the backup server for its state on a schedule and serves the last answers at /metrics in
the Prometheus text format, with a health probe at /healthz.

A scrape is answered from memory and never waits on the server. Each part of the server is
asked about on its own schedule: the server itself and its datastores every 30 seconds, its
jobs and tasks every minute, and its snapshots every 5 minutes, since listing them has the
server read every one, unless --intervals says otherwise. A server that stops answering is
reported as pbs_up 0, and what it last said of each part is served for three of that part's
intervals and then left off.

--metrics names the parts of the server to ask about, every one unless set, and --skip leaves
some of those out. Both also take poll, the readings of how the asking goes.

The server is reached over https and no other way, on port 8007 unless the address names
another. A server as it comes shows a certificate it made itself, so say which one is its:
--fingerprint is that certificate's fingerprint, as the server's dashboard shows it, and only
a server showing it is spoken to. --ca-file is for a server given a certificate with its own
name on it. --skip-certificate-check takes any certificate.

The token wants the Audit role on /, given to the token and to its user: with less, the server
leaves out what the token may not see, and the page is missing it without saying so.

--task-window says how far back the server's list of tasks is read: how long a backup that
failed is reported as failed when none has been taken since.

--labels puts labels of your choosing on every reading, hostname=pbs say, for when whatever
scrapes the page adds none of its own.

Every setting is also an environment variable: PBS_EXPORTER_SERVER, PBS_EXPORTER_TOKEN_ID and
PBS_EXPORTER_TOKEN_SECRET, PBS_EXPORTER_FINGERPRINT, PBS_EXPORTER_CA_FILE,
PBS_EXPORTER_SKIP_CERTIFICATE_CHECK, PBS_EXPORTER_LISTEN, PBS_EXPORTER_LABELS,
PBS_EXPORTER_METRICS, PBS_EXPORTER_SKIP, PBS_EXPORTER_INTERVALS and PBS_EXPORTER_TASK_WINDOW.`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			// the settings say how much is logged, so they are filled before the first line is
			if err := load(); err != nil {
				return err
			}
			started()

			p, err := f.poller(connect)
			if err != nil {
				return err
			}

			page, err := f.page(p)
			if err != nil {
				return err
			}

			// one signal stops both the polling and the serving
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			return exporter.Serve(ctx, f.Listen, p, page)
		},
	}
}
