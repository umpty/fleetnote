//go:build lab

// Package lab compares every fact with what the system itself says, on real systems in containers.
//
// It needs docker, and LAB_IMAGE names the image, such as debian:13.
package lab_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/report"
	"github.com/umpty/fleetnote/internal/server"
)

// machine is a server in a container with an id, or a virtual one without.
type machine struct {
	id, folder, binary string
}

func shell(t *testing.T, name string, arguments ...string) string {
	t.Helper()

	var stderr strings.Builder

	// A build of an image and the updates of a machine take the longest.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	command := exec.CommandContext(ctx, name, arguments...)
	command.Stderr = &stderr
	command.WaitDelay = 5 * time.Second

	output, err := command.Output()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s%s", name, arguments, err, output, stderr.String())
	}

	return strings.TrimRight(string(output), "\n")
}

// truth runs something on the server without fleetnote.
func (m machine) truth(t *testing.T, script string) string {
	t.Helper()

	if m.id == "" {
		return shell(t, "ssh", "-F", filepath.Join(m.folder, "ssh"), "root", script)
	}

	return shell(t, "docker", "exec", m.id, "sh", "-c", script)
}

func (m machine) rows(t *testing.T, script string) []string {
	t.Helper()

	found := strings.Fields(m.truth(t, script))
	slices.Sort(found)

	return slices.Compact(found)
}

func start(t *testing.T, arguments ...string) machine {
	t.Helper()

	image := os.Getenv("LAB_IMAGE")
	if image == "" {
		t.Skip("LAB_IMAGE is not set")
	}

	name := "fleetnote-lab-" + regexp.MustCompile(`\W+`).ReplaceAllString(image, "-")
	shell(t, "docker", "build", "--quiet", "--build-arg", "BASE="+image, "--tag", name, ".")

	arguments = append([]string{
		"run", "--detach", "--hostname", "lab", "--publish", "127.0.0.1::22", "--cpus", "3", "--memory", "2g",
		"--privileged", "--cgroupns", "private", "--tmpfs", "/run", "--env", "container=docker",
		"--volume", "/closed/disk",
	}, arguments...)
	id := shell(t, "docker", append(arguments, name)...)
	t.Cleanup(func() { shell(t, "docker", "rm", "--force", "--volumes", id) })

	made := machine{id: id, folder: t.TempDir()}
	// A layer of an image keeps no change of the times only, which is all that apt leaves on a list that is the same.
	made.truth(t, "chmod 644 /var/lib/apt/lists/*Release 2> /dev/null || true")
	made.binary = binary(t, made.folder)
	made.connect(t)

	return made
}

// connect gives a key to the users of the server, and its host key to ssh.
func (m machine) connect(t *testing.T) {
	t.Helper()

	key := filepath.Join(m.folder, "key")
	shell(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "lab key", "-f", key)
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}

	for home, user := range map[string]string{"/root": "root", "/home/ops": "ops"} {
		m.truth(t, fmt.Sprintf(`mkdir -p %[1]s/.ssh && printf '%%s\nfrom="10.0.0.1",command="echo very-secret-6 ssh-rsa AAAA" %%s\n' '%[3]s' '%[3]s' > %[1]s/.ssh/authorized_keys &&
			chown -R %[2]s %[1]s/.ssh && chmod 700 %[1]s/.ssh && chmod 600 %[1]s/.ssh/authorized_keys`, home, user, strings.TrimSpace(string(public))))
	}

	hostKey := strings.Join(strings.Fields(m.truth(t, "cat /etc/ssh/ssh_host_ed25519_key.pub"))[:2], " ")
	m.configure(t, shell(t, "docker", "inspect", "--format", `{{(index (index .NetworkSettings.Ports "22/tcp") 0).HostPort}}`, m.id), hostKey)
	m.wait(t)
}

// configure writes a configuration for ssh that knows only this server.
func (m machine) configure(t *testing.T, port, hostKey string) {
	t.Helper()

	write(t, filepath.Join(m.folder, "known"), "[127.0.0.1]:"+port+" "+hostKey+"\n")
	write(t, filepath.Join(m.folder, "ssh"), fmt.Sprintf(`Host root
  User root
Host ops
  User ops
Host *
  HostName 127.0.0.1
  Port %s
  IdentityFile %s
  IdentitiesOnly yes
  IdentityAgent none
  UserKnownHostsFile %s
  GlobalKnownHostsFile /dev/null
`, port, filepath.Join(m.folder, "key"), filepath.Join(m.folder, "known")))
}

// wait returns once root can log in.
func (m machine) wait(t *testing.T) {
	t.Helper()

	for deadline := time.Now().Add(5 * time.Minute); ; time.Sleep(time.Second) {
		output, err := exec.Command("ssh", "-o", "ConnectTimeout=20", "-F", filepath.Join(m.folder, "ssh"), "root", "true").CombinedOutput()
		if err == nil {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("ssh: %v\n%s", err, output)
		}
	}
}

// greet logs in as every user, because the first login of a user leaves more than the next one.
func (m machine) greet(t *testing.T) {
	t.Helper()
	// The kernel loads a module for this. fleetnote uses ss only where that is there.
	m.truth(t, "ss -Hltn")
	// At a full hour these start anacron, which writes down when it ran.
	m.truth(t, "systemctl stop cron crond cronie 2> /dev/null || true")

	for _, name := range []string{"root", "ops"} {
		shell(t, "ssh", "-F", filepath.Join(m.folder, "ssh"), name, "true")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fleetnote runs in a home of its own.
func (m machine) fleetnote(arguments ...string) *exec.Cmd {
	command := exec.Command(m.binary, append([]string{"--ssh-config", filepath.Join(m.folder, "ssh")}, arguments...)...)
	command.Env = append(os.Environ(), "HOME="+m.folder, "XDG_CONFIG_HOME="+m.folder+"/config", "XDG_STATE_HOME="+m.folder+"/state")

	return command
}

// read runs fleetnote, as root and as an ordinary user.
func (m machine) read(t *testing.T) (root, ops *server.Server, text string) {
	t.Helper()

	// One after the other: while root is logged in, nobody else can tell who holds the ports of root.
	const list = "ops backup=/srv/dumps backup=/root/x\n" +
		"root site=other.example backup=/srv/dumps \"backup=/srv/two words\" backup=/srv/missing backup=/root/x\n"

	command := m.fleetnote("--hosts", "-", "--json", "--parallel", "1")
	command.Stdin = strings.NewReader(list)
	command.Stderr = os.Stderr

	output, err := command.Output()
	if err != nil {
		t.Fatalf("fleetnote: %v\n%s", err, output)
	}

	var made report.Report
	if err := json.Unmarshal(output, &made); err != nil {
		t.Fatal(err)
	}

	return made.Servers[1], made.Servers[0], string(output)
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()

	first, _ := json.Marshal(got)
	second, _ := json.Marshal(want)

	if string(first) != string(second) {
		t.Errorf("%s:\n got %s\nwant %s", what, first, second)
	}
}

func near(t *testing.T, what string, got, want, tolerance uint64) {
	t.Helper()

	if max(got, want)-min(got, want) > tolerance {
		t.Errorf("%s = %d, want %d", what, got, want)
	}
}

func TestServer(t *testing.T) {
	m := start(t)
	systemd := m.truth(t, "[ -d /run/systemd/system ] && echo yes || true") == "yes"

	if systemd {
		m.truth(t, "systemctl is-system-running --wait > /dev/null || true; systemctl start restic.service; systemctl start broken.service || true; systemd-run --quiet /bin/false --password very-secret-11")
	} else {
		m.truth(t, "mkdir -p /run/openrc/failed; ln -sf /etc/init.d/nginx /run/openrc/failed/broken")
	}

	var (
		root, ops *server.Server
		text      string
	)

	m.greet(t)
	m.leavesNothing(t, "as root and as an ordinary user", func() { root, ops, text = m.read(t) })

	page := filepath.Join(m.folder, "page.html")
	shell(t, "sh", "-c", `"$@" > "$0"`, filepath.Join(m.folder, "text"), m.binary, "--ssh-config", filepath.Join(m.folder, "ssh"), "--no-save", "--html", page, "root", "ops")

	if found, _ := exec.Command("grep", "-r", "-l", "very-secret", m.folder).Output(); len(found) > 0 || strings.Contains(text, "very-secret") {
		t.Errorf("a secret is in the report or in what is stored: %s%s", found, regexp.MustCompile(`.*very-secret.*`).FindString(text))
	}

	for _, one := range []*server.Server{root, ops} {
		t.Run(one.Name, func(t *testing.T) {
			system(t, m, one)
			updates(t, m, one)
			ports(t, m, one)
			users(t, m, one)
			certificates(t, m, one)
			jobs(t, m, one, systemd)
			backups(t, one, systemd)
		})

		if systemd {
			says(t, one, "certificate of port 8443", "a connection would start the service behind it")
			same(t, "the service that sleeps", m.truth(t, "systemctl is-active sleeper.socket sleeper.service || true"), "active\ninactive")
		}
	}

	// Another version may fail at everything, and that is what one wants to see then.
	if t.Failed() && os.Getenv("LAB_FLEETNOTE") == "" {
		return
	}

	t.Run("changes", func(t *testing.T) { changes(t, m) })
	t.Run("silent port", func(t *testing.T) { silentPort(t, m) })
	t.Run("lists of packages", func(t *testing.T) { gaps(t, m) })
	t.Run("host key", func(t *testing.T) { hostKeys(t, m) })

	if systemd {
		t.Run("silent systemd", func(t *testing.T) { silentSystemd(t, m) })
	}
}

func system(t *testing.T, m machine, one *server.Server) {
	t.Helper()

	same(t, "login", one.Login, server.Login{User: one.Name, Root: one.Name == "root"})
	same(t, "complete", one.Complete, true)

	id := m.truth(t, `. /etc/os-release; echo "$ID"`)
	same(t, "system", one.System.ID, id)
	same(t, "kernel", one.System.Kernel, m.truth(t, "uname -r"))
	same(t, "architecture", one.System.Architecture, m.truth(t, "uname -m"))

	if one.System.SupportEnds == nil != one.System.Rolling {
		t.Errorf("no end of support for %s %s", id, one.System.Version)
	}

	const closed = "/closed/disk"
	if m.truth(t, "grep -c ' "+closed+" ' /proc/self/mounts || true") == "0" {
		t.Log("no disk under a closed folder")
	} else if one.Login.Root {
		same(t, "disk", slices.ContainsFunc(one.Disks, func(disk server.Disk) bool { return disk.Mount == closed }), true)
	} else {
		same(t, "a closed disk", slices.Contains(one.Unread, server.Unread{Topic: server.TopicDisk, What: "disk " + closed, Why: "it needs root"}), true)
	}

	disk := strings.Fields(m.truth(t, "df -Pk / | tail -n 1"))
	at := slices.IndexFunc(one.Disks, func(disk server.Disk) bool { return disk.Mount == "/" })
	if at < 0 {
		t.Fatalf("no / in %+v", one.Disks)
	}

	const kib, slack = 1024, 2 << 30
	for i, value := range []uint64{one.Disks[at].Size, one.Disks[at].Used, one.Disks[at].Available} {
		want, _ := strconv.ParseUint(disk[i+1], 10, 64)
		near(t, "disk "+disk[i+1], value, want*kib, slack)
	}

	total, _ := strconv.ParseUint(m.truth(t, `free -b | awk '/^Mem/ { print $2 }'`), 10, 64)
	near(t, "memory", one.Memory.Total, total, 0)

	available, _ := strconv.ParseUint(m.truth(t, `free -b | awk '/^Mem/ { print $7 }'`), 10, 64)
	near(t, "available memory", one.Memory.Available, available, total/4)

	now, _ := strconv.ParseInt(m.truth(t, "date +%s"), 10, 64)
	near(t, "clock", uint64(one.Clock.Server.Unix()+time.Now().Unix()), uint64(now+one.Clock.Here.Unix()), 60)
}

func updates(t *testing.T, m machine, one *server.Server) {
	t.Helper()

	var all, security []string

	switch {
	case m.truth(t, "command -v apt-get || true") != "":
		all = m.rows(t, `apt-get -s dist-upgrade | awk '/^Inst/ && $3 ~ /^\[/ { print $2 }'`)
		security = m.rows(t, `apt-get -s dist-upgrade | awk '/^Inst/ && $3 ~ /^\[/ && /-[Ss]ecurity/ { print $2 }'`)
	case m.truth(t, "command -v dnf5 || true") != "":
		all = m.rows(t, `dnf -q -C check-upgrade | awk 'NF == 3 { print $1 }'`)
		security = m.rows(t, `dnf -q -C check-upgrade --security | awk 'NF == 3 { print $1 }'`)
	case m.truth(t, "command -v dnf || true") != "":
		all = m.rows(t, `dnf -q -C check-update | awk '/^Obsoleting/ { exit } NF == 3 { print $1 }'`)
		security = m.rows(t, `dnf -q -C check-update --security | awk '/^Obsoleting/ { exit } NF == 3 { print $1 }'`)
	case m.truth(t, "command -v apk || true") != "":
		all = m.rows(t, `apk version -l '<' | awk '$2 == "<" { sub(/-[^-]*-r[0-9]*$/, "", $1); print $1 }'`)
	case m.truth(t, "command -v pacman || true") != "":
		all = m.rows(t, `pacman -Qu | awk '{ print $1 }'`)
	default:
		if one.Updates != nil {
			t.Errorf("updates = %+v on a system whose package manager is not read", one.Updates)
		}

		return
	}

	got, urgent := []string{}, []string{}

	for _, update := range one.Updates.Waiting {
		got = append(got, update.Name)

		if update.Security {
			urgent = append(urgent, update.Name)
		}
	}

	slices.Sort(got)
	slices.Sort(urgent)
	same(t, "updates", got, all)
	t.Logf("%d updates, %d for security", len(got), len(urgent))

	// A fix that a newer version from elsewhere stands in front of is seen here, and not by apt itself.
	for _, name := range security {
		if !slices.Contains(urgent, name) {
			t.Errorf("the update of %s is not known to be for security", name)
		}
	}

	if one.Updates.Manager == "dnf" {
		same(t, "security updates", urgent, security)
	}

	// The list of Arch has the time of its contents.
	fresh := 12 * time.Hour
	if one.Updates.Manager == "pacman" {
		fresh = 10 * 24 * time.Hour
	}

	if one.Updates.ListedAt == nil || time.Since(*one.Updates.ListedAt) > fresh {
		t.Errorf("list of packages of %v, though the image was just made", one.Updates.ListedAt)
	}
}

func ports(t *testing.T, m machine, one *server.Server) {
	t.Helper()

	want := m.rows(t, `ss -Hltun | awk '{ port = $5; sub(/.*:/, "", port); print port "/" $1 }'`)

	var got []string

	for _, port := range one.Ports {
		got = append(got, fmt.Sprintf("%d/%s", port.Port, port.Protocol))

		if port.Port == 8080 && port.Open || port.Port == 443 && !port.Open {
			t.Errorf("open is wrong for %+v", port)
		}

		if one.Login.Root && (port.Port == 22 && !strings.HasPrefix(port.Program, "sshd") || port.Port == 443 && port.Program != "nginx") {
			t.Errorf("program is wrong for %+v", port)
		}
	}

	slices.Sort(got)
	same(t, "ports", got, want)
	same(t, "known ports", []bool{slices.Contains(got, "22/tcp"), slices.Contains(got, "443/tcp"), slices.Contains(got, "8080/tcp")}, []bool{true, true, true})
}

func users(t *testing.T, m machine, one *server.Server) {
	t.Helper()

	found := map[string]server.User{}
	for _, user := range one.Users {
		found[user.Name] = user
	}

	if _, robot := found["robot"]; robot || len(found) < 5 {
		t.Errorf("users = %+v, want those with a shell", one.Users)
	}

	if !one.Login.Root && !strings.HasPrefix(strings.Join(found["boss"].Admin, ", "), "group ") || !slices.Equal(found["root"].Admin, []string{"root"}) || !one.Login.Root && len(found["ops"].Admin) > 0 {
		t.Errorf("administrators are wrong in %+v", one.Users)
	}

	same(t, "rights of the group that docker has", found["captain"].Admin, []string{"group captains"})

	prints := strings.Fields(m.truth(t, "ssh-keygen -lf /home/ops/.ssh/authorized_keys"))
	if keys := found["ops"].Keys; len(keys) != 2 || keys[0].Fingerprint != prints[1] || keys[1].Fingerprint != prints[1] || keys[0].Comment != "lab" {
		t.Errorf("keys = %+v, want two with %s", keys, prints[1])
	}

	if !one.Login.Root {
		if found["root"].Keys != nil || found["carl"].Keys != nil || found["hidden"].Keys != nil || found["boss"].Password != "" || one.SSH != nil {
			t.Errorf("an ordinary user knows too much: %+v, %+v", one.Users, one.SSH)
		}

		return
	}

	same(t, "passwords", []string{found["boss"].Password, found["ops"].Password}, []string{"set", "locked"})
	same(t, "expired", []bool{found["gone"].Expired, found["ops"].Expired}, []bool{true, false})
	filed := func(why string) bool { return strings.HasPrefix(why, "keys of filed: ") }
	same(t, "keys where .ssh is a file", []int{len(found["filed"].Keys), len(slices.DeleteFunc(whys(one), func(why string) bool { return !filed(why) }))}, []int{0, 0})
	same(t, "keys in a path with a space", found["spaced"].Keys, nil)
	says(t, one, "keys of spaced", "the path of their file has a space")
	same(t, "keys behind a pipe", found["grouped"].Keys, nil)

	if keys := found["boss"].Keys; len(keys) > 0 || keys == nil && !slices.ContainsFunc(one.Unread, func(unread server.Unread) bool { return strings.HasPrefix(unread.What, "keys ") }) {
		t.Errorf("keys of nobody = %+v, %q", keys, whys(one))
	}

	same(t, "number of keys", []int{len(found["carl"].Keys), len(found["hidden"].Keys)}, []int{201, 1})

	for _, name := range []string{"boss", "ruled", "grouped", "carl", "dora", "erin", "numbered", "ops"} {
		// sudo itself tells what a user may do.
		list := m.truth(t, "sudo -n -l -U "+name+" || true")

		want := ""
		if regexp.MustCompile(`(?m)^\s+\((ALL|root)( : ALL)?\) NOPASSWD: ALL$`).MatchString(list) {
			want = "sudo"
		} else if strings.Contains(list, "targetpw") {
			want = "sudo with the password of root"
		} else if regexp.MustCompile(`(?m)^\s+\((ALL|root)( : ALL)?\) (NOPASSWD: )?ALL$`).MatchString(list) {
			want = "sudo"
		} else if strings.Contains(list, "may run the following") {
			want = "sudo for some commands"
		}

		same(t, "rights of "+name, strings.Join(found[name].Admin, ", "), want)

		// Without PAM this mark in front of a password keeps out everybody.
		barred := m.truth(t, `"$(command -v sshd)" -T -C user=root,host=x,addr=192.0.2.9,laddr=192.0.2.2,lport=22 | grep -c -i "^usepam yes" || true`) == "0" && strings.HasPrefix(m.truth(t, "getent shadow "+name+" | cut -d: -f2"), "!")
		allowed := !barred && m.truth(t, `"$(command -v sshd)" -T -C user=`+name+`,host=x,addr=192.0.2.9,laddr=192.0.2.2,lport=22 | tr '[:upper:]' '[:lower:]' | grep -c -E '^(password|kbdinteractive|challengeresponse)authentication yes' || true`) != "0"
		same(t, "password of "+name+" over SSH", found[name].SSHPassword, allowed)
	}

	login := m.truth(t, `"$(command -v sshd)" -T -C user=root,host=x,addr=192.0.2.9,laddr=192.0.2.2,lport=22 | tr '[:upper:]' '[:lower:]' | awk '$1 == "permitrootlogin" { print $2 }'`)
	same(t, "login of root", one.SSH.Root, login)
}

func certificates(t *testing.T, m machine, one *server.Server) {
	t.Helper()

	found := map[string]*server.Certificate{}
	for _, certificate := range one.Certificates {
		found[certificate.Names[0]] = certificate
	}

	files := map[string]string{"shop.example": "/etc/lab/shop.pem", "other.example": "/etc/lab/other.pem", "proxy1.example": "/etc/haproxy/certs/proxy1.pem"}
	for _, name := range []string{"proxy2", "proxy3", "mail1", "mail2", "mail3", "mail4", "web3", "imap1", "imap2", "web1", "web2", "caddy1"} {
		files[name+".example"] = "/etc/lab/" + name + ".pem"
	}

	for i := range 210 {
		name := fmt.Sprintf("many%d.example", i+1)
		files[name] = "/etc/lab/many/" + strings.TrimSuffix(name, ".example") + ".pem"
	}

	files["zz-last.example"] = "/etc/lab/zz-last.example.pem"
	files["own.example"] = "/home/ops/own.pem"

	if one.Login.Root {
		files["kept.example"] = "/etc/letsencrypt/live/kept.example/cert.pem"
	}

	why := map[string]string{}
	for _, unread := range one.Unread {
		why[unread.What] = unread.Why
	}

	same(t, "files that are none", []string{why["certificate /home/ops/pipe.pem"], why["certificate /home/ops/zero.pem"]},
		[]string{"it is not a file", "it is not a file"})
	for _, what := range []string{
		"certificate $config_directory/mail.pem", "certificate hash:/etc/postfix/sni", "certificate $CERTS/proxy.pem", "certificate $CERTS/web.pem",
		"certificate $ssl_other", "certificate $CADDY_CERT", "certificate data:", "certificate /srv/%x%.pem",
	} {
		same(t, what, why[what], "the setting is not a plain path")
	}

	same(t, "a link of a user", why["certificate /home/ops/theirs.pem"],
		map[bool]string{true: "a user made it lead to a file of somebody else", false: "it needs root"}[one.Login.Root])

	same(t, "number of certificates", len(found), len(files))

	for name, file := range files {
		if strings.HasPrefix(name, "many") {
			if found[name] == nil {
				t.Errorf("no certificate of %s", name)
			}

			continue
		}

		print := strings.ToLower(strings.ReplaceAll(m.truth(t, "openssl x509 -noout -fingerprint -sha256 -in "+file+" | sed 's/.*=//'"), ":", ""))
		ends, err := time.Parse("Jan _2 15:04:05 2006 MST", m.truth(t, "openssl x509 -noout -enddate -in "+file+" | sed 's/.*=//'"))
		if err != nil {
			t.Fatal(err)
		}

		got := found[name]
		if got == nil {
			t.Errorf("no certificate of %s in %q", name, slices.Collect(maps.Keys(found)))

			continue
		}

		if got.Fingerprint != print || !got.Ends.Equal(ends) || got.InUse != (name != "kept.example") {
			t.Errorf("%s = %+v, want %s until %s", name, got, print, ends)
		}

		if (name == "shop.example" || name == "other.example") && !slices.Contains(got.Seen, "port 443") {
			t.Errorf("%s was not seen on port 443: %q", name, got.Seen)
		}
	}
}

func jobs(t *testing.T, m machine, one *server.Server, systemd bool) {
	t.Helper()

	var timers []string

	for _, job := range one.Jobs {
		if job.Kind == "timer" {
			timers = append(timers, job.Name)
		}

		if job.Name == "later.timer" {
			seconds, _ := strconv.ParseInt(m.truth(t, "cut -d. -f1 /proc/uptime"), 10, 64)
			if job.Next == nil || job.Next.Before(time.Now().Add(47*time.Hour)) && seconds < 7200 || job.Next.After(time.Now().Add(51*time.Hour)) {
				t.Errorf("next run of %s is %v", job.Name, job.Next)
			}
		}
	}

	cron := slices.ContainsFunc(one.Jobs, func(job server.Job) bool {
		return job.Kind == "cron" && job.Name == "/usr/bin/true" && job.When == "7 5 * * 1" && job.User == "root"
	})
	same(t, "job of the system", cron, true)

	mine := func(name, user string) bool {
		return slices.ContainsFunc(one.Jobs, func(job server.Job) bool { return job.Name == name && job.User == user })
	}
	if m.truth(t, "command -v crontab || true") != "" {
		same(t, "job of root", mine("fetch", "root"), one.Login.Root)

		// On Alpine crontab shows a user nothing without another package.
		if m.truth(t, "su ops -s /bin/sh -c 'crontab -l' > /dev/null 2>&1 && echo yes || true") == "yes" || one.Login.Root {
			same(t, "job of a user", mine("a command", "ops"), true)
		} else {
			says(t, one, "crontab of ops", "it gave an error")
		}
	}

	if !systemd {
		same(t, "failed", one.FailedUnits, []server.Unit{{Name: "broken"}})

		return
	}

	slices.Sort(timers)
	same(t, "timers", timers, m.rows(t, `systemctl list-units --type=timer --state=active --plain --no-legend | awk '{ print $1 }'`))

	var failed []string
	for _, unit := range one.FailedUnits {
		failed = append(failed, unit.Name)

		if unit.Name == "broken.service" && (unit.Since == nil || time.Since(*unit.Since) > time.Hour) {
			t.Errorf("broken.service = %+v", unit)
		}
	}

	slices.Sort(failed)
	same(t, "failed units", failed, m.rows(t, `systemctl list-units --state=failed --plain --no-legend | awk '{ print $1 }'`))
}

func backups(t *testing.T, one *server.Server, systemd bool) {
	t.Helper()

	found := map[string]server.Backup{}
	for _, backup := range one.Backups {
		found[backup.Name] = backup
	}

	if last := found["/srv/dumps"].Last; last == nil || last.Format(time.DateTime) != "2026-02-03 04:05:06" {
		t.Errorf("/srv/dumps = %v", last)
	}

	if systemd && (found["restic.timer"].Last == nil || found["restic.timer"].Failed) {
		t.Errorf("restic.timer = %+v", found["restic.timer"])
	}

	if one.Login.Root {
		same(t, "notes", []string{found["/srv/two words"].Note, found["/srv/missing"].Note, found["/root/x"].Note},
			[]string{"the newest file is empty", "there is nothing at this path", "there is nothing at this path"})
	} else {
		same(t, "a closed path", found["/root/x"], server.Backup{Name: "/root/x"})
	}
}
