#!/usr/bin/env bash
# A throwaway Proxmox Backup Server for the live tests, in Docker.
#
#   up    builds it, starts it, fills it with made-up backups, and prints the live tests' settings as export lines
#   logs  shows what the server said
#   down  removes it
#
# Proxmox builds the server for x86-64 only. On an Arm machine Docker runs it under emulation, which is slower but works.
set -euo pipefail

name=${PBS_EXPORTER_TEST_CONTAINER:-pbs-exporter-testpbs}
port=${PBS_EXPORTER_TEST_PORT:-18007}
here=$(cd "$(dirname "$0")/.." && pwd)

up() {
	# whatever already answers on the port would be taken for the server, and the server filled before it is up
	if (exec 3<> "/dev/tcp/127.0.0.1/$port") 2> /dev/null; then
		echo "testpbs: something else is listening on 127.0.0.1:$port: set PBS_EXPORTER_TEST_PORT to a port that is free" >&2
		exit 1
	fi

	echo "testpbs: building the server" >&2
	docker build --platform linux/amd64 -q -t "$name" "$here/testpbs" > /dev/null
	docker rm -f "$name" > /dev/null 2>&1 || true

	# the server keeps its working state on a tmpfs, as systemd mounts one for it, and will not run without
	echo "testpbs: starting it on 127.0.0.1:$port" >&2
	docker run -d --platform linux/amd64 --name "$name" --tmpfs /run/proxmox-backup:rw,nosuid,nodev,noexec,uid=34,gid=34,mode=755 -p "127.0.0.1:$port:8007" "$name" > /dev/null

	# it is up once it asks for a token, which it takes 3 seconds to do on purpose
	local status=""
	for _ in $(seq 1 60); do
		status=$(curl -ks --max-time 10 -o /dev/null -w '%{http_code}' "https://127.0.0.1:$port/api2/json/version" || true)
		[ "$status" = 401 ] && break
		sleep 1
	done
	if [ "$status" != 401 ]; then
		echo "testpbs: the server did not come up: it last answered $status" >&2
		exit 1
	fi

	echo "testpbs: filling it with made-up backups" >&2
	echo "export PBS_EXPORTER_TEST_SERVER='127.0.0.1:$port'"
	docker exec "$name" furnish.sh | while IFS='=' read -r key value; do
		printf "export %s='%s'\n" "$key" "$value"
	done
}

case "${1:-}" in
	up) up ;;
	logs) docker logs "$name" 2>&1 | tail -200 ;;
	down) docker rm -f "$name" > /dev/null 2>&1 || true ;;
	*)
		echo "usage: $0 up|logs|down" >&2
		exit 2
		;;
esac
