fleetnote() {
PATH=$PATH:/usr/local/sbin:/usr/sbin:/sbin:/usr/local/bin:/usr/bin:/bin
LC_ALL=C
TZ=UTC0
export PATH LC_ALL TZ

# The answer. Each part ends with the exit code of what wrote it and the most bytes that it may have.
section() { printf '\n%s= %s\n' "$mark" "$1"; }
item() { printf '\n%s> %s\n' "$mark" "$1"; }
ended() { printf '\n%s. %s %s\n' "$mark" "$1" "${2:-0}"; }

started=$(date +%s)
left() { [ $(($(date +%s) - started)) -lt "$1" ]; }

# A program from a snap makes a folder in the home of who starts it, so it counts as missing.
has() {
  found_at=$(command -v "$1" 2> /dev/null) || return 1
  case "$(readlink -f "$found_at")" in */snap | /snap/*) return 1 ;; esac
}

# within SECONDS COMMAND... ends a command that takes too long, and starts none when the time for everything is over.
if has timeout && timeout -k 1 1 true 2> /dev/null && [ "$(basename "$(readlink -f "$(command -v timeout)")")" != busybox ]; then
  within() {
    seconds=$1
    shift
    if left "$limit"; then timeout -k 2 "$seconds" "$@" < /dev/null 2> /dev/null; else return 126; fi
  }
else
  # The one of busybox leaves a process that holds the output open for a second.
  within() {
    seconds=$1
    shift
    left "$limit" || return 126
    "$@" < /dev/null 2> /dev/null &
    job=$!
    (
      exec > /dev/null 2>&1 3>&- 4>&-
      while sleep 1; do
        seconds=$((seconds - 1))
        if [ "$seconds" -eq 0 ]; then kill "$job"; elif [ "$seconds" -lt -1 ]; then kill -9 "$job"; fi
      done
    ) &
    guard=$!
    wait "$job" 2> /dev/null
    result=$?
    kill "$guard" 2> /dev/null
    wait "$guard" 2> /dev/null
    return "$result"
  }
fi

# ask NAME SECONDS BYTES COMMAND... answers with what a command writes.
ask() {
  item "$1"
  bytes=$3
  waiting=$2
  shift 3
  { code=$({ { within "$waiting" "$@"; echo "$?" >&3; } | head -c "$bytes" >&4; } 3>&1); } 4>&1
  ended "$code" "$bytes"
}

# keep SECONDS COMMAND... puts what a command writes in $kept and its exit code in $code.
keep() {
  waiting=$1
  shift
  kept=$(within "$waiting" "$@")
  code=$?
}

root=$(id -u)
newline='
'

# Everything that opens a file goes through this. Links are followed by hand: one that an ordinary user made leads
# root only to a file of that same user. The checks are made on the open file, so it cannot be exchanged after them.
# shellcheck disable=SC2016
reader='
path=$1 bytes=$2 root=$3 how=$4 whose=$5
at= rest=${path#/} theirs= hops=0
while [ -n "$rest" ]; do
  part=${rest%%/*}
  case "$rest" in */*) rest=${rest#*/} ;; *) rest= ;; esac
  case "$part" in
    "" | .) continue ;;
    ..) at=${at%/*}; continue ;;
  esac
  if [ -L "$at/$part" ]; then
    hops=$((hops + 1))
    [ "$hops" -le 20 ] || exit 45
    if [ "$root" -eq 0 ]; then
      who=$(stat -c %u "$at/$part")
      if [ "$who" != 0 ]; then
        [ -z "$theirs" ] || [ "$theirs" = "$who" ] || exit 45
        theirs=$who
      fi
    fi
    to=$(readlink "$at/$part") || exit 44
    case "$to" in /*) at= rest=${to#/}${rest:+/$rest} ;; *) rest=$to${rest:+/$rest} ;; esac
  else
    if [ ! -e "$at/$part" ]; then
      if [ -x "${at:-/}" ] || [ ! -d "${at:-/}" ]; then exit 46; else exit 44; fi
    fi
    at=$at/$part
  fi
done
[ -f "$at" ] || exit 43
[ -r "$at" ] || exit 44
exec 3< "$at" || exit 44
[ "$(stat -L -c %s /dev/fd/3)" -le "$bytes" ] || exit 52
if [ "$root" -eq 0 ]; then
  set -- $(stat -L -c "%u %h %f" /dev/fd/3)
  case "$3" in 8???) ;; *) exit 43 ;; esac
  [ -z "$theirs" ] || [ "$theirs" = "$1" ] || exit 45
  [ -z "$whose" ] || [ "$whose" = "$1" ] || exit 45
  above=$(stat -c %u "${at%/*}/")
  if [ "$above" != 0 ] && [ "$above" != "$1" ] && [ "$2" != 1 ]; then exit 45; fi
fi
if [ "$how" = sum ]; then
  head -c "$bytes" <&3 | sha256sum
else
  exec head -c "$bytes" <&3
fi
'

# A path below a mount on demand is left alone, because looking at it would mount it. So is one on a file system that
# hangs, as one over the network does when its server is gone. $why is the reason.
mounts=$(awk '{ print $2, $3 }' /proc/self/mounts 2> /dev/null)
case "$mounts" in *" autofs"* | *" nfs"* | *" cifs"* | *" smb3"* | *" ceph"* | *" 9p"* | *" fuse"* | *" glusterfs"*) distant=1 ;; *) distant= ;; esac
dead=
barred() {
  [ -n "$distant" ] || return 1
  # shellcheck disable=SC2016
  below=$(printf '%s\n' "$mounts" | awk -v path="$1/" '
    { mount = $1 == "/" ? "/" : $1 "/"; if (index(path, mount) == 1 && length(mount) >= best) { best = length(mount); found = $2 " " $1 } }
    END { print found }
  ')
  case "$below" in
    autofs*) why=47 ;;
    nfs* | cifs* | smb3* | ceph* | 9p* | fuse* | glusterfs*)
      why=51
      case "$dead" in *"|$below|"*) return 0 ;; esac
      within 3 ls -d "$1" > /dev/null
      case "$?" in
        124 | 137 | 143) dead="$dead|$below|" ;;
        126) why=126 ;;
        *) return 1 ;;
      esac
      ;;
    *) return 1 ;;
  esac
}

# open_file PATH BYTES text|sum [USER] writes a file, and only when it belongs to that user if one is given.
open_file() {
  if barred "$1"; then return "$why"; fi
  within 5 sh -c "$reader" fleetnote "$1" "$2" "$root" "$3" "${4:-}"
}

# file NAME PATH BYTES [USER] answers with a whole file, or with nothing when it is larger.
file() {
  item "$1"
  open_file "$2" "$3" text "${4:-}"
  code=$?
  ended "$code"
}

# active NAME reads from the control groups whether a service runs. Asking a socket or a bus could start one.
active() {
  for group in $(within 5 find /sys/fs/cgroup -maxdepth 6 -type d -name "$1"); do
    if [ -n "$(cat "$group/cgroup.procs" "$group"/*/cgroup.procs 2> /dev/null | head -n 1)" ]; then return 0; fi
  done
  return 1
}

# systemctl of root talks to the manager itself, and that of a user to the bus.
systemd=none
if [ -d /run/systemd/system ] && has systemctl; then
  if [ "$root" -eq 0 ] || active dbus.service || active dbus-broker.service; then systemd=yes; else systemd=bus; fi
fi

section login
printf '%s\n%s\n' "$root" "${LOGNAME:-$(id -un)}"
ended 0

section system
uname -s
uname -r
uname -v
uname -m
uname -n
ended 0
file release /etc/os-release 65536
file "release of the vendor" /usr/lib/os-release 65536
file debian /etc/debian_version 1024
item extended
if [ -f /etc/apt/sources.list.d/ubuntu-esm-infra.sources ] || [ -f /etc/apt/sources.list.d/ubuntu-esm-infra.list ]; then echo yes; fi
ended 0
item container
container=
if has systemd-detect-virt; then container=$(within 5 systemd-detect-virt --container); fi
if [ -z "$container" ] || [ "$container" = none ]; then
  # An old systemd does not know every kind.
  if [ -f /.dockerenv ]; then
    container=docker
  elif [ -f /run/.containerenv ]; then
    container=podman
  elif [ -f /run/systemd/container ]; then
    container=$(open_file /run/systemd/container 100 text)
  elif [ -f /run/host/container-manager ]; then
    container=$(open_file /run/host/container-manager 100 text)
  fi
fi
printf '%s\n' "$container"
ended 0

if [ "$(uname -s)" != Linux ]; then
  section end
  return
fi

section clock
date +%s
awk '$1 == "btime" { print $2 }' /proc/stat 2> /dev/null
ended 0
file uptime /proc/uptime 100
file boot /proc/sys/kernel/random/boot_id 100

section memory
awk '/^(MemTotal|MemFree|MemAvailable|Buffers|Cached|SwapTotal|SwapFree):/ { print $1, $2 }' /proc/meminfo 2> /dev/null
ended "$?"

section disks
ended 0
while read -r device mount kind options _; do
  case "$kind" in
    ext[234] | xfs | btrfs | zfs | f2fs | jfs | reiserfs | bcachefs | nilfs2 | vfat | exfat | ntfs | ntfs3 | fuseblk | overlay) ;;
    nfs | nfs4 | cifs | smb3 | ceph | glusterfs | 9p | fuse.sshfs | fuse.glusterfs | fuse.rclone)
      item "network $kind $options"
      printf '%s\n%s\n' "$device" "$mount"
      ended 0
      continue
      ;;
    *) continue ;;
  esac
  path=$(printf '%b.' "$(printf '%s' "$mount" | sed 's/\\\([0-7][0-7][0-7]\)/\\0\1/g')")
  path=${path%.}
  # A file can be mounted as well, as containers do with /etc/hosts.
  if within 5 test -f "$path"; then continue; fi
  item "local $kind $options"
  printf '%s\n%s\n' "$device" "$mount"
  within 5 stat -f -c '%S %b %f %a %c %d' "$path"
  ended "$?"
done < /proc/self/mounts

listening() {
  for table in tcp tcp6 udp udp6; do
    [ -e "/proc/net/$table" ] || continue
    awk -v kind="$table" 'FNR > 1 && ($4 == "0A" || $4 == "07" && $3 ~ /:0000$/) { print kind, $2, $8, $10 }' "/proc/net/$table" 2> /dev/null || return 1
  done
}

# holders LISTENING answers with the number of each socket, the process that holds it and the name of its program.
holders() {
  # shellcheck disable=SC2012
  ls -ln /proc/[0-9]*/fd 2> /dev/null | awk -v ports="$1" '
    BEGIN {
      count = split(ports, rows, "\n")
      for (row = 1; row <= count; row++) {
        split(rows[row], words, " ")
        wanted[words[4]] = 1
      }
    }
    /^\/proc\// { process = $0; gsub(/[^0-9]/, "", process) }
    match($0, /socket:\[[0-9]+\]/) {
      socket = substr($0, RSTART + 8, RLENGTH - 9)
      if (socket in wanted && !((process, socket) in seen)) {
        seen[process, socket] = 1
        print process, socket
      }
    }
  ' | while read -r process socket; do
    if read -r name < "/proc/$process/comm"; then printf '%s %s %s\n' "$socket" "$process" "$name"; fi
  done 2> /dev/null
}

section ports
ports=$(listening)
code=$?
printf '%s\n' "$ports"
ended "$code"
item programs
holders "$ports"
ended 0

# rpm and dnf write to their databases and lists when root asks them something, so nobody asks where that works.
modest=
if [ "$root" -eq 0 ] && has rpm && has setpriv; then
  modest='setpriv --reuid 65534 --regid 65534 --clear-groups --'
  # shellcheck disable=SC2086
  within 10 $modest rpm -q rpm > /dev/null || modest=
fi

section updates
ended 0
if has apt-cache && has dpkg-query; then
  # Without these settings it writes its caches again.
  quiet='-o Dir::Cache::pkgcache= -o Dir::Cache::srcpkgcache= -o Debug::NoLocking=1'
  lists=/var/lib/apt/lists
  # shellcheck disable=SC2086
  ask apt 20 1048576 apt-get $quiet --print-uris update
  # apt sets the time of the change of a list that it asked for, also when the answer was that it is the same. Others
  # can do that too, but the folder for parts tells when apt tried it last.
  # shellcheck disable=SC2016
  ask times 5 1048576 sh -c 'stat -c "%Y %n" "$1/partial"; stat -c "%Z %n" "$1"/*Release; true' fleetnote "$lists"
  ask files 5 1048576 ls "$lists"
  # shellcheck disable=SC2016
  ask offered 10 4194304 sh -c 'awk "NF == 3 && \$2 > 0 && \$3 ~ /(^|\\/)Packages\$/ && \$3 !~ /installer/ && !seen[FILENAME, \$3]++ { print FILENAME, \$3 }" "$1"/*Release; true' fleetnote "$lists"
  # shellcheck disable=SC2086
  keep 30 apt list --upgradable $quiet
  item names
  names=$(printf '%s\n' "$kept" | awk -F/ 'NF > 1 && !/^Listing/ { print $1 }' | sort -u)
  printf '%s\n' "$names"
  ended "$code"
  # shellcheck disable=SC2086
  if [ -n "$names" ]; then ask policy 30 8388608 apt-cache $quiet policy $names; fi
elif has dnf5; then
  # Without these settings it copies the cache to the home directory and writes a log.
  quiet='-q -C --setopt=build_cache=0 --setopt=cachedir=/var/cache/libdnf5 --setopt=logdir=/proc'
  # A file about a repository can be closed to others.
  who=$modest
  if [ -n "$(within 10 find /etc/dnf /etc/yum.repos.d /var/cache/libdnf5 \( -type d ! -perm -5 -o -type f ! -perm -4 \) | head -n 1)" ]; then who=; fi
  # shellcheck disable=SC2086
  ask dnf5 20 1048576 $who dnf5 $quiet repo list --json
  # Names that are made of an address have this sign in them.
  # shellcheck disable=SC2016
  ask addresses 5 1048576 sh -c 'awk "/^\\[/ { gsub(/[][]/, \"\"); id = \$1 } id ~ /_/ && /^baseurl[ \t]*=/ { sub(/^[^=]*=[ \t]*/, \"\"); print id, \$1 }" /etc/yum.repos.d/*.repo /etc/distro.repos.d/*.repo /usr/share/dnf5/repos.d/*.repo; true'
  # shellcheck disable=SC2016
  ask times 5 1048576 sh -c 'stat -c "%Y %n" /var/cache/libdnf5/*/repodata/*; true'
  # shellcheck disable=SC2086
  ask all 30 4194304 $who dnf5 $quiet check-upgrade --json
  # shellcheck disable=SC2086
  ask security 30 4194304 $who dnf5 $quiet check-upgrade --security --json
  # shellcheck disable=SC2086
  ask installed 20 4194304 $modest rpm -qa --qf '%{NAME} %{ARCH} %{EPOCHNUM}:%{VERSION}-%{RELEASE}\n'
elif has dnf; then
  python=/usr/libexec/platform-python
  [ -x "$python" ] || python=python3
  # The command itself writes logs and locks. Its library does not have to.
  ask dnf 40 4194304 "$python" -I -B -c '
import glob, os
import dnf, dnf.const, dnf.lock, dnf.rpm, dnf.yum.misc
class Lock:
    def __enter__(self): return self
    def __exit__(self, *_): return False
# The library writes to the database and to the lists that it reads, unless it has no right to.
if os.getuid() == 0:
    needed = []
    for place in ("/etc/dnf/*", "/etc/dnf/vars/*", "/etc/yum/vars/*", "/etc/yum.repos.d/*", "/var/lib/rpm/*", "/var/cache/dnf/*/repodata/*"):
        needed += [name for name in glob.glob(place) if os.path.isfile(name)]
    os.setgroups([]); os.setegid(65534); os.seteuid(65534)
    try:
        for name in needed: open(name, "rb").close()
    except OSError:
        os.seteuid(0); os.setegid(0)
dnf.const.LOG_HAWKEY = "null"
dnf.lock.build_metadata_lock = lambda *_, **__: Lock()
dnf.yum.misc.getCacheDir = lambda *_, **__: "/var/cache/dnf"
base = dnf.Base()
base.conf.read()
base.conf.logdir = "/dev"
base.conf.cachedir = "/var/cache/dnf"
base.conf.cacheonly = 1
base.conf.substitutions["releasever"] = dnf.rpm.detect_releasever("/")
base.conf.substitutions.update_from_etc("/")
base.read_all_repos()
wanted = [repo.id for repo in base.repos.iter_enabled()]
# The name of a repository can be made of its address, and the address tells which part of it is the server.
def origin(repo):
    named = str(getattr(repo, "name", "") or "")
    given = getattr(repo, "baseurl", None) or [""]
    address = given if isinstance(given, str) else given[0]
    return "made" if "config-manager" in named or "://" in named else "-", "".join(str(address).split()) or "-"
def primary(repo):
    try: return repo._repo.getMetadataPath("primary")
    except Exception: return ""
# One list that is missing would stop the reading of the others, unless a setting says to skip it.
for name in wanted: base.repos[name].skip_if_unavailable = True
base.fill_sack_from_repos_in_cache(load_system_repo=True)
for name in wanted:
    path = primary(base.repos[name]) if base.repos[name].enabled else ""
    if path and os.path.exists(path): print("list", name, int(os.stat(path).st_mtime))
    else: print("missing", name, *origin(base.repos[name]))
if any(repo._repo.getMetadataPath("updateinfo") for repo in base.repos.iter_enabled()): print("advisories")
query = base.sack.query().filterm(upgrades_by_priority=True).filterm(arch__neq=["src", "nosrc"])
urgent = set(str(package) for package in query.filter(advisory_type__eqg__gt__upgrade="security"))
urgent = set(name.rsplit("-", 2)[0] + "." + name.rsplit(".", 1)[1] for name in urgent)
installed = dict(((package.name, package.arch), package.evr) for package in base.sack.query().installed())
for package in query.latest():
    key = package.name + "." + package.arch
    print("package", key, installed.get((package.name, package.arch), "-"), package.evr, key in urgent)
print("whole")
'
elif has apk; then
  # shellcheck disable=SC2016
  ask apk 5 1048576 sh -c 'cat /etc/apk/repositories /etc/apk/repositories.d/*; true'
  # shellcheck disable=SC2016
  ask times 5 1048576 sh -c 'stat -L -c "%Y %n" /etc/apk/cache/APKINDEX.* /var/cache/apk/APKINDEX.*; true'
  # The names of lists that are missing are in its warnings.
  ask list 30 4194304 sh -c 'exec apk --no-network list -u 2>&1'
elif has pacman; then
  ask pacman 10 65536 pacman-conf --repo-list
  # shellcheck disable=SC2016
  ask times 5 1048576 sh -c 'stat -c "%Y %n" /var/lib/pacman/sync/*.db; true'
  ask list 30 4194304 pacman -Qu
fi

section restart
if [ -f /run/reboot-required ] || [ -f /var/run/reboot-required ]; then echo required; fi
ended 0
file packages /run/reboot-required.pkgs 65536
ask modules 5 65536 ls /lib/modules
if has dpkg-query; then
  # shellcheck disable=SC2016
  ask kernels 20 1048576 dpkg-query -W -f '${db:Status-Status} ${Package} ${Version}\n' 'linux-image-*'
fi
if has rpm; then
  # shellcheck disable=SC2086
  ask since 20 1048576 $modest rpm -q --qf '%{INSTALLTIME} %{NAME} %{VERSION}-%{RELEASE}.%{ARCH}\n' \
    kernel kernel-core kernel-rt kernel-rt-core kernel-default glibc systemd dbus dbus-daemon dbus-broker linux-firmware openssl-libs gnutls
fi

section jobs
printf '%s\n' "$systemd"
ended 0
if [ "$systemd" = yes ]; then
  keep 20 systemctl list-units --state=failed --plain --no-legend --no-pager --full
  item failed
  failed=$(printf '%s\n' "$kept" | awk '{ print $1 }')
  printf '%s\n' "$failed"
  ended "$code"
  set -f
  # shellcheck disable=SC2086
  if [ -n "$failed" ]; then ask "failed units" 20 4194304 systemctl show --no-pager -p Id,Result,StateChangeTimestamp -- $failed; fi
  keep 20 systemctl show --no-pager -p Id,ActiveState,Triggers,NextElapseUSecRealtime,NextElapseUSecMonotonic,LastTriggerUSec -- '*.timer'
  item timers
  printf '%s\n' "$kept"
  ended "$code"
  services=$(printf '%s\n' "$kept" | sed -n 's/^Triggers=//p')
  # shellcheck disable=SC2086
  if [ -n "$services" ]; then ask services 20 4194304 systemctl show --no-pager -p Id,Result,ExecMainStatus,ExecMainExitTimestamp -- $services; fi
  set +f
elif [ -d /run/openrc ]; then
  item openrc
  if [ -d /run/openrc/failed ]; then ls /run/openrc/failed; fi
  ended "$?"
fi
for table in /etc/crontab /etc/cron.d/*; do
  if [ -e "$table" ]; then file "table $table" "$table" 1048576; fi
done
if [ -d /etc/cron.d ] && { [ ! -r /etc/cron.d ] || [ ! -x /etc/cron.d ]; }; then
  item "tables /etc/cron.d"
  ended 44
fi
if [ -e /etc/anacrontab ]; then file anacron /etc/anacrontab 1048576; fi
closed=
# The table of a user who is not root can be closed to that user as well, and then only crontab shows it.
mine=
if [ "$root" -ne 0 ] && has crontab; then
  mine=$(id -un)
  ask own 5 1048576 sh -c 'exec crontab -l 2>&1'
fi
for folder in /var/spool/cron/crontabs /var/spool/cron/tabs /var/spool/cron /etc/crontabs; do
  [ -d "$folder" ] && [ ! -L "$folder" ] || continue
  if [ -r "$folder" ] && [ -x "$folder" ]; then
    for table in "$folder"/*; do
      # busybox leaves a note for its cron there.
      case "${table##*/}" in cron.update | "$mine") continue ;; esac
      if [ -e "$table" ] && [ ! -d "$table" ]; then file "user ${table##*/}" "$table" 1048576; fi
    done
  else
    closed=1
  fi
done
if [ -n "$closed" ]; then
  item crontabs
  ended 44
fi
for folder in /etc/cron.hourly /etc/cron.daily /etc/cron.weekly /etc/cron.monthly /etc/periodic/15min /etc/periodic/hourly /etc/periodic/daily /etc/periodic/weekly /etc/periodic/monthly; do
  [ -d "$folder" ] || continue
  if [ ! -r "$folder" ] || [ ! -x "$folder" ]; then
    item "folder $folder"
    ended 44
    continue
  fi
  for script in "$folder"/*; do
    if [ -f "$script" ] && [ -x "$script" ]; then
      item "script $script"
      open_file "$script" 16777216 sum
      ended "$?"
    fi
  done
done

section containers
ended 0
# Only the program itself can be asked. In its place podman has a script that starts podman.
genuine() { has docker && [ "$(head -c 4 "$(readlink -f "$(command -v docker)")" 2> /dev/null | tail -c 3)" = ELF ]; }
daemon=$(
  for process in /proc/[0-9]*; do
    if read -r name < "$process/comm"; then
      case "$name" in dockerd | rootlesskit) echo "$name $(stat -c %u "$process")" ;; esac
    fi
  done 2> /dev/null
)
case "$daemon" in *rootlesskit*) item "docker rootless"; ended 0 ;; esac
if [ -S /var/run/docker.sock ] || has docker || [ -n "$daemon" ]; then
  runs=
  case "$systemd:$daemon" in
    none:*"dockerd 0"*) runs=1 ;;
    none:*) ;;
    *) if active docker.service || active snap.docker.dockerd.service; then runs=1; fi ;;
  esac
  if [ -L /var/run/docker.sock ] && [ ! -d /var/lib/docker ]; then
    :
  elif [ -z "$runs" ]; then
    if genuine || [ -d /var/lib/docker ]; then
      item "docker stopped"
      ended 0
    fi
  elif [ ! -w /var/run/docker.sock ]; then
    item "docker closed"
    ended 44
  elif ! genuine; then
    item "docker missing"
    ended 0
  else
    program=$(command -v docker)
    moby() { within 20 "$program" --host unix:///var/run/docker.sock "$@"; }
    ids=$(moby ps -a -q --no-trunc)
    code=$?
    item docker
    # shellcheck disable=SC2086
    if [ "$code" -eq 0 ] && [ -n "$ids" ]; then
      moby inspect --type container --format \
        '{{.Name}}|{{.Config.Image}}|{{.Image}}|{{.State.Status}}|{{.State.StartedAt}}|{{if .State.Health}}{{.State.Health.Status}}{{end}}' $ids
      code=$?
    fi
    ended "$code"
    # shellcheck disable=SC2086
    if [ "$code" -eq 0 ] && [ -n "$ids" ]; then
      item "docker images"
      images=$(moby inspect --type container --format '{{.Image}}' $ids | sort -u)
      moby image inspect --format '{{.Id}}|{{.Created}}' $images
      ended "$?"
    fi
  fi
fi
# Others than docker use containerd too.
for process in /proc/[0-9]*; do
  if read -r name < "$process/comm" && [ "$name" = containerd-shim ]; then
    tr '\0' '\n' < "$process/cmdline" | awk 'before == "-namespace" && $0 != "moby" && $0 ~ /^[a-zA-Z0-9._-]+$/ { print } { before = $0 }'
  fi
done 2> /dev/null | sort -u | while read -r space; do
  item "containerd $space"
  ended 0
done
# podman cannot be asked without a trace: it makes locks, databases and a process that stays. Its files tell the same.
# storage OWNER NUMBER FOLDER RUNNING... reads one storage. The last folders hold what does not outlive a restart.
visited='|'
storage() {
  owner=$1
  number=$2
  store=$3
  shift 3
  case "$visited" in *"|$owner $store|"*) return ;; esac
  visited="$visited$owner $store|"
  if barred "$store"; then
    item "podman $owner $store"
    ended "$why"
    return
  fi
  # A user can name any folder, and gets to see only files that belong to the same user.
  whose=
  if [ "$number" != 0 ]; then whose=$number; fi
  for driver in overlay vfs btrfs zfs; do
    folder=$store/$driver-containers
    for run in "$@"; do
      if [ "$run" != - ] && [ -d "$run/$driver-containers" ]; then
        file "volatile $owner $folder" "$run/$driver-containers/volatile-containers.json" 16777216 "$whose"
      fi
    done
    [ -d "$folder" ] || continue
    file "podman $owner $folder" "$folder/containers.json" 16777216 "$whose"
    file "volatile $owner $folder" "$folder/volatile-containers.json" 16777216 "$whose"
    file "images $owner $folder" "$store/$driver-images/images.json" 16777216 "$whose"
    # Its place depends on the version.
    for each in $running; do
      for run in "$@" "$store"; do
        for health in "$run/$driver-containers/$each/healthcheck.log" "$run/$driver-containers/$each/userdata/healthcheck.log"; do
          if [ -f "$health" ]; then
            file "health $folder/$each" "$health" 1048576 "$whose"
            break 2
          fi
        done
      done
    done
  done
}
# configured KEY FILE [USER] reads the last value of a setting of the storage.
configured() {
  open_file "$2" 1048576 text "${3:-}" | sed -n "s/^[ \t]*$1[ \t]*=[ \t]*[\"']\([^\"']*\)[\"'].*/\1/p" | tail -n 1
}
# general KEY reads a setting of the storage that holds for everybody.
general() {
  for settings in /etc/containers/storage.conf.d/*.conf /etc/containers/storage.conf /usr/share/containers/storage.conf; do
    [ -f "$settings" ] || continue
    value=$(configured "$1" "$settings")
    if [ -n "$value" ]; then
      printf '%s\n' "$value"
      return
    fi
  done
}
# Beside each container that runs stands a conmon, and its command names the storage.
monitors=$(
  for process in /proc/[0-9]*; do
    if read -r name < "$process/comm" && [ "$name" = conmon ]; then
      printf '%s ' "$(stat -c %u "$process")"
      awk '{ sub(/^.*\) /, ""); printf "%s ", $20 }' "$process/stat"
      tr '\0' '\n' < "$process/cmdline" | awk '
        before == "-c" && id == "" { id = $0 }
        before == "--exit-command-arg" {
          if (option == "--root") store = $0
          if (option == "--runroot") run = $0
          option = $0
        }
        { before = $0 }
        END {
          if (id !~ /^[0-9a-f]+$/ || length(id) != 64) id = "-"
          if (store !~ /^\/[^ \t]*$/) store = "-"
          if (run !~ /^\/[^ \t]*$/) run = "-"
          print id, store, run
        }
      '
    fi
  done 2> /dev/null
)
item conmon
printf '%s\n' "$monitors"
ended 0
running=$(printf '%s\n' "$monitors" | awk '$3 != "-" { print $3 }')
shared=$(general graphroot)
shared=${shared:-/var/lib/containers/storage}
passing=$(general runroot)
if [ -d "$shared" ] && [ -x "$shared" ]; then
  storage root 0 "$shared" "${passing:-/run/containers/storage}"
elif [ -d "$shared" ] || { [ -d "${shared%/*}" ] && [ ! -x "${shared%/*}" ]; }; then
  item "podman root $shared"
  ended 44
fi
set -f
for place in $(printf '%s\n' "$monitors" | awk '$4 != "-" { print $1 "|" $4 "|" $5 }' | sort -u); do
  number=${place%%"|"*}
  run=${place##*"|"}
  store=${place#*"|"}
  # An ordinary user is told once that the containers of others are closed.
  [ "$root" -eq 0 ] || [ "$root" = "$number" ] || continue
  owner=$(awk -F: -v number="$number" '$3 == number { print $1; exit }' /etc/passwd)
  storage "${owner:-$number}" "$number" "${store%"|"*}" "$run"
done
set +f

section users
ended 0
# What stands beside the name of a user can be anything, and stays on the server.
users=$(open_file /etc/passwd 4194304 text)
code=$?
users=$(printf '%s\n' "$users" | awk 'BEGIN { FS = OFS = ":" } NF == 7 { $5 = "" } { print }')
item passwd
printf '%s\n' "$users"
ended "$code"
file group /etc/group 4194304
file nsswitch /etc/nsswitch.conf 65536
# The Red Hat family names it in that file also where nobody uses it.
if ! has sssd || { [ "$root" -eq 0 ] && [ -z "$(ls /etc/sssd/sssd.conf /etc/sssd/conf.d/*.conf 2> /dev/null)" ]; }; then
  item "no sssd"
  ended 0
fi
# Whoever may write to the socket of docker can become root. The settings can give it another group than the one named
# docker. While it is there, only the group that it has counts.
if [ -S /var/run/docker.sock ]; then
  item "docker group"
  stat -L -c '%A %g' /var/run/docker.sock | awk 'substr($1, 6, 1) == "w" { print $2 }'
  ended 0
elif has dockerd || [ -d /etc/docker ] || [ -d /var/snap/docker ]; then
  item "docker group"
  worst=0
  for one in /etc/docker/daemon.json /var/snap/docker/current/config/daemon.json; do
    if barred "$one"; then
      worst=$why
      continue
    fi
    [ -e "$one" ] || continue
    text=$(open_file "$one" 1048576 text)
    code=$?
    [ "$code" -eq 0 ] || worst=$code
    printf '%s\n' "$text" | tr '\n' ' ' | sed -n 's/.*"group"[ \t]*:[ \t]*"\([^"]*\)".*/\1/p'
  done
  if [ "$systemd" = yes ]; then
    within 5 systemctl show --no-pager -p SocketGroup docker.socket | sed -n 's/^SocketGroup=//p'
    within 5 systemctl show --no-pager -p ExecStart docker.service |
      sed -n -e 's/.* --group[= ]\([^ ;]*\).*/\1/p' -e 's/.* -G[= ]*\([^ ;]*\).*/\1/p'
  fi
  ended "$worst"
fi
if [ "$root" -eq 0 ]; then
  item passwords
  # A hash never leaves the server.
  awk -F: '{ print $1 ":" ($2 == "" ? "none" : $2 ~ /^!/ ? "barred" : $2 ~ /^[$_]/ || length($2) == 13 ? "set" : "locked") ":" $8 }' /etc/shadow 2> /dev/null
  ended "$?"
  if [ -e /etc/doas.conf ] || [ -d /etc/doas.d ]; then
    item doas
    ended 0
  fi
  rules=
  # The one that is written in Rust has a file of its own when somebody made it.
  case "$(readlink -f "$(command -v sudo)")" in */cargo/*) own=/etc/sudoers-rs ;; *) own= ;; esac
  elsewhere=
  if [ -f /etc/sudo.conf ]; then
    elsewhere=$(open_file /etc/sudo.conf 1048576 text | sed -n 's/^[ \t]*Plugin[ \t].*sudoers_file=\(\/[^ \t]*\).*/\1/p' | head -n 1)
  fi
  for one in $elsewhere $own /etc/sudoers /usr/etc/sudoers; do
    if [ -z "$rules" ] && [ -e "$one" ]; then rules=$one; fi
  done
  converter=cvtsudoers
  has "$converter" || converter=cvtsudoers.ws
  if [ -n "$rules" ] && has "$converter"; then
    # It resolves names for others itself with -e, but some versions leave out those that they do not know.
    # A setting for a user and one for whom the user becomes look the same in the answer, so they are asked apart.
    ask sudoers 10 4194304 "$converter" -f json -d global,host,user,command "$rules"
    ask "sudoers become" 10 1048576 "$converter" -f json -d runas -s aliases,privileges "$rules"
    ask addresses 5 1048576 ip -o addr show up
  elif [ -n "$rules" ] || has sudo; then
    item sudoers
    ended 127
  fi
  if has sshd; then
    # It starts itself again, and needs its full path for that.
    server=$(command -v sshd)
    # Settings can depend on the address and the port that a login comes to. These are the ones of this login.
    # shellcheck disable=SC2086
    set -- $SSH_CONNECTION
    case "${3:-}" in "" | *[!0-9A-Fa-f.:]*) here=laddr=192.0.2.2 ;; *) here=laddr=$3 ;; esac
    case "${4:-}" in "" | *[!0-9]*) here=$here,lport=22 ;; *) here=$here,lport=$4 ;; esac
    keep 5 "$server" -T
    [ "$code" -eq 0 ] || keep 5 "$server" -T -C "$here"
    [ "$code" -eq 0 ] || keep 5 "$server" -T -C "user=root,host=client.invalid,addr=192.0.2.1,$here"
    item sshd
    printf '%s\n' "$kept"
    ended "$code"
    pending=/etc/ssh/sshd_config
    [ -e "$pending" ] || pending=/usr/etc/ssh/sshd_config
    seen='|'
    count=0
    while [ -n "$pending" ]; do
      one=${pending%%"$newline"*}
      case "$pending" in *"$newline"*) pending=${pending#*"$newline"} ;; *) pending= ;; esac
      case "$seen" in *"|$one|"*) continue ;; esac
      seen="$seen$one|"
      count=$((count + 1))
      item "sshd settings $one"
      if [ "$count" -gt 100 ]; then
        ended 52
        break
      fi
      text=$(open_file "$one" 1048576 text)
      code=$?
      printf '%s\n' "$text"
      ended "$code"
      # A relative path begins in /etc/ssh, and a pattern stands for every file that it fits.
      for one in $(printf '%s\n' "$text" | awk 'tolower($0) ~ /^[ \t]*include[ \t=]/ {
        gsub(/["=]/, " ")
        for (i = 2; i <= NF && $i !~ /^#/; i++) print $i ~ /^\// ? $i : "/etc/ssh/" $i
      }'); do
        if [ -e "$one" ]; then pending=$one${pending:+$newline$pending}; fi
      done
    done
  fi
  # PAM can take an empty password or refuse it, and can ask for more than a password.
  item pam
  pending=sshd
  seen=' '
  while [ -n "$pending" ]; do
    one=${pending%% *}
    pending=${pending#"$one"}
    pending=${pending# }
    case "$seen" in *" $one "*) continue ;; esac
    seen="$seen$one "
    for path in "/etc/pam.d/$one" "/usr/etc/pam.d/$one" "/usr/lib/pam.d/$one"; do
      if [ -e "$path" ]; then break; fi
    done
    text=$(open_file "$path" 65536 text | awk '
      { sub(/#.*/, ""); sub(/^-/, "") }
      $1 == "@include" && $2 ~ /^[A-Za-z0-9._-]+$/ { print "include " $2 }
      ($2 == "include" || $2 == "substack") && $3 ~ /^[A-Za-z0-9._-]+$/ { print "include " $3 }
      $1 == "auth" && /pam_unix\.so/ && /[ \t]nullok([ \t]|$)/ { print "nullok" }
      $1 ~ /^(auth|account)$/ && match($0, /pam_(access|listfile|time|google_authenticator|duo|oath|radius_auth|yubico|u2f|tacplus)\.so/) {
        print "module " substr($0, RSTART, RLENGTH - 3)
      }
    ')
    printf '%s\n' "$text" | sed '/^include /d'
    for one in $(printf '%s\n' "$text" | sed -n 's/^include //p'); do pending="$pending${pending:+ }$one"; done
  done | sort -u
  ended 0
  # Another server for logins, or other settings on the command line, are not in these files.
  item "other logins"
  for process in /proc/[0-9]*; do
    if read -r name < "$process/comm"; then
      case "$name" in
        dropbear | tinysshd) echo "program $name" ;;
        sshd)
          tr '\0' ' ' < "$process/cmdline" | awk '
            $1 == "sshd:" && !/\[listener\]/ { next }
            {
              for (i = 1; i <= NF; i++) {
                if ($i ~ /^-f/) { file = $i == "-f" ? $(i + 1) : substr($i, 3); if (file != "/etc/ssh/sshd_config") print "file " file }
                if ($i ~ /^-o/) {
                  option = $i == "-o" ? $(i + 1) : substr($i, 3)
                  sub(/=.*/, "", option)
                  if (tolower(option) !~ /^(ciphers|macs|.*algorithms|.*keytypes)$/ && option ~ /^[A-Za-z]+$/) print "option " option
                }
              }
            }
          '
          ;;
      esac
    fi
  done 2> /dev/null | sort -u
  ended 0
  if [ -e /etc/krb5.keytab ]; then
    item keytab
    ended 0
  fi
fi
# Thousands of users may not take the time of everything else.
until=$(($(date +%s) - started + 15))
printf '%s\n' "$users" | while IFS=: read -r name _ id _ _ home shell; do
  case "$name" in "" | [-+#]*) continue ;; esac
  case "$shell" in */nologin | */false | */sync | */shutdown | */halt) login= ;; *) login=1 ;; esac
  near=
  if ! barred "$home"; then near=1; fi
  if [ -n "$near" ] && { [ "$root" -eq 0 ] || [ "$id" = "$root" ]; } && [ "$home" != / ]; then
    settings=$home/.config/containers/storage.conf
    store=
    run=
    state=0
    if [ -e "$settings" ]; then
      text=$(open_file "$settings" 1048576 text "$id")
      state=$?
      store=$(configured graphroot "$settings" "$id")
      run=$(configured runroot "$settings" "$id")
    fi
    if [ "$state" -ne 0 ]; then
      item "podman $name $settings"
      ended "$state"
    fi
    if [ "$id" != 0 ]; then
      if [ -z "$store" ]; then store=$(general rootless_storage_path); fi
      store=$(printf '%s\n' "${store:-$home/.local/share/containers/storage}" | awk -v name="$name" -v id="$id" -v home="$home" '
        { gsub(/[$][{]?HOME[}]?/, home); gsub(/[$][{]?UID[}]?/, id); gsub(/[$][{]?USER[}]?/, name); sub(/^~/, home); print }
      ')
      case "$store" in
        *'$'* | [!/]*)
          item "podman $name $store"
          ended 53
          ;;
        *) storage "$name" "$id" "$store" "${run:--}" "/run/user/$id/containers" "/tmp/storage-run-$id/containers" "/tmp/containers-user-$id/containers" ;;
      esac
    elif [ -n "$store" ]; then
      storage "$name" 0 "$store" "${run:--}"
    fi
  fi
  [ -n "$login" ] || continue
  if ! left "$limit"; then
    item "keys $name"
    ended 126
    continue
  fi
  places=$home/.ssh/authorized_keys$newline$home/.ssh/authorized_keys2
  if [ "$root" -ne 0 ] || ! has sshd; then
    :
  elif left "$until"; then
    keep 5 "$server" -T -C "user=$name,host=client.invalid,addr=192.0.2.1,$here"
    item "sshd $name"
    printf '%s\n' "$kept"
    ended "$code"
    if [ "$code" -eq 0 ] && [ -n "$kept" ]; then
      places=$(printf '%s\n' "$kept" | awk -v name="$name" -v id="$id" -v home="$home" '
        tolower($1) == "authorizedkeysfile" {
          for (i = 2; i <= NF; i++) {
            if ($i == "none") continue
            path = ""
            text = $i
            while ((at = index(text, "%")) > 0) {
              sign = substr(text, at + 1, 1)
              path = path substr(text, 1, at - 1) (sign == "h" ? home : sign == "u" ? name : sign == "U" ? id : sign == "%" ? "%" : "%" sign)
              text = substr(text, at + 2)
            }
            path = path text
            print path ~ /^\// ? path : home "/" path
          }
        }
      ')
    fi
  else
    item "sshd $name"
    ended 126
  fi
  if [ -z "$places" ]; then
    item "keys $name"
    ended 46
  fi
  printf '%s\n' "$places" | while IFS= read -r place; do
    [ -n "$place" ] || continue
    # Most users have none, and this saves the time of a look at each file.
    case "$place" in
      "$home"/.ssh/*)
        if [ -n "$near" ] && [ -d "$home" ] && [ -x "$home" ] && [ ! -e "$home/.ssh" ] && [ ! -L "$home/.ssh" ]; then
          item "keys $name"
          ended 46
          continue
        fi
        ;;
    esac
    file "keys $name" "$place" 4194304
  done
done

section certificates
ended 0
configs=
for folder in /etc/nginx /etc/apache2 /etc/httpd /etc/haproxy /etc/caddy /etc/dovecot /etc/postfix/main.cf /etc/postfix/master.cf /etc/letsencrypt/live; do
  if [ -e "$folder" ]; then
    if [ -r "$folder" ] && { [ ! -d "$folder" ] || [ -x "$folder" ]; }; then
      configs="$configs $folder"
    else
      item "folder $folder"
      ended 44
    fi
  fi
done
if [ -d /etc/letsencrypt ] && [ ! -x /etc/letsencrypt ]; then
  item "folder /etc/letsencrypt"
  ended 44
fi
found=
if [ -n "$configs" ]; then
  # shellcheck disable=SC2086
  keep 10 find -L $configs -maxdepth 10 \( -name 'sites-available*' -o -name '*-available' \) -prune -o \
    -type f ! -name '*.pem' ! -name '*.key' ! -name '*.crt' \
    ! -name '*~' ! -name '*.bak' ! -name '*.old' ! -name '*.orig' ! -name '*.save' ! -name '*.disabled' ! -name '*.dpkg-*' ! -name '*.rpm*' ! -name '*.sw?' -print
  item search
  ended "$code"
  found=$(
    printf '%s\n' "$kept" | while IFS= read -r path; do
      [ -n "$path" ] || continue
      printf '\n%s%s\n' "$mark" "$path"
      open_file "$path" 2097152 text
      printf '\n%s! %s %s\n' "$mark" "$?" "$path"
    done | awk -v mark="$mark" '
      # A path is a plain one, or it is named as not read. Only the kind of an address is shown, because the rest of it
      # can hold a password for a key.
      function place(path, base) {
        gsub(/["\047<,]/, "", path)
        if (path == "") return
        if (path ~ /^[A-Za-z][A-Za-z0-9+.-]*:/) { if (path !~ /^[a-z]+:\/[A-Za-z0-9_.\/-]+$/) sub(/:.*/, ":", path); vague(path) }
        else if (path ~ /[$%{}*]/ || path !~ /^\// && base == "") vague(path)
        else say("file " (path ~ /^\// ? "" : base "/") path)
      }
      function vague(path) { say("vague " (path ~ /^[A-Za-z0-9_.\/$%:*@+-]+$/ ? path : "-")) }
      # A snippet of nginx counts only when a setting includes it.
      function say(text) {
        if (source ~ /^\/etc\/nginx\/snippets\//) snippets[source] = snippets[source] text "\n"
        else print text
      }
      function names(from, to, word) {
        for (; from <= to; from++) {
          word = tolower(words[from])
          gsub(/["\047,]/, "", word)
          sub(/^https?:\/\//, "", word)
          sub(/:[0-9]+$/, "", word)
          if (word ~ /^[a-z0-9][a-z0-9.-]*\.[a-z0-9-]*[a-z][a-z0-9-]*$/) say("name " word)
        }
      }
      function include(path, name) {
        gsub(/["\047]/, "", path)
        name = path
        sub(/.*\//, "", name)
        if (path ~ /[$%]/ || path ~ /-available\//) print "outside " path
        else if (path ~ /snippets\//) included[name] = 1
        else if (path ~ /^\// && path !~ /^\/etc\/(nginx|apache2|httpd|haproxy|caddy|dovecot|letsencrypt)\// && path !~ /^\/(usr|etc)\/(share|lib)/) print "outside " path
      }
      # Every way to write a variable becomes $NAME, so that its braces end no setting.
      function variables(text) {
        while (match(text, /[$][{][^{}]*[}]/)) text = substr(text, 1, RSTART) substr(text, RSTART + 2, RLENGTH - 3) substr(text, RSTART + RLENGTH)
        while (match(text, /[{][$][^{}]*[}]/)) text = substr(text, 1, RSTART - 1) substr(text, RSTART + 1, RLENGTH - 2) substr(text, RSTART + RLENGTH)
        while (match(text, /[{]env[.][^{}]*[}]/)) text = substr(text, 1, RSTART - 1) "$" substr(text, RSTART + 1, RLENGTH - 2) substr(text, RSTART + RLENGTH)
        return text
      }
      # postfix has its settings in one file, and those of one service on the line of that service in another.
      function postfix(text, count, at, value) {
        gsub(/=/, " = ", text)
        gsub(/[{},]/, " ", text)
        count = split(text, words, /[ \t]+/)
        for (at = 1; at < count; at++) {
          if (tolower(words[at]) !~ /^(smtpd_tls_(cert|eccert|dcert)_file|smtpd_tls_chain_files|tls_server_sni_maps)$/ || words[at + 1] != "=") continue
          for (value = at + 2; value <= count && words[value] != "-o"; value++) if (words[value] != "none") place(words[value], "")
        }
      }
      function setting(text, count, first, word, value, w) {
        gsub(/=/, " = ", text)
        count = split(text, words, /[ \t{]+/)
        first = words[1] == "" ? 2 : 1
        word = tolower(words[first])
        value = words[first + 1]
        if (word == "ssl_certificate") place(value, "/etc/nginx")
        else if (word == "sslcertificatefile" || word == "mdcertificatefile") place(value, source ~ /httpd/ ? "/etc/httpd" : "/etc/apache2")
        else if (word == "ssl_server_cert_file") place(words[first + 2], "")
        else if (word == "ssl_cert" || word == "ssl_alt_cert") {
          # Without this sign the certificate itself stands here.
          value = words[first + 2] == "<" ? "<" words[first + 3] : words[first + 2]
          if (value ~ /^["\047]?</) place(value, ""); else if (value != "") vague("-")
        }
        else if (word == "crt-base") base = value
        else if (word == "bind" || word == "load" && source ~ /haproxy/ || word == "ssl-f-use") {
          for (w = first; w < count; w++) {
            if (words[w] == "crt") place(words[w + 1], base == "" ? "/etc/haproxy" : base)
            if (words[w] == "crt-list") print "list " words[w + 1]
          }
        }
        else if (word == "tls" && source ~ /caddy/) { if (value ~ /^["\047]?(\/|[$])/ || value ~ /\//) place(value, "/etc/caddy") }
        else if (word == "load" && source ~ /caddy/) { for (w = first + 1; w <= count; w++) place(words[w], "/etc/caddy") }
        else if (word == "server_name" || word == "servername" || word == "serveralias") names(first + 1, count)
        else if (word == "include" || word == "includeoptional" || word == "!include" || word == "!include_try" || word == "import" && value ~ /\//) include(words[first + 1] == "=" ? words[first + 2] : value)
      }
      function finish() {
        if (source ~ /^\/etc\/postfix\//) postfix(variables(rest))
        else if (rest != "") setting(variables(rest))
        rest = ""
      }
      index($0, mark "!") == 1 {
        finish()
        split($0, words, " ")
        if (words[2] != 0) print "closed " words[2] " " substr($0, length(mark) + length(words[2]) + 4)
        next
      }
      index($0, mark) == 1 { source = substr($0, length(mark) + 1); next }
      # A setting of nginx goes on until its semicolon.
      source ~ /^\/etc\/nginx\// {
        line = variables($0)
        sub(/^#.*/, "", line)
        sub(/[ \t;{}]#.*/, " ", line)
        while (match(line, /"[^"{};]*[{};][^"]*"|\047[^\047{};]*[{};][^\047]*\047/)) {
          value = substr(line, RSTART, RLENGTH)
          gsub(/[{};]/, "%", value)
          line = substr(line, 1, RSTART - 1) value substr(line, RSTART + RLENGTH)
        }
        rest = variables(rest " " line)
        while (match(rest, /[;{}]/)) {
          setting(substr(rest, 1, RSTART - 1))
          rest = substr(rest, RSTART + 1)
        }
        if (length(rest) > 100000) { rest = ""; vague("-") }
        next
      }
      /^[ \t]*#/ { next }
      # One of postfix goes on in lines that begin with a space.
      source ~ /^\/etc\/postfix\// {
        if ($0 !~ /^[ \t]/) finish()
        if (length(rest) < 100000) rest = rest " " $0
        next
      }
      {
        if (source ~ /[Cc]addyfile/ && /^[^ \t].*[{][ \t]*$/) names(1, split($0, words, /[ \t{]+/))
        rest = rest $0
        if (rest ~ /\\$/ && length(rest) < 100000) { sub(/\\$/, " ", rest); next }
        finish()
      }
      END {
        finish()
        for (source in snippets) {
          name = source
          sub(/.*\//, "", name)
          if (name in included || "*.conf" in included || "*" in included) printf "%s", snippets[source]
        }
        if (base != "") print "base " base
        print "parsed"
      }
    '
    for path in /etc/letsencrypt/live/*/cert.pem; do
      if [ -e "$path" ]; then printf 'kept %s\n' "$path"; fi
    done
  )
  # HAProxy can have its certificates in a list, with one on each line.
  base=$(printf '%s\n' "$found" | sed -n 's/^base //p' | tail -n 1)
  listed=$(
    printf '%s\n' "$found" | sed -n 's/^list //p' | sort -u | while IFS= read -r path; do
      text=$(open_file "$path" 1048576 text)
      code=$?
      if [ "$code" -ne 0 ]; then printf 'closed %s %s\n' "$code" "$path"; fi
      printf '%s\n' "$text" | awk -v base="${base:-/etc/haproxy}" '
        NF == 0 || /^[ \t]*#/ { next }
        $1 !~ /^[A-Za-z0-9_.\/@+-]+$/ { print "vague -"; next }
        { print "file " ($1 ~ /^\// ? "" : base "/") $1 }
      '
    done
  )
  found=$found$newline$listed
  item settings
  printf '%s\n' "$found" | sed -n '/^closed /p; /^outside /p; /^vague /p; /^parsed$/p' | sort -u
  ended 0
fi

pem() {
  item "$2 $1"
  # Only the first certificate, and never a line of a key that stands in the same file.
  { code=$({ { open_file "$1" 1048576 text; echo "$?" >&3; } | awk '
    /^-----BEGIN CERTIFICATE-----/ && !done { on = 1; next }
    /^-----/ { if (on) done = 1; on = 0; next }
    on
  ' >&4; } 3>&1); } 4>&1
  ended "$code"
}
printf '%s\n' "$found" | sort -u | while read -r kind path; do
  case "$kind" in file | kept) ;; *) continue ;; esac
  if ! left "$limit"; then
    item "$kind $path"
    ended 126
  elif ! barred "$path" && [ -d "$path" ]; then
    if [ ! -r "$path" ] || [ ! -x "$path" ]; then
      item "folder $path"
      ended 44
      continue
    fi
    for one in "$path"/*; do
      if [ -f "$one" ]; then pem "$one" "$kind"; fi
    done
  else
    pem "$path" "$kind"
  fi
done

section backups
ended 0
backup() {
  item "path $1"
  if barred "$1"; then
    ended "$why"
    return
  fi
  if [ ! -e "$1" ]; then
    parent=$(dirname "$1")
    while [ ! -e "$parent" ]; do parent=$(dirname "$parent"); done
    if [ -x "$parent" ]; then ended 46; else ended 44; fi
    return
  fi
  keep 20 find -H "$1" -type f -exec stat -c '%Y %s' {} +
  printf '%s\n' "$kept" | awk 'NF == 2 { count++; if ($1 >= last) { last = $1; size = $2 } } END { if (count) print last, size, count }'
  ended "$code"
}
each_backup

section still
now=$(listening)
code=$?
printf '%s\n' "$now"
ended "$code"

# Last, because a program that listens and does not answer takes time. What is not asked in that time is named.
section shown
ended 0
addresses=$(printf '%s\n' "$now" | awk '
  function byte(at) { return index("123456789ABCDEF", substr(address, at, 1)) * 16 + index("123456789ABCDEF", substr(address, at + 1, 1)) }
  BEGIN { split("01BB 443 01D1 465 027C 636 0355 853 03E1 993 03E3 995 20FB 8443", known, " "); for (i = 1; i < 15; i += 2) number[known[i]] = known[i + 1] }
  /^tcp/ {
    port = $2
    address = $2
    sub(/.*:/, "", port)
    sub(/:.*/, "", address)
    if (!(port in number)) next
    if (address ~ /^0+$/ || address == "0100007F") host = "127.0.0.1"
    else if (address == "00000000000000000000000001000000") host = "[::1]"
    else if (length(address) == 8) host = byte(7) "." byte(5) "." byte(3) "." byte(1)
    else if (address ~ /^0000000000000000FFFF0000/) { address = substr(address, 25); host = byte(7) "." byte(5) "." byte(3) "." byte(1) }
    else if (address ~ /^....80FE/) host = "other"
    else {
      host = "["
      for (word = 0; word < 4; word++) {
        part = substr(address, word * 8 + 1, 8)
        host = host (word ? ":" : "") substr(part, 7, 2) substr(part, 5, 2) ":" substr(part, 3, 2) substr(part, 1, 2)
      }
      host = host "]"
    }
    print number[port], host, $3, $4
  }' | sort -u)
if [ -n "$addresses" ]; then
  # A connection to a port that systemd or inetd holds would start the service behind it. Who holds a port is looked up
  # again, because a service can have stopped since the start. An ordinary user sees that of the own programs only. For
  # the others the group that the kernel keeps with a socket tells it, and where there is none the owner of the port.
  own=$(readlink /proc/self/ns/net)
  starters=$(
    for process in /proc/[0-9]*; do
      read -r name < "$process/comm" || continue
      case "$process:$name" in
        /proc/1:systemd) continue ;;
        *:systemd | *:systemd-socket-* | *:inetd | *:xinetd | *:busybox | *:tcpsvd | *:tcpserver | *:s6-tcpserver* | *:socat | *:ncat | *:nc) ;;
        *) continue ;;
      esac
      group=$(sed -n 's/^0:://p' "$process/cgroup")
      if space=$(readlink "$process/ns/net"); then
        if [ "$space" != "$own" ]; then echo inside; fi
      else
        case "$group" in *docker* | *containerd* | *libpod* | *kube* | *lxc* | *machine*) echo inside ;; esac
      fi
      printf 'starter %s %s\n' "$(stat -c %u "$process")" "$group"
    done 2> /dev/null
  )
  if [ "$root" -ne 0 ]; then
    if ! read -r _ < /proc/1/comm; then starters='hidden'; fi
    # The question of ss makes the kernel load a module, so it is asked only where that is there already.
    if has ss && grep -q ' tcp_diag_' /proc/kallsyms; then
      starters=$starters$newline$(within 5 ss -Hltne | sed -n 's/.* ino:\([0-9]*\) .* cgroup:\([^ ]*\).*/group \1 \2/p')
    fi
    # What the first process holds, the bus tells.
    case "$systemd" in
      yes)
        keep 20 systemctl show --no-pager -p Id,SubState,Listen -- '*.socket'
        if [ "$code" -eq 0 ]; then
          starters=$starters$newline$(printf '%s\n' "$kept" | awk -v RS= '
            /(^|\n)SubState=listening(\n|$)/ {
              count = split($0, rows, "\n")
              for (i = 1; i <= count; i++) if (rows[i] ~ /^Listen=.*[=:][0-9]+ \(Stream\)/) {
                sub(/ \(Stream\).*/, "", rows[i])
                sub(/.*[=:]/, "", rows[i])
                print "sleeping " rows[i]
              }
            }
          ')
        else
          starters=$starters${newline}silent
        fi
        ;;
      bus) starters=$starters${newline}silent ;;
    esac
  fi 2> /dev/null
  refusals=$(
    {
      printf '%s\n' "$starters"
      holders "$now" | sed 's/^/holder /'
      printf '%s\n' "$addresses" | sed 's/^/port /'
    } | awk -v root="$root" '
      function starts(name) { return name ~ /^(systemd|systemd-socket-.*|inetd|xinetd|busybox|tcpsvd|tcpserver|s6-tcpserver.*|socat|ncat|nc)$/ }
      # A program of the system that opened its port itself. The state of a socket of systemd is known from the bus.
      function plain(place) {
        if (hidden || place in starting) return 0
        return place ~ /^\/system\.slice\/[^\/]+\.service(\/|$)/ || !silent && place ~ /^\/system\.slice\/[^\/]+\.socket$/
      }
      $1 == "starter" { users[$2] = 1; starting[$3] = 1 }
      $1 == "inside" || $1 == "hidden" { inside = 1 }
      $1 == "hidden" { hidden = 1 }
      $1 == "silent" { silent = 1 }
      $1 == "group" { group[$2] = $3 }
      $1 == "sleeping" { sleeps[$2] = 1 }
      $1 == "holder" {
        inode = $2
        sub(/^holder [0-9]+ [0-9]+ /, "")
        if (starts($0)) starter[inode] = 1; else other[inode] = 1
        # These lead to a program in a container.
        if ($0 ~ /^(docker-proxy|rootlessport|rootlesskit|pasta|slirp4netns|conmon|containerd|incusd|lxd)/) leads[inode] = 1
      }
      $1 == "port" {
        code = 0
        if ($5 in group && group[$5] ~ /docker|containerd|libpod|podman|incus|lxd/) leads[$5] = 1
        if ($2 in sleeps || $5 in starter && !($5 in other)) code = 50
        else if ($5 in leads && inside) code = 49
        else if ($5 in other) code = 0
        else if (root == 0 || hidden || ($4 in users || silent) && !($5 in group && plain(group[$5]))) code = 49
        if (code > worst[$2]) worst[$2] = code
        known[$2] = 1
      }
      END { for (port in known) print port, worst[port] + 0 }
    '
  )
  names=$(printf '%s\n' "$found" | sed -n 's/^name //p' | sort -u)
  asking=$(($(date +%s) - started + 20))
  [ "$asking" -le "$limit" ] || asking=$limit
  printf '%s\n' "$addresses" | awk '{ print $1, $2 }' | sort -u | while read -r port host; do
    refused=$(printf '%s\n' "$refusals" | awk -v port="$port" '$1 == port && $2 > 0 { print $2 }')
    if [ "$host" = other ]; then
      refused=48
    elif [ -z "$refused" ] && ! has openssl; then
      refused=127
    fi
    for name in - $names $sites; do
      if [ "$name" = - ]; then set --; else set -- -servername "$name"; fi
      case "$name:$port" in -:* | *:443 | *:8443) ;; *) continue ;; esac
      if [ -z "$refused" ] && ! left "$asking"; then refused=126; fi
      item "port $port $name"
      if [ -n "$refused" ]; then
        ended "$refused"
        if [ "$name" = - ] && [ "$refused" != 126 ]; then break; fi
        continue
      fi
      shown=$(within 4 openssl s_client -connect "$host:$port" "$@")
      code=$?
      printf '%s\n' "$shown" | awk '
        /^-----BEGIN CERTIFICATE-----/ && !done { on = 1; next }
        /^-----/ { if (on) done = 1; on = 0; next }
        on
      '
      ended "$code"
      case "$code" in 124 | 137 | 143) refused=51 ;; esac
    done
  done
fi

section end
}
fleetnote < /dev/null
