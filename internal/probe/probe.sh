fleetnote() {
PATH=$PATH:/usr/local/sbin:/usr/sbin:/sbin:/usr/local/bin:/usr/bin:/bin
LC_ALL=C
TZ=UTC0
export PATH LC_ALL TZ

section() { printf '\n%s= %s\n' "$mark" "$1"; }
item() { printf '\n%s> %s\n' "$mark" "$1"; }
unread() { printf '\n%s! %s %s\n' "$mark" "$1" "$2"; }
has() { command -v "$1" > /dev/null 2>&1; }

if has timeout && timeout 1 true 2> /dev/null; then
  within() {
    seconds=$1
    shift
    timeout "$seconds" "$@" 2> /dev/null
  }
else
  within() {
    shift
    "$@" 2> /dev/null
  }
fi

# within answers 124 when the time is over, and 143 where busybox stops the program.
late() { [ "$1" -eq 124 ] || [ "$1" -eq 143 ]; }

# Any user can put a pipe where a file is expected, and it would hold up everything behind it.
show() {
  [ -f "$1" ] && [ -r "$1" ] && within 5 head -c 65536 "$1"
}

root=$(id -u)
systemd=
if [ -d /run/systemd/system ] && has systemctl; then systemd=1; fi

section login
printf '%s\n%s\n' "$root" "$(id -un)"

section system
uname -s
uname -r
uname -v
uname -m
item release
show /etc/os-release || show /usr/lib/os-release
item debian
show /etc/debian_version
item extended
if [ -f /etc/apt/sources.list.d/ubuntu-esm-infra.sources ] || [ -f /etc/apt/sources.list.d/ubuntu-esm-infra.list ]; then echo yes; fi
item container
container=
if has systemd-detect-virt; then container=$(within 5 systemd-detect-virt --container); fi
if [ -z "$container" ] || [ "$container" = none ]; then
  # An old systemd does not know every kind.
  if [ -f /.dockerenv ]; then
    container=docker
  elif [ -f /run/.containerenv ]; then
    container=podman
  elif [ -r /run/systemd/container ]; then
    container=$(show /run/systemd/container)
  elif [ -r /run/host/container-manager ]; then
    container=$(show /run/host/container-manager)
  fi
fi
printf '%s\n' "$container"

if [ "$(uname -s)" != Linux ]; then
  section end
  return
fi

section clock
date +%s
awk '$1 == "btime" { print $2 }' /proc/stat 2> /dev/null
item uptime
show /proc/uptime
item boot
show /proc/sys/kernel/random/boot_id

section memory
awk '/^(MemTotal|MemFree|MemAvailable|Buffers|Cached|SwapTotal|SwapFree):/ { print $1, $2 }' /proc/meminfo 2> /dev/null

section disks
while read -r device mount kind options _; do
  case "$kind" in
    ext[234] | xfs | btrfs | zfs | f2fs | jfs | reiserfs | bcachefs | nilfs2 | vfat | exfat | ntfs | ntfs3 | fuseblk | overlay) ;;
    nfs | nfs4 | cifs | smb3 | ceph | glusterfs | 9p | fuse.sshfs | fuse.glusterfs | fuse.rclone)
      item "network $kind $options"
      printf '%s\n%s\n' "$device" "$mount"
      continue
      ;;
    *) continue ;;
  esac
  path=$(printf '%b.' "$(printf '%s' "$mount" | sed 's/\\\([0-7][0-7][0-7]\)/\\0\1/g')")
  path=${path%.}
  [ -d "$path" ] || continue
  item "local $kind $options"
  printf '%s\n%s\n' "$device" "$mount"
  within 5 stat -f -c '%S %b %f %a %c %d' "$path" || unread disk "$?"
done < /proc/self/mounts

listening() {
  awk 'FNR > 1 && ($4 == "0A" || $4 == "07" && $3 ~ /:0000$/) {
    kind = FILENAME
    sub(/.*\//, "", kind)
    print kind, $2, $8, $10
  }' /proc/net/tcp /proc/net/tcp6 /proc/net/udp /proc/net/udp6 2> /dev/null
}

section ports
ports=$(listening)
printf '%s\n' "$ports"
item programs
# shellcheck disable=SC2012
ls -l /proc/[0-9]*/fd 2> /dev/null | awk -v ports="$ports" '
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
  if read -r name < "/proc/$process/comm"; then printf '%s %s\n' "$socket" "$name"; fi
done 2> /dev/null
item names
awk -F: -v ids="$(printf '%s\n' "$ports" | awk '{ printf "%s ", $3 }')" '
  BEGIN { count = split(ids, list, " "); for (i = 1; i <= count; i++) wanted[list[i]] = 1 }
  $3 in wanted { print $3, $1 }
' /etc/passwd 2> /dev/null

section updates
if has apt-cache && has dpkg-query; then
  item apt
  stat -c %Y /var/lib/apt/lists/partial /var/lib/apt/periodic/update-success-stamp 2> /dev/null
  if ls /var/lib/apt/lists/*Release > /dev/null 2>&1; then
    quiet='-o Dir::Cache::pkgcache= -o Dir::Cache::srcpkgcache= -o Debug::NoLocking=1'
    # shellcheck disable=SC2086
    names=$(within 30 apt list --upgradable $quiet) || unread updates "$?"
    names=$(printf '%s\n' "$names" | awk -F/ 'NF > 1 && !/^Listing/ { print $1 }' | sort -u)
    item policy
    # shellcheck disable=SC2086
    if [ -n "$names" ]; then within 30 apt-cache $quiet policy $names || unread updates "$?"; fi
  else
    unread updates lists
  fi
elif has dnf5; then
  item dnf5
  stat -c '%Y %n' /var/cache/libdnf5/*/repodata/*primary.xml* 2> /dev/null
  ls /var/cache/libdnf5/*/repodata/*updateinfo* 2> /dev/null
  if ls /var/cache/libdnf5/*/repodata/repomd.xml > /dev/null 2>&1; then
    # Without these settings it copies the cache to the home directory and writes a log.
    quiet='-q -C --setopt=build_cache=0 --setopt=cachedir=/var/cache/libdnf5 --setopt=logdir=/proc'
    item all
    # shellcheck disable=SC2086
    within 30 dnf5 $quiet check-upgrade --json
    code=$?
    [ "$code" -eq 0 ] || [ "$code" -eq 100 ] || unread updates "$code"
    item security
    # shellcheck disable=SC2086
    within 30 dnf5 $quiet check-upgrade --security --json
    code=$?
    [ "$code" -eq 0 ] || [ "$code" -eq 100 ] || unread updates "$code"
    item installed
    within 20 rpm -qa --qf '%{NAME} %{ARCH} %{EPOCHNUM}:%{VERSION}-%{RELEASE}\n'
  else
    unread updates lists
  fi
elif has dnf; then
  item dnf
  stat -c '%Y %n' /var/cache/dnf/*/repodata/*primary.xml* 2> /dev/null
  if ls /var/cache/dnf/*/repodata/repomd.xml > /dev/null 2>&1; then
    python=/usr/libexec/platform-python
    [ -x "$python" ] || python=python3
    item packages
    # The command itself writes logs and locks. Its library does not have to.
    within 30 "$python" -I -B -c '
import sys
import dnf, dnf.const, dnf.lock, dnf.rpm, dnf.yum.misc
class Lock:
    def __enter__(self): return self
    def __exit__(self, *_): return False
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
base.fill_sack_from_repos_in_cache(load_system_repo=True)
if any(repo._repo.getMetadataPath("updateinfo") for repo in base.repos.iter_enabled()):
    print("advisories")
query = base.sack.query().filterm(upgrades_by_priority=True).filterm(arch__neq=["src", "nosrc"])
urgent = set(str(package) for package in query.filter(advisory_type__eqg__gt__upgrade="security"))
urgent = set(name.rsplit("-", 2)[0] + "." + name.rsplit(".", 1)[1] for name in urgent)
installed = dict(((package.name, package.arch), package.evr) for package in base.sack.query().installed())
for package in query.latest():
    key = package.name + "." + package.arch
    print("package", key, installed.get((package.name, package.arch), "-"), package.evr, key in urgent)
' || unread updates "$?"
  else
    unread updates lists
  fi
elif has apk; then
  item apk
  stat -L -c %Y /etc/apk/cache/APKINDEX.* /var/cache/apk/APKINDEX.* 2> /dev/null
  item list
  if has timeout; then timeout 30 apk --no-network list -u 2>&1; else apk --no-network list -u 2>&1; fi
elif has pacman; then
  item pacman
  stat -c %Y /var/lib/pacman/sync /var/lib/pacman/sync/*.db 2> /dev/null
  if ls /var/lib/pacman/sync/*.db > /dev/null 2>&1; then
    item list
    within 30 pacman -Qu
    code=$?
    if late "$code"; then unread updates "$code"; fi
  else
    unread updates lists
  fi
fi

section restart
if [ -f /run/reboot-required ] || [ -f /var/run/reboot-required ]; then echo required; fi
item packages
head -c 4096 /run/reboot-required.pkgs 2> /dev/null
item modules
ls /lib/modules 2> /dev/null
item kernels
if has dpkg-query; then
  # shellcheck disable=SC2016
  within 20 dpkg-query -W -f '${db:Status-Status} ${Package} ${Version}\n' 'linux-image-*'
fi
item since
if has rpm; then
  within 20 rpm -q --qf '%{INSTALLTIME} %{NAME} %{VERSION}-%{RELEASE}.%{ARCH}\n' \
    kernel kernel-core kernel-rt kernel-rt-core kernel-default glibc systemd dbus dbus-daemon dbus-broker linux-firmware openssl-libs gnutls |
    grep '^[0-9]'
fi

pem() {
  if [ -r "$1" ]; then
    item "$2 $1"
    # Only the first certificate, and never a line of a key that stands in the same file.
    awk '
      /^-----BEGIN CERTIFICATE-----/ { on = 1; next }
      /^-----/ { if (on) exit; next }
      on
    ' "$1" 2> /dev/null | head -c 65536
  elif [ -e "$1" ] || [ ! -x "${1%/*}" ]; then
    unread certificate "$1"
  fi
}

section certificates
configs=
for folder in /etc/nginx /etc/apache2 /etc/httpd /etc/haproxy /etc/caddy /etc/dovecot /etc/postfix/main.cf /etc/letsencrypt/live; do
  [ -e "$folder" ] || continue
  if [ -r "$folder" ] && { [ ! -d "$folder" ] || [ -x "$folder" ]; }; then
    configs="$configs $folder"
  else
    unread folder "$folder"
  fi
done
if [ -d /etc/letsencrypt ] && [ ! -x /etc/letsencrypt ]; then unread folder /etc/letsencrypt; fi
[ -z "$configs" ] || found=$(
  # shellcheck disable=SC2086
  find -L $configs -maxdepth 5 \( -name 'sites-available*' -o -name '*-available' \) -prune -o \
    -type f -size -1024k ! -name '*.pem' ! -name '*.key' ! -name '*.crt' \
    ! -name '*~' ! -name '*.bak' ! -name '*.old' ! -name '*.orig' ! -name '*.save' ! -name '*.disabled' ! -name '*.dpkg-*' ! -name '*.rpm*' ! -name '*.sw?' -exec awk '
    function place(path, base) {
      gsub(/["\047<,]/, "", path)
      if (path == "" || path ~ /[$%{]/) return
      if (path !~ /^\//) path = base "/" path
      print "file", path
    }
    function names(from, to, word) {
      for (; from <= to; from++) {
        word = tolower(words[from])
        gsub(/["\047,]/, "", word)
        sub(/^https?:\/\//, "", word)
        sub(/:[0-9]+$/, "", word)
        if (word ~ /^[a-z0-9][a-z0-9.-]*\.[a-z0-9-]*[a-z][a-z0-9-]*$/) print "name", word
      }
    }
    {
      line = $0
      sub(/^[ \t]*#.*/, "", line)
      parts = split(line, part, /[;]/)
      for (p = 1; p <= parts; p++) {
        gsub(/=/, " = ", part[p])
        count = split(part[p], words, /[ \t{]+/)
        first = 1
        if (words[1] == "") first = 2
        word = tolower(words[first])
        if (word == "ssl_certificate") place(words[first + 1], "/etc/nginx")
        else if (word == "sslcertificatefile") place(words[first + 1], FILENAME ~ /httpd/ ? "/etc/httpd" : "/etc/apache2")
        else if (word == "smtpd_tls_cert_file" || word == "ssl_cert" || word == "ssl_server_cert_file") place(words[first + 2], "/")
        else if (word == "smtpd_tls_chain_files") { for (w = first + 2; w <= count; w++) place(words[w], "/") }
        else if (word == "bind" && FILENAME ~ /haproxy/) { for (w = first; w < count; w++) if (words[w] == "crt") place(words[w + 1], "/etc/haproxy") }
        else if (word == "tls" && FILENAME ~ /caddy/ && words[first + 1] ~ /\//) place(words[first + 1], "/etc/caddy")
        else if (word == "server_name" || word == "servername" || word == "serveralias") names(first + 1, count)
        else if (FILENAME ~ /[Cc]addyfile/ && line ~ /^[^ \t].*[{][ \t]*$/) names(first, count)
      }
    }
    END { print "parsed" }
  ' {} + 2> /dev/null
  for path in /etc/letsencrypt/live/*/cert.pem; do
    if [ -e "$path" ]; then printf 'kept %s\n' "$path"; fi
  done
)
if [ -n "$configs" ]; then
  # A line at the end shows that the search ran at all, so that an empty result means something.
  case "$configs $found" in
    " /etc/letsencrypt/live "* | *parsed*) ;;
    *) unread configs "$configs" ;;
  esac
fi
printf '%s\n' "${found:-}" | sort -u | head -n 200 | while read -r kind path; do
  case "$kind" in file | kept) ;; *) continue ;; esac
  if [ -d "$path" ]; then
    for one in "$path"/*; do
      if [ -f "$one" ]; then pem "$one" "$kind"; fi
    done
  else
    pem "$path" "$kind"
  fi
done

names=$(printf '%s\n' "${found:-}" | sed -n 's/^name //p' | sort -u | head -n 50)
tls=$(printf '%s\n' "$ports" | awk '
  function byte(at) { return index("123456789ABCDEF", substr(address, at, 1)) * 16 + index("123456789ABCDEF", substr(address, at + 1, 1)) }
  BEGIN { split("01BB 443 01D1 465 027C 636 0355 853 03E1 993 03E3 995 20FB 8443", known, " "); for (i = 1; i < 15; i += 2) number[known[i]] = known[i + 1] }
  /^tcp/ {
    port = $2
    address = $2
    sub(/.*:/, "", port)
    sub(/:.*/, "", address)
    if (!(port in number)) next
    if (address ~ /^0+$/ || address == "0100007F" || address == "00000000000000000000000001000000") host = "127.0.0.1"
    else if (length(address) == 8) host = byte(7) "." byte(5) "." byte(3) "." byte(1)
    else next
    if (address == "00000000000000000000000001000000") host = "[::1]"
    print host ":" number[port]
  }' | sort -u)
if [ -n "$tls" ]; then
  if has openssl; then
    for address in $tls; do
      for name in - $names $sites; do
        if [ "$name" = - ]; then set --; else set -- -servername "$name"; fi
        case "$name:${address##*:}" in -:* | *:443 | *:8443) ;; *) continue ;; esac
        item "port ${address##*:} $name"
        within 5 openssl s_client -connect "$address" "$@" < /dev/null | awk '
          /^-----BEGIN CERTIFICATE-----/ { on = 1; next }
          /^-----/ { if (on) exit; next }
          on
        '
      done
    done
  else
    for address in $tls; do unread openssl "${address##*:}"; done
  fi
fi

section jobs
if [ -n "$systemd" ]; then
  item failed
  failed=$(within 20 systemctl list-units --state=failed --plain --no-legend --no-pager --full | awk '{ print $1 }')
  # shellcheck disable=SC2086
  if [ -n "$failed" ]; then
    set -f
    within 20 systemctl show --no-pager -p Id,Description,Result,StateChangeTimestamp -- $failed
    set +f
  fi
  item timers
  timers=$(within 20 systemctl show --no-pager -p Id,ActiveState,Triggers,NextElapseUSecRealtime,NextElapseUSecMonotonic,LastTriggerUSec -- '*.timer') || unread jobs "$?"
  printf '%s\n' "$timers"
  item services
  services=$(printf '%s\n' "$timers" | sed -n 's/^Triggers=//p')
  # shellcheck disable=SC2086
  if [ -n "$services" ]; then
    set -f
    within 20 systemctl show --no-pager -p Id,Result,ExecMainStatus,ExecMainExitTimestamp -- $services
    set +f
  fi
elif [ -d /run/openrc ]; then
  item openrc
  ls /run/openrc/failed 2> /dev/null
fi
for table in /etc/crontab /etc/cron.d/*; do
  [ -f "$table" ] || continue
  if [ -r "$table" ]; then
    item "table $table"
    show "$table"
  else
    unread crontab "$table"
  fi
done
crontabs=
for folder in /var/spool/cron/crontabs /var/spool/cron /etc/crontabs; do
  [ -d "$folder" ] && [ ! -L "$folder" ] || continue
  if [ -r "$folder" ] && [ -x "$folder" ]; then
    for table in "$folder"/*; do
      if [ -f "$table" ]; then
        item "user ${table##*/}"
        show "$table"
      fi
    done
  else
    crontabs=closed
  fi
done
if [ -n "$crontabs" ]; then
  unread crontabs closed
  if has crontab; then
    item "user $(id -un)"
    within 5 crontab -l
  fi
fi
for folder in /etc/cron.hourly /etc/cron.daily /etc/cron.weekly /etc/cron.monthly /etc/periodic/15min /etc/periodic/hourly /etc/periodic/daily /etc/periodic/weekly /etc/periodic/monthly; do
  [ -d "$folder" ] || continue
  item "folder ${folder##*[./]}"
  for file in "$folder"/*; do
    if [ -f "$file" ] && [ -x "$file" ]; then printf '%s\n' "${file##*/}"; fi
  done
done

section containers
engine() {
  item "$1"
  ids=$(within 20 "$1" ps -a -q --no-trunc)
  code=$?
  if [ "$code" -ne 0 ]; then
    unread "$1" "$code"
    return
  fi
  [ -n "$ids" ] || return
  # shellcheck disable=SC2086
  within 20 "$1" inspect --type container --format \
    '{{.Name}}|{{.Config.Image}}|{{.Image}}|{{.State.Status}}|{{.State.StartedAt}}|{{if .State.Health}}{{.State.Health.Status}}{{end}}' $ids ||
    unread "$1" "$?"
  item "$1 images"
  # shellcheck disable=SC2046,SC2086
  within 20 "$1" image inspect --format '{{.Id}}|{{.Created}}' $(within 20 "$1" inspect --type container --format '{{.Image}}' $ids | sort -u)
}
if has docker || [ -S /var/run/docker.sock ]; then
  if ! has docker; then
    unread docker client
  elif [ -S /var/run/docker.sock ] && [ ! -w /var/run/docker.sock ] && [ -z "${DOCKER_HOST:-}" ]; then
    unread docker closed
  else
    engine docker
  fi
fi
if has podman && ! { has docker && [ "$(readlink -f "$(command -v docker)")" = "$(readlink -f "$(command -v podman)")" ]; }; then
  # The first call for a user makes a storage, so only those who have one are asked.
  if [ "$root" -eq 0 ] && [ -d /var/lib/containers/storage ]; then
    engine podman
  elif [ "$root" -ne 0 ] && [ -d "$HOME/.local/share/containers/storage" ]; then
    engine podman
  fi
  if [ "$root" -ne 0 ]; then unread podman closed; else unread podman users; fi
fi

section users
if has getent; then users=$(within 20 getent passwd); else users=$(show /etc/passwd); fi
users=$(printf '%s\n' "$users" | awk -F: '
  $7 !~ /\/(nologin|false|sync|shutdown|halt)$/ { print $1 ":" $3 ":" $4 ":" $6 ":" ($7 == "" ? "/bin/sh" : $7) }' | head -n 5000)
printf '%s\n' "$users"
rules=
if [ "$root" -eq 0 ]; then
  rules=$(cat /etc/sudoers /etc/sudoers.d/* 2> /dev/null | awk '/^[ \t]*[^#@ \t]+[ \t].*=/ && $1 !~ /^(Defaults|.*_Alias)/ { print $1 }')
fi
item groups
if has getent; then within 20 getent group; else show /etc/group; fi | awk -F: -v rules="$rules" '
  BEGIN {
    count = split("%sudo\n%wheel\n%admin\n%docker\n%lxd\n%incus-admin\n" rules, list, "\n")
    for (i = 1; i <= count; i++) wanted[list[i]] = 1
  }
  ("%" $1) in wanted { print $1 ":" $3 ":" $4 }
'
if [ "$root" -eq 0 ]; then
  item passwords
  awk -F: '{ print $1 ":" ($2 == "" ? "none" : $2 ~ /^[$_]/ || length($2) == 13 ? "set" : "locked") ":" $8 }' /etc/shadow 2> /dev/null
  item sudoers
  printf '%s\n' "$rules"
  item sshd
  # It starts itself again, and needs its full path for that.
  if has sshd; then within 5 "$(command -v sshd)" -T | awk '{ $1 = tolower($1) } $1 ~ /^(passwordauthentication|kbdinteractiveauthentication|permitrootlogin|authorizedkeysfile|authorizedkeyscommand|allowusers|denyusers|allowgroups|denygroups)$/'; fi
fi
printf '%s\n' "$users" | while IFS=: read -r name _ _ home _; do
  [ -n "$name" ] || continue
  for file in "$home/.ssh/authorized_keys" "$home/.ssh/authorized_keys2"; do
    if [ -e "$file" ]; then
      item "keys $name"
      show "$file" || unread keys "$name"
    fi
  done
  if [ -d "$home" ] && { [ ! -x "$home" ] || { [ -d "$home/.ssh" ] && [ ! -x "$home/.ssh" ]; }; }; then unread keys "$name"; fi
done

section backups
backup() {
  item "path $1"
  if [ ! -e "$1" ]; then
    parent=$(dirname "$1")
    while [ ! -e "$parent" ]; do parent=$(dirname "$parent"); done
    if [ -x "$parent" ]; then echo missing; else echo closed; fi
    return
  fi
  found=$(within 20 find -H "$1" -type f -exec stat -c '%Y %s' {} + && echo whole)
  printf '%s\n' "$found" | sort -n | tail -n 1
  printf '%s\n' "$found" | grep -c '^[0-9]'
  case "$found" in *whole) ;; *) echo closed ;; esac
}
each_backup

section still
listening

section end
}
fleetnote < /dev/null
