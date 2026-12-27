package probe_test

import (
	"strings"
	"testing"
)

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

const (
	usualSSH  = "permitrootlogin prohibit-password\npubkeyauthentication yes\npasswordauthentication yes\n"
	noWay     = "no" + " no"
	bothWays  = "yes" + " yes"
	onlyByKey = "no yes"
	notTold   = "? ?"
	isSet     = "set:"
	isNone    = "none:"
)

func TestKnowsHowSSHLetsAUserIn(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, state, settings, want, unread string }{
		{"both", isSet, usualSSH, bothWays, ""},
		{"only a key", isSet, "pubkeyauthentication yes\npasswordauthentication no\n", onlyByKey, ""},
		{"only a password", isSet, "pubkeyauthentication no\npasswordauthentication yes\n", "yes no", ""},
		{"a dialog with PAM", isSet, "pubkeyauthentication yes\npasswordauthentication no\nkbdinteractiveauthentication yes\nusepam yes\n", bothWays, ""},
		{"a dialog without PAM", isSet, "pubkeyauthentication yes\npasswordauthentication no\nkbdinteractiveauthentication yes\nusepam no\n", onlyByKey, ""},
		{"expired", "set:20000", usualSSH, noWay, ""},
		{"barred without PAM", "barred:", usualSSH, noWay, ""},
		{"barred with PAM", "barred:", usualSSH + "usepam yes\n", bothWays, ""},
		{"an empty password", isNone, usualSSH, onlyByKey, ""},
		{"an empty password that is allowed", isNone, usualSSH + "permitemptypasswords yes\n", bothWays, ""},
		{"an empty password and a list of methods", isNone, usualSSH + "permitemptypasswords yes\nauthenticationmethods publickey password\n", onlyByKey, ""},
		{"on the list", isSet, usualSSH + "allowusers dora\nallowusers c*\n", bothWays, ""},
		{"not on the list", isSet, usualSSH + "allowusers dora\n", noWay, ""},
		{"kept out", isSet, usualSSH + "denyusers ca?l\n", noWay, ""},
		{"a group", isSet, usualSSH + "allowgroups su*\n", bothWays, ""},
		{"a group with a space", isSet, usualSSH + "allowgroups domain sudo\n", noWay, ""},
		{"no group", isSet, usualSSH + "allowgroups staff\n", noWay, ""},
		{"a group kept out", isSet, usualSSH + "denygroups sudo\n", noWay, ""},
		{"from everywhere", isSet, usualSSH + "allowusers carl@*\n", bothWays, ""},
		{"from one place", isSet, usualSSH + "allowusers carl@10.0.0.*\n", notTold, "how SSH lets in carl: it depends on where the login comes from"},
		{"kept out from one place", isSet, usualSSH + "denyusers carl@10.0.0.*\n", notTold, "how SSH lets in carl: it depends on where the login comes from"},
		{"one method", isSet, usualSSH + "authenticationmethods publickey\n", onlyByKey, ""},
		{"one of two", isSet, usualSSH + "authenticationmethods publickey keyboard-interactive:pam\n", onlyByKey, ""},
		{"a dialog that is on", isSet, usualSSH + "usepam yes\nkbdinteractiveauthentication yes\nauthenticationmethods keyboard-interactive:pam\n", "yes no", ""},
		{"a password that is off", isSet, "pubkeyauthentication yes\nusepam yes\nkbdinteractiveauthentication yes\nauthenticationmethods password publickey\n", onlyByKey, ""},
		{"any", isSet, usualSSH + "authenticationmethods any\n", bothWays, ""},
		{"two together", isSet, usualSSH + "authenticationmethods publickey,password\n", notTold, "how SSH lets in carl: it asks for more than one thing"},
		{"two keys", isSet, usualSSH + "authenticationmethods publickey,publickey\n", onlyByKey, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := read(t, rootHead+clock+people+"\n@> passwords\nroot:set:\ncarl:"+test.state+"\n"+settingsOfSSH+
				"\n@> sshd carl\n"+test.settings+closedToPasswords("root", "dora", "eve", "fred")+tail)

			carl := got.Users[1]
			if ways := told(carl.SSHPassword) + " " + told(carl.SSHKey); ways != test.want {
				t.Errorf("password and key: %s, want %s", ways, test.want)
			}

			if test.unread == "" {
				expectUnread(t, got)
			} else {
				expectUnread(t, got, test.unread)
			}
		})
	}
}

// sshd puts a space between the paths of keys, and says nothing about one inside a path.
func TestNamesKeysInAPathWithASpace(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		setting, answer string
		known           bool
	}{
		{`AuthorizedKeysFile "/etc/ssh/my keys/%u"`, "/etc/ssh/my keys/%u", false},
		{`  authorizedkeysfile=.ssh/a '/etc/my keys'`, ".ssh/a /etc/my keys", false},
		{`AuthorizedKeysFile /etc/my\ keys`, "/etc/my keys", false},
		{`AuthorizedKeysFile "/etc/ssh/keys/%u"`, "/etc/ssh/keys/%u", true},
		{`#AuthorizedKeysFile "/etc/ssh/my keys/%u"`, ".ssh/authorized_keys", true},
	} {
		got := read(t, rootHead+clock+people+"\n@> passwords\nroot:set:\n"+settingsOfSSH+"\n@> sshd settings /etc/ssh/sshd_config\n"+test.setting+"\n\n@. 0 0\n"+
			"\n@> sshd carl\n"+usualSSH+"authorizedkeysfile "+test.answer+"\n"+closedToPasswords("root", "dora", "eve", "fred")+"\n@> keys carl\n@. 46\n"+tail)

		if known := got.Users[1].Keys != nil; known != test.known {
			t.Errorf("%s: keys = %#v", test.setting, got.Users[1].Keys)
		}

		if test.known {
			expectUnread(t, got)
		} else {
			expectUnread(t, got, "keys of carl: the path of their file has a space")
		}
	}
}

func TestKnowsWhatPAMTakes(t *testing.T) {
	t.Parallel()

	const settings = usualSSH + "permitemptypasswords yes\n"

	for _, test := range []struct{ state, settings, pam, want string }{
		{isNone, settings + "usepam yes\n", "nullok", bothWays},
		{isNone, settings + "usepam yes\n", "", onlyByKey},
		{isNone, settings + "usepam no\n", "", bothWays},
		{isSet, settings + "usepam yes\n", "", bothWays},
	} {
		got := read(t, rootHead+clock+people+"\n@> passwords\nroot:set:\ncarl:"+test.state+"\n"+settingsOfSSH+
			"\n@> sshd carl\n"+test.settings+"\n@> pam\n"+test.pam+"\n\n@. 0 0\n"+closedToPasswords("root", "dora", "eve", "fred")+tail)

		if ways := told(got.Users[1].SSHPassword) + " " + told(got.Users[1].SSHKey); ways != test.want {
			t.Errorf("%+v: %s", test, ways)
		}
	}

	got := read(t, rootHead+clock+people+"\n@> passwords\nroot:set:\n"+strings.Replace(settingsOfSSH, "permitrootlogin", "usepam yes\npermitrootlogin", 1)+everybody()+"\n@> pam\nnullok\nmodule pam_access\n\n@. 0 0\n"+tail)
	expectUnread(t, got, "what pam_access asks of a login over SSH: only the settings of the SSH server are judged")
}

func TestKnowsHowRootGetsIn(t *testing.T) {
	t.Parallel()

	for setting, want := range map[string]string{"yes": bothWays, "prohibit-password": onlyByKey, "without-password": onlyByKey, "no": noWay} {
		got := read(t, rootHead+people+"\n@> passwords\nroot:set:\n"+settingsOfSSH+"\n@> sshd root\n"+
			strings.Replace(usualSSH, "prohibit-password", setting, 1)+closedToPasswords("carl", "dora", "eve", "fred")+tail)

		root := got.Users[0]
		if ways := told(root.SSHPassword) + " " + told(root.SSHKey); ways != want {
			t.Errorf("%s: password and key: %s, want %s", setting, ways, want)
		}
	}
}

func TestNamesWhatHoldsForSomeLoginsOnly(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+people+"\n@> passwords\nroot:set:\n"+settingsOfSSH+everybody()+`
@> sshd settings /etc/ssh/sshd_config
# Match Address 1.2.3.4
Match User carl
Match Group staff User address
Match all
Match invalid-user
  Match	Address 10.0.0.0/8,!10.1.0.0/16

@> sshd settings /srv/more/lan.conf
match user="carl" LocalPort=2222
PasswordAuthentication yes

@> sshd settings /srv/more/closed.conf
@. 45

@> other logins
program dropbear
file /etc/ssh/second
option PermitRootLogin

@> keytab
`+tail)

	expectUnread(t, got,
		"settings of the SSH server for Address 10.0.0.0/8,!10.1.0.0/16: they hold for some logins only, and one from outside is judged",
		"settings of the SSH server for user carl LocalPort 2222: they hold for some logins only, and one from outside is judged",
		"settings of the SSH server in /srv/more/closed.conf: a user made it lead to a file of somebody else",
		"logins through dropbear: only the settings of OpenSSH are read",
		"settings of an SSH server in /etc/ssh/second: only those of the usual one are read",
		"setting PermitRootLogin of an SSH server: it stands on its command line")
}

func TestNamesTheKeysThatNoFileTells(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+people+`
@> passwords
root:set:

@> sshd
permitrootlogin yes
gssapiauthentication yes
hostbasedauthentication yes

@> keytab

@> sshd root
permitrootlogin yes
trustedusercakeys /etc/ssh/ca.pub

@> sshd carl
trustedusercakeys /etc/ssh/ca.pub
authorizedkeyscommand /usr/bin/ask --token secret

@> sshd dora
authorizedkeyscommand /usr/bin/ask --token secret

@> sshd eve
@. 255

@> keys carl
@. 46

@> keys dora
ssh-ed25519 `+ed25519+` command="x"

@> keys eve
@. 46
`+tail)

	if got.Users[1].Keys != nil || len(got.Users[2].Keys) != 1 || got.Users[3].Keys != nil {
		t.Errorf("keys = %+v", got.Users)
	}

	if comment := got.Users[2].Keys[0].Comment; comment != "" {
		t.Errorf("comment = %q, though it can be a command", comment)
	}

	expectUnread(t, got,
		"logins with Kerberos: who has an account there is not known here",
		"logins from trusted servers: they are not read",
		"logins with certificates that /etc/ssh/ca.pub signs: who has one is not known here",
		"keys of carl, dora from /usr/bin/ask: the program is not asked",
		"how SSH lets in eve, fred: sshd did not tell")
}
