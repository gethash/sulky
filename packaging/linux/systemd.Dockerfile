# A Linux machine with systemd as PID 1 and one user, sk, with linger on,
# so its user manager runs from boot: the machine `make linux-systemd`
# runs packaging/linux/check.sh in, which checks sulky's install,
# restarts and uninstall against a real systemd user manager.
#
# It also runs an sshd for the remote path: a second user, client, reaches
# sk's daemon only through `ssh -L` of its Unix socket, as a Mac reaches a
# daemon on a host. Key authentication only; client's key pair and the
# host key are made at build, and client knows the host key beforehand
# (StrictHostKeyChecking=yes works without a first-use prompt).
#
# BASE picks the Debian: trixie (systemd 257, OpenSSH 10) has systemd-creds
# --user and the socket-activated ssh-agent; bookworm (systemd 252,
# OpenSSH 9.2) is what many hosts still run and has neither, so check.sh
# expects the file key store there (`make linux-systemd LINUX_BASE=...`).
ARG BASE=debian:trixie-slim
FROM ${BASE}

RUN apt-get update -q \
	&& DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
		systemd systemd-sysv dbus dbus-user-session libpam-systemd git procps ca-certificates \
		openssh-server openssh-client \
	&& rm -rf /var/lib/apt/lists/*

RUN useradd -m -s /bin/bash sk \
	&& mkdir -p /var/lib/systemd/linger \
	&& touch /var/lib/systemd/linger/sk

# AllowStreamLocalForwarding yes is sshd's default; it is set anyway, as
# the guide tells people to check it on their host.
RUN printf '%s\n' \
		'PasswordAuthentication no' \
		'KbdInteractiveAuthentication no' \
		'PubkeyAuthentication yes' \
		'AllowStreamLocalForwarding yes' \
		>/etc/ssh/sshd_config.d/sulky-check.conf \
	&& rm -f /etc/ssh/ssh_host_*_key* \
	&& ssh-keygen -q -t ed25519 -N '' -f /etc/ssh/ssh_host_ed25519_key \
	&& useradd -m -s /bin/bash client \
	&& runuser -u client -- install -d -m 0700 /home/client/.ssh \
	&& runuser -u client -- ssh-keygen -q -t ed25519 -N '' -f /home/client/.ssh/id_ed25519 \
	&& printf 'localhost %s\n' "$(cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub)" >/home/client/.ssh/sulky_known_hosts \
	&& chown client:client /home/client/.ssh/sulky_known_hosts \
	&& install -d -o sk -g sk -m 0700 /home/sk/.ssh \
	&& install -o sk -g sk -m 0600 /home/client/.ssh/id_ed25519.pub /home/sk/.ssh/authorized_keys \
	&& usermod -p '*' sk \
	&& systemctl enable ssh.service

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
