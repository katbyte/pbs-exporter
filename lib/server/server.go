// Package server asks a Proxmox Backup Server the poller's questions over its API and turns what it says into the poller's own words.
//
// Each question is one or a few of the API's reads, asked through pbs-mcp's typed client, whose types are made from the server's own description of
// each answer. Nothing here dials or logs in, and nothing an answer says of who owns a backup or who started a task is kept.
package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/katbyte/go-kt/prometheus/poller"
	"github.com/katbyte/pandorest/client"
	"github.com/katbyte/pbs-exporter/lib/poll"
	"github.com/katbyte/pbs-mcp/sdk/pbs"
)

// DefaultTaskWindow is how far back the list of tasks is read unless the settings say otherwise: long enough to hold the last backup of a guest
// backed up once a week.
const DefaultTaskWindow = 8 * 24 * time.Hour

// Options says how to ask.
type Options struct {
	// TaskWindow is how far back the list of tasks is read: how long a backup that failed goes on being said to have failed when none has been
	// taken since. Zero is DefaultTaskWindow.
	TaskWindow time.Duration
	// Certificate is the transport under the client that watches the server's certificate, nil for none.
	Certificate *Certificate
	// TokenID names the token the client asks with, as user@realm!name, so the server can be asked when it expires.
	TokenID string
	// Now is the clock, for a test; nil is the machine's own.
	Now func() time.Time
}

// Server is one backup server, asked through pbs-mcp's client.
type Server struct {
	api *pbs.Client
	o   Options

	// lastRuns is how each job last ended, by kind and name, for while it runs again: the server says nothing of the last run of a job that is
	// running, and an alert on a job that failed should not stop while the next run tries.
	mu       sync.Mutex
	lastRuns map[string]*poll.Run

	// wrote is which namespace each backup task wrote to, by UPID, read from its log once
	wrote map[string]written
}

// written is the namespace a backup task wrote to, and whether its log said.
type written struct {
	ns    string
	known bool
}

// Server answers every question the poller has.
var _ poll.PBS = (*Server)(nil)

// New is the server at the other end of api.
func New(api *pbs.Client, o Options) *Server {
	if o.TaskWindow <= 0 {
		o.TaskWindow = DefaultTaskWindow
	}

	if o.Now == nil {
		o.Now = time.Now
	}

	return &Server{api: api, o: o, lastRuns: map[string]*poll.Run{}, wrote: map[string]written{}}
}

// System asks which server answers, and when the certificate it answered with runs out.
func (s *Server) System(ctx context.Context) (poll.System, error) {
	v, err := client.Record(s.api.GetVersion(ctx))
	if err != nil {
		return poll.System{}, err
	}

	sys := poll.System{Version: fullVersion(v.Version, v.Release)}
	if s.o.Certificate != nil {
		sys.CertificateExpires = s.o.Certificate.Expires()
	}

	return sys, nil
}

// Updates asks how many updates wait to be installed. The server looks for them once a day, and is not asked to look again.
func (s *Server) Updates(ctx context.Context) (int, error) {
	updates, err := s.api.GetNodesByNodeAptUpdate(ctx, pbs.Node)
	if err != nil {
		return 0, err
	}

	return len(updates.Answer), nil
}

// Datastores asks for every datastore the token may see and how full each one is. The two answers are put together by the datastore's name.
func (s *Server) Datastores(ctx context.Context) ([]poll.Datastore, error) {
	stores, err := s.api.GetAdminDatastore(ctx)
	if err != nil {
		return nil, err
	}

	usage, err := s.api.GetStatusDatastoreUsage(ctx)
	if err != nil {
		return nil, err
	}

	now := s.o.Now()
	used := map[string]*pbs.GetStatusDatastoreUsageAnswer{}
	for i := range usage.Answer {
		used[usage.Answer[i].Store] = &usage.Answer[i]
	}

	out := make([]poll.Datastore, 0, len(stores.Answer))
	for i := range stores.Answer {
		d := &stores.Answer[i]
		u := used[d.Store]
		delete(used, d.Store)

		out = append(out, datastore(d.Store, cmp.Or(d.BackendType, backendOf(u)), cmp.Or(d.MountStatus, mountOf(u)), maintenanceType(d.Maintenance), u, now))
	}

	// one the list leaves out and the usage has is still a datastore
	for _, name := range slices.Sorted(maps.Keys(used)) {
		u := used[name]
		out = append(out, datastore(name, u.BackendType, u.MountStatus, "", u, now))
	}

	return out, nil
}

// datastore is one datastore in the poller's words, with how full it is when the server said.
func datastore(name, backend, mount, maintenance string, u *pbs.GetStatusDatastoreUsageAnswer, now time.Time) poll.Datastore {
	d := poll.Datastore{Name: name, Backend: backend, MountStatus: mount, Maintenance: cmp.Or(maintenance, poll.NoMaintenance)}
	if u == nil {
		return d
	}

	// the server gives -1 for a size it could not read, and none at all for a datastore whose usage is an error
	d.Unreadable = u.Error != ""
	if !d.Unreadable {
		d.Size, d.Used, d.Available = size(u.Total), size(u.Used), size(u.Avail)
	}

	// an estimate in the past is the server saying the datastore is not filling, and none is too little history yet
	if full := u.EstimatedFullDate; full > now.Unix() {
		d.FullAt = time.Unix(full, 0).UTC()
	}

	if g := u.GcStatus; g != nil && g.Upid != "" {
		d.GC = &poll.GC{DiskBytes: g.DiskBytes, IndexBytes: g.IndexDataBytes, DiskChunks: g.DiskChunks, IndexFiles: g.IndexFileCount, RemovedBytes: g.RemovedBytes, PendingBytes: g.PendingBytes, RemovedChunks: g.RemovedChunks, PendingChunks: g.PendingChunks, BadChunks: g.StillBad, RemovedBad: g.RemovedBad}
		if c := g.CacheStats; c != nil {
			d.GC.Cache = &poll.GCCache{Hits: c.Hits, Misses: c.Misses}
		}
	}

	return d
}

// size is a size the server gave, and nil for one it could not read. Nothing free is a full datastore, so 0 is a size like any other.
func size(n int64) *int64 {
	if n < 0 {
		return nil
	}

	return &n
}

// backendOf and mountOf are what the usage says of a datastore, for a server whose list of datastores does not.
func backendOf(u *pbs.GetStatusDatastoreUsageAnswer) string {
	if u == nil {
		return ""
	}

	return u.BackendType
}

func mountOf(u *pbs.GetStatusDatastoreUsageAnswer) string {
	if u == nil {
		return ""
	}

	return u.MountStatus
}

// offline is the maintenance modes in which a datastore cannot be read.
var offline = []string{"offline", "unmount", "delete"}

// Groups asks every datastore for every snapshot in every namespace and gathers them into their backup groups. A datastore that cannot be read is
// left out and said in the error, and the rest are kept: one removable disk unplugged does not cost the others their readings.
func (s *Server) Groups(ctx context.Context) ([]poll.Group, error) {
	stores, err := s.api.GetAdminDatastore(ctx)
	if err != nil {
		return nil, err
	}

	var out []poll.Group
	var failed []error
	for i := range stores.Answer {
		d := &stores.Answer[i]
		if d.MountStatus == "notmounted" || slices.Contains(offline, maintenanceType(d.Maintenance)) {
			continue
		}

		groups, err := s.groupsIn(ctx, d.Store)
		if err != nil {
			failed = append(failed, fmt.Errorf("datastore %s: %w", d.Store, err))

			continue
		}
		out = append(out, groups...)
	}

	if len(failed) > 0 {
		return out, poller.Partial(errors.Join(failed...))
	}

	return out, nil
}

// groupsIn is every backup group in one datastore, every namespace in it included.
func (s *Server) groupsIn(ctx context.Context, store string) ([]poll.Group, error) {
	namespaces, err := s.api.GetAdminDatastoreByStoreNamespace(ctx, store)
	if err != nil {
		return nil, err
	}

	// the datastore's own namespace is always there, whether or not the list names it
	names := []string{""}
	for _, ns := range namespaces.Answer {
		if !slices.Contains(names, ns.Ns) {
			names = append(names, ns.Ns)
		}
	}

	var out []poll.Group
	for _, ns := range names {
		snapshots, err := s.api.GetAdminDatastoreByStoreSnapshots(ctx, store, pbs.GetAdminDatastoreByStoreSnapshotsOptions{Ns: ns})
		if err != nil {
			return nil, fmt.Errorf("namespace %q: %w", ns, err)
		}
		out = append(out, gather(store, ns, snapshots.Answer)...)
	}

	return out, nil
}

// gather puts the snapshots of one namespace into their groups, in the order of type and then ID. A snapshot that is not finished is counted, and is
// not its group's newest or oldest.
func gather(store, ns string, snapshots []snapshot) []poll.Group {
	// newest first, so a group's first finished snapshot is its newest and the first note found is the newest one
	sorted := slices.Clone(snapshots)
	slices.SortStableFunc(sorted, func(a, b snapshot) int { return cmp.Compare(b.BackupTime, a.BackupTime) })

	var out []poll.Group
	at := map[string]int{}
	for i := range sorted {
		snap := &sorted[i]
		key := snap.BackupType + "/" + snap.BackupId

		n, seen := at[key]
		if !seen {
			n = len(out)
			at[key] = n
			out = append(out, poll.Group{Datastore: store, Namespace: ns, Type: snap.BackupType, ID: snap.BackupId, Snapshots: map[string]int{}})
		}

		g := &out[n]
		g.Snapshots[verification(snap)]++
		if snap.Protected {
			g.Protected++
		}

		if !finished(snap) {
			g.Unfinished++

			continue
		}

		if g.Newest.At.IsZero() {
			g.Newest = poll.Snapshot{At: unix(snap.BackupTime), Size: snapshotSize(snap.Size), Verification: verification(snap), Verified: verified(snap), Encrypted: encrypted(snap)}
		}
		g.Oldest = unix(snap.BackupTime)

		if g.Name == "" {
			g.Name = snap.Comment
		}
	}

	slices.SortFunc(out, func(a, b poll.Group) int { return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.ID, b.ID)) })

	return out
}

// snapshot is one backup of one guest or host, as the server lists it.
type snapshot = pbs.GetAdminDatastoreByStoreSnapshotsAnswer

// snapshotSize is every archive in a snapshot added up, and nil when the server does not say.
func snapshotSize(n int64) *int64 {
	if n <= 0 {
		return nil
	}

	return &n
}

// verification is how the last check of a snapshot went.
func verification(snap *snapshot) string {
	if snap.Verification == nil {
		return poll.NotVerified
	}

	switch snap.Verification.State {
	case "ok":
		return poll.VerifiedOK
	case "failed":
		return poll.VerifyFailed
	}

	return poll.NotVerified
}

// verified is when the last check of a snapshot started, and the zero time for one never checked.
func verified(snap *snapshot) time.Time {
	if snap.Verification == nil {
		return time.Time{}
	}

	started, err := taskStart(snap.Verification.Upid)
	if err != nil {
		return time.Time{}
	}

	return started
}

// manifest is the file in every snapshot that lists what is in it. It is signed, never encrypted, so it is not counted among the archives.
const manifest = "index.json.blob"

// finished says a snapshot's backup ended: its manifest is there, which a backup writes last. The server lists one still being written, or cut off
// and left behind, as a snapshot with no manifest, and does not count it as the group's last backup either.
func finished(snap *snapshot) bool {
	return slices.ContainsFunc(snap.Files, func(f pbs.GetAdminDatastoreByStoreSnapshotsAnswerFiles) bool { return f.Filename == manifest })
}

// encrypted says every archive in a snapshot is encrypted.
func encrypted(snap *snapshot) bool {
	var archives int
	for _, f := range snap.Files {
		if f.Filename == manifest {
			continue
		}

		if f.CryptMode != "encrypt" {
			return false
		}
		archives++
	}

	return archives > 0
}

// unix is a time the server gives in seconds since 1970.
func unix(seconds int64) time.Time {
	return time.Unix(seconds, 0).UTC()
}

// at is a time the server may not give, and the zero time when it does not.
func at(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}

	return unix(seconds)
}
