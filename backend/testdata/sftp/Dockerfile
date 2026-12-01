FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends openssh-server \
    && rm -rf /var/lib/apt/lists/* /etc/ssh/ssh_host_* \
    && useradd --create-home --shell /usr/sbin/nologin fixture \
    && passwd -d fixture \
    && mkdir -p /run/sshd /srv/fixture/export
ENTRYPOINT ["/bin/sh", "-ec", "install -m 600 /keys/host /run/host; install -m 644 /keys/client.pub /run/fixture.pub; exec /usr/sbin/sshd -f /dev/null -D -e -p 2222 -h /run/host -o AuthorizedKeysFile=/run/fixture.pub -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o PermitEmptyPasswords=no -o PermitRootLogin=no -o AllowUsers=fixture -o DisableForwarding=yes -o PermitTTY=no -o ChrootDirectory=/srv/fixture -o 'ForceCommand=internal-sftp -R' -o 'Subsystem=sftp internal-sftp'"]
