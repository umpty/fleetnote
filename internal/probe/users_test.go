package probe_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/umpty/fleetnote/internal/server"
)

const ed25519 = "AAAAC3NzaC1lZDI1NTE5AAAAIM0Rgt1WXmRVekLKnz11Kf6/2UuVwoajqJ1X+W3pP7hA"

const people = `
@= users

@> passwd
root:x:0:0:root:/root:/bin/bash
carl:x:1000:1000::/home/carl:/bin/bash
dora:x:1001:1001::/home/dora:
eve:x:1002:27::/home/eve:/bin/zsh
fred:x:1003:1003::/home/fred:/bin/sh
robot:x:1004:1004::/home/robot:/usr/sbin/nologin
+::::::
broken

@> group
root:x:0:
sudo:x:27:carl
staff:x:1001:
docker:x:999:fred
broken

@> nsswitch
@. 46
`

const onlyDocker = "root=root carl= dora= eve= fred=group docker"

const settingsOfSSH = `
@> sshd
permitrootlogin prohibit-password
passwordauthentication no
kbdinteractiveauthentication no
authorizedkeysfile .ssh/authorized_keys .ssh/authorized_keys2
`

// closedToPasswords is what sshd says about each user when no setting is about one of them.
func closedToPasswords(names ...string) string {
	var said strings.Builder
	for _, name := range names {
		said.WriteString("\n@> sshd " + name + "\npermitrootlogin prohibit-password\npasswordauthentication no\n")
	}

	return said.String()
}

func everybody() string {
	return closedToPasswords("root", "carl", "dora", "eve", "fred")
}

func TestReadsUsersAsRoot(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+clock+people+`
@> passwords
root:set:
carl:locked:20000
dora:none:20815
eve:set:20814

@> sudoers
{"User_Specs":[]}
`+settingsOfSSH+everybody()+`
@> keys carl
# a comment
ssh-ed25519 `+ed25519+` carl@laptop
from="10.0.0.1",command="echo \" ssh-rsa AAAA secret" ssh-ed25519 `+ed25519+` second key
cert-authority ssh-ed25519 `+ed25519+`
ssh-ed25519 !!! broken
ssh-ed25519
nonsense

@> keys dora
@. 46

@> keys eve
@. 44

@> keys fred
@. 43
`+tail)

	const key = `"fingerprint":"SHA256:rmIJbcH2n6N9oI85lOkUzGtovL/iKfp5vS0B4b3MCUY"`

	equal(t, "users", got.Users, `[{"name":"root","id":0,"shell":"/bin/bash","admin":"root","rules":"#0","password":"set","expired":false,"ssh_password":false,"keys":null},`+
		`{"name":"carl","id":1000,"shell":"/bin/bash","rules":"#0","password":"locked","expired":true,"ssh_password":false,"keys":[`+
		`{"kind":"ssh-ed25519",`+key+`,"comment":"carl@laptop","limited":false},`+
		`{"kind":"ssh-ed25519",`+key+`,"comment":"second key","limited":true,"digest":"#53"},`+
		`{"kind":"authority ssh-ed25519",`+key+`,"limited":true,"digest":"#14"}]},`+
		`{"name":"dora","id":1001,"shell":"/bin/sh","rules":"#0","password":"none","expired":false,"ssh_password":false,"keys":[]},`+
		`{"name":"eve","id":1002,"shell":"/bin/zsh","rules":"#0","password":"set","expired":true,"ssh_password":false,"keys":null},`+
		`{"name":"fred","id":1003,"shell":"/bin/sh","admin":"group docker","rules":"#0","expired":false,"ssh_password":false,"keys":null}]`)
	equal(t, "ssh", got.SSH, `{"passwords":false,"root":"prohibit-password","limits":[]}`)
	expectUnread(t, got, "keys of fred: it is not a file", "keys of eve: it needs root")
}

func admins(one *server.Server) string {
	found := make([]string, 0, len(one.Users))
	for i := range one.Users {
		user := &one.Users[i]
		found = append(found, user.Name+"="+user.Admin)
	}

	return strings.Join(found, " ")
}

// These are documents of cvtsudoers, which has read what is included and has put users in the place of their aliases.
func TestReadsTheRulesForSudo(t *testing.T) {
	t.Parallel()

	const everything = `"Cmnd_Specs":[{"runasusers":[{"username":"ALL"}],"Commands":[{"command":"ALL"}]}]}`

	rule := func(who, where, what string) string {
		return `{"User_List":[` + who + `],"Host_List":[` + where + `],` + what
	}
	everywhere := `{"hostname":"ALL"}`

	for _, test := range []struct{ name, rules, want string }{
		{"two in one rule", rule(`{"username":"carl"},{"username":"dora"}`, everywhere, everything), "root=root carl=sudo dora=sudo eve= fred=group docker"},
		{"a number", rule(`{"userid":1001}`, everywhere, everything), "root=root carl= dora=sudo eve= fred=group docker"},
		{"a group", rule(`{"usergroup":"sudo"}`, everywhere, everything), "root=root carl=sudo dora= eve=sudo fred=group docker"},
		{"a number of a group", rule(`{"usergid":1001}`, everywhere, everything), "root=root carl= dora=sudo eve= fred=group docker"},
		{"all but one", rule(`{"username":"ALL"},{"username":"dora","negated":true}`, everywhere, everything), "root=root carl=sudo dora= eve=sudo fred=sudo"},
		{"another host", rule(`{"username":"carl"}`, `{"hostname":"other"}`, everything), onlyDocker},
		{"this host", rule(`{"username":"carl"}`, `{"hostname":"LAB"}`, everything), "root=root carl=sudo dora= eve= fred=group docker"},
		{
			"one program", rule(`{"username":"carl"}`, everywhere, `"Cmnd_Specs":[{"Commands":[{"command":"/usr/bin/id"}]}]}`),
			"root=root carl=sudo for some commands dora= eve= fred=group docker",
		},
		{
			"all programs as another user",
			rule(`{"username":"carl"}`, everywhere, `"Cmnd_Specs":[{"runasusers":[{"username":"web"}],"Commands":[{"command":"ALL"}]}]}`),
			"root=root carl=sudo for some commands dora= eve= fred=group docker",
		},
		{
			"all programs as root by its number",
			rule(`{"username":"carl"}`, everywhere, `"Cmnd_Specs":[{"runasusers":[{"userid":0}],"Commands":[{"command":"ALL"}]}]}`),
			"root=root carl=sudo dora= eve= fred=group docker",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, rootHead+people+"\n@> passwords\nroot:set:\n\n@> sudoers\n{\"User_Specs\":["+test.rules+"]}\n"+settingsOfSSH+everybody()+tail)
			if admins(got) != test.want {
				t.Errorf("administrators are %s\nwant %s", admins(got), test.want)
			}

			expectUnread(t, got)
		})
	}
}

func TestSaysWhenSudoAsksForThePasswordOfRoot(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+people+"\n@> passwords\nroot:set:\n\n@> sudoers\n"+`{"Defaults":[{"Options":[{"env_reset":true}]},{"Options":[{"targetpw":true}]}],
"User_Specs":[{"User_List":[{"username":"ALL"}],"Host_List":[{"hostname":"ALL"}],"Cmnd_Specs":[{"Commands":[{"command":"ALL"}]}]}]}
`+settingsOfSSH+everybody()+tail)
	if admin := got.Users[1].Admin; admin != "sudo with the password of root" {
		t.Errorf("carl is an administrator by %q", admin)
	}
}

func TestNamesTheRulesThatAreNotRead(t *testing.T) {
	t.Parallel()

	const passwords = "\n@> passwords\nroot:set:\n"

	for _, test := range []struct{ name, answer, admins, unread string }{
		{
			"no program", "\n@> sudoers\n@. 127\n", "root=root carl=group sudo dora= eve=group sudo fred=group docker",
			"rules for sudo: the server has no program for it",
		},
		{"no sense", "\n@> sudoers\n{\n", "root=root carl=group sudo dora= eve=group sudo fred=group docker", "rules for sudo: it makes no sense"},
		{"no sudo", "", onlyDocker, ""},
		{"doas", "\n@> doas\n", onlyDocker, "rules for doas: they are not read"},
		{
			"a netgroup", "\n@> sudoers\n{\"User_Specs\":[{\"User_List\":[{\"netgroup\":\"x\"}],\"Host_List\":[{\"hostname\":\"ALL\"}]}]}\n",
			onlyDocker, "rules for sudo for a netgroup: who is in it is not known here",
		},
		{
			"an address", "\n@> sudoers\n{\"User_Specs\":[{\"User_List\":[{\"username\":\"carl\"}],\"Host_List\":[{\"networkaddr\":\"10.0.0.0/8\"}]}]}\n",
			onlyDocker, "rules for sudo for an address: whether they hold here is not known",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, rootHead+people+passwords+test.answer+settingsOfSSH+everybody()+tail)
			if admins(got) != test.admins {
				t.Errorf("administrators are %s\nwant %s", admins(got), test.admins)
			}

			if test.unread == "" {
				expectUnread(t, got)
			} else {
				expectUnread(t, got, test.unread)
			}
		})
	}
}

func TestReadsAllKeysOfALargeFile(t *testing.T) {
	t.Parallel()

	const count = 201

	file := strings.Repeat("ssh-ed25519 "+ed25519+" "+strings.Repeat("x", 400)+"\n", count)

	got := read(t, rootHead+people+"\n@> passwords\nroot:set:\n"+settingsOfSSH+everybody()+"\n@> keys carl\n"+file+tail)
	if keys := got.Users[1].Keys; len(keys) != count {
		t.Errorf("%d keys, want %d", len(keys), count)
	}

	got = read(t, rootHead+people+"\n@> passwords\nroot:set:\n"+settingsOfSSH+everybody()+"\n@> keys carl\n"+file+"@. 52\n"+tail)
	if keys := got.Users[1].Keys; keys != nil {
		t.Errorf("%d keys from a file that was cut off, want none known", len(keys))
	}

	expectUnread(t, got, "keys of carl: it is too large")
}

func TestReadsWhatTheSSHServerAllowsEachUser(t *testing.T) {
	t.Parallel()

	const matched = "permitrootlogin prohibit-password\npasswordauthentication yes\n"

	got := read(t, rootHead+people+"\n@> passwords\nroot:set:\n"+settingsOfSSH+`allowusers root carl
denygroups staff

@> sshd settings
PasswordAuthentication no
Match User carl Address 10.0.0.0/8
  PasswordAuthentication yes

@> sshd root
`+matched+`
@> sshd carl
`+matched+`
@> sshd dora
passwordauthentication no

@> sshd eve
@. 255
`+tail)

	found := map[string]string{}

	for i := range got.Users {
		user := &got.Users[i]
		found[user.Name] = "not known"
		if user.SSHPassword != nil {
			found[user.Name] = strconv.FormatBool(*user.SSHPassword)
		}
	}

	equal(t, "passwords over SSH", found, `{"carl":"true","dora":"false","eve":"not known","fred":"not known","root":"false"}`)
	equal(t, "ssh", got.SSH, `{"passwords":false,"root":"prohibit-password","limits":["allowusers root carl","denygroups staff"]}`)
	expectUnread(t, got, "settings of the SSH server for some addresses: they are read as for an address outside",
		"whether a password is enough for eve, fred: sshd did not tell")
}

func TestNamesTheKeysThatAreElsewhere(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+people+`
@> passwords
root:set:

@> sshd
permitrootlogin yes
passwordauthentication yes
authorizedkeysfile %h/.ssh/authorized_keys .ssh/authorized_keys2 /etc/keys/%u
authorizedkeyscommand /usr/bin/ask --token secret

@> sshd root
permitrootlogin yes
passwordauthentication yes
`+closedToPasswords("carl", "dora", "eve", "fred")+`
@> keys carl
@. 46

@> keys dora
ssh-ed25519 `+ed25519+`
`+tail)

	if keys := got.Users[1].Keys; keys != nil {
		t.Errorf("keys of carl = %+v, want not known", keys)
	}

	if keys := got.Users[2].Keys; len(keys) != 1 {
		t.Errorf("keys of dora = %+v, want one", keys)
	}

	if allowed := got.Users[0].SSHPassword; allowed == nil || !*allowed {
		t.Error("root may use a password")
	}

	expectUnread(t, got, "keys in /etc/keys/%u: only .ssh in the home of each user is looked at",
		"keys from /usr/bin/ask: only .ssh in the home of each user is looked at")
}

func TestSaysWhatAnOrdinaryUserCannotSee(t *testing.T) {
	t.Parallel()

	var closed strings.Builder
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		closed.WriteString("\n@> keys " + name + "\n@. 44\n")
	}

	got := read(t, head+strings.Replace(people, "@> nsswitch\n@. 46\n", "@> nsswitch\npasswd: files systemd sss [NOTFOUND=return] ldap # nis\ngroup: files\nhosts: dns\n", 1)+
		closed.String()+"\n@> keys carl\n@. 46\n"+tail)
	equal(t, "ssh", got.SSH, null)

	if carl := got.Users[1]; carl.Keys != nil || carl.Admin != "group sudo" {
		t.Errorf("carl = %+v, want the group sudo and keys that are not known", carl)
	}

	expectUnread(t, got, "users from sss: only the files of the server are read", "users from ldap: only the files of the server are read",
		"keys of a, b, c, d, e and 2 others: it needs root", "passwords and rules for sudo: it needs root", "settings of the SSH server: it needs root")
}

func TestDoesNotNameADirectoryThatNobodyUses(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+strings.Replace(people, "@> nsswitch\n@. 46\n", "@> nsswitch\npasswd: files sss\n\n@> no sssd\n", 1)+
		"\n@> passwords\nroot:set:\n"+settingsOfSSH+everybody()+tail)
	expectUnread(t, got)
}

func TestSaysWhenTheAccountsAreClosed(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+people+"\n@> passwords\n@. 2\n"+tail)
	expectUnread(t, got, "passwords: /etc/shadow could not be read", "settings of the SSH server: there is no sshd to ask")

	got = read(t, rootHead+people+"\n@> passwords\nroot:set:\n\n@> sshd\n@. 255\n"+tail)
	expectUnread(t, got, "settings of the SSH server: sshd gave no answer")

	got = read(t, rootHead+"\n@= users\n\n@> passwd\n@. 52\n"+tail)
	equal(t, "users", got.Users, null)
	expectUnread(t, got, "users: it is too large")
}
