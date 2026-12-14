# A Linux machine with systemd as PID 1 and one user, sk, with linger on,
# so its user manager runs from boot: the machine `make linux-systemd`
# runs packaging/linux/check.sh in, which checks sulky's install,
# restarts and uninstall against a real systemd user manager.
FROM debian:trixie-slim

RUN apt-get update -q \
	&& DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
		systemd systemd-sysv dbus dbus-user-session libpam-systemd git procps ca-certificates \
	&& rm -rf /var/lib/apt/lists/*

RUN useradd -m -s /bin/bash sk \
	&& mkdir -p /var/lib/systemd/linger \
	&& touch /var/lib/systemd/linger/sk

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
