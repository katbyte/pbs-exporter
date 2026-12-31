// Package readings is what the poller knows of the backup server, as Prometheus readings for a metrics page to hold.
package readings

import (
	"slices"

	"github.com/katbyte/go-kt/prometheus/metrics"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/prometheus/client_golang/prometheus"
)

// list is every reading the page can hold.
var list = metrics.NewList(poll.Namespace)

// reading describes one reading of the server.
func reading(name, help string, labels ...string) *prometheus.Desc {
	return list.Reading(name, help, labels...)
}

// groupLabels say which backup group a reading is of: where it is, what it is of, and what that is called.
var groupLabels = []string{"datastore", "namespace", "type", "id", "name"}

// ofGroup is the labels of a group reading, with any of its own after them.
func ofGroup(more ...string) []string {
	return slices.Concat(groupLabels, more)
}

// jobLabels say which job a reading is of.
var jobLabels = []string{"kind", "id", "datastore"}

var (
	up = reading("up", "Whether the backup server answered the last time it was asked about itself (1) or not (0).")

	serverInfo        = reading("server_info", "Always 1, with the version of Proxmox Backup Server.", "version")
	certificateExpiry = reading("certificate_expiry_timestamp_seconds", "When the certificate the server answers with runs out, in seconds since 1970.")
	updatesPending    = reading("updates_pending", "Updates to the server's packages waiting to be installed, as of its last daily check for them.")

	datastoreInfo        = reading("datastore_info", "Always 1, with what each datastore is kept on: filesystem, or s3 for an object store.", "datastore", "backend")
	datastoreMount       = reading("datastore_mount_status", "Whether each datastore is in each mount status (1) or not (0): mounted or notmounted for one on a removable disk, nonremovable for the rest.", "datastore", "status")
	datastoreMaintenance = reading("datastore_maintenance", "Whether each datastore is in each maintenance mode (1) or not (0): none when it is in use as usual.", "datastore", "mode")
	datastoreUnreadable  = reading("datastore_unreadable", "Whether the server could not look at how full each datastore is (1) or could (0).", "datastore")
	datastoreSize        = reading("datastore_size_bytes", "The size of the storage each datastore is on.", "datastore")
	datastoreUsed        = reading("datastore_used_bytes", "How much of the storage each datastore is on is used.", "datastore")
	datastoreAvailable   = reading("datastore_available_bytes", "How much of the storage each datastore is on is free.", "datastore")
	datastoreFull        = reading("datastore_full_timestamp_seconds", "When the server expects each datastore to be full, from how it filled over the last month, in seconds since 1970. Only while it is filling.", "datastore")
	datastoreGroups      = reading("datastore_groups", "Backup groups in each datastore, every namespace counted, by type: vm, ct or host.", "datastore", "type")
	datastoreSnapshots   = reading("datastore_snapshots", "Snapshots kept in each datastore, every namespace counted, by type: vm, ct or host.", "datastore", "type")

	gcDisk    = reading("datastore_gc_disk_bytes", "What each datastore's chunks took on disk when garbage collection last ran.", "datastore")
	gcIndex   = reading("datastore_gc_index_bytes", "What each datastore's backups would have taken if each were kept whole, when garbage collection last ran: over gc_disk_bytes, how many times over sharing chunks saves.", "datastore")
	gcChunks  = reading("datastore_gc_disk_chunks", "How many chunks each datastore held when garbage collection last ran.", "datastore")
	gcRemoved = reading("datastore_gc_removed_bytes", "What the last garbage collection of each datastore gave back.", "datastore")
	gcPending = reading("datastore_gc_pending_bytes", "What the next garbage collection of each datastore will give back, held until no backup still being written can need it.", "datastore")
	gcBad     = reading("datastore_gc_bad_chunks", "Chunks of each datastore a verify found damaged that were still there after the last garbage collection.", "datastore")

	gcIndexFiles    = reading("datastore_gc_index_files", "How many index files the last garbage collection of each datastore read: one for each archive of each snapshot.", "datastore")
	gcRemovedChunks = reading("datastore_gc_removed_chunks", "How many chunks the last garbage collection of each datastore removed.", "datastore")
	gcPendingChunks = reading("datastore_gc_pending_chunks", "How many chunks the next garbage collection of each datastore will remove.", "datastore")
	gcRemovedBad    = reading("datastore_gc_removed_bad_chunks", "Chunks of each datastore a verify found damaged that the last garbage collection removed.", "datastore")
	gcCacheHits     = reading("datastore_gc_cache_hits", "How many times the last garbage collection of each datastore met a chunk it had already marked as in use, and did not mark it again.", "datastore")
	gcCacheMisses   = reading("datastore_gc_cache_misses", "How many times the last garbage collection of each datastore had to mark a chunk as in use.", "datastore")

	groupSnapshots  = reading("group_snapshots", "Snapshots each backup group keeps, by how each one's last verify went: ok, failed, or none for one never verified.", ofGroup("verification")...)
	groupProtected  = reading("group_protected_snapshots", "Snapshots each backup group keeps that are protected from pruning.", groupLabels...)
	groupUnfinished = reading("group_unfinished_snapshots", "Snapshots each backup group keeps whose backup did not finish: still being written, or cut off and left behind.", groupLabels...)
	groupLast       = reading("group_last_backup_timestamp_seconds", "When the newest snapshot of each backup group was taken, in seconds since 1970.", groupLabels...)
	groupFirst      = reading("group_first_backup_timestamp_seconds", "When the oldest snapshot each backup group keeps was taken, in seconds since 1970.", groupLabels...)
	groupLastSize   = reading("group_last_backup_size_bytes", "The size of the newest snapshot of each backup group: every archive in it added up, before chunks are shared.", groupLabels...)
	groupLastVerify = reading("group_last_backup_verification", "Whether the last verify of the newest snapshot of each backup group went each way (1) or not (0): ok, failed, or none for one never verified.", ofGroup("state")...)
	groupVerifiedAt = reading("group_last_backup_verified_timestamp_seconds", "When the last verify of the newest snapshot of each backup group started, in seconds since 1970. None for one never verified.", groupLabels...)
	groupEncrypted  = reading("group_last_backup_encrypted", "Whether every archive in the newest snapshot of each backup group is encrypted (1) or not (0).", groupLabels...)
	groupTaskFailed = reading("group_last_backup_task_failed", "Whether the newest backup of each group to end within the task window failed (1) or not (0). A backup that failed leaves no snapshot, so this is where it shows.", groupLabels...)
	groupTaskEnded  = reading("group_last_backup_task_timestamp_seconds", "When the newest backup of each group to end within the task window ended, in seconds since 1970, whether it failed or not.", groupLabels...)
	groupTaskTook   = reading("group_last_backup_task_duration_seconds", "How long the newest backup of each group to end within the task window took, whether it failed or not.", groupLabels...)

	jobs            = reading("jobs", "Jobs, by kind: gc, verify, prune or sync. Every datastore has one gc job, scheduled or not.", "kind")
	jobsFailed      = reading("jobs_failed", "Jobs whose last run failed, by kind.", "kind")
	jobScheduled    = reading("job_scheduled", "Whether each job runs on a schedule (1) or only when somebody starts it (0).", jobLabels...)
	jobRunning      = reading("job_running", "Whether each verify, prune or sync job is running now (1) or not (0). The server does not say it of a garbage collection.", jobLabels...)
	jobLastFailed   = reading("job_last_run_failed", "Whether the last run of each job failed, or was lost track of when the server stopped (1), or not (0).", jobLabels...)
	jobLastWarnings = reading("job_last_run_warnings", "How many warnings the last run of each job gave.", jobLabels...)
	jobLastEnded    = reading("job_last_run_timestamp_seconds", "When the last run of each job ended, in seconds since 1970.", jobLabels...)
	jobLastTook     = reading("job_last_run_duration_seconds", "How long the last run of each job took.", jobLabels...)
	jobNext         = reading("job_next_run_timestamp_seconds", "When each scheduled job runs next, in seconds since 1970.", jobLabels...)

	tasksRunning = reading("tasks_running", "Tasks running now, by type: backup, garbage_collection, verificationjob and the rest.", "type")
	tasksEnded   = reading("tasks", "Tasks that ended within the task window, by type and result: ok, warning, error, or unknown for one the server lost track of.", "type", "result")

	subscriptionStatus  = reading("subscription_status", "Whether the server's subscription is in each state (1) or not (0): active, new, notfound for a server with none, invalid, expired or suspended.", "status")
	subscriptionDue     = reading("subscription_next_due_timestamp_seconds", "When the server's subscription is next to be renewed, in seconds since 1970. None for a server with no subscription.")
	subscriptionChecked = reading("subscription_checked_timestamp_seconds", "When the server last checked its subscription, in seconds since 1970. None for a server with no subscription.")

	datastoreOperations = reading("datastore_active_operations", "Reads and writes of each datastore going on now, as the server counts them: a backup writes, and a restore reads.", "datastore", "operation")

	tokenExpiry = reading("token_expiry_timestamp_seconds", "When the token the exporter asks with stops working, in seconds since 1970: when it or its user expires, whichever is first. None for one that never does.")

	trafficIn       = reading("traffic_control_in_bytes_per_second", "How fast data is coming in under each traffic control rule now.", "rule")
	trafficOut      = reading("traffic_control_out_bytes_per_second", "How fast data is going out under each traffic control rule now.", "rule")
	trafficLimitIn  = reading("traffic_control_limit_in_bytes_per_second", "The fastest each traffic control rule lets data come in. None for a rule that sets no limit.", "rule")
	trafficLimitOut = reading("traffic_control_limit_out_bytes_per_second", "The fastest each traffic control rule lets data go out. None for a rule that sets no limit.", "rule")
	trafficBurstIn  = reading("traffic_control_burst_in_bytes", "How much data each traffic control rule lets come in faster than its limit at once. None for a rule that sets none.", "rule")
	trafficBurstOut = reading("traffic_control_burst_out_bytes", "How much data each traffic control rule lets go out faster than its limit at once. None for a rule that sets none.", "rule")
)

// taskKinds is the kinds of task every server has, written at 0 when there are none so a dashboard has a line for each.
var taskKinds = []string{"backup", "garbage_collection", "verificationjob", "prunejob", "syncjob"}

// backupTypes is every kind of backup group.
var backupTypes = []string{"vm", "ct", "host"}

// Source is where the server's state comes from: a poller, or a test's own.
type Source interface {
	State() poll.State
}

// Readings writes what the source knows as readings. It asks the server nothing, so a scrape is answered from memory however slow the server is.
type Readings struct {
	source Source
}

// New is the readings of this server.
func New(source Source) *Readings {
	return &Readings{source: source}
}

// Describe names every reading there can be.
func (*Readings) Describe(ch chan<- *prometheus.Desc) { list.Describe(ch) }

// Collect writes every reading there is an answer for. A question the server has never answered has no reading, which is not the same as a reading
// of zero.
func (r *Readings) Collect(ch chan<- prometheus.Metric) {
	s := r.source.State()
	w := &writer{metrics.NewWriter(ch)}

	w.up(&s)
	w.datastores(&s)
	w.groups(&s)
	w.jobs(&s)
	w.tasks(&s)
	w.updates(&s)
	w.subscription(&s)
	w.operations(&s)
	w.token(&s)
	w.traffic(&s)
}

// writer writes the server's readings.
type writer struct{ *metrics.Writer }

// up says whether the server answers, which is what says how far to trust the rest, which server it is, and when its certificate runs out. The
// poller writes how each part's own asking goes.
func (w *writer) up(s *poll.State) {
	if s.Rounds[poll.AreaSystem].Ran {
		w.Flag(up, s.Up())
	}

	if s.System.Known() {
		w.Gauge(serverInfo, 1, s.System.Value.Version)
		w.At(certificateExpiry, s.System.Value.CertificateExpires)
	}
}

// datastores is every datastore and how full it is, with how many groups and snapshots it keeps when the snapshots are known.
func (w *writer) datastores(s *poll.State) {
	if !s.Datastores.Known() {
		return
	}

	for i := range s.Datastores.Value {
		d := &s.Datastores.Value[i]

		w.Gauge(datastoreInfo, 1, d.Name, d.Backend)
		w.Flag(datastoreUnreadable, d.Unreadable, d.Name)
		w.States(datastoreMaintenance, poll.MaintenanceModes, d.Maintenance, d.Name)
		if d.MountStatus != "" {
			w.States(datastoreMount, poll.MountStatuses, d.MountStatus, d.Name)
		}

		w.size(datastoreSize, d.Size, d.Name)
		w.size(datastoreUsed, d.Used, d.Name)
		w.size(datastoreAvailable, d.Available, d.Name)
		w.At(datastoreFull, d.FullAt, d.Name)

		if g := d.GC; g != nil {
			w.Gauge(gcDisk, g.DiskBytes, d.Name)
			w.Gauge(gcIndex, g.IndexBytes, d.Name)
			w.Gauge(gcChunks, g.DiskChunks, d.Name)
			w.Gauge(gcRemoved, g.RemovedBytes, d.Name)
			w.Gauge(gcPending, g.PendingBytes, d.Name)
			w.Gauge(gcBad, g.BadChunks, d.Name)

			w.Gauge(gcIndexFiles, g.IndexFiles, d.Name)
			w.Gauge(gcRemovedChunks, g.RemovedChunks, d.Name)
			w.Gauge(gcPendingChunks, g.PendingChunks, d.Name)
			w.Gauge(gcRemovedBad, g.RemovedBad, d.Name)
			if c := g.Cache; c != nil {
				w.Gauge(gcCacheHits, c.Hits, d.Name)
				w.Gauge(gcCacheMisses, c.Misses, d.Name)
			}
		}
	}
}

// size writes a size or a rate the server may not have given, of a datastore or a rule.
func (w *writer) size(d *prometheus.Desc, n *int64, of string) {
	if n != nil {
		w.Gauge(d, *n, of)
	}
}

// groups is every backup group and the snapshots it keeps, the datastores' counts of them, and how the newest backup of each group went.
func (w *writer) groups(s *poll.State) {
	names := map[[4]string]string{}
	if s.Groups.Known() {
		w.counts(s)

		for i := range s.Groups.Value {
			g := &s.Groups.Value[i]
			labels := []string{g.Datastore, g.Namespace, g.Type, g.ID, g.Name}
			names[[4]string{g.Datastore, g.Namespace, g.Type, g.ID}] = g.Name

			for _, v := range poll.Verifications {
				w.Gauge(groupSnapshots, g.Snapshots[v], slices.Concat(labels, []string{v})...)
			}

			w.Gauge(groupProtected, g.Protected, labels...)
			w.Gauge(groupUnfinished, g.Unfinished, labels...)

			// a group whose only backup is still being written has no newest snapshot to say anything of
			if g.Newest.At.IsZero() {
				continue
			}

			w.At(groupLast, g.Newest.At, labels...)
			w.At(groupFirst, g.Oldest, labels...)
			w.States(groupLastVerify, poll.Verifications, g.Newest.Verification, labels...)
			w.At(groupVerifiedAt, g.Newest.Verified, labels...)
			w.Flag(groupEncrypted, g.Newest.Encrypted, labels...)
			if g.Newest.Size != nil {
				w.Gauge(groupLastSize, *g.Newest.Size, labels...)
			}
		}
	}

	if !s.Tasks.Known() {
		return
	}

	for _, b := range s.Tasks.Value.Backups {
		labels := []string{b.Datastore, b.Namespace, b.Type, b.ID, names[[4]string{b.Datastore, b.Namespace, b.Type, b.ID}]}
		w.Flag(groupTaskFailed, b.Result == poll.ResultError || b.Result == poll.ResultUnknown, labels...)
		w.At(groupTaskEnded, b.Ended, labels...)
		w.Gauge(groupTaskTook, b.Took.Seconds(), labels...)
	}
}

// counts is how many groups and snapshots each datastore keeps, by type: every datastore known of, at 0 for one with none. One that cannot be read,
// as a disk not plugged in, has none: 0 would say it is empty.
func (w *writer) counts(s *poll.State) {
	groups := map[string]map[string]int{}
	snapshots := map[string]map[string]int{}
	if s.Datastores.Known() {
		for _, d := range s.Datastores.Value {
			if !d.Unreadable {
				groups[d.Name], snapshots[d.Name] = map[string]int{}, map[string]int{}
			}
		}
	}

	for i := range s.Groups.Value {
		g := &s.Groups.Value[i]
		if groups[g.Datastore] == nil {
			groups[g.Datastore], snapshots[g.Datastore] = map[string]int{}, map[string]int{}
		}

		groups[g.Datastore][g.Type]++
		snapshots[g.Datastore][g.Type] += g.Count()
	}

	for store, n := range groups {
		w.Counts(datastoreGroups, backupTypes, n, store)
		w.Counts(datastoreSnapshots, backupTypes, snapshots[store], store)
	}
}

// jobs is every scheduled job and how it last went, and how many of each kind there are and have failed.
func (w *writer) jobs(s *poll.State) {
	if !s.Jobs.Known() {
		return
	}

	count, failed := map[poll.JobKind]int{}, map[poll.JobKind]int{}
	for i := range s.Jobs.Value {
		j := &s.Jobs.Value[i]
		labels := []string{string(j.Kind), j.ID, j.Datastore}
		count[j.Kind]++

		w.Flag(jobScheduled, j.Scheduled, labels...)
		w.At(jobNext, j.Next, labels...)
		if j.Kind != poll.GCJob {
			w.Flag(jobRunning, j.Running, labels...)
		}

		if r := j.LastRun; r != nil {
			if r.Failed() {
				failed[j.Kind]++
			}

			w.Flag(jobLastFailed, r.Failed(), labels...)
			w.Gauge(jobLastWarnings, r.Warnings, labels...)
			w.At(jobLastEnded, r.Ended, labels...)
			if r.Timed {
				w.Gauge(jobLastTook, r.Took.Seconds(), labels...)
			}
		}
	}

	w.Counts(jobs, poll.JobKinds, count)
	w.Counts(jobsFailed, poll.JobKinds, failed)
}

// tasks is how many tasks of each kind are running, and how many ended within the window and how.
func (w *writer) tasks(s *poll.State) {
	if !s.Tasks.Known() {
		return
	}

	t := &s.Tasks.Value
	w.Counts(tasksRunning, taskKinds, t.Running)

	kinds := append([]string{}, taskKinds...)
	for kind := range t.Ended {
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}

	for _, kind := range kinds {
		w.Counts(tasksEnded, poll.Results, t.Ended[kind], kind)
	}
}

// updates is how many updates wait to be installed.
func (w *writer) updates(s *poll.State) {
	if s.Updates.Known() {
		w.Gauge(updatesPending, s.Updates.Value)
	}
}

// subscription is how the server's subscription stands, and when it is next due.
func (w *writer) subscription(s *poll.State) {
	if !s.Subscription.Known() {
		return
	}

	sub := &s.Subscription.Value
	w.States(subscriptionStatus, poll.SubscriptionStatuses, sub.Status)
	w.At(subscriptionDue, sub.NextDue)
	w.At(subscriptionChecked, sub.Checked)
}

// operations is how many reads and writes of each datastore are going on now.
func (w *writer) operations(s *poll.State) {
	if !s.Operations.Known() {
		return
	}

	for _, o := range s.Operations.Value {
		w.Gauge(datastoreOperations, o.Read, o.Datastore, "read")
		w.Gauge(datastoreOperations, o.Write, o.Datastore, "write")
	}
}

// token is when the token the server is asked with stops working.
func (w *writer) token(s *poll.State) {
	if s.Token.Known() {
		w.At(tokenExpiry, s.Token.Value.Expires)
	}
}

// traffic is how fast data moves under each traffic control rule, and the limits the rule sets.
func (w *writer) traffic(s *poll.State) {
	if !s.Traffic.Known() {
		return
	}

	for i := range s.Traffic.Value {
		r := &s.Traffic.Value[i]

		w.Gauge(trafficIn, r.In, r.Name)
		w.Gauge(trafficOut, r.Out, r.Name)
		w.size(trafficLimitIn, r.LimitIn, r.Name)
		w.size(trafficLimitOut, r.LimitOut, r.Name)
		w.size(trafficBurstIn, r.BurstIn, r.Name)
		w.size(trafficBurstOut, r.BurstOut, r.Name)
	}
}
