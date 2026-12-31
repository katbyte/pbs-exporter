package server

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/katbyte/pbs-exporter/lib/poll"
)

// warningsPrefix starts the status of a task that ended with warnings: WARNINGS: 2.
const warningsPrefix = "WARNINGS: "

// result reads a task's status as how it ended and how many warnings it gave. A status that is neither OK, warnings nor unknown is what went wrong.
// An empty one, for a task still running or a job never run, has no result, and is false.
func result(status string) (r string, warnings int, ok bool) {
	switch {
	case status == "":
		return "", 0, false
	case status == "OK":
		return poll.ResultOK, 0, true
	case status == "unknown":
		return poll.ResultUnknown, 0, true
	case strings.HasPrefix(status, warningsPrefix):
		n, err := strconv.Atoi(strings.TrimPrefix(status, warningsPrefix))
		if err != nil {
			return poll.ResultWarning, 1, true
		}

		return poll.ResultWarning, n, true
	}

	return poll.ResultError, 0, true
}

// taskStart is when the task a UPID names started, which the UPID holds: UPID:node:pid:pstart:task:start:type:id:user:, the start in hex seconds
// since 1970.
func taskStart(upid string) (time.Time, error) {
	fields := strings.Split(upid, ":")
	if len(fields) != 10 || fields[0] != "UPID" {
		return time.Time{}, fmt.Errorf("%q is not a task's UPID", upid)
	}

	start, err := strconv.ParseInt(fields[5], 16, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a task's UPID: %w", upid, err)
	}

	return time.Unix(start, 0).UTC(), nil
}

// taskBackup is the kind of task that takes a backup, the one kind read for more than how it ended.
const taskBackup = "backup"

// backupOf is the datastore and backup group a backup task wrote to, from its ID: store:type/id. The ID does not say which namespace; the task's log
// does, which backupNamespace reads. It is false for an ID written otherwise.
func backupOf(id string) (store, kind, group string, ok bool) {
	store, path, found := strings.Cut(id, ":")
	kind, group, named := strings.Cut(path, "/")
	if !found || !named || store == "" || kind == "" || group == "" || strings.Contains(group, "/") {
		return "", "", "", false
	}

	return store, kind, group, true
}

// backupStarted starts the line a backup task writes first, which ends with the snapshot it is taking, in quotes: "ns/a/ns/b/vm/100/2026-12-14T02:00:00Z"
// for one in the namespace a/b.
const backupStarted = "starting new backup on datastore "

// backupNamespace is the namespace a backup task wrote to, from the first line of its log, and false for a line that is not that one.
func backupNamespace(line string) (string, bool) {
	_, said, found := strings.Cut(line, backupStarted)
	open, end := strings.Index(said, `"`), strings.LastIndex(said, `"`)
	if !found || open < 0 || end <= open {
		return "", false
	}

	var ns []string
	parts := strings.Split(said[open+1:end], "/")
	for len(parts) > 3 && parts[0] == "ns" {
		ns, parts = append(ns, parts[1]), parts[2:]
	}

	if len(parts) != 3 || slices.Contains(parts, "") || slices.Contains(ns, "") {
		return "", false
	}

	return strings.Join(ns, "/"), true
}

// maintenanceType is the kind of maintenance a datastore is in, from how the server writes it: "offline", or "type=read-only,message=moving disks".
// Empty for none.
func maintenanceType(maintenance string) string {
	for part := range strings.SplitSeq(maintenance, ",") {
		key, value, named := strings.Cut(strings.TrimSpace(part), "=")
		switch {
		case !named && key != "":
			return key
		case key == "type":
			return value
		}
	}

	return ""
}

// fullVersion is the server's version with its release: 4.2 and 8 are 4.2.8.
func fullVersion(version, release string) string {
	if release == "" {
		return version
	}

	return version + "." + release
}

// date is a day the server gives as 2027-03-01, at its start, and the zero time when it gives none or one that cannot be read.
func date(day string) time.Time {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return time.Time{}
	}

	return t.UTC()
}

// byteSize is a size the server gives as a number and a unit, 100 MB or 50 MiB, in bytes: KB, MB and on are thousands, KiB, MiB and on are 1024s,
// and no unit is bytes. It is nil for none given, and for one that cannot be read.
func byteSize(size string) *int64 {
	number := strings.TrimSpace(size)
	if number == "" {
		return nil
	}

	number = strings.TrimRight(number, "bB")
	base := 1000.0
	if rest, binary := strings.CutSuffix(number, "i"); binary {
		number, base = rest, 1024
	}

	unit := 1.0
	if n := len(number); n > 0 {
		if power := strings.IndexByte("kmgtp", number[n-1]|0x20); power >= 0 {
			number = number[:n-1]
			for range power + 1 {
				unit *= base
			}
		}
	}

	value, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
	if err != nil || value < 0 {
		return nil
	}

	return new(int64(value * unit))
}
