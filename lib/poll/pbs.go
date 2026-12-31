// Package poll asks a Proxmox Backup Server for its state on a schedule and keeps the last good answers, so the metrics page is served from memory
// and a slow or stopped server never holds up a scrape.
//
// The types here are the exporter's own words for what a server says, not the API's: only what the page reports has a field. Nothing says who owns
// a backup or who started a task, and there is no field for a user's name, so none can reach a label.
package poll

import (
	"context"
	"time"
)

// PBS is the questions asked of one backup server. Every one of them only reads.
type PBS interface {
	// System is the server itself. It is what says the server answers at all.
	System(ctx context.Context) (System, error)
	Datastores(ctx context.Context) ([]Datastore, error)
	// Groups is every backup group in every datastore, said by the snapshots it keeps, which the server has to read every one of to say.
	Groups(ctx context.Context) ([]Group, error)
	Jobs(ctx context.Context) ([]Job, error)
	Tasks(ctx context.Context) (Tasks, error)
	// Updates is how many updates to the server's packages wait to be installed, as of its last daily check for them.
	Updates(ctx context.Context) (int, error)
	Subscription(ctx context.Context) (Subscription, error)
	// Operations is how many reads and writes of each datastore are going on now.
	Operations(ctx context.Context) ([]Operations, error)
	// Token is the token the server is asked with.
	Token(ctx context.Context) (Token, error)
	// Traffic is every rule that limits how fast the server sends and takes data.
	Traffic(ctx context.Context) ([]TrafficRule, error)
}

// System is what a server says of itself.
type System struct {
	// Version is the whole version: 4.2.8.
	Version string
	// CertificateExpires is when the certificate the server answered with runs out, and the zero time when none was seen.
	CertificateExpires time.Time
}

// MountStatuses is every mount status a datastore can have, as the server words them: one on a removable disk is mounted or notmounted, and the
// rest are nonremovable.
var MountStatuses = []string{"mounted", "notmounted", "nonremovable"}

// NoMaintenance is the maintenance mode of a datastore that is in none.
const NoMaintenance = "none"

// MaintenanceModes is every maintenance mode a datastore can be in, none first, in the order the page lists them.
var MaintenanceModes = []string{NoMaintenance, "read-only", "offline", "unmount", "delete", "s3-refresh"}

// Datastore is one datastore and how full it is.
type Datastore struct {
	Name string
	// Backend is filesystem, or s3 for one kept in an object store.
	Backend     string
	MountStatus string
	// Maintenance is the mode it is in, NoMaintenance for none.
	Maintenance string
	// Unreadable says the server could not look at how full it is; the sizes are then nil. What it said is not kept: it names paths.
	Unreadable bool
	// Size, Used and Available are in bytes.
	Size      *int64
	Used      *int64
	Available *int64
	// FullAt is when the server expects it to be full, from how it filled over the last month, and the zero time when it is not filling or the
	// server has too little history to say.
	FullAt time.Time
	// GC is what its last garbage collection found, nil for a datastore never collected.
	GC *GC
}

// GC is what a datastore's last garbage collection found. Sizes are in bytes.
type GC struct {
	// DiskBytes is what the datastore's chunks take on disk, and IndexBytes what its backups would take if each were kept whole.
	DiskBytes  int64
	IndexBytes int64
	DiskChunks int64
	// IndexFiles is how many index files it read: one for each archive of each snapshot.
	IndexFiles int64
	// RemovedBytes is what it gave back, and PendingBytes what it will give back next time. RemovedChunks and PendingChunks are the same in chunks.
	RemovedBytes  int64
	PendingBytes  int64
	RemovedChunks int64
	PendingChunks int64
	// BadChunks is chunks a verify found damaged and that are still there, and RemovedBad those it took away.
	BadChunks  int64
	RemovedBad int64
	// Cache is how its memory of chunks already marked did, nil when the server does not say.
	Cache *GCCache
}

// GCCache is how a garbage collection's memory of the chunks it had already marked as in use did.
type GCCache struct {
	// Hits is how many times a chunk was found there and not marked again, and Misses how many times one had to be marked.
	Hits   int64
	Misses int64
}

// How the last check of a snapshot went, as the page words it.
const (
	VerifiedOK   = "ok"
	VerifyFailed = "failed"
	NotVerified  = "none"
)

// Verifications is every way a snapshot's last check can have gone, in the order the page lists them.
var Verifications = []string{VerifiedOK, VerifyFailed, NotVerified}

// Group is one backup group: every snapshot kept of one guest or host in one namespace of one datastore.
type Group struct {
	Datastore string
	// Namespace is a/b for b inside a, and empty for the datastore's own.
	Namespace string
	// Type is vm, ct or host, and ID the guest's number or the host's name.
	Type string
	ID   string
	// Name is the note on its newest snapshot that has one: the guest's name, for one Proxmox VE backed up.
	Name string
	// Snapshots is how many snapshots it keeps, by how each one's last check went. One still being written is among them.
	Snapshots map[string]int
	// Protected is how many of them are kept from pruning.
	Protected int
	// Unfinished is how many of them did not finish: still being written, or cut off and left behind.
	Unfinished int
	// Newest is its newest finished snapshot, and Oldest when its oldest was taken. Both are zero for a group whose only backup is still being
	// written.
	Newest Snapshot
	Oldest time.Time
}

// Count is how many snapshots the group keeps.
func (g *Group) Count() int {
	var n int
	for _, count := range g.Snapshots {
		n += count
	}

	return n
}

// Snapshot is one backup in a group.
type Snapshot struct {
	At time.Time
	// Size is every archive in it added up, in bytes, before chunks are shared; nil when the server does not say.
	Size *int64
	// Verification is how its last check went: VerifiedOK, VerifyFailed or NotVerified, and Verified when that check started, the zero time for
	// one never checked.
	Verification string
	Verified     time.Time
	// Encrypted says every archive in it is encrypted.
	Encrypted bool
}

// JobKind is which kind of scheduled job a job is.
type JobKind string

const (
	// GCJob is a datastore's garbage collection, of which each datastore has one, named by the datastore.
	GCJob     JobKind = "gc"
	VerifyJob JobKind = "verify"
	PruneJob  JobKind = "prune"
	SyncJob   JobKind = "sync"
)

// JobKinds is every kind, in the order the page lists them.
var JobKinds = []JobKind{GCJob, VerifyJob, PruneJob, SyncJob}

// How a task or a job's run ended, as the server sorts it.
const (
	ResultOK      = "ok"
	ResultWarning = "warning"
	ResultError   = "error"
	// ResultUnknown is a run the server lost track of, as when it was stopped while the run went on. It did not finish, so it counts as failed.
	ResultUnknown = "unknown"
)

// Results is every way a task can end, in the order the page lists them.
var Results = []string{ResultOK, ResultWarning, ResultError, ResultUnknown}

// Job is one scheduled job.
type Job struct {
	Kind JobKind
	// ID is the job's own name, or the datastore's for its garbage collection.
	ID        string
	Datastore string
	// Scheduled says it runs on a schedule; one that is not runs only when somebody starts it.
	Scheduled bool
	// Running says it is running now. The server does not say it of a garbage collection.
	Running bool
	// Next is when it runs next, and the zero time for a job with no schedule.
	Next time.Time
	// LastRun is nil for a job never run. One running again has the last run it was seen to finish, until this one does.
	LastRun *Run
}

// Run is how a job's last run went.
type Run struct {
	// Result is ResultOK, ResultWarning, ResultError or ResultUnknown, and Warnings how many warnings it gave.
	Result   string
	Warnings int
	Ended    time.Time
	// Took is how long it ran, and Timed false when the server does not say.
	Took  time.Duration
	Timed bool
}

// Failed says the run did not finish as it should: it went wrong, or the server lost track of it.
func (r *Run) Failed() bool {
	return r.Result == ResultError || r.Result == ResultUnknown
}

// Tasks is what the server's list of tasks says: what is running now, and how the tasks of the last while ended.
type Tasks struct {
	// Running is how many tasks of each kind are running, backup or garbage_collection say.
	Running map[string]int
	// Ended is how many tasks of each kind ended in the window the server was asked about, by result.
	Ended map[string]map[string]int
	// Backups is the newest backup of each group that ended in that window. A backup that failed leaves no snapshot behind, so this is where it
	// shows.
	Backups []BackupTask
}

// BackupTask is one backup of one group, as the task that wrote it went.
type BackupTask struct {
	Datastore string
	Namespace string
	Type      string
	ID        string
	Result    string
	Ended     time.Time
	// Took is how long it ran.
	Took time.Duration
}

// SubscriptionStatuses is every state a subscription can be in, as the server words them: notfound is a server with none.
var SubscriptionStatuses = []string{"active", "new", "notfound", "invalid", "expired", "suspended"}

// Subscription is the server's subscription to Proxmox's support and its enterprise packages. Its key and the server's ID are not kept.
type Subscription struct {
	// Status is one of SubscriptionStatuses.
	Status string
	// NextDue is when it is next to be renewed, and Checked when the server last checked it. Each is the zero time when the server does not say.
	NextDue time.Time
	Checked time.Time
}

// Operations is what is going on in one datastore now: a backup or a sync into it writes, and a restore, a verify or a sync out of it reads.
type Operations struct {
	Datastore string
	Read      int64
	Write     int64
}

// Token is the token the server is asked with.
type Token struct {
	// Expires is when it stops working: when it or the user it belongs to expires, whichever is first, and the zero time when neither does.
	Expires time.Time
}

// TrafficRule is one rule that limits how fast the server sends and takes data. Rates are in bytes a second and bursts in bytes.
type TrafficRule struct {
	Name string
	// In and Out are how fast data is coming in and going out under the rule now.
	In  int64
	Out int64
	// LimitIn and LimitOut are the fastest the rule lets each go, and BurstIn and BurstOut how much may go faster than that at once. Each is nil
	// when the rule sets none.
	LimitIn  *int64
	LimitOut *int64
	BurstIn  *int64
	BurstOut *int64
}
