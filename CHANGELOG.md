# Changelog

## Unreleased

- **Each guest's last backup says how long it took, whether it is encrypted, and when it was last verified.**
- **The server's certificate expiry and waiting updates are reported.** `--skip updates` leaves updates out.
- **A backup still running is no longer taken for a guest's newest.** Its last backup stays the last one that finished.
- **The settings file is `~/.pbs-exporter` only.** `./.pbs-exporter` is no longer read, and a key that names no setting stops the start.
- **How much is logged is a setting.** `--log`, or `LOG` in the settings file, as well as `PBS_EXPORTER_LOG`.

## 0.1.0 (Unreleased)

- **First version.** Reports a Proxmox Backup Server's datastores, backups, jobs and tasks as a metrics page.
