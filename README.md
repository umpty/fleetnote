<img src=".github/logo.svg" width="72" height="72" alt="">

# fleetnote

One page about all your servers, read over SSH without installing anything on them.

Not released yet.

## Install and update

```sh
curl -fsSL https://raw.githubusercontent.com/umpty/install/main/install.sh | sh -s -- fleetnote
```

Run the same command again to update. With Homebrew: `brew install umpty/tap/fleetnote` and `brew upgrade`. It runs on Linux and macOS.

## Usage

```sh
fleetnote db1 web1
```

```
db1  AlmaLinux 9.9 (Chartreuse Bobcat), x86_64, up 6 minutes, as root
  notice        a restart is needed: kernel 5.14.0-741.38.1.el9_9.x86_64 is installed and 5.14.0-570.12.1.el9_6.x86_64 is running; dbus 1.12.20-10.el9_9.1.x86_64 was installed after the start and 7 other reasons
  changed       nothing since 2026-12-27 05:25 UTC
  support       until 2032-05-31
  updates       none waiting, list of 6 minutes ago
  restart       needed
  certificates  none seen
  jobs          1 scheduled job, no failed service
  disk          / 13% of 11 GiB, /boot 27% of 960 MiB, /boot/efi 4% of 200 MiB
  memory        2.3 GiB of 2.9 GiB left
  containers    2 running, 2 not, oldest image quay.io/prometheus/busybox:latest of 9 days ago
  ports         22/tcp sshd, 111/tcp rpcbind, 111/udp rpcbind; only local 323/udp chronyd
  users         root (1 key), ops (1 key)
  backup        none seen

web1  Alpine Linux v3.20, aarch64, docker container, as ops, without root
  fault         support ended on 2026-04-01
  changed       nothing since 2026-12-27 05:38 UTC
  support       until 2026-04-01
  updates       8 waiting, apk does not tell which are for security, list of 10 seconds ago
  restart       not known
  certificates  zz-last.example until 2026-12-30, other.example until 2027-01-01, shop.example until 2028-01-31
  jobs          3 scheduled jobs seen, failed services not known
  disk          / 52% of 205 GiB
  memory        5.3 GiB of 7.7 GiB left, swap 522 MiB of 1.0 GiB left
  containers    none seen
  ports         22/tcp, 443/tcp; only local 8080/tcp
  users         root (keys not known), ops (1 key), boss (group wheel, keys not known), ruled (keys not known), gone (keys not known)
  backup        none seen
  not read      restart: a container runs the kernel of its host
                failed services: neither systemd nor OpenRC runs here
                crontab of ops: it gave an error
                crontab of root, containers of podman of other users, programs behind some ports, keys of root, passwords and rules for sudo, settings of the SSH server, certificates in /etc/letsencrypt/live, certificate /etc/lab/other.pem: it needs root

2 servers, 1 with a fault, 1 with a notice
```

These two are test machines. The first report about a server has no line about changes. Later ones tell what is new:

```
  changed       8080/tcp listens on 0.0.0.0 instead of 127.0.0.1
  changed       job /usr/local/bin/sync, 5 4 * * *, root has other arguments
  changed       mallory may log in
  changed       mallory is an administrator by group sudo
  since         2026-12-27 01:25 UTC
```

A server is a name that `ssh` knows. Your configuration, agent, jump hosts and known host keys are used as they are, so what works with `ssh web1` works here. Nothing is asked: a key has to be in the agent or free of a password.

As one HTML page, or for programs:

```sh
fleetnote --html servers.html
fleetnote --json | jq -r '.servers[] | select(.restart.needed) | .name'
```

The page is one file. It loads nothing, runs nothing and is readable by you only. [docs/json.md](docs/json.md) describes the JSON.

Every Monday from cron, with a mail only when a server could not be read. cron has no SSH agent, so this takes a key without a password:

```
0 7 * * 1 "$HOME/.local/bin/fleetnote" --quiet --html "$HOME/servers.html"
```

`fleetnote --help` describes every option. The exit code says whether the servers were read, and not how they are: 0 for all of them, 3 when one is missing.

### What it reads

| | Where it comes from | Without root |
|---|---|---|
| End of support | The release of the system, and a table from [endoflife.date](https://endoflife.date) inside the program | |
| Updates | The lists of packages that the server has. They are not refreshed, and the report says how old they are | |
| Restart | The running kernel against the installed ones. On the Red Hat family also what was installed since the start | |
| Certificates | Files named in the settings of nginx, Apache, HAProxy, Caddy, Postfix and Dovecot, the store of certbot, and what ports 443, 465, 636, 853, 993, 995 and 8443 show | Those in closed files only when a port shows them |
| Jobs | Failed services and timers of systemd, failed services of OpenRC, crontabs, anacron, and the folders such as `cron.daily` | Not the crontabs of others |
| Containers | Docker when it runs, and the files of Podman, also in a storage that a user or a running container names | Docker for members of its group, Podman its own |
| Ports | The kernel | Not the programs of others, and some ports are not asked for a certificate |
| Users | Accounts with a login shell in the files of the server, their keys, groups, passwords, what the rules for sudo and the settings of OpenSSH come to for each of them | Not the keys, passwords and rules of others |
| Backup | Timers named after a backup program, and paths that you name | Not what is in closed folders |

What could not be read is named, and never counted as none. That goes for a part as well: a list of packages that is missing, a crontab that is closed, a port that gives no answer.

Not looked at: timers that a user runs with `systemctl --user`, `at` jobs, firewalls, file systems on the network, containers that neither Docker nor Podman made, rules of polkit, and the accounts of a directory such as LDAP. Named and not read are rules for `doas`, netgroups, keys that a program hands out, logins with Kerberos or signed keys, other SSH servers than OpenSSH, settings that hold for some addresses or ports only, keys in a path with a space, and settings of certificates with a variable in them.

The settings of nginx are tested with nginx running. Those of Apache, HAProxy, Caddy, Postfix and Dovecot are tested as files in the forms that their manuals show.

Compared with the last time are the release and the kernel, restarts, updates, certificates, failed services, jobs with their arguments and scripts with their contents, disks, containers with their image, ports with their addresses and programs, and users with their keys, the limits of these, their rights and their ways in over SSH. What a timer starts, and the settings of a container, are not compared.

Updates are read with apt, dnf, apk and pacman. Every other Linux is read without them. It is tested on Debian 11 to 13, Ubuntu 22.04 to 26.04, AlmaLinux 8 to 10, Rocky Linux 9, CentOS Stream 10, Fedora 44, Amazon Linux 2023, Alpine 3.20 to 3.25, Arch and openSUSE Leap 16.

### What it does on a server

It sends one shell script, which `fleetnote --show-script` prints. The script only reads. It writes no file, asks no mirror, never uses sudo, and leaves alone what would start by a question: Docker when it does not run, and a port where systemd, inetd or their kind wait to start a service. The lab compares every file, process and service of a server before and after a run.

A run can still leave something, or have to wait. The login is recorded like any other. The certificate check opens connections from the server to its own ports, which Postfix, Dovecot and HAProxy can write in their log. When one of these passes the connection on to a port where systemd waits, the service there starts, as it does for everybody who connects. As root, `rpm` touches its lock files where its database is closed to others. Where a file system over the network hangs, a question to it stays until it answers.

A server cannot do anything here either. Control characters, invisible ones and markup in its answers are shown as text. It gets 1 minute and 16 MiB, and whatever it answers, the report about the others is made.

### What it never shows

The arguments and variables of a job, because they often hold a password. Only the first program of a job is named, and "a command" when it is not certain which word that is. Descriptions of services are left out, and of the comment of a key only the first word is shown. Hashes of passwords and private keys do not leave the server. [docs/text.md](docs/text.md) lists every text from a server and what is done to it.

To see that arguments changed, a hash of them is stored, keyed with a secret on your machine. Somebody who gets the whole folder with both can guess a short password from it.

## Configuration

Write your servers in `~/.config/fleetnote/hosts`, on macOS in `~/Library/Application Support/fleetnote/hosts`, one on each line. Then `fleetnote` reads them all.

```
web1 site=www.example.org site=shop.example.org
db1 backup=/srv/dumps
ops@10.0.0.7
```

`site=` names a site whose certificate is asked for, which a proxy in a container needs. `backup=` names a file or folder, and the newest file in it counts as the last backup.

The last answer of each server is kept in `~/.local/state/fleetnote`, on macOS in `~/Library/Application Support/fleetnote`, readable by you only. The next report is compared with it. `--no-save` leaves it as it was.

## Development

```sh
make check
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). The ends of support come from [endoflife.date](https://endoflife.date).
