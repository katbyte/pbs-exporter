# api-defs

What the exporter reads from a Proxmox Backup Server's API, and what it relies on that the API's description does not spell out.

## The documents

- [API viewer](https://pbs.proxmox.com/docs/api-viewer/index.html): every path, its parameters, its answer and the privileges it needs.
- [Administration guide](https://pbs.proxmox.com/docs/): user management, tokens and roles.

Nothing is kept here: [pbs-mcp](https://github.com/katbyte/pbs-mcp) keeps the description its client is made from, and puts right where it is wrong.

## Asking

Every question is a GET under `https://server:8007/api2/json`, with the header `Authorization: PBSAPIToken=user@realm!token:secret`. The answer is `{"data": ...}`. The Audit role on `/` and RemoteAudit on `/remote`, given to the token and its user, may ask every one.

| Path | What is read |
|---|---|
| `version` | `version`, `release` |
| `admin/datastore` | `store`, `maintenance`, `mount-status`, `backend-type` |
| `status/datastore-usage` | `store`, `total`, `used`, `avail`, `error`, `estimated-full-date`, `gc-status` and all in it |
| `admin/datastore/{store}/namespace` | `ns` |
| `admin/datastore/{store}/snapshots?ns=` | `backup-type`, `backup-id`, `backup-time`, `comment`, `size`, `protected`, `verification.state`, `verification.upid`, `files[].filename`, `files[].crypt-mode` |
| `admin/gc` | `store`, `schedule`, `duration`, `last-run-state`, `last-run-endtime`, `next-run` |
| `admin/verify` | `id`, `store`, `schedule`, `last-run-state`, `last-run-endtime`, `last-run-upid`, `next-run` |
| `admin/prune` | the same, and `disable` |
| `admin/sync?sync-direction=all` | the same as verify |
| `nodes/localhost/tasks?since=&limit=0` | `worker_type`, `worker_id`, `starttime`, `endtime`, `status` |
| `nodes/localhost/tasks/{upid}/log?start=0&limit=1` | the first line, for a backup in a datastore with namespaces |
| `nodes/localhost/apt/update` | how many updates are listed |
| `nodes/localhost/subscription` | `status`, `nextduedate`, `checktime` |
| `admin/datastore/{store}/active-operations` | `read`, `write` |
| `access/users/{user}/token/{name}` | `expire`, of the token asked with |
| `access/users/{user}` | `expire`, of that token's user |
| `admin/traffic-control` | `name`, `cur-rate-in`, `cur-rate-out`, `rate-in`, `rate-out`, `burst-in`, `burst-out` |

When the server's certificate runs out is not asked: it is read from the connection itself.

Who owns a snapshot (`owner`) and who started a task (`user`) come back too, and are never read. Nor are a subscription's key and the server's ID, or the networks and users a traffic control rule is for.

## What the description leaves out

- **How a run ended.** `last-run-state` and a task's `status` are `OK`, `WARNINGS: n`, `unknown` for a run the server lost track of, or the error itself. A task still running has neither `status` nor `endtime`.
- **When a run started.** Jobs give only when the last run ended. The start is in its UPID, `UPID:node:pid:pstart:task:starttime:type:id:user:`, as hex seconds. A snapshot's last verify is dated the same way, from `verification.upid`.
- **Which group a backup wrote.** A backup task's `worker_id` is `store:type/id`, whatever the namespace. Its log's first line names the snapshot, namespace and all: `starting new backup on datastore 'backups' from ::1: "ns/lab/vm/100/2026-12-12T06:50:21Z"`.
- **Space that cannot be read.** A datastore that is not mounted, or is offline for maintenance, has `error` set and no sizes, or `avail` of -1.
- **Maintenance** is `read-only,message=...` or `offline` in `admin/datastore`, without the `type=` it is set with.
- **A full date in the past** means the datastore is not filling.
- **A backup still running** is listed as a snapshot with no `files` and no `size`, as is one cut off and left behind. A snapshot is finished once `index.json.blob` is among its files, which is how the server itself picks a group's last backup.
- **An encrypted snapshot** has `crypt-mode` `encrypt` on every archive but its manifest, `index.json.blob`, which is `sign-only`. One taken without a key has `none` throughout.
- **A limit's size** in a traffic control rule is a number and a unit, `100 MB` or `50 MiB`: thousands for `KB` and on, 1024s for `KiB` and on.
- **An expiry of 0**, or none, is a token or a user that never expires. A token stops working when its user does.
- **Updates** are as of the server's last refresh of its package lists, which it does daily. Reading the list does not refresh it.
- **Sync jobs that copy from or to another server** are left out of `admin/sync` without Remote.Audit on that server.
- **A token sees what its user sees.** With privilege separation, the token's own grants are cut down to its user's.
