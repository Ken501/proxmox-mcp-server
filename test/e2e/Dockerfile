# A single-node Proxmox VE for tests: the real API, without a kernel or virtualization of
# its own. Never use it for anything else.
FROM mirror.gcr.io/library/debian:trixie
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl systemd systemd-sysv dbus ifupdown2 openssl procps iproute2 e2fsprogs openssh-client \
 && curl -fsSL -o /usr/share/keyrings/proxmox-archive-keyring.gpg https://enterprise.proxmox.com/debian/proxmox-archive-keyring-trixie.gpg \
 && printf 'Types: deb\nURIs: http://download.proxmox.com/debian/pve\nSuites: trixie\nComponents: pve-no-subscription\nSigned-By: /usr/share/keyrings/proxmox-archive-keyring.gpg\n' > /etc/apt/sources.list.d/pve.sources
# The packages' setup scripts expect a running systemd. The services start at first boot,
# so failures here don't matter as long as the packages are in place.
RUN printf '#!/bin/sh\nexit 101\n' > /usr/sbin/policy-rc.d && chmod +x /usr/sbin/policy-rc.d; \
    apt-get update; apt-get install -y --no-install-recommends pve-manager qemu-server pve-container zstd || true; \
    rm -f /usr/sbin/policy-rc.d /etc/apt/sources.list.d/pve-enterprise.sources; \
    dpkg -s pve-manager qemu-server pve-container > /dev/null
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
