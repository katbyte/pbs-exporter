package server

import (
	"testing"
	"time"

	"github.com/katbyte/pbs-exporter/lib/poll"
)

// How a task or a job's last run ended is read from the server's words for it, which are OK, WARNINGS: and a count, unknown, or what went wrong.
func TestHowARunEndedIsRead(t *testing.T) {
	t.Parallel()

	for status, want := range map[string]struct {
		result   string
		warnings int
		ended    bool
	}{
		"":                            {},
		"OK":                          {poll.ResultOK, 0, true},
		"WARNINGS: 3":                 {poll.ResultWarning, 3, true},
		"WARNINGS: many":              {poll.ResultWarning, 1, true},
		"unknown":                     {poll.ResultUnknown, 0, true},
		"job aborted":                 {poll.ResultError, 0, true},
		"datastore 'usb' not mounted": {poll.ResultError, 0, true},
	} {
		got, warnings, ended := result(status)
		if got != want.result || warnings != want.warnings || ended != want.ended {
			t.Errorf("%q is read as %q, %d warnings, ended %t", status, got, warnings, ended)
		}
	}
}

// When a task started is read from its UPID, where it is written in hex.
func TestWhenATaskStartedIsReadFromItsUPID(t *testing.T) {
	t.Parallel()

	got, err := taskStart("UPID:pbs:000004D2:002A3B4C:00000000:6B1D3740:verificationjob:backups\\x3averify\\x2dweekly:root@pam:")
	if want := time.Unix(0x6B1D3740, 0).UTC(); err != nil || !got.Equal(want) {
		t.Errorf("started %s, not %s: %v", got, want, err)
	}

	for _, upid := range []string{"", "UPID:pbs", "UPID:pbs:1:2:3:nothex:backup:x:root@pam:", "TASK:pbs:1:2:3:6B1D3740:backup:x:root@pam:"} {
		if _, err := taskStart(upid); err == nil {
			t.Errorf("%q was read as a UPID", upid)
		}
	}
}

// Which group a backup task wrote is read from its worker ID, which names the guest but never the namespace.
func TestTheGroupABackupWroteIsReadFromItsID(t *testing.T) {
	t.Parallel()

	for id, want := range map[string][3]string{
		"backups:vm/100":      {"backups", "vm", "100"},
		"backups:host/laptop": {"backups", "host", "laptop"},
		"usb:ct/200":          {"usb", "ct", "200"},
	} {
		store, kind, group, ok := backupOf(id)
		if got := [3]string{store, kind, group}; !ok || got != want {
			t.Errorf("%q is read as %v, %t", id, got, ok)
		}
	}

	for _, id := range []string{"", "backups", "backups:", ":vm/100", "backups:vm", "backups:vm/", "backups:/100", "backups:lab/vm/100"} {
		if _, _, _, ok := backupOf(id); ok {
			t.Errorf("%q was read as a group", id)
		}
	}
}

// The namespace a backup wrote to is read from the first line of its log, as a 4.2 server writes it, however deep the namespace.
func TestTheNamespaceABackupWroteIsReadFromItsLog(t *testing.T) {
	t.Parallel()

	const started = `2026-12-14T02:00:00+00:00: starting new backup on datastore 'backups' from ::ffff:192.0.2.10: `
	for line, want := range map[string]string{
		started + `"vm/100/2026-12-14T02:00:00Z"`:                                  "",
		started + `"ns/lab/vm/100/2026-12-14T02:00:00Z"`:                           "lab",
		started + `"ns/lab/ns/test/ct/200/2026-12-14T02:00:00Z"`:                   "lab/test",
		`starting new backup on datastore 'b': "host/laptop/2026-12-14T02:00:00Z"`: "",
	} {
		if got, ok := backupNamespace(line); !ok || got != want {
			t.Errorf("%q is read as %q, %t, want %q", line, got, ok, want)
		}
	}

	for _, line := range []string{
		"",
		"2026-12-14T02:00:00+00:00: protocol upgrade done",
		started,
		started + `"vm/100"`,
		started + `"ns/lab/vm/100"`,
		started + `"ns//vm/100/2026-12-14T02:00:00Z"`,
		started + `"vm//2026-12-14T02:00:00Z"`,
		started + `"lab/vm/100/2026-12-14T02:00:00Z"`,
	} {
		if got, ok := backupNamespace(line); ok {
			t.Errorf("%q was read as the namespace %q", line, got)
		}
	}
}

// A datastore's maintenance is read as its kind, whether the server words it type=kind with a message after or the kind alone.
func TestADatastoresMaintenanceIsReadAsItsKind(t *testing.T) {
	t.Parallel()

	for maintenance, want := range map[string]string{
		"":                                    "",
		"type=read-only":                      "read-only",
		"type=offline,message=moving disks":   "offline",
		"message=moving disks,type=unmount":   "unmount",
		"read-only":                           "read-only",
		"message=no type given":               "",
		"type=s3-refresh,message=a,b,c=d,e=f": "s3-refresh",
	} {
		if got := maintenanceType(maintenance); got != want {
			t.Errorf("%q is read as %q, not %q", maintenance, got, want)
		}
	}
}

// A version is the version and the release together, as the server's dashboard shows it.
func TestAVersionIsWrittenWhole(t *testing.T) {
	t.Parallel()

	for v, want := range map[[2]string]string{{"4.2", "8"}: "4.2.8", {"4.2", ""}: "4.2", {}: ""} {
		if got := fullVersion(v[0], v[1]); got != want {
			t.Errorf("%v is written %q, not %q", v, got, want)
		}
	}
}

// A size is read in bytes whichever unit the server gives it in: thousands for KB and on, 1024s for KiB and on.
func TestASizeIsReadInBytes(t *testing.T) {
	t.Parallel()

	for size, want := range map[string]int64{
		"0":       0,
		"512":     512,
		"512 B":   512,
		"100 MB":  100_000_000,
		"100MB":   100_000_000,
		"50 MiB":  50 << 20,
		"1.5 GiB": 3 << 29,
		"2 KB":    2000,
		"2k":      2000,
		"3 TiB":   3 << 40,
		"1 PB":    1_000_000_000_000_000,
	} {
		if got := byteSize(size); got == nil || *got != want {
			t.Errorf("%q is read as %v, not %d", size, got, want)
		}
	}

	for _, size := range []string{"", " ", "fast", "MB", "-1 MB", "1 XB"} {
		if got := byteSize(size); got != nil {
			t.Errorf("%q was read as a size: %d", size, *got)
		}
	}
}

// A day is read as its start, and one that is not a day as no time at all.
func TestADayIsReadAsItsStart(t *testing.T) {
	t.Parallel()

	if got, want := date("2027-06-30"), time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("read as %s, not %s", got, want)
	}

	for _, day := range []string{"", "soon", "2027-13-40"} {
		if got := date(day); !got.IsZero() {
			t.Errorf("%q was read as %s", day, got)
		}
	}
}
