# Queries

Alerts and queries to start from. Every reading is in [readings.md](readings.md).

```promql
pbs_up == 0                                                          # the server is not answering
time() - pbs_poll_last_success_timestamp_seconds > 3 * pbs_poll_interval_seconds   # a part of the server has gone unanswered three polls running
pbs_group_last_backup_task_failed == 1                               # a guest's last backup failed
time() - pbs_group_last_backup_timestamp_seconds > 36 * 3600         # a guest has not been backed up in 36 hours
pbs_group_last_backup_verification{state="failed"} == 1              # a guest's newest backup failed its verify
time() - pbs_group_last_backup_verified_timestamp_seconds > 30 * 86400   # a guest's newest backup has not been verified in 30 days
pbs_group_last_backup_encrypted == 0                                 # a guest's newest backup is not encrypted
min_over_time(pbs_group_unfinished_snapshots[1d]) > 0                # a backup was cut off and left behind a day ago or more
pbs_job_last_run_failed == 1                                         # a job failed its last run
time() - pbs_job_last_run_timestamp_seconds{kind="gc"} > 2 * 86400   # garbage collection has not run in two days
pbs_datastore_gc_bad_chunks > 0                                      # a datastore holds damaged chunks
pbs_datastore_used_bytes / pbs_datastore_size_bytes > 0.85           # a datastore is over 85% full
pbs_datastore_full_timestamp_seconds - time() < 30 * 86400           # a datastore will be full within a month
pbs_datastore_unreadable == 1                                        # a datastore cannot be read, as for a disk not plugged in
pbs_datastore_maintenance{mode!="none"} == 1                         # a datastore is in maintenance
pbs_certificate_expiry_timestamp_seconds - time() < 14 * 86400       # the server's certificate runs out within two weeks
pbs_updates_pending > 0                                              # updates are waiting to be installed
pbs_token_expiry_timestamp_seconds - time() < 14 * 86400             # the exporter's token stops working within two weeks
pbs_subscription_next_due_timestamp_seconds - time() < 30 * 86400    # the subscription is due within a month
pbs_subscription_status{status=~"invalid|expired|suspended"} == 1    # the subscription has lapsed
```

## For a dashboard

```promql
time() - pbs_group_last_backup_timestamp_seconds                     # how old each guest's newest backup is
pbs_datastore_gc_index_bytes / pbs_datastore_gc_disk_bytes           # how many times over sharing chunks saves
sum by (datastore) (pbs_datastore_snapshots)                         # snapshots kept in each datastore
sum by (type) (pbs_tasks{result=~"error|unknown"})                   # tasks that failed in the task window, by type
pbs_group_last_backup_task_duration_seconds                          # how long each guest's last backup took
pbs_datastore_active_operations                                      # what is reading and writing each datastore now
pbs_traffic_control_in_bytes_per_second / pbs_traffic_control_limit_in_bytes_per_second   # how much of each rule's limit is in use
```

## How often to scrape

Scraping more often than the server is asked gains nothing. The page only changes when a poll comes back: every 30 seconds for the datastores, what is going on in them and traffic control, every minute for jobs and tasks, every 5 minutes for snapshots, and every hour for updates, the subscription and the token, or as `--intervals` says.
