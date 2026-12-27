#!/bin/sh
set -eu

if command -v apt-get > /dev/null; then
  export DEBIAN_FRONTEND=noninteractive
  if grep -q bullseye /etc/os-release; then
    # Its packages have left the mirrors.
    sed -i -e '/^deb /d' -e 's/^# deb http:/deb [check-valid-until=no] http:/' /etc/apt/sources.list
  fi
  apt-get update
  apt-get install -y openssh-server systemd systemd-sysv cron nginx-light openssl iproute2 sudo procps
elif command -v dnf > /dev/null; then
  dnf install -y openssh-server openssh-clients systemd cronie nginx openssl iproute sudo procps-ng util-linux findutils shadow-utils
  dnf makecache
elif command -v zypper > /dev/null; then
  zypper --non-interactive install openssh-server openssh-clients systemd cron nginx openssl iproute2 sudo procps util-linux findutils gawk
elif command -v apk > /dev/null; then
  apk update
  apk add openssh openrc nginx openssl iproute2 sudo shadow procps findutils
elif command -v pacman > /dev/null; then
  pacman -Sy --noconfirm archlinux-keyring
  pacman -S --noconfirm --needed openssh cronie nginx openssl iproute2 sudo procps-ng
fi

ssh-keygen -A
useradd -m -s /bin/sh ops
admins=sudo
getent group sudo > /dev/null || admins=wheel
groupadd -f "$admins"
useradd -m -s /bin/sh -G "$admins" boss
useradd -m -s /bin/sh ruled
useradd -m -s /bin/sh grouped
groupadd keepers
usermod -aG keepers grouped
echo '%keepers ALL=(ALL) ALL' > /etc/sudoers.d/keepers
chmod 440 /etc/sudoers.d/keepers
useradd -m -s /bin/sh gone
useradd -m -s "$(command -v nologin || echo /sbin/nologin)" robot
echo 'boss:a long password for a test' | chpasswd
usermod -p '*' ops
usermod -p '*' ruled
usermod -e 2020-01-01 gone
echo 'ruled ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/ruled
chmod 440 /etc/sudoers.d/ruled

# The ways to give rights that a look for one name at the start of a line does not see.
for name in carl dora erin numbered; do useradd -m -s /bin/sh "$name"; done
printf 'User_Alias TEAM = erin\ncarl, dora ALL=(ALL) ALL\nTEAM ALL=(ALL) /usr/bin/true\n#%s ALL=(ALL) ALL\n' "$(id -u numbered)" > /etc/sudoers-of-others
rules=/etc/sudoers
if [ ! -e "$rules" ]; then cp /usr/etc/sudoers "$rules"; fi
echo '#include /etc/sudoers-of-others' >> "$rules"
chmod 440 /etc/sudoers-of-others

mkdir -p ~carl/.ssh
ssh-keygen -q -t ed25519 -N '' -C '' -f /tmp/key
awk '{ for (i = 1; i <= 201; i++) printf "%s %s %0400d\n", $1, $2, i }' /tmp/key.pub > ~carl/.ssh/authorized_keys
rm /tmp/key /tmp/key.pub
chown -R carl ~carl
chmod 700 ~carl

lines='PasswordAuthentication no\nChallengeResponseAuthentication no'
match='Match User carl\n  PasswordAuthentication yes\nMatch User spaced\n  AuthorizedKeysFile "/etc/ssh/my keys/%%u"\nMatch LocalPort 7\n  PasswordAuthentication yes'
settings=/etc/ssh/sshd_config
if [ ! -e "$settings" ] || grep -qi '^include.*sshd_config.d' "$settings"; then
  mkdir -p /etc/ssh/sshd_config.d
  printf "$lines\n$match\n" > /etc/ssh/sshd_config.d/00-lab.conf
else
  sed -i "1i $lines" "$settings"
  printf "$match\n" >> "$settings"
fi

mkdir -p /closed/disk /closed/home/.ssh
useradd -M -d /closed/home -s /bin/sh hidden
awk 'NR == 1' ~carl/.ssh/authorized_keys > /closed/home/.ssh/authorized_keys
chmod 700 /closed

useradd -m -s /bin/sh filed
useradd -m -s /bin/sh spaced

# Docker does not run here, and its settings give its socket to another group.
groupadd captains
useradd -m -s /bin/sh -G captains captain
mkdir -p /etc/docker
printf '{\n  "proxies": { "http-proxy": "http://me:very-secret-15@proxy.example" },\n  "group": "captains"\n}\n' > /etc/docker/daemon.json
mkdir -p '/etc/ssh/my keys'
awk 'NR == 1' ~carl/.ssh/authorized_keys > '/etc/ssh/my keys/spaced'
echo text > ~filed/.ssh

mkdir -p ~grouped/.ssh
mkfifo ~grouped/.ssh/authorized_keys

mkdir -p /etc/nginx/conf.d /etc/lab /srv/dumps/deep "/srv/two words" /etc/letsencrypt/live/kept.example
openssl req -x509 -newkey rsa:2048 -nodes -keyout /etc/lab/shop.key -out /etc/lab/shop.pem -days 400 \
  -subj /CN=shop.example -addext 'subjectAltName=DNS:shop.example,DNS:www.shop.example,IP:10.1.2.3'
openssl req -x509 -newkey rsa:2048 -nodes -keyout /etc/lab/other.key -out /etc/lab/other.pem -days 5 -subj /CN=other.example
openssl req -x509 -newkey rsa:2048 -nodes -keyout /etc/lab/kept.key -out /etc/letsencrypt/live/kept.example/cert.pem -days 90 -subj /CN=kept.example
cat /etc/lab/other.key >> /etc/lab/other.pem
chmod 700 /etc/letsencrypt/live
chmod 600 /etc/lab/other.pem /etc/lab/*.key
cat > /etc/nginx/nginx.conf << 'END'
events {}
http {
  server {
    listen 443 ssl default_server;
    listen [::]:443 ssl default_server;
    server_name shop.example www.shop.example;
    ssl_certificate /etc/lab/shop.pem; ssl_certificate_key /etc/lab/shop.key;
  }
  server {
    listen 443 ssl;
    listen 127.0.0.1:8080;
    server_name other.example;
    ssl_certificate "/etc/lab/other.pem";
    ssl_certificate_key /etc/lab/other.key;
  }
  server {
    listen 443 ssl;
    server_name NAMES;
    ssl_certificate /etc/lab/shop.pem;
    ssl_certificate_key /etc/lab/shop.key;
  }
  server {
    listen 443 ssl;
    server_name zz-last.example;
    ssl_certificate /etc/lab/$ssl_server_name.pem;
    ssl_certificate_key /etc/lab/$ssl_server_name.key;
  }
}
END
sed -i "s/NAMES/$(seq 55 | sed 's/.*/n&.example/' | tr '\n' ' ')/" /etc/nginx/nginx.conf
openssl req -x509 -newkey rsa:2048 -nodes -keyout /etc/lab/zz-last.example.key -out /etc/lab/zz-last.example.pem -days 3 -subj /CN=zz-last.example
chmod 644 /etc/lab/zz-last.example.key
# An old nginx takes no variable here.
nginx -t || sed -i 's/\$ssl_server_name/zz-last.example/' /etc/nginx/nginx.conf

# What an ordinary user can put in a place that a setting names.
mkfifo ~ops/pipe.pem
ln -s /dev/zero ~ops/zero.pem
ln -s /etc/lab/other.pem ~ops/theirs.pem
openssl req -x509 -newkey rsa:2048 -nodes -keyout /dev/null -out ~ops/own.pem -days 90 -subj /CN=own.example
chown -h ops ~ops/*.pem
for name in pipe zero theirs own; do printf 'ssl_certificate %s/%s.pem;\n' ~ops "$name"; done > /etc/nginx/conf.d/user.conf

printf 'ssl_certificate\n  /etc/lab/web3.pem;\ntcp_nodelay on; # ssl_certificate /etc/lab/unused.pem;\nssl_certificate data:$pem;\nssl_certificate "/srv/{x}.pem";\n' >> /etc/nginx/conf.d/user.conf

# The settings of servers that do not run here, in the forms that their manuals show.
mkdir -p /etc/haproxy/certs /etc/caddy /etc/postfix /etc/dovecot/conf.d /etc/httpd/conf.d /etc/apache2/sites-enabled /etc/apache2/sites-available
for name in proxy1 proxy2 proxy3 mail1 mail2 mail3 mail4 web3 imap1 imap2 web1 web2 caddy1 unused; do
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -keyout "/etc/lab/$name.key" -out "/etc/lab/$name.pem" -days 90 -subj "/CN=$name.example"
done
cat /etc/lab/proxy1.pem /etc/lab/proxy1.key > /etc/haproxy/certs/proxy1.pem
mkdir /etc/lab/many
for number in $(seq 210); do
  openssl req -x509 -key /etc/lab/proxy1.key -out "/etc/lab/many/many$number.pem" -days 90 -subj "/CN=many$number.example"
  echo "ssl_certificate /etc/lab/many/many$number.pem;" >> /etc/nginx/conf.d/user.conf
done
printf 'frontend web\n    bind :443 ssl crt /etc/haproxy/certs/ alpn h2\n    bind *:8443 ssl crt /etc/lab/proxy2.pem\n    bind :444 ssl crt-list /etc/haproxy/list crt "${CERTS}/proxy.pem"\n' > /etc/haproxy/haproxy.cfg
sed -i '1i global\n    crt-base /etc/lab' /etc/haproxy/haproxy.cfg
printf '# certificates\nproxy3.pem [alpn h2] proxy3.example\n' > /etc/haproxy/list
printf 'smtpd_tls_cert_file = /etc/lab/mail1.pem\nsmtpd_tls_chain_files =\n  /etc/lab/mail2.pem,\n  /etc/lab/mail3.pem\nmyhostname=x\nsmtpd_tls_eccert_file = $config_directory/mail.pem\ntls_server_sni_maps = hash:/etc/postfix/sni\n' > /etc/postfix/main.cf
printf 'smtps inet n - n - - smtpd\n  -o smtpd_tls_wrappermode=yes\n  -o smtpd_tls_cert_file=/etc/lab/mail4.pem\n' > /etc/postfix/master.cf
printf 'ssl_cert = </etc/lab/imap1.pem\nssl_alt_cert = <$ssl_other\n' > /etc/dovecot/conf.d/10-ssl.conf
printf 'ssl_server_cert_file = /etc/lab/imap2.pem\n' > /etc/dovecot/dovecot.conf
printf '<VirtualHost *:443>\n  ServerName www.web1.example:443\n  SSLCertificateFile "/etc/lab/web1.pem"\n</VirtualHost>\n' > /etc/httpd/conf.d/web.conf
printf '  sslcertificatefile /etc/lab/web2.pem\n  #SSLCertificateFile /etc/lab/unused.pem\n  SSLCertificateFile ${CERTS}/web.pem\n' > /etc/apache2/sites-enabled/web.conf
printf 'SSLCertificateFile /etc/lab/unused.pem\n' > /etc/httpd/conf.d/web.conf.bak
printf 'SSLCertificateFile /etc/lab/unused.pem\n' > /etc/apache2/sites-available/unused.conf
printf 'caddy1.example, https://www.caddy1.example {\n\ttls /etc/lab/caddy1.pem /etc/lab/caddy1.key\n}\ncaddy2.example {\n\ttls {$CADDY_CERT} {$CADDY_KEY}\n}\n' > /etc/caddy/Caddyfile

printf 'one\n' > /srv/dumps/old.sql
touch -d '2026-01-02 03:04:05' /srv/dumps/old.sql
printf 'three\n' > /srv/dumps/deep/new.sql
touch -d '2026-02-03 04:05:06' /srv/dumps/deep/new.sql
: > '/srv/two words/empty.sql'

if [ -d /etc/systemd/system ]; then
  cd /etc/systemd/system
  printf '[Unit]\nDescription=Broken by design\n[Service]\nType=oneshot\nExecStart=/bin/false\n' > broken.service
  printf '[Service]\nType=oneshot\nExecStart=/bin/true\n' > restic.service
  printf '[Timer]\nOnCalendar=*-*-* 03:04:05\nPersistent=yes\n[Install]\nWantedBy=timers.target\n' > restic.timer
  printf '[Timer]\nOnBootSec=50h\nUnit=restic.service\n[Install]\nWantedBy=timers.target\n' > later.timer
  # There is no terminal for these in a container, so they fail some time after the start.
  systemctl mask getty@tty1.service console-getty.service
  printf '[Service]\nExecStart=/bin/sleep 100000\n' > sleeper.service
  printf '[Socket]\nListenStream=8443\n[Install]\nWantedBy=sockets.target\n' > sleeper.socket
  systemctl enable restic.timer later.timer nginx sleeper.socket
  systemctl enable ssh 2> /dev/null || systemctl enable sshd
  printf '#!/bin/sh\nexec /sbin/init\n' > /start
else
  printf '#!/bin/sh\nmkdir -p /run/nginx\nnginx\nexec /usr/sbin/sshd -D -e\n' > /start
fi
chmod +x /start

mkdir -p /etc/cron.d /var/spool/cron
printf 'SECRET=very-secret-1\n7 5 * * 1 root TOKEN=very-secret-2 /usr/bin/true --password very-secret-3 | logger -t x\n8 5 * * 1 root mysqldump -pS3cret!very-secret-9 db\n9 5 * * 1 root curl -s https://x.example/{very-secret-10}\n' > /etc/cron.d/lab
if command -v crontab > /dev/null; then
  printf '@daily fetch -u me:very-secret-4 https://example.org\n' | crontab -
  printf '7 3 1 1 * "very-secret-5" x\n' | crontab -u ops -
fi
