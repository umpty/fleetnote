package probe_test

import (
	"strings"
	"testing"
)

const (
	everywhere = `"Host_List":[{"hostname":"ALL"}]`
	allAsRoot  = `"Cmnd_Specs":[{"runasusers":[{"username":"ALL"}],"Commands":[{"command":"ALL"}]}]`
	carlOnly   = `"User_List":[{"username":"carl"}]`
	carlIs     = "root=root carl=%s dora= eve= fred=group docker"
	viaSudo    = "sudo"
	partly     = "sudo for some commands"
	asRoot     = "sudo with the password of root"
)

const (
	asksAgain  = `{"authenticate":true}`
	oneCommand = `{"command":"/bin/id"}`
	anEditor   = `{"command":"sudoedit"}`
	ofTarget   = `{"Options":[{"targetpw":true}]}`
	notHere    = "all rules for sudo of carl: whether a rule holds on this server is not known"
	onlyCarl   = "root=root carl=sudo dora= eve= fred=group docker"
)

// ruled returns an answer with these rules, settings, and settings for the user that somebody becomes.
func ruled(rules, defaults, whoToBecome string) string {
	return rootHead + clock + people + "\n@> passwords\nroot:set:\n\n@> sudoers\n{\"User_Specs\":[" + rules + `],"Defaults":[` + defaults + "]}\n" +
		strings.Replace(become, "become\n", "become\n"+whoToBecome, 1) + settingsOfSSH + everybody() + tail
}

func TestKnowsWhichServerARuleIsFor(t *testing.T) {
	t.Parallel()

	// The server is named lab, and has the addresses 10.2.3.4/16 and fd00::5/64.
	for _, test := range []struct{ hosts, admin, unread string }{
		{`{"hostname":"la*"}`, viaSudo, ""},
		{`{"hostname":"L?B"}`, viaSudo, ""},
		{`{"hostname":"[!x]ab"}`, viaSudo, ""},
		{`{"hostname":"[!l]ab"}`, "", ""},
		{`{"hostname":"lab.example"}`, "", ""},
		{`{"hostname":"web1-*"}`, "", ""},
		{`{"hostname":"ALL"},{"hostname":"la*","negated":true}`, "", ""},
		{`{"hostname":"la*","negated":true},{"hostname":"ALL"}`, viaSudo, ""},
		{`{"networkaddr":"10.2.3.4"}`, viaSudo, ""},
		{`{"networkaddr":"10.2.0.0"}`, viaSudo, ""},
		{`{"networkaddr":"10.2.0.0/16"}`, viaSudo, ""},
		{`{"networkaddr":"10.2.0.0/255.255.0.0"}`, viaSudo, ""},
		{`{"networkaddr":"10.0.0.0/8"}`, viaSudo, ""},
		{`{"networkaddr":"10.2.9.9/16"}`, viaSudo, ""},
		{`{"networkaddr":"10.9.0.0/16"}`, "", ""},
		{`{"networkaddr":"10.2.3.5"}`, "", ""},
		{`{"networkaddr":"127.0.0.1"}`, "", ""},
		{`{"networkaddr":"fd00::/64"}`, viaSudo, ""},
		{`{"networkaddr":"fd00::5"}`, viaSudo, ""},
		{`{"networkaddr":"10.2.0.0/99"}`, "", notHere},
		{`{"networkaddr":"10.2.0.0/255.0.255.0"}`, "", notHere},
		{`{"hostname":"[l"}`, "", notHere},
		{`{"netgroup":"farm"}`, "", notHere},
		{`{"netgroup":"farm"},{"hostname":"lab"}`, viaSudo, ""},
	} {
		t.Run(test.hosts, func(t *testing.T) {
			t.Parallel()

			got := read(t, ruled(`{`+carlOnly+`,"Host_List":[`+test.hosts+`],`+allAsRoot+`}`, "", ""))
			if want := strings.Replace(carlIs, "%s", test.admin, 1); admins(got) != want {
				t.Errorf("administrators are %s\nwant %s", admins(got), want)
			}

			if test.unread == "" {
				expectUnread(t, got)
			} else {
				expectUnread(t, got, test.unread)
			}
		})
	}

	got := read(t, strings.Replace(ruled(`{`+carlOnly+`,"Host_List":[{"networkaddr":"10.2.3.4"}],`+allAsRoot+`}`, "", ""),
		"1: lo    inet 127.0.0.1/8 scope host lo\n", "@. 127\n@> x\n", 1))
	expectUnread(t, got, notHere)

	// Sudo asks a name server for the full name then.
	got = read(t, ruled(`{`+carlOnly+`,"Host_List":[{"hostname":"lab.example"}],`+allAsRoot+`}`, `{"Options":[{"fqdn":true}]}`, ""))
	expectUnread(t, got, notHere)
}

func TestKnowsForWhomARuleIs(t *testing.T) {
	t.Parallel()

	const doubt = ": a rule is for a netgroup or for a group from elsewhere"

	for _, test := range []struct{ users, admins, unread string }{
		{`{"username":"CARL"}`, onlyCarl, ""},
		{`{"usergroup":"SUDO"}`, "root=root carl=sudo dora= eve=sudo fred=group docker", ""},
		{`{"usergid":999}`, "root=root carl= dora= eve= fred=sudo, group docker", ""},
		{`{"username":"ALL"},{"usergroup":"sudo","negated":true}`, "root=root carl= dora=sudo eve= fred=sudo, group docker", ""},
		{`{"netgroup":"admins"}`, onlyDocker, "all rules for sudo of root, carl, dora, eve, fred" + doubt},
		{`{"nonunixgroup":"admins"},{"username":"carl"}`, onlyCarl, "all rules for sudo of root, dora, eve, fred" + doubt},
	} {
		t.Run(test.users, func(t *testing.T) {
			t.Parallel()

			got := read(t, ruled(`{"User_List":[`+test.users+`],`+everywhere+`,`+allAsRoot+`}`, "", ""))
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

func TestResolvesNamesInTheRules(t *testing.T) {
	t.Parallel()

	const (
		crew       = `{"useralias":"CREW"}`
		thisHost   = `{"hostname":"lab"}`
		everything = `{"command":"ALL"}`
		becomeRoot = `{"username":"root"}`
	)

	const names = `],"User_Aliases":{"CREW":[{"username":"carl"},{"username":"dora","negated":true}],"ALLOWED":[{"useralias":"CREW"}],"ROUND":[{"useralias":"ROUND"}]},` +
		`"Host_Aliases":{"HERE":[{"hostname":"la?"}]},"Runas_Aliases":{"BOSS":[{"username":"root"}]},"Command_Aliases":{"SHELLS":[{"command":"/bin/sh"}],"EVERY":[{"command":"ALL"}]},"More":[`

	for _, test := range []struct{ users, hosts, become, commands, admin string }{
		{crew, `{"hostalias":"HERE"}`, `{"runasalias":"BOSS"}`, `{"cmndalias":"EVERY"}`, viaSudo},
		{`{"useralias":"ALLOWED"}`, thisHost, becomeRoot, `{"cmndalias":"SHELLS"}`, partly},
		{`{"username":"ALL"},{"useralias":"CREW","negated":true}`, thisHost, becomeRoot, everything, ""},
		{crew, `{"hostalias":"HERE","negated":true}`, becomeRoot, everything, ""},
		{crew, thisHost, `{"runasalias":"BOSS","negated":true}`, oneCommand, partly},
		{`{"useralias":"CARL"}`, `{"hostalias":"LAB"}`, `{"runasalias":"root"}`, everything, viaSudo},
		{crew, thisHost, becomeRoot, `{"cmndalias":"NONE"}`, ""},
		{`{"useralias":"ROUND"}`, thisHost, becomeRoot, everything, ""},
	} {
		rule := `{"User_List":[` + test.users + `],"Host_List":[` + test.hosts + `],"Cmnd_Specs":[{"runasusers":[` + test.become + `],"Commands":[` + test.commands + `]}]}`

		got := read(t, ruled(rule, names, ""))
		if strings.Join(got.Users[1].Admin, ", ") != test.admin {
			t.Errorf("%s makes carl %q, want %q", rule, got.Users[1].Admin, test.admin)
		}

		if strings.Contains(test.commands, "NONE") {
			expectUnread(t, got, "all rules for sudo of carl: the word NONE in a rule is not understood")
		} else {
			expectUnread(t, got)
		}
	}

	rules := func(shell string) string {
		return read(t, ruled(`{`+carlOnly+`,`+everywhere+`,"Cmnd_Specs":[{"Commands":[{"cmndalias":"SHELLS"}]}]}`, strings.Replace(names, "/bin/sh", shell, 1), "")).Users[1].Rules
	}
	if rules("/bin/sh") == rules("/bin/bash") {
		t.Error("another command behind a name is no change")
	}
}

// Nothing in a rule is passed over in silence: it gives a right, or it is named.
func TestNamesWhatItDoesNotUnderstandInARule(t *testing.T) {
	t.Parallel()

	const (
		of      = "all rules for sudo of carl: "
		strange = of + "a word in a rule is not understood"
		edits   = "sudo to edit every file"
	)

	for _, test := range []struct{ commands, options, defaults, admin, unread string }{
		{anEditor, "", "", edits, ""},
		{`{"command":"sudoedit"},{"command":"/bin/id"}`, "", "", edits + ", " + partly, ""},
		{anEditor, asksAgain, `{"Options":[{"targetpw":true},{"exempt_group":"docker"}]}`, edits + " with the password of root", ""},
		{anEditor, asksAgain, `{"Options":[{"targetpw":true},{"exempt_group":"sudo"}]}`, edits, ""},
		{`{"command":"sudoedit /etc/motd"}`, "", "", partly, ""},
		{anEditor, "", ofTarget, edits + " with the password of root", ""},
		{anEditor, `{"authenticate":false}`, ofTarget, edits, ""},
		{`{"command":"sudoedit"},{"command":"sudoedit","negated":true}`, "", "", "", ""},
		{`{"command":"ALL"},{"command":"sudoedit","negated":true}`, "", "", viaSudo, ""},
		{`{"command":"sudoedit"},{"command":"ALL","negated":true}`, "", "", "", ""},
		{`{"command":"list"}`, "", "", "", ""},
		{`{"command":"^.*$"}`, "", "", partly, of + "a pattern in a rule can be for every command"},
		{`{"command":"ALL","sha256":"abc"}`, "", "", partly, ""},
		{`{"cmndalias":"GONE"}`, "", "", "", of + "the word GONE in a rule is not understood"},
		{`{"command":"very secret"}`, "", "", "", strange},
		{`{"something":"new"}`, "", "", "", strange},
		{`{"something":"new"},{"command":"ALL"}`, "", "", viaSudo, strange},
		{oneCommand, `{"runchroot":"/srv"},{"noexec":true}`, "", partly, ""},
		{oneCommand, `{"brandnew":true}`, "", partly, of + "the word brandnew in a rule is not understood"},
		{`7`, "", "", "", of + "a rule makes no sense"},
	} {
		rule := `{` + carlOnly + `,` + everywhere + `,"Cmnd_Specs":[{"runasusers":[{"username":"root"}],"Options":[` + test.options + `],"Commands":[` + test.commands + `]}]}`

		got := read(t, ruled(rule, test.defaults, ""))
		if admin := strings.Join(got.Users[1].Admin, ", "); admin != test.admin {
			t.Errorf("%s makes carl %q, want %q", rule, admin, test.admin)
		}

		if test.unread == "" {
			expectUnread(t, got)
		} else {
			expectUnread(t, got, test.unread)
		}
	}
}

// The settings of docker can give its socket to any group.
func TestCountsTheGroupOfDocker(t *testing.T) {
	t.Parallel()

	const docker = "\n@> docker group\n"

	with := func(item string) string { return strings.Replace(ruled("", "", ""), tail, item+tail, 1) }

	for _, test := range []struct{ item, want string }{
		{"999", "root=root carl= dora= eve= fred=group docker"},
		{"27", "root=root carl=group sudo dora= eve=group sudo fred=group docker"},
		{"sudo", "root=root carl=group sudo dora= eve=group sudo fred=group docker"},
		{"", onlyDocker},
	} {
		if got := admins(read(t, with(docker+test.item+"\n"))); got != test.want {
			t.Errorf("group %q: administrators are %s\nwant %s", test.item, got, test.want)
		}
	}

	expectUnread(t, read(t, with(docker+"\n@. 44\n")), "the group that may use docker: it was refused, also to root")
}

func TestAsksThePasswordOfTheLastRule(t *testing.T) {
	t.Parallel()

	rule := func(option string) string {
		return `{` + carlOnly + `,` + everywhere + `,"Cmnd_Specs":[{"runasusers":[{"username":"root"}],"Options":[` + option + `],"Commands":[` + anEditor + `]}]}`
	}

	for rules, want := range map[string]string{
		rule(`{"authenticate":false}`) + "," + rule(""): "sudo to edit every file with the password of root",
		rule("") + "," + rule(`{"authenticate":false}`): "sudo to edit every file",
	} {
		if admin := read(t, ruled(rules, ofTarget, "")).Users[1].Admin; strings.Join(admin, ", ") != want {
			t.Errorf("carl is an administrator by %q, want %q", admin, want)
		}
	}
}

func TestShowsEveryWayToRoot(t *testing.T) {
	t.Parallel()

	// fred is in the group docker, and the rule is one of no weight.
	got := read(t, ruled(`{"User_List":[{"username":"fred"}],`+everywhere+`,"Cmnd_Specs":[{"runasusers":[{"username":"root"}],"Commands":[{"command":"/usr/bin/uptime"}]}]}`, "", ""))
	if want := "root=root carl= dora= eve= fred=sudo for some commands, group docker"; admins(got) != want {
		t.Errorf("administrators are %s\nwant %s", admins(got), want)
	}
}

func TestFollowsTheRulesInTheirOrder(t *testing.T) {
	t.Parallel()

	specs := func(commands string) string {
		return `{` + carlOnly + `,` + everywhere + `,"Cmnd_Specs":[` + commands + `]}`
	}

	const (
		all     = `{"runasusers":[{"username":"ALL"}],"Commands":[{"command":"ALL"}]}`
		nothing = `{"runasusers":[{"username":"ALL"}],"Commands":[{"command":"ALL","negated":true}]}`
		one     = `{"runasusers":[{"username":"ALL"}],"Commands":[{"command":"/bin/id"}]}`
	)

	for _, test := range []struct{ name, rules, defaults, admin string }{
		{"taken back", specs(all + "," + nothing), "", ""},
		{"given again", specs(nothing) + "," + specs(all), "", viaSudo},
		{"one left", specs(all + "," + nothing + "," + one), "", partly},
		{"one taken back", specs(one + "," + `{"runasusers":[{"username":"ALL"}],"Commands":[{"command":"/bin/id","negated":true}]}`), "", ""},
		{"one taken back for root", specs(`{"Commands":[{"command":"/bin/id"}]}` + "," + `{"runasusers":[{"userid":0}],"Commands":[{"command":"ALL","negated":true}]}`), "", ""},
		{"one taken back for another", specs(`{"Commands":[{"command":"/bin/id"}]}` + "," + `{"runasusers":[{"username":"web"}],"Commands":[{"command":"ALL","negated":true}]}`), "", partly},
		{"taken back from all but root", specs(`{"runasusers":[{"username":"web"}],"Commands":[{"command":"/bin/id"}]}` + "," + `{"runasusers":[{"username":"ALL"},{"username":"root","negated":true}],"Commands":[{"command":"ALL","negated":true}]}`), "", ""},
		{"left for root", specs(`{"Commands":[{"command":"/bin/id"}]}` + "," + `{"runasusers":[{"username":"ALL"},{"username":"root","negated":true}],"Commands":[{"command":"ALL","negated":true}]}`), "", partly},
		{"left for a group", specs(`{"runasusers":[{"username":""}],"runasgroups":[{"usergroup":"docker"}],"Commands":[{"command":"ALL"}]}` + "," + nothing), "", partly},
		{"a group of the user", specs(`{"runasusers":[{"username":""}],"runasgroups":[{"usergroup":"sudo"}],"Commands":[{"command":"ALL"}]}`), "", ""},
		{"a group more than those of the user", specs(`{"runasusers":[{"username":""}],"runasgroups":[{"usergroup":"sudo"},{"usergroup":"docker"}],"Commands":[{"command":"ALL"}]}`), "", partly},
		{"as the own name", specs(`{"runasusers":[{"username":"carl"}],"Commands":[{"command":"ALL"}]}`), "", ""},
		{"as the own name by default", specs(`{"Commands":[{"command":"ALL"}]}`), `{"Options":[{"runas_default":"carl"}]}`, ""},
		{"never given", specs(`{"Commands":[{"command":"ALL","negated":true}]}`), "", ""},
		{"all but one", specs(`{"Commands":[{"command":"ALL"},{"command":"/bin/su","negated":true}]}`), "", viaSudo},
		{"as the user who asks", specs(`{"runasusers":[{"username":""}],"Commands":[{"command":"ALL"}]}`), "", ""},
		{"only a group", specs(`{"runasgroups":[{"usergroup":"docker"}],"Commands":[{"command":"ALL"}]}`), "", partly},
		{"another default", specs(`{"Commands":[{"command":"ALL"}]}`), `{"Options":[{"runas_default":"web"}]}`, partly},
		{"another default for somebody else", specs(`{"Commands":[{"command":"ALL"}]}`), `{"Binding":[{"username":"dora"}],"Options":[{"runas_default":"web"}]}`, viaSudo},
		{"not as root", specs(`{"runasusers":[{"username":"ALL"},{"userid":0,"negated":true}],"Commands":[{"command":"ALL"}]}`), "", partly},
		{"a group of root", specs(`{"runasusers":[{"usergroup":"root"}],"Commands":[{"command":"ALL"}]}`), "", viaSudo},
		{"over", specs(`{"Options":[{"notafter":"20261226000000Z"}],"Commands":[{"command":"ALL"}]}`), "", ""},
		{"later", specs(`{"Options":[{"notbefore":"20261228000000Z"}],"Commands":[{"command":"ALL"}]}`), "", ""},
		{"now", specs(`{"Options":[{"notbefore":"20261226000000Z"},{"notafter":"20261228000000Z"}],"Commands":[{"command":"ALL"}]}`), "", viaSudo},
		{"a name for nothing", specs(`{"Commands":[{"command":"SHELLS"}]}`), "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got, want := admins(read(t, ruled(test.rules, test.defaults, ""))), strings.Replace(carlIs, "%s", test.admin, 1); got != want {
				t.Errorf("administrators are %s\nwant %s", got, want)
			}
		})
	}

	got := read(t, ruled(specs(`{"runasusers":[{"netgroup":"x"}],"Commands":[{"command":"ALL"}]}`), "", ""))
	expectUnread(t, got, "all rules for sudo of carl: whether a rule is for root is not known")
}

func TestKnowsWhosePasswordSudoAsksFor(t *testing.T) {
	t.Parallel()

	rule := func(options string) string {
		return `{` + carlOnly + `,` + everywhere + `,"Cmnd_Specs":[{"Options":[` + options + `],"Commands":[{"command":"ALL"}]}]}`
	}

	const free = `{"authenticate":false}`

	for _, test := range []struct{ name, options, defaults, become, admin string }{
		{"for all", "", ofTarget, "", asRoot},
		{"for this user", "", `{"Binding":[{"username":"carl"}],"Options":[{"rootpw":true}]}`, "", asRoot},
		{"for another user", "", `{"Binding":[{"username":"dora"}],"Options":[{"targetpw":true}]}`, "", viaSudo},
		{"for a group", "", `{"Binding":[{"usergroup":"sudo"}],"Options":[{"targetpw":true}]}`, "", asRoot},
		{"for this server", "", `{"Binding":[{"hostname":"lab"}],"Options":[{"targetpw":true}]}`, "", asRoot},
		{"for another server", "", `{"Binding":[{"hostname":"web"}],"Options":[{"targetpw":true}]}`, "", viaSudo},
		{"for one command", "", `{"Binding":[{"command":"/bin/id"}],"Options":[{"targetpw":true}]}`, "", viaSudo},
		{"for all commands", "", `{"Binding":[{"command":"ALL"}],"Options":[{"targetpw":true}]}`, "", asRoot},
		{"as root", "", "", `{"Binding":[{"username":"root"}],"Options":[{"targetpw":true}]}`, asRoot},
		{"as another", "", "", `{"Binding":[{"username":"carl"}],"Options":[{"targetpw":true}]}`, viaSudo},
		{"taken back", "", `{"Options":[{"targetpw":true}]},{"Binding":[{"username":"carl"}],"Options":[{"targetpw":false}]}`, "", viaSudo},
		{"without a password", free, ofTarget, "", viaSudo},
		{"without a password by a setting", "", `{"Options":[{"targetpw":true},` + free + `]}`, "", viaSudo},
		{"with a password after all", asksAgain, `{"Options":[{"targetpw":true},` + free + `]}`, "", asRoot},
		{"of a group that is let off", "", `{"Options":[{"targetpw":true},{"exempt_group":"sudo"}]}`, "", viaSudo},
		{"of the one to become", "", `{"Options":[{"runaspw":true}]}`, "", asRoot},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			whoToBecome := test.become
			if whoToBecome != "" {
				whoToBecome = `{"Defaults":[` + whoToBecome + `]}`
			}

			if got, want := admins(read(t, ruled(rule(test.options), test.defaults, whoToBecome))), strings.Replace(carlIs, "%s", test.admin, 1); got != want {
				t.Errorf("administrators are %s\nwant %s", got, want)
			}
		})
	}

	got := read(t, ruled(rule(""), `{"Binding":[{"netgroup":"x"}],"Options":[{"targetpw":true}]},{"Binding":[{"netgroup":"x"}],"Options":[{"lecture":true}]}`, ""))
	expectUnread(t, got, "all rules for sudo of root, carl, dora, eve, fred: whether a setting of sudo holds is not known")

	first, second := read(t, ruled(rule(""), "", "")), read(t, ruled(rule(""), ofTarget, ""))
	if first.Users[1].Rules == second.Users[1].Rules {
		t.Error("another password leaves the digest of the rules as it was")
	}
}
