# A throwaway Proxmox Backup Server for the live tests: make testacc builds it, fills it with made-up backups and throws it away.
#
# It is the server as Proxmox ships it, from their own package repository, run without systemd. Proxmox builds it for x86-64 only, so on an Arm
# machine it runs under emulation: slower, but enough for a datastore of a few megabytes.
FROM mirror.gcr.io/library/debian:trixie-slim

ARG DEBIAN_FRONTEND=noninteractive

# Proxmox's signing key, held to the checksum their install guide gives for it
ADD https://enterprise.proxmox.com/debian/proxmox-archive-keyring-trixie.gpg /usr/share/keyrings/proxmox-archive-keyring.gpg

# nothing is started as it is installed: start.sh starts the two daemons the server is
RUN echo "136673be77aba35dcce385b28737689ad64fd785a797e57897589aed08db6e45  /usr/share/keyrings/proxmox-archive-keyring.gpg" | sha256sum -c - \
    && chmod 644 /usr/share/keyrings/proxmox-archive-keyring.gpg \
    && printf 'Types: deb\nURIs: http://download.proxmox.com/debian/pbs\nSuites: trixie\nComponents: pbs-no-subscription\nSigned-By: /usr/share/keyrings/proxmox-archive-keyring.gpg\n' > /etc/apt/sources.list.d/pbs.sources \
    && printf '#!/bin/sh\nexit 101\n' > /usr/sbin/policy-rc.d && chmod 755 /usr/sbin/policy-rc.d \
    && apt-get update \
    && apt-get install -y --no-install-recommends proxmox-backup-server proxmox-backup-client ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY start.sh furnish.sh /usr/local/bin/

EXPOSE 8007
CMD ["/usr/local/bin/start.sh"]
