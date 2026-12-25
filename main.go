// Package main implements pbs-exporter, which reports how a Proxmox Backup Server and its backups are doing as a Prometheus metrics page.
package main

import (
	"os"

	"github.com/gookit/color"
	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/pbs-exporter/cli"
)

func main() {
	// the log level comes from PBS_EXPORTER_LOG; read it once here, before anything logs
	clog.SetLevelFromEnv("PBS_EXPORTER_LOG")

	cmd, err := cli.Make()
	if err != nil {
		clog.Log.Error(color.Sprintf("<red>pbs-exporter: building cmd</> %v", err))

		os.Exit(1)
	}

	if err := cmd.Execute(); err != nil {
		clog.Log.Error(color.Sprintf("<red>pbs-exporter:</> %v", err))

		os.Exit(1)
	}

	os.Exit(0)
}
