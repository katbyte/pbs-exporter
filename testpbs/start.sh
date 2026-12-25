#!/usr/bin/env bash
# Starts the two daemons a backup server is, as systemd would: the API, as root and on the machine alone, and the proxy in front of it on 8007,
# as the backup user. The container lives as long as the proxy does.
set -euo pipefail

daemons=/usr/lib/x86_64-linux-gnu/proxmox-backup

# they keep their working state on a tmpfs, which systemd mounts for them and docker run --tmpfs does here
if [ "$(stat -f -c %T /run/proxmox-backup 2> /dev/null)" != tmpfs ]; then
	echo "start.sh: /run/proxmox-backup is not a tmpfs: run with --tmpfs /run/proxmox-backup:uid=34,gid=34,mode=755" >&2
	exit 1
fi

"$daemons/proxmox-backup-api" &

# the proxy asks the API, so the API comes up first
for _ in $(seq 1 240); do
	[ -e /run/proxmox-backup/api.pid ] && break
	sleep 0.5
done

exec setpriv --reuid=backup --regid=backup --init-groups "$daemons/proxmox-backup-proxy"
