// Package cli implements the pbs-exporter command line interface: the cobra commands, flag and config handling, and the server that serves the
// metrics page.
package cli

import (
	"fmt"
	"strings"

	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/prometheus/exporter"
	"github.com/katbyte/go-kt/version"
	"github.com/spf13/cobra"
)

// versionSaid is the version the program gives of itself: a release's tag and the commit it was built from, or for a local build, how far past
// the tag it is and at which commit, which names the commit already.
func versionSaid() string {
	if version.GitCommit == "" || strings.Contains(version.Version, version.GitCommit) {
		return version.Version
	}

	return version.Version + " (" + version.GitCommit + ")"
}

// started logs which version is running, first thing, so a log says what wrote it.
func started() {
	clog.Log.Infof("starting %s %s", toolName, versionSaid())
}

func Make() (*cobra.Command, error) {
	return makeWith(connect)
}

// makeWith is Make with the server's client made by connect, so a test can stand in for a backup server.
func makeWith(connect connector) (*cobra.Command, error) {
	root := &cobra.Command{
		Use:   "pbs-exporter [command]",
		Short: "pbs-exporter reports how a Proxmox Backup Server and its backups are doing as a Prometheus metrics page",
		Long: `Reports how a Proxmox Backup Server and its backups are doing as a Prometheus metrics page:
how full each datastore is, when each guest was last backed up and whether that backup
verified, how the garbage collection, verify, prune and sync jobs last went, and which
backups failed. It only ever asks the server questions, over its API, with a read-only token.
Complete documentation is available at https://github.com/katbyte/pbs-exporter`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Run \"pbs-exporter help\" for more information about available pbs-exporter commands.")
			return nil
		},
	}

	root.AddCommand(&cobra.Command{
		Use:           "version",
		Short:         "Print the version number of pbs-exporter",
		Long:          `Print the version number of pbs-exporter`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		Run: func(cmd *cobra.Command, _ []string) {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "pbs-exporter "+versionSaid())
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "print",
		Short: "Ask the backup server once and print the metrics page",
		Long: `Asks the backup server every question once and prints the page a scrape would read, without
serving anything: a check that the address, the token and the fingerprint work, and a look at
what would be reported.`,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			started()

			f := GetFlags()
			p, err := f.poller(connect)
			if err != nil {
				return err
			}

			page, err := f.page(p)
			if err != nil {
				return err
			}

			// the page is printed either way, with what a server that did not answer looks like on it; why each part failed is in the log
			return exporter.Print(cmd.Context(), cmd.OutOrStdout(), p, page)
		},
	})

	root.AddCommand(serveCmd(connect))

	if err := configureFlags(root); err != nil {
		return nil, fmt.Errorf("unable to configure flags: %w", err)
	}
	// the settings file is read once the flags are parsed, since a flag can name it; before any command's own checks, which read what it holds
	root.PersistentPreRunE = func(*cobra.Command, []string) error { return loadConfig() }

	return root, nil
}
