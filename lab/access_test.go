//go:build lab

package lab_test

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/umpty/fleetnote/internal/server"
)

// people have a password that is their name with a word behind it, and jan is the one that some rules make them become.
var people = []string{"gus", "finn", "hugo", "iris", "jan"}

// setUpPeople makes accounts of every kind, a key for them, and a way to try passwords without a terminal.
const setUpPeople = `
systemctl stop nginx sleeper.socket 2> /dev/null || pkill nginx
rm -rf /etc/nginx /etc/haproxy /etc/apache2 /etc/httpd /etc/caddy /etc/dovecot /etc/postfix /etc/letsencrypt
groupadd staff 2> /dev/null; groupadd night
for name in gus finn hugo iris jan; do useradd -m -s /bin/sh "$name"; echo "$name:$name-word" | chpasswd; done
echo 'root:root-word' | chpasswd
usermod -aG staff finn; usermod -aG staff,night hugo; usermod -aG night iris
getent group docker > /dev/null || groupadd docker; usermod -aG docker jan
echo text > /etc/editable; echo text > /etc/unnamed
for name in barred late empty; do useradd -m -s /bin/sh "$name"; echo "$name:$name-word" | chpasswd; done
usermod -L barred
usermod -e 2020-01-01 late
usermod -p '' empty
# A wrong password costs two seconds otherwise, and there are thousands of them here.
sed -i -e 's/pam_unix.so/pam_unix.so nodelay/' -e '/pam_faildelay/d' /etc/pam.d/* 2> /dev/null
mkdir -p /etc/ssh/keys /srv/more
ssh-keygen -q -t ed25519 -N '' -f /tmp/key
printf '#!/bin/sh\necho "$WORD"\n' > /tmp/word; chmod 755 /tmp/word
true`

type dice struct {
	*rand.Rand
}

func (d dice) one(all ...string) string {
	return all[d.IntN(len(all))]
}

func (d dice) some(most int, all ...string) []string {
	found := make([]string, 0, most)
	for range 1 + d.IntN(most) {
		found = append(found, d.one(all...))
	}

	return found
}

// rules returns a file for sudo in which nearly everything can stand that decides who may become root.
func (d dice) rules(address string) string {
	var file strings.Builder

	file.WriteString("Defaults !lecture, passwd_tries=1\nUser_Alias CREW = gus, %night\nHost_Alias FARM = web1-*, 10.0.0.0/8, !lab\n" +
		"Host_Alias HERE = la?\nRunas_Alias BOSS = root\nCmnd_Alias SHELLS = /usr/bin/tac, /usr/bin/wc\nCmnd_Alias EDIT = sudoedit\nroot ALL=(ALL:ALL) ALL\n")

	flags := []string{"targetpw", "rootpw", "runaspw", "!targetpw", "!rootpw", "!authenticate", "authenticate", "runas_default=jan", "exempt_group=staff", "insults"}
	for range d.IntN(4) {
		fmt.Fprintf(&file, "Defaults%s %s\n", d.one("", "", ":gus", ":finn", ":%staff", ":CREW", ":ALL", "@lab", "@web1", "@HERE", ">root", ">jan", "!SHELLS", "!ALL"), d.one(flags...))
	}

	hosts := []string{"ALL", "ALL", "ALL", "lab", "LAB", "la*", "web1-*", "!lab", "FARM", "HERE", address, address + "/8", "10.255.0.0/16", "192.0.2.0/255.255.255.0", "?ab"}
	users := []string{"gus", "finn", "hugo", "iris", "FINN", "%staff", "%night", "#" + "ID", "CREW", "ALL", "!hugo", "!%night"}
	become := []string{"", "", "(ALL)", "(ALL:ALL)", "(root)", "(jan)", "(ALL,!root)", "(#0)", "(BOSS)", "(%staff)", "(:staff)", "(root,jan)"}
	what := []string{"ALL", "ALL", "ALL", "!ALL", "/usr/bin/tac", "ALL, !/usr/bin/tac", "SHELLS", "!SHELLS", "sudoedit", "EDIT", "!sudoedit", "ALL, !sudoedit", "/usr/bin/wc, EDIT", "sudoedit /etc/editable"}

	for range 2 + d.IntN(6) {
		fmt.Fprintf(&file, "%s %s=%s %s%s\n", strings.Join(d.some(3, users...), ","), strings.Join(d.some(2, hosts...), ","),
			d.one(become...), d.one("", "", "NOPASSWD: ", "PASSWD: ", "NOTAFTER=20200101000000Z "), d.one(what...))
	}

	return file.String()
}

// settings returns two files for sshd, and the second one lies outside its folder.
func (d dice) settings() (first, second string) {
	line := func() string {
		return d.one(
			"PasswordAuthentication yes", "PasswordAuthentication no", "PasswordAuthentication yes", "PubkeyAuthentication no", "PubkeyAuthentication yes",
			"KbdInteractiveAuthentication yes", "KbdInteractiveAuthentication no", "PermitEmptyPasswords yes", "PermitRootLogin yes", "PermitRootLogin no",
			"PermitRootLogin prohibit-password", "AuthorizedKeysFile /etc/ssh/keys/%u", "AuthorizedKeysFile .ssh/authorized_keys /etc/ssh/keys/%u",
			"AuthorizedKeysFile none", "AuthorizedKeysFile %h/.ssh/%u", "AuthenticationMethods publickey", "AuthenticationMethods publickey,password", "AuthenticationMethods password publickey",
			"DenyUsers gus", "DenyGroups night", "AllowUsers root gus finn h* late barred empty", "AllowGroups staff root gus",
		)
	}

	var main, more strings.Builder

	main.WriteString("HostKey /etc/ssh/ssh_host_ed25519_key\nPidFile /tmp/second.pid\nMaxStartups 200\n")

	if d.IntN(3) > 0 {
		main.WriteString("UsePAM " + d.one("yes", "no") + "\n")
	}

	if d.IntN(2) == 0 {
		main.WriteString("Include /srv/more/*.conf\n")
	}

	for range d.IntN(4) {
		main.WriteString(line() + "\n")
	}

	matches := []string{"User gus", "User hugo,iris", "Group staff", "User *,!finn", "Address 203.0.113.0/24", "User gus Address 203.0.113.0/24", "All", "Group night User iris", "LocalPort 7", "LocalAddress 203.0.113.9"}

	for _, file := range []*strings.Builder{&main, &more} {
		for range d.IntN(4) {
			file.WriteString("Match " + d.one(matches...) + "\n  " + line() + "\n")
		}
	}

	return main.String(), more.String() + "Match all\n"
}

func put(path, text string) string {
	return "echo " + base64.StdEncoding.EncodeToString([]byte(text)) + " | base64 -d > " + path + "\n"
}

// askSudo tries what each user may do, and prints "NAME none|some|USER|edit USER", with the one whose password it takes to become
// root. Only a real run tells: what sudo lists for another user differs from it.
const askSudo = `
become() {
  if su "$name" -s /bin/sh -c "sudo -k; SUDO_EDITOR=true sudo -n $*" > /dev/null 2>&1; then echo free; return; fi
  for whose in "$name" root jan "$2"; do
    if echo "$whose-word" | su "$name" -s /bin/sh -c "sudo -k; SUDO_EDITOR=true sudo -S -p '' $*" > /dev/null 2>&1; then echo "$whose"; return; fi
  done
  return 1
}
ask() {
  name=$1
  if become -u root /usr/bin/nl /dev/null; then return; fi
  if whose=$(become -u root -e /etc/unnamed); then echo "edit $whose"; return; fi
  for command in "/usr/bin/nl /dev/null" "/usr/bin/tac /dev/null" "/usr/bin/wc /dev/null" "-e /etc/editable"; do
    for whom in "-u root" "-u jan" "-u finn" "-u hugo" "-g staff" "-g daemon"; do
      # To become oneself, or to take a group that one has, is nothing.
      case "$whom" in "-u $name") continue ;; esac
      if [ "$whom" = "-g staff" ] && id -nG "$name" | grep -qw staff; then continue; fi
      if become $whom $command > /dev/null; then echo some; return; fi
    done
  done
  echo none
}
for name in gus finn hugo iris jan; do (echo "$name $(ask "$name")") & done
wait`

// askSSH logs in with a key and with a password, and prints "NAME yes|no yes|no", the password first.
const askSSH = `
/usr/sbin/sshd -p 2222 -E /tmp/sshd.log || { "$(command -v sshd)" -t; exit 1; }
try() {
  name=$1
  shift
  timeout 20 ssh -F none -p 2222 -o UserKnownHostsFile=/dev/null -o StrictHostKeyChecking=no -o NumberOfPasswordPrompts=1 "$@" "$name@127.0.0.1" exit 7 < /dev/null > /dev/null 2>&1
  if [ $? = 7 ]; then echo yes; else echo no; fi
}
ask() {
  export WORD="$1-word" DISPLAY=:0 SSH_ASKPASS=/tmp/word SSH_ASKPASS_REQUIRE=force
  if [ "$1" = empty ]; then WORD=; fi
  password=$(try "$1" -o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive)
  key=$(try "$1" -i /tmp/key -o IdentitiesOnly=yes -o PreferredAuthentications=publickey)
  echo "$1 $password $key"
}
for name in root gus finn hugo iris jan barred late empty; do ask "$name" & done
wait
kill "$(cat /tmp/second.pid)"
rm -f /tmp/sshd.log`

func told(value *bool) string {
	switch {
	case value == nil:
		return "?"
	case *value:
		return "yes"
	default:
		return "no"
	}
}

// answers reads lines that begin with a name.
func answers(text string) map[string]string {
	found := map[string]string{}

	for line := range strings.Lines(text) {
		name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		found[name] = rest
	}

	return found
}

// TestAccess writes many files for sudo and sshd by chance, and compares who may do what with sudo and with a login.
func TestAccess(t *testing.T) {
	m := start(t)
	m.truth(t, setUpPeople)

	count, seed := 45, uint64(20261227)
	if text := os.Getenv("LAB_SEED"); text != "" {
		seed, _ = strconv.ParseUint(text, 10, 64)
	}

	address := m.truth(t, "ip -o -4 addr show up scope global | awk '{ sub(/\\/.*/, \"\", $4); print $4; exit }'")
	id := m.truth(t, "id -u iris")
	penalties := m.truth(t, `if "$(command -v sshd)" -T -C user=root,host=x,addr=192.0.2.9,laddr=192.0.2.2,lport=22 | grep -qi persourcepenalties; then echo 'PerSourcePenalties no'; fi`)

	compared, doubted := 0, 0

	for round := range count {
		d := dice{rand.New(rand.NewPCG(seed, uint64(round)))}
		rules := strings.ReplaceAll(d.rules(address), "#ID", "#"+id)
		first, second := "", ""
		// Chance also makes settings that sshd does not start with.
		for valid := false; !valid; {
			first, second = d.settings()
			first = penalties + "\n" + first
			valid = m.truth(t, "mkdir -p /srv/more\n"+put("/srv/more/x.conf", second)+put("/tmp/try", first)+
				`if "$(command -v sshd)" -t -f /tmp/try > /dev/null 2>&1; then echo yes; fi`) == "yes"
		}

		// The key of each user lies in one of the places, in several, or nowhere.
		keys := ""
		for _, name := range append([]string{"root", "barred", "late", "empty"}, people...) {
			for _, place := range []string{"/etc/ssh/keys/" + name, "~" + name + "/.ssh/authorized_keys", "~" + name + "/.ssh/" + name} {
				if name == "root" && strings.HasSuffix(place, "authorized_keys") {
					// This program comes in with that one.
					keys += "grep -qf /tmp/key.pub /root/.ssh/authorized_keys || cat /tmp/key.pub >> /root/.ssh/authorized_keys\n"
				} else if d.IntN(2) == 0 {
					keys += fmt.Sprintf("mkdir -p %[1]s; cat /tmp/key.pub > %[2]s; chown %[3]s %[1]s %[2]s; chmod 755 %[1]s; chmod 644 %[2]s\n", place[:strings.LastIndex(place, "/")], place, name)
				}
			}
		}

		m.truth(t, "rm -rf /etc/ssh/keys ~gus/.ssh ~finn/.ssh ~hugo/.ssh ~iris/.ssh ~jan/.ssh ~barred/.ssh ~late/.ssh ~empty/.ssh /etc/ssh/sshd_config.d\nmkdir -p /srv/more /etc/ssh/keys\n"+
			keys+"chown root /etc/ssh/keys\n"+put("/etc/sudoers", rules)+put("/etc/ssh/sshd_config", first)+put("/srv/more/x.conf", second)+
			"chmod 440 /etc/sudoers; visudo -cf /etc/sudoers > /dev/null\n")

		one := m.look(t)
		sudo, ssh := answers(m.truth(t, askSudo)), answers(m.truth(t, askSSH))

		wrong := []string{}

		for i := range one.Users {
			user := &one.Users[i]

			if want, asked := sudo[user.Name]; asked {
				compared++

				if slices.Contains(user.Admin, "group docker") != (user.Name == "jan") {
					wrong = append(wrong, fmt.Sprintf("%s has the ways %q", user.Name, user.Admin))
				}

				if got := rights(user); got != want && got != strings.Replace(want, "free", user.Name, 1) {
					wrong = append(wrong, fmt.Sprintf("sudo of %s: got %s (%s), want %s", user.Name, got, user.Admin, want))
				}
			}

			if want, asked := ssh[user.Name]; asked {
				if user.SSHKey == nil {
					doubted++

					if !named(one, "how SSH lets in ", user.Name) {
						wrong = append(wrong, "SSH of "+user.Name+" is not known, and nothing says so")
					}

					continue
				}

				compared++

				key, password := *user.SSHKey && len(user.Keys) > 0, *user.SSHPassword && user.Password != "locked"
				if want == "yes yes" && user.Password == "none" {
					// An empty password lets in before any key is asked for.
					key = true
				}

				if got := told(&password) + " " + told(&key); got != want {
					wrong = append(wrong, fmt.Sprintf("SSH of %s: password and key %s, want %s; %+v", user.Name, got, want, *user))
				}
			}
		}

		if strings.Contains(first, "/srv/more") && strings.Contains(second, "203.0.113.0/24") || strings.Contains(first, "203.0.113.0/24") {
			if !slices.ContainsFunc(one.Unread, func(unread server.Unread) bool { return strings.Contains(unread.What, "Address 203.0.113.0/24") }) {
				wrong = append(wrong, "nothing says that some settings are for some addresses")
			}
		}

		if len(wrong) > 0 {
			t.Errorf("round %d:\n%s\nsudoers:\n%s\nsshd:\n%s\n/srv/more/x.conf:\n%s\nunread: %q", round, strings.Join(wrong, "\n"), rules, first, second, whys(one))
		}

		if t.Failed() && os.Getenv("LAB_FLEETNOTE") == "" {
			break
		}
	}

	t.Logf("%d answers about users in %d rounds compared, %d logins not told", compared, count, doubted)
}

// rights puts the answer of this program about sudo in the words of askSudo.
func rights(user *server.User) string {
	for _, way := range user.Admin {
		what, whose, isOther := strings.Cut(way, " with the password of ")
		if !isOther {
			whose = user.Name
		}

		switch what {
		case "sudo":
			return whose
		case "sudo to edit every file":
			return "edit " + whose
		case "sudo for some commands":
			return "some"
		}
	}

	return "none"
}

func named(one *server.Server, what, name string) bool {
	return slices.ContainsFunc(one.Unread, func(unread server.Unread) bool {
		return strings.HasPrefix(unread.What, what) && (strings.Contains(unread.What, name) || strings.Contains(unread.What, " other"))
	})
}
