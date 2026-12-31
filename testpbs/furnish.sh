#!/usr/bin/env bash
# Fills a throwaway backup server with made-up backups, jobs and tasks: one of each thing the exporter reports on, under the names the live tests look
# for. It runs once, inside the server's container, after start.sh has the server up. It prints the exporter's token and the server's fingerprint as
# NAME=value lines, and everything else to stderr.
#
# Nothing is left to run on a schedule that would change what the tests look for while they run: a job that would is scheduled for years from now.
set -euo pipefail

say() { echo "furnish: $*" >&2; }

now=$(date +%s)
hour=3600
day=86400

# the server's own certificate, which every client here is held to
fingerprint=$(proxmox-backup-manager cert info | sed -n 's/^Fingerprint (sha256): //p')
export PBS_FINGERPRINT=$fingerprint

# token makes a user and a token of its own, and gives back the token's secret. A third word is when the token expires, in seconds since 1970.
token() {
	proxmox-backup-manager user create "$1" >&2
	proxmox-backup-manager user generate-token "$1" "$2" ${3:+--expire "$3"} | sed -n 's/.*"value": *"\([^"]*\)".*/\1/p'
}

# grant gives a role on a path to a token and the user it belongs to: a token sees only what its user may see too
grant() {
	proxmox-backup-manager acl update "$1" "$2" --auth-id "${3%%!*}" >&2
	proxmox-backup-manager acl update "$1" "$2" --auth-id "$3" >&2
}

# ended waits for a task to end, by the last line of its log, which the task writes as it ends. The server's list of tasks is never asked: under
# emulation, asking it while a task runs has the server list the task as ended, how unknown, while it goes on.
ended() {
	for _ in $(seq 1 600); do
		[[ $(tail -n 1 "$1" 2> /dev/null) == *': TASK '* ]] && return
		sleep 1
	done

	say "$1 has not ended after 10 minutes. Its log ends:"
	tail -n 20 "$1" >&2 || true
	exit 1
}

# task has the server start something it does as a task, through its API, and waits for it to end. The manager's own commands do the same, but
# under emulation can lose track of how the task ended.
task() {
	local upid pstart
	upid=$(proxmox-backup-debug api create "$@" --output-format json | sed -e 's/^"//' -e 's/"$//' -e 's/\\\\/\\/g')
	echo "$upid" >&2
	if [[ $upid != UPID:* ]]; then
		say "$1 started no task"
		exit 1
	fi

	# a task's log is kept under the last two digits of the server's start, which the task's id holds
	IFS=: read -r _ _ _ pstart _ <<< "$upid"
	ended "/var/log/proxmox-backup/tasks/${pstart: -2}/$upid"
}

# run starts a job now, as its schedule would, and waits for it to end
run() {
	say "running $1"
	task "/admin/$1/run"
}

say "datastores"
mkdir -p /datastore
task /config/datastore --name backups --path /datastore/backups --gc-schedule daily
task /config/datastore --name archive --path /datastore/archive --gc-schedule 'sun 04:00'
task /config/datastore --name spare --path /datastore/spare
task /config/datastore --name parked --path /datastore/parked

say "the exporter's token, with the grants the README gives it, that expires on the first day of 2099"
secret=$(token metrics@pbs exporter 4070908800)
grant / Audit 'metrics@pbs!exporter'
grant /remote RemoteAudit 'metrics@pbs!exporter'

say "a token to take the backups with"
PBS_PASSWORD=$(token writer@pbs backup)
export PBS_PASSWORD
grant /datastore DatastoreAdmin 'writer@pbs!backup'

# when is a snapshot's time as its name says it
when() { date -u -d "@$1" +%Y-%m-%dT%H:%M:%SZ; }

# backup takes one snapshot of a made-up guest, some time ago, in a datastore and namespace, with a note naming the guest when one is given. Each
# snapshot holds data of its own, so it has chunks of its own, and is encrypted with the key in $key when it is set. The snapshot's name is left in
# $snapshot.
backup() {
	local store=$1 ns=$2 type=$3 id=$4 ago=$5 note=${6:-}
	local at=$((now - ago)) dir=/tmp/guests/$store-$ns-$type-$id
	local where=(--repository "writer@pbs!backup@localhost:$store") crypt=()
	[ -n "$ns" ] && where+=(--ns "$ns")
	[ -n "${key:-}" ] && crypt=(--keyfile "$key")

	mkdir -p "$dir"
	head -c 65536 /dev/urandom > "$dir/disk-$at"
	proxmox-backup-client backup "root.pxar:$dir" "${where[@]}" "${crypt[@]}" --backup-type "$type" --backup-id "$id" --backup-time "$at" >&2

	snapshot=$type/$id/$(when "$at")
	if [ -n "$note" ]; then
		proxmox-backup-client snapshot notes update "$snapshot" "$note" "${where[@]}" >&2
	fi
}

# cutoff starts a backup of a guest too big to finish at once and kills the client partway, as a guest that went away would. The server ends the
# task as failed and keeps no snapshot.
cutoff() {
	local ns=$1 type=$2 id=$3
	local where=(--repository 'writer@pbs!backup@localhost:backups') out=/tmp/cut-off-$ns-$type-$id.log
	[ -n "$ns" ] && where+=(--ns "$ns")

	# each client writes a log of its own: in a shared one, the line the last client wrote has this one killed before it reaches the server
	touch /tmp/cut-off-start
	proxmox-backup-client backup root.pxar:/tmp/guests/big "${where[@]}" --backup-type "$type" --backup-id "$id" > "$out" 2>&1 &
	local client=$!
	until grep -q 'Upload directory' "$out" 2> /dev/null; do
		sleep 0.1
	done

	kill -9 "$client" 2> /dev/null || true
	if wait "$client"; then
		say "the backup of $type/$id finished before it could be cut off"
		exit 1
	fi

	# the server ends its side of the backup once it sees the client gone, in the one backup task written to since the client started
	local log
	log=$(find /var/log/proxmox-backup/tasks -name 'UPID:*:backup:*' -newer /tmp/cut-off-start)
	if [[ -z $log || $log == *$'\n'* ]]; then
		say "the backup of $type/$id did not start exactly one task on the server: ${log:-none}"
		exit 1
	fi
	ended "$log"
}

say "backups"
backup backups "" vm 100 $((58 * hour)) web
proxmox-backup-client snapshot protected update "$snapshot" true --repository 'writer@pbs!backup@localhost:backups' >&2
backup backups "" vm 100 $((34 * hour)) web
backup backups "" vm 101 $((35 * hour)) files
backup backups "" ct 200 $((36 * hour)) dns
backup backups "" host laptop $((5 * day))

proxmox-backup-client namespace create lab --repository 'writer@pbs!backup@localhost:backups' >&2
backup backups lab vm 100 $((3 * day)) lab-web

backup archive "" vm 300 $((200 * day)) old-mail

say "an encrypted backup"
proxmox-backup-client key create --kdf none /tmp/backup.key >&2
key=/tmp/backup.key backup spare "" host fileserver $((2 * day)) fileserver

say "a backup whose data is damaged after it is taken, so its verify fails"
touch /tmp/before
backup backups "" vm 101 $((11 * hour)) files
find /datastore/backups/.chunks -type f -newer /tmp/before -print0 | while IFS= read -r -d '' chunk; do
	printf 'damaged' | dd of="$chunk" bs=1 seek=64 conv=notrunc status=none
done

say "verify jobs: one that finds the damage, and one that finds none"
proxmox-backup-manager verify-job create verify-all --store backups --schedule '2099-01-01 03:00' >&2
proxmox-backup-manager verify-job create verify-lab --store backups --ns lab >&2
run verify/verify-all
run verify/verify-lab

say "backups since the verify, so never verified"
backup backups "" vm 100 $((10 * hour)) web
backup backups "" ct 200 $((12 * hour))

say "backups cut off partway: one of a guest never backed up, and one in lab of a guest the datastore's own namespace has too"
mkdir -p /tmp/guests/big
head -c $((512 << 20)) /dev/urandom > /tmp/guests/big/disk
cutoff "" vm 102
cutoff lab vm 100
rm -rf /tmp/guests/big

say "prune jobs: one that runs, and one turned off"
proxmox-backup-manager prune-job create prune-daily --store backups --schedule daily --keep-last 3 >&2
proxmox-backup-manager prune-job create prune-archive --store archive --schedule weekly --keep-last 1 --disable true >&2
run prune/prune-daily

say "sync jobs: one within the server, and one from a server that is not there"
proxmox-backup-manager sync-job create copy-to-archive --store archive --remote-store backups --group-filter group:ct/200 --schedule hourly >&2
proxmox-backup-manager remote create offsite --host 127.0.0.1 --port 1 --auth-id 'sync@pbs' --password unused >&2
proxmox-backup-manager sync-job create copy-offsite --store archive --remote offsite --remote-store backups --schedule hourly >&2
run sync/copy-to-archive
run sync/copy-offsite

say "garbage collection, which warns of the damaged chunks"
task /admin/datastore/backups/gc
task /admin/datastore/archive/gc

say "a backup left unfinished: a snapshot with nothing in it, newer than the one the laptop has"
install -d -o backup -g backup "/datastore/backups/host/laptop/$(when $((now - hour)))"

say "maintenance: one datastore read-only, one offline"
proxmox-backup-manager datastore update spare --maintenance-mode 'type=read-only,message=moving disks' >&2
proxmox-backup-manager datastore update parked --maintenance-mode type=offline >&2

say "a traffic control rule, for a network nothing here is on, so nothing is slowed"
proxmox-backup-manager traffic-control create offsite --network 192.0.2.0/24 --rate-in 100MB --rate-out 50MiB --burst-in 200MB >&2

say "done"
echo "PBS_EXPORTER_TEST_TOKEN_ID=metrics@pbs!exporter"
echo "PBS_EXPORTER_TEST_TOKEN_SECRET=$secret"
echo "PBS_EXPORTER_TEST_FINGERPRINT=$fingerprint"
