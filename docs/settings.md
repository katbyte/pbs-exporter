# Settings

Every setting is a flag, an environment variable `PBS_EXPORTER_` and the flag's name, or a line in a settings file. The [README](../README.md#settings) lists them all.

## The token

The program logs in with an API token and only reads. Give the token, and the user it belongs to, the Audit role on `/` and RemoteAudit on `/remote`:

```bash
proxmox-backup-manager user create metrics@pbs
proxmox-backup-manager user generate-token metrics@pbs exporter
proxmox-backup-manager acl update / Audit --auth-id metrics@pbs
proxmox-backup-manager acl update / Audit --auth-id 'metrics@pbs!exporter'
proxmox-backup-manager acl update /remote RemoteAudit --auth-id metrics@pbs
proxmox-backup-manager acl update /remote RemoteAudit --auth-id 'metrics@pbs!exporter'
```

The same can be done under Configuration, Access Control in the web interface. The token's name is the user and the token's own name with `!` between: `metrics@pbs!exporter`. Its secret is shown once, when it is made.

Every grant is needed. A token sees only what its user may see too. Audit does not cover sync jobs that copy from another server; RemoteAudit does. With less, the server leaves out what the token may not see, and the page is missing it without saying so.

## The server's certificate

The server is only spoken to over https, on port 8007 unless the address names another. Choose one way to trust its certificate:

- **`--fingerprint`** trusts exactly the server's own certificate, whatever name is on it. Use it for a server as it comes. The dashboard's **Show Fingerprint** gives it, as does `proxmox-backup-manager cert info`.
- **`--ca-file`** is for a server you gave a certificate with its real name on it, from an authority in that file.
- **`--skip-certificate-check`** accepts any certificate, so whatever answers at the address is handed the token.

With none of them, the certificate has to be one the system trusts. A server whose certificate is renewed has a new fingerprint: update the setting.

## The settings file

The program reads `~/.pbs-exporter`. No file is read from the folder it is started in. Keys are the long flag names in capitals, with an underscore between words:

```env
SERVER=pbs.example.net
TOKEN_ID=metrics@pbs!exporter
TOKEN_SECRET=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
FINGERPRINT=AB:CD:...
```

A flag or an environment variable wins over the file. `--config` (or `PBS_EXPORTER_CONFIG`) names another file to read. It is then the only one read, and one that is not there stops the program from starting.

A key that names no setting stops the program from starting too, as does a value a setting cannot take. The message names the key and the file, never the value.

## What is asked, and how often

Each part of the server is asked about on its own schedule. Three settings change that, each a list with commas between:

- **`--metrics`** names the parts to ask about, like `datastores,jobs`. Left unset, it is all of them.
- **`--skip`** leaves parts out of those, like `tasks`.
- **`--intervals`** says how often to ask about a part, like `snapshots=15m,jobs=5m`. The rest keep the times below.

| Part | What it covers | Every |
|---|---|---|
| `system` | the server's version and certificate, and whether it answers | 30s |
| `datastores` | space, mount and maintenance state, garbage collection | 30s |
| `snapshots` | every backup group and its snapshots | 5m |
| `jobs` | garbage collection, verify, prune and sync jobs | 1m |
| `tasks` | tasks running and ended | 1m |
| `updates` | updates waiting to be installed | 1h |
| `subscription` | how the subscription stands and when it is due | 1h |
| `operations` | reads and writes going on in each datastore | 30s |
| `token` | when the exporter's token expires | 1h |
| `traffic` | traffic control rules and how fast data moves under each | 30s |
| `poll` | how the asking of each part goes: `pbs_poll_*` | |

- `system` is always asked about, since it is what says the server is answering.
- Listing snapshots has the server read every one, so it is asked least often. Raise it on a server with many thousands.
- The server looks for updates once a day, so asking more often than hourly gains little.
- `operations` asks once for each datastore. The others ask once or twice in all.
- `poll` asks the server nothing, so leaving it out changes only the page.
- A word that names no part, or a time that cannot be read, stops the program at start.

What a part last said is served for three of its intervals after the server stops answering, then left off.

## The task window

`--task-window` says how far back the task list is read, 8 days by default. It decides how long a failed backup is reported when none has been taken since. Make it longer than the longest gap between backups of any guest.

## Logging

`--log`, `PBS_EXPORTER_LOG` or `LOG` in the settings file says how much is logged. `warn` is the default. `info` adds which version is running and what is being reported on. `debug` adds each question and answer, with the secret blanked. A word that is no level stops the program from starting.

## Docker

[`docker-compose.yml`](../docker-compose.yml) runs the released image, with the secret in a `.env` beside it ([`.env.example`](../.env.example)):

```bash
cp .env.example .env   # put the secret in it
docker compose up -d
curl -s http://127.0.0.1:9097/metrics
```

The page has no password, so the example serves it on `127.0.0.1` only. Whatever scrapes it usually runs on the same host.

## Labels of your own

`--labels` puts labels on every reading, like `hostname=pbs`, for when whatever scrapes the page adds none of its own. A label a reading already has, like `datastore`, is refused at start.
