// Package main implements pbs-exporter, which reports how a Proxmox Backup Server and its backups are doing as a Prometheus metrics page.
package main

import (
	"os"

	"github.com/gookit/color"
	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/pbs-exporter/cli"
)

func main() {
	// how much is logged is a setting: making the command reads PBS_EXPORTER_LOG, and a command that reads its settings --log and the file
	if err := cli.Make().Execute(); err != nil {
		clog.Log.Error(color.Sprintf("<red>pbs-exporter:</> %v", err))

		os.Exit(1)
	}

	os.Exit(0)
}
