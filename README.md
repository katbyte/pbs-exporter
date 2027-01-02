# pbs-exporter - Proxmox Backup Server health as a Prometheus metrics page

[![GitHub release](https://img.shields.io/github/v/release/katbyte/pbs-exporter?color=blueviolet)](https://github.com/katbyte/pbs-exporter/releases/latest)
[![Go Version](https://img.shields.io/github/go-mod/go-version/katbyte/pbs-exporter?color=00ADD8)](https://github.com/katbyte/pbs-exporter/blob/main/go.mod)
![build](https://github.com/katbyte/pbs-exporter/actions/workflows/build.yaml/badge.svg)
![tests](https://github.com/katbyte/pbs-exporter/actions/workflows/pr-tests.yaml/badge.svg)
![lint](https://github.com/katbyte/pbs-exporter/actions/workflows/pr-golangci-lint.yaml/badge.svg)
[![coverage](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/katbyte/pbs-exporter/badges/coverage.json)](https://github.com/katbyte/pbs-exporter/actions/workflows/coverage.yaml)

Reports how a [Proxmox Backup Server](https://www.proxmox.com/en/products/proxmox-backup-server/overview) and its backups are doing as a [Prometheus](https://prometheus.io) metrics page.

It answers the questions that matter about backups: when was each guest last backed up, did that backup verify, did last night's backup fail, how full is each datastore, and did garbage collection, verify, prune and sync run.

**It only reads, and it names no people.** It runs on another machine, asks the server's API with a read-only token, and installs nothing. Who owns a backup or started a task never reaches the page. Written for Proxmox Backup Server 4.

## Install

Any one of:

```bash
docker pull ghcr.io/katbyte/pbs-exporter:latest
go install github.com/katbyte/pbs-exporter@latest
brew install katbyte/tap/pbs-exporter
```

Every release is signed with cosign and carries a record of how it was built. To check a download, or the image:

```bash
gh attestation verify pbs-exporter_*_linux_amd64.tar.gz --repo katbyte/pbs-exporter
gh attestation verify oci://ghcr.io/katbyte/pbs-exporter:latest --repo katbyte/pbs-exporter
```

## Quick start

1. On the server, make a user and a token for it, and give both the Audit role on `/` and RemoteAudit on `/remote`:

   ```bash
   proxmox-backup-manager user create metrics@pbs
   proxmox-backup-manager user generate-token metrics@pbs exporter   # shows the secret once
   proxmox-backup-manager acl update / Audit --auth-id metrics@pbs
   proxmox-backup-manager acl update / Audit --auth-id 'metrics@pbs!exporter'
   proxmox-backup-manager acl update /remote RemoteAudit --auth-id metrics@pbs
   proxmox-backup-manager acl update /remote RemoteAudit --auth-id 'metrics@pbs!exporter'
   ```

2. Note the server's certificate fingerprint: the dashboard's **Show Fingerprint**, or `proxmox-backup-manager cert info`.
3. Check it works, then serve the page:

   ```bash
   export PBS_EXPORTER_SERVER=pbs.example.net
   export PBS_EXPORTER_TOKEN_ID='metrics@pbs!exporter'
   export PBS_EXPORTER_TOKEN_SECRET=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
   export PBS_EXPORTER_FINGERPRINT=AB:CD:...

   pbs-exporter print   # ask once and print the page
   pbs-exporter serve   # serve it at /metrics, with a health check at /healthz
   ```

To run it in Docker, see [`docker-compose.yml`](docker-compose.yml): set the server, token and fingerprint in it and the secret in a `.env` ([`.env.example`](.env.example)).

## What it reports

| Area | What you see |
|---|---|
| [The server](docs/readings.md#the-server) | whether it answers, its version, when its certificate and the exporter's token run out, updates waiting, and its subscription |
| [Datastores](docs/readings.md#datastores) | space, when it will be full, mount and maintenance state, garbage collection, and reads and writes going on now |
| [Backups](docs/readings.md#backup-groups) | per guest: last backup, its size, whether it is encrypted and when and how it last verified, snapshot counts, and how the last backup task went |
| [Jobs](docs/readings.md#jobs) | garbage collection, verify, prune and sync: last run, result, duration, next run |
| [Tasks](docs/readings.md#tasks) | running now, and how many ended in each way |
| [Traffic control](docs/readings.md#traffic-control) | per rule: how fast data moves now, and its limits |

Every reading is listed in [docs/readings.md](docs/readings.md).

A failed backup leaves no snapshot, so it shows only in the task list. `pbs_group_last_backup_task_failed` is where to look.

### What it leaves to other tools

The server can also say how the machine under it is doing. That is left out on purpose: tools made for it say more, and work on every machine, not only a backup server.

| Left out | Use instead |
|---|---|
| CPU, memory, network and disk activity | [node_exporter](https://github.com/prometheus/node_exporter), or Grafana Alloy's `prometheus.exporter.unix` |
| Whether each service is running | the same, with its `systemd` collector turned on |
| Disk health | [smartctl_exporter](https://github.com/prometheus-community/smartctl_exporter) |
| ZFS pools | [zfs-exporter](https://github.com/katbyte/zfs-exporter) |

## Settings

Each setting is a flag, an environment variable or a line in a settings file. [docs/settings.md](docs/settings.md) has the detail.

| Variable | Flag | What it is |
|---|---|---|
| `PBS_EXPORTER_SERVER` | `--server` | the server's name or address |
| `PBS_EXPORTER_TOKEN_ID` | `--token-id` | the token, as `user@realm!token` |
| `PBS_EXPORTER_TOKEN_SECRET` | `--token-secret` | the token's secret |
| `PBS_EXPORTER_FINGERPRINT` | `--fingerprint` | the server's certificate fingerprint |
| `PBS_EXPORTER_CA_FILE` | `--ca-file` | an authority to trust for the server's certificate |
| `PBS_EXPORTER_SKIP_CERTIFICATE_CHECK` | `--skip-certificate-check` | accept any certificate |
| `PBS_EXPORTER_LISTEN` | `--listen` | where the page is served, default `:9097` |
| `PBS_EXPORTER_LABELS` | `--labels` | labels for every reading, as `name=value,name=value` |
| `PBS_EXPORTER_INTERVALS` | `--intervals` | how often to ask about a part, like `snapshots=15m` |
| `PBS_EXPORTER_TASK_WINDOW` | `--task-window` | how far back tasks are read, default `192h` |
| `PBS_EXPORTER_METRICS` | `--metrics` | the parts to ask about, like `datastores,jobs`; default all |
| `PBS_EXPORTER_SKIP` | `--skip` | parts to leave out, like `tasks`; `poll` leaves out the `pbs_poll_*` readings |
| `PBS_EXPORTER_LOG` | `--log` | how much to log: `warn` (default), `info` or `debug` |
| `PBS_EXPORTER_CONFIG` | `--config` | the settings file to read |

The server is only spoken to over https. A new server shows a certificate it made itself, so give its fingerprint: only that certificate is then trusted.

## Scraping

```yaml
scrape_configs:
  - job_name: pbs
    scrape_interval: 30s
    static_configs:
      - targets: ['127.0.0.1:9097']
```

A scrape is answered from memory and never waits on the server. If the server stops answering, `pbs_up` goes to 0.

A few alerts worth having, with more in [docs/queries.md](docs/queries.md):

```promql
pbs_up == 0                                                # the server is not answering
pbs_group_last_backup_task_failed == 1                     # a guest's last backup failed
time() - pbs_group_last_backup_timestamp_seconds > 36*3600 # a guest has not been backed up in 36 hours
pbs_job_last_run_failed == 1                               # a job failed
```

## What CI holds it to

- **Tests.** Unit tests run under the race detector. The whole page is saved and compared. The program runs end to end against a stand-in server over https.
- **Lint.** golangci-lint, markdownlint, typos, yamllint, shellcheck and actionlint.
- **Security.** CodeQL, govulncheck, Trivy on the built program, and zizmor on the workflows.

## More

- [docs/readings.md](docs/readings.md): every reading and its labels.
- [docs/settings.md](docs/settings.md): the token, the certificate, the settings file.
- [docs/queries.md](docs/queries.md): alerts and queries to start from.
- [docs/development.md](docs/development.md): building, the tests and how the code is laid out.
- [api-defs/README.md](api-defs/README.md): which parts of the API it reads.
- [CONTRIBUTING.md](CONTRIBUTING.md): sending a change, and how releases are cut.
