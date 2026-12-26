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

show() {
  if [ -r "$1" ]; then
    head -c 65536 "$1" 2> /dev/null
  else
    return 1
  fi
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
if has systemd-detect-virt; then
  within 5 systemd-detect-virt --container
elif [ -f /.dockerenv ]; then
  echo docker
elif [ -f /run/.containerenv ]; then
  echo podman
elif [ -r /run/systemd/container ]; then
  show /run/systemd/container
fi

if [ "$(uname -s)" != Linux ]; then
  section end
  return
fi

section clock
date +%s
awk '$1 == "btime" { print $2 }' /proc/stat 2> /dev/null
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

section end
}
fleetnote < /dev/null
