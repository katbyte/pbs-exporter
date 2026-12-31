# Readings

Every reading starts `pbs_`. Times are in seconds since 1970. States are spelled as the server spells them: `notmounted`, `read-only`.

## Polling

| Reading | Labels | What it says |
|---|---|---|
| `pbs_up` | | 1 when the server answered the last time it was asked about itself |
| `pbs_poll_interval_seconds` | `poll` | how often each part is asked about |
| `pbs_poll_duration_seconds` | `poll` | how long the last poll of each part took |
| `pbs_poll_last_success_timestamp_seconds` | `poll` | when each part was last answered |
| `pbs_poll_failures_total` | `poll` | failed polls of each part since start |
| `pbs_exporter_build_info` | `version`, `commit`, `goversion` | always 1; the version running |

`poll` is the part of the server, named as [the settings](settings.md#what-is-asked-and-how-often) name it: `system`, `datastores`, `snapshots`, `jobs`, `tasks`, `updates`, `subscription`, `operations`, `token`, `traffic`. A part has no `pbs_poll_*` readings until it has been asked once. `--skip poll` leaves them off the page; `pbs_up` stays.

## The server

| Reading | Labels | What it says |
|---|---|---|
| `pbs_server_info` | `version` | always 1; the version, like `4.2.8` |
| `pbs_certificate_expiry_timestamp_seconds` | | when the certificate it answers with runs out |
| `pbs_updates_pending` | | updates waiting to be installed, as of the server's own daily check |
| `pbs_token_expiry_timestamp_seconds` | | when the exporter's token stops working: when it or its user expires, whichever is first; none for one that never does |
| `pbs_subscription_status` | `status` | 1 for how the subscription stands: `active`, `new`, `notfound`, `invalid`, `expired`, `suspended` |
| `pbs_subscription_next_due_timestamp_seconds` | | when the subscription is next to be renewed; none without one |
| `pbs_subscription_checked_timestamp_seconds` | | when the server last checked it; none without one |

`notfound` is a server with no subscription.

## Datastores

| Reading | Labels | What it says |
|---|---|---|
| `pbs_datastore_info` | `datastore`, `backend` | always 1; `filesystem`, or `s3` for an object store |
| `pbs_datastore_mount_status` | `datastore`, `status` | 1 for the current status: `mounted`, `notmounted`, `nonremovable` |
| `pbs_datastore_maintenance` | `datastore`, `mode` | 1 for the current mode: `none`, `read-only`, `offline`, `unmount`, `delete`, `s3-refresh` |
| `pbs_datastore_unreadable` | `datastore` | 1 when the server could not say how full it is, as for a disk not plugged in |
| `pbs_datastore_size_bytes` | `datastore` | size of the storage it is on |
| `pbs_datastore_used_bytes` | `datastore` | space used |
| `pbs_datastore_available_bytes` | `datastore` | space free |
| `pbs_datastore_full_timestamp_seconds` | `datastore` | when the server expects it to be full; only while it is filling |
| `pbs_datastore_groups` | `datastore`, `type` | backup groups, by `vm`, `ct` or `host`; none while it cannot be read |
| `pbs_datastore_snapshots` | `datastore`, `type` | snapshots kept, by type; none while it cannot be read |
| `pbs_datastore_active_operations` | `datastore`, `operation` | what is going on in it now: `read`, as a restore does, and `write`, as a backup does |

From the last garbage collection, for a datastore that has had one:

| Reading | Labels | What it says |
|---|---|---|
| `pbs_datastore_gc_disk_bytes` | `datastore` | what the chunks take on disk |
| `pbs_datastore_gc_index_bytes` | `datastore` | what the backups would take kept whole; over `gc_disk_bytes`, the saving from sharing chunks |
| `pbs_datastore_gc_disk_chunks` | `datastore` | how many chunks |
| `pbs_datastore_gc_removed_bytes` | `datastore` | what it gave back |
| `pbs_datastore_gc_pending_bytes` | `datastore` | what the next one will give back |
| `pbs_datastore_gc_bad_chunks` | `datastore` | chunks a verify found damaged that are still there |
| `pbs_datastore_gc_removed_bad_chunks` | `datastore` | damaged chunks it removed |
| `pbs_datastore_gc_removed_chunks` | `datastore` | how many chunks it removed |
| `pbs_datastore_gc_pending_chunks` | `datastore` | how many chunks the next one will remove |
| `pbs_datastore_gc_index_files` | `datastore` | index files it read: one for each archive of each snapshot |
| `pbs_datastore_gc_cache_hits` | `datastore` | times it met a chunk already marked as in use; only from a server that says |
| `pbs_datastore_gc_cache_misses` | `datastore` | times it had to mark a chunk as in use; only from a server that says |

## Backup groups

A group is every snapshot of one guest or host in one namespace. Each reading has `datastore`, `namespace`, `type`, `id` and `name`. `namespace` is empty for the datastore's own. `name` is the note on the newest snapshot that has one, which for a Proxmox VE backup is the guest's name.

| Reading | Extra labels | What it says |
|---|---|---|
| `pbs_group_last_backup_timestamp_seconds` | | when the newest snapshot was taken |
| `pbs_group_first_backup_timestamp_seconds` | | when the oldest snapshot kept was taken |
| `pbs_group_last_backup_size_bytes` | | size of the newest snapshot, before chunks are shared |
| `pbs_group_last_backup_verification` | `state` | 1 for how the newest snapshot's verify went: `ok`, `failed`, `none` |
| `pbs_group_last_backup_verified_timestamp_seconds` | | when that verify started; none for a snapshot never verified |
| `pbs_group_last_backup_encrypted` | | 1 when every archive in the newest snapshot is encrypted |
| `pbs_group_snapshots` | `verification` | snapshots kept, by how each verified |
| `pbs_group_protected_snapshots` | | snapshots protected from pruning |
| `pbs_group_unfinished_snapshots` | | snapshots whose backup did not finish: still being written, or cut off and left behind |
| `pbs_group_last_backup_task_failed` | | 1 when the newest backup task to end in the task window failed |
| `pbs_group_last_backup_task_timestamp_seconds` | | when that task ended |
| `pbs_group_last_backup_task_duration_seconds` | | how long that task took |

The newest snapshot is the newest that finished. A backup still running is listed by the server as a snapshot, so it is counted in `pbs_group_snapshots` under `none` and in `pbs_group_unfinished_snapshots`, and the `last_backup` readings stay with the one before it. One cut off and left behind is counted the same way until it is removed. A group whose only backup is still running has only its counts.

A failed backup leaves no snapshot, so the last three come from the task list. A guest whose backups have never worked has them with an empty `name`. A task the server lost track of, as when it was restarted mid-backup, counts as failed.

## Jobs

Each reading has `kind`, `id` and `datastore`. `kind` is `gc`, `verify`, `prune` or `sync`. A garbage collection's `id` is its datastore's name.

| Reading | Labels | What it says |
|---|---|---|
| `pbs_jobs` | `kind` | jobs of each kind |
| `pbs_jobs_failed` | `kind` | jobs whose last run failed |
| `pbs_job_scheduled` | | 1 when it runs on a schedule; 0 when it has none or is turned off |
| `pbs_job_running` | | 1 while it runs; not for `gc`, which the server does not say |
| `pbs_job_next_run_timestamp_seconds` | | when it runs next |
| `pbs_job_last_run_failed` | | 1 when the last run failed, or the server lost track of it |
| `pbs_job_last_run_warnings` | | warnings the last run gave |
| `pbs_job_last_run_timestamp_seconds` | | when the last run ended |
| `pbs_job_last_run_duration_seconds` | | how long the last run took |

While a job runs again, its last-run readings keep what the previous run said.

## Tasks

| Reading | Labels | What it says |
|---|---|---|
| `pbs_tasks_running` | `type` | tasks running now |
| `pbs_tasks` | `type`, `result` | tasks that ended in the task window: `ok`, `warning`, `error`, `unknown` |

`type` is the server's: `backup`, `garbage_collection`, `verificationjob`, `prunejob`, `syncjob`, `reader` and more. Those five are always written, at 0 when there were none.

## Traffic control

One of each for every rule that limits how fast the server sends and takes data. A server with no rules has none.

| Reading | Labels | What it says |
|---|---|---|
| `pbs_traffic_control_in_bytes_per_second` | `rule` | how fast data is coming in under the rule now |
| `pbs_traffic_control_out_bytes_per_second` | `rule` | how fast data is going out under it now |
| `pbs_traffic_control_limit_in_bytes_per_second` | `rule` | the fastest it lets data come in; none when it sets no limit |
| `pbs_traffic_control_limit_out_bytes_per_second` | `rule` | the fastest it lets data go out; none when it sets no limit |
| `pbs_traffic_control_burst_in_bytes` | `rule` | how much may come in faster than the limit at once; none when it sets none |
| `pbs_traffic_control_burst_out_bytes` | `rule` | how much may go out faster than the limit at once; none when it sets none |
