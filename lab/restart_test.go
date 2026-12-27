//go:build lab

package lab_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/umpty/fleetnote/internal/server"
)

// TestRestart follows a whole machine with a kernel of its own from an old image through its updates and a restart.
// LAB_DISK names the image of the disk. It needs qemu, KVM and cloud-localds.
func TestRestart(t *testing.T) {
	disk := os.Getenv("LAB_DISK")
	if disk == "" {
		t.Skip("LAB_DISK is not set")
	}

	m := boot(t, disk)
	m.truth(t, "cloud-init status --wait > /dev/null 2>&1 || true")
	refresh(t, m)

	before := m.truth(t, "uname -r -v")
	compare(t, m, "after the start", false)

	// The one who looks here comes over SSH as well, and stays the same user in between.
	// Units of every user write some minutes after a login that the start was a good one, and clean up.
	m.truth(t, "systemctl --global mask grub-boot-success.timer systemd-tmpfiles-clean.timer 2> /dev/null || true")
	m.truth(t, "loginctl enable-linger root; systemctl stop '*.timer' 2> /dev/null || true")
	m.greet(t)
	m.leavesNothing(t, "on a whole machine", func() { m.read(t) })

	containers(t, m)
	upgrade(t, m)
	compare(t, m, "after the updates", true)

	for _, name := range []string{"root", "ops"} {
		text, err := m.fleetnote(name).CombinedOutput()
		t.Logf("%v\n%s", err, text)
	}

	if left := m.truth(t, "uname -r -v"); left != before {
		t.Fatalf("the kernel changed from %s to %s without a restart", before, left)
	}

	_ = exec.Command("ssh", "-F", filepath.Join(m.folder, "ssh"), "root", "systemctl reboot").Run()

	time.Sleep(20 * time.Second)
	m.wait(t)

	if after := m.truth(t, "uname -r -v"); after == before {
		t.Errorf("the restart brought no other kernel than %s", before)
	}

	compare(t, m, "after the restart", false)
}

// compare asks fleetnote and the tool of the distribution.
func compare(t *testing.T, m machine, when string, want bool) {
	t.Helper()

	root, ops, _ := m.read(t)
	for _, one := range []*server.Server{root, ops} {
		if one.Restart == nil {
			t.Errorf("%s %s does not know about a restart: %+v", when, one.Name, one.Unread)

			continue
		}

		t.Logf("%s, as %s: %v %q", when, one.Name, one.Restart.Needed, one.Restart.Reasons)

		if one.Restart.Needed != want {
			t.Errorf("%s: needed = %v, want %v", when, one.Restart.Needed, want)
		}

		system(t, m, one)
		updates(t, m, one)
	}

	truth := m.truth(t, `if command -v needrestart > /dev/null; then needrestart -b -k | sed -n 's/^NEEDRESTART-KSTA: //p'
		elif command -v dnf > /dev/null; then if dnf needs-restarting -r > /dev/null 2>&1; then echo 1; else echo 3; fi; fi`)
	if truth != "" && (truth != "1") != want {
		t.Errorf("%s the system says %s", when, truth)
	}
}

const image = "quay.io/prometheus/busybox:latest"

// containers compares the containers of a machine that can run them with what the engines say.
func containers(t *testing.T, m machine) {
	t.Helper()

	// On the Red Hat family the program docker is a script that starts podman.
	packages := "docker.io podman"
	if m.truth(t, "command -v dnf || true") != "" {
		packages = "podman podman-docker"
	} else if m.truth(t, "command -v pacman || true") != "" {
		packages = "docker podman"
	}

	m.install(t, packages)

	engines := []string{"podman"}
	if strings.Contains(packages, "docker.io") || strings.HasPrefix(packages, "docker ") {
		m.truth(t, "modprobe overlay; systemctl start docker")

		engines = append(engines, "docker")
	}

	var want []string

	for _, engine := range engines {
		want = append(want, m.contain(t, engine, "root")...)
	}

	m.truth(t, "loginctl enable-linger ops; grep -q ^ops: /etc/subuid || echo ops:500000:65536 | tee -a /etc/subuid >> /etc/subgid")

	mine := m.contain(t, "podman", "ops")

	root, ops, text := m.read(t)
	if strings.Contains(text, "very-secret") {
		t.Error("the settings of a container are in the report")
	}

	want = append(want, mine...)
	slices.Sort(want)
	same(t, "containers", known(t, root), want)
	same(t, "containers of the ordinary user", known(t, ops), mine)
	says(t, ops, "containers of podman", "it needs root")

	// The checks of the health of a container write files by themselves.
	for _, engine := range engines {
		m.truth(t, fmt.Sprintf("%[1]s rm -f %[1]s-up > /dev/null 2>&1; %[1]s run -d --name %[1]s-calm %[2]s sleep 100000 > /dev/null", engine, image))
	}

	shell(t, "ssh", "-F", filepath.Join(m.folder, "ssh"), "ops", "podman rm -f podman-up > /dev/null 2>&1; podman run -d --name podman-calm "+image+" sleep 100000 > /dev/null")
	m.truth(t, fmt.Sprintf(`podman --root /srv/own --runroot /run/own run -d --name podman-own %[1]s sleep 100000 > /dev/null 2>&1
		podman --transient-store run -d --name podman-passing %[1]s sleep 100000 > /dev/null`, image))
	// From here on this user keeps everything in another place, and what runs in the old one is still told.
	shell(t, "ssh", "-F", filepath.Join(m.folder, "ssh"), "ops", `mkdir -p ~/.config/containers "$XDG_RUNTIME_DIR/other"
		printf '[storage]\ndriver = "overlay"\ngraphroot = "%s/other"\nrunroot = "%s/other"\ntransient_store = true\n' "$HOME" "$XDG_RUNTIME_DIR" > ~/.config/containers/storage.conf
		podman run -d --name podman-moved `+image+` sleep 100000 > /dev/null; podman create --name podman-idle `+image+` true > /dev/null`)

	root, ops, _ = m.read(t)
	for _, want := range []string{
		"podman-calm of ops running", "podman-moved of ops running", "podman-idle of ops stopped", "podman-calm of root running", "podman-own of root running", "podman-passing of root running",
	} {
		for _, one := range []*server.Server{root, ops} {
			if one == ops && strings.Contains(want, " of root ") {
				continue
			}

			same(t, want+" for "+one.Name, slices.ContainsFunc(known(t, one), func(line string) bool { return strings.HasPrefix(line, want) }), true)
		}
	}

	const file = "/srv/own/overlay-containers/containers.json"

	m.truth(t, "mv "+file+" "+file+".away")
	says(t, m.look(t), "1 running container of podman of root", "none of its files that are looked at tells about it")
	m.truth(t, "mv "+file+".away "+file)

	inside(t, m, engines)

	if len(engines) == 1 {
		return
	}

	says(t, ops, "containers of docker", "it needs root or the group docker")
	m.truth(t, "groupadd captains; usermod -aG captains ops; chgrp captains /var/run/docker.sock")

	root, _, _ = m.read(t)
	for i := range root.Users {
		if one := &root.Users[i]; one.Name == "ops" && !slices.Contains(one.Admin, "group captains") {
			t.Errorf("the group that docker has does not count: %q", one.Admin)
		}
	}

	m.truth(t, "gpasswd -d ops captains > /dev/null; chgrp docker /var/run/docker.sock")
	m.truth(t, "usermod -aG docker ops")

	if _, ops, _ = m.read(t); !slices.ContainsFunc(ops.Containers, func(one server.Container) bool { return one.Engine == "docker" }) {
		t.Errorf("a member of the group docker sees %+v, %+v", ops.Containers, ops.Unread)
	}

	m.truth(t, "gpasswd -d ops docker > /dev/null; systemctl stop docker.service; systemctl start docker.socket")
	m.leavesNothing(t, "with docker stopped and its socket open", func() {
		root, ops, _ = m.read(t)
		says(t, root, "containers of docker", "its service does not run, and a question could start it")
	})
	same(t, "docker", m.truth(t, "systemctl is-active docker.service || true"), "inactive")
}

// inside gives ports to containers in which a connection starts a program.
func inside(t *testing.T, m machine, engines []string) {
	t.Helper()

	numbers := map[string]string{"podman": "993", "docker": "995"}
	for _, engine := range engines {
		m.truth(t, fmt.Sprintf(`%[1]s run -d --name %[1]s-inside -p %[2]s:%[2]s %[3]s nc -lk -p %[2]s -e touch /started > /dev/null; sleep 2`, engine, numbers[engine], image))
	}

	var root, ops *server.Server

	m.leavesNothing(t, "with containers", func() { root, ops, _ = m.read(t) })

	for _, engine := range engines {
		same(t, "started in a container of "+engine, m.truth(t, engine+" exec "+engine+"-inside ls /started 2> /dev/null || true"), "")

		for _, one := range []*server.Server{root, ops} {
			if m.truth(t, "ss -Hltn sport = :"+numbers[engine]) != "" {
				says(t, one, "certificate of port "+numbers[engine], "a connection could start a service behind it")
			}
		}

		m.truth(t, engine+" rm -f "+engine+"-inside > /dev/null 2>&1")
	}
}

// contain starts a container and ends another one, and returns what the engine says about them.
func (m machine) contain(t *testing.T, engine, user string) []string {
	t.Helper()

	run := func(script string) string {
		return shell(t, "ssh", "-F", filepath.Join(m.folder, "ssh"), user, script)
	}
	run(fmt.Sprintf(`%[1]s pull -q %[2]s > /dev/null
		%[1]s run -d --name %[1]s-up --env SECRET=very-secret-7 --health-cmd false --health-interval 1s --health-retries 1 %[2]s sh -c 'sleep 100000' very-secret-8 > /dev/null
		%[1]s run --name %[1]s-done %[2]s true
		sleep 5`, engine, image))

	built := run(fmt.Sprintf(`date -u -d "$(%s image inspect --format '{{.Created}}' %s | sed 's/ [A-Z]*$//')" +%%FT%%TZ`, engine, image))
	if built < "2000" {
		built = "null"
	}

	name := engine + "-%s of " + user
	stopped := map[string]string{"docker": "exited", "podman": "stopped"}[engine]

	return []string{fmt.Sprintf(name, "done") + " " + stopped + "  " + built, fmt.Sprintf(name, "up") + " running unhealthy " + built}
}

func known(t *testing.T, one *server.Server) []string {
	t.Helper()

	var found []string

	for _, container := range one.Containers {
		built := "null"
		if container.Built != nil {
			built = container.Built.Format(time.RFC3339)
		}

		found = append(found, container.Name+" of "+container.Owner+" "+container.State+" "+container.Health+" "+built)

		if container.Image != image {
			t.Errorf("image of %s = %s", container.Name, container.Image)
		}

		if container.State == "running" && (container.Started == nil || time.Since(*container.Started).Abs() > time.Hour) {
			t.Errorf("%s runs since %v", container.Name, container.Started)
		}
	}

	slices.Sort(found)

	return found
}

func refresh(t *testing.T, m machine) {
	t.Helper()

	m.truth(t, `if command -v apt-get > /dev/null; then
		export DEBIAN_FRONTEND=noninteractive
		systemctl stop unattended-upgrades apt-daily.timer apt-daily-upgrade.timer 2> /dev/null || true
		apt-get -o DPkg::Lock::Timeout=300 update > /dev/null && apt-get -o DPkg::Lock::Timeout=300 install -y needrestart > /dev/null 2>&1
		rm -f /run/reboot-required
	elif command -v dnf > /dev/null; then
		dnf -y -q install 'dnf-command(needs-restarting)' procps-ng > /dev/null 2>&1 || true
		dnf -q makecache > /dev/null
	elif command -v pacman > /dev/null; then
		pacman -Sy --noconfirm archlinux-keyring > /dev/null 2>&1
	fi`)
}

func upgrade(t *testing.T, m machine) {
	t.Helper()

	m.truth(t, `if command -v apt-get > /dev/null; then
		DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l apt-get -y -o DPkg::Lock::Timeout=300 dist-upgrade > /tmp/log 2>&1
	elif command -v dnf > /dev/null; then
		dnf -y upgrade > /tmp/log 2>&1
	else
		pacman -Su --noconfirm > /tmp/log 2>&1
	fi || { tail -n 30 /tmp/log >&2; exit 1; }`)
}

// boot starts the image with a key for root and ops, and with a host key that is known beforehand.
func boot(t *testing.T, disk string) machine {
	t.Helper()

	m := machine{folder: t.TempDir()}
	m.binary = binary(t, m.folder)

	for _, name := range []string{"key", "host"} {
		shell(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "lab key", "-f", filepath.Join(m.folder, name))
	}

	content := func(name string) string {
		text, err := os.ReadFile(filepath.Join(m.folder, name))
		if err != nil {
			t.Fatal(err)
		}

		return strings.TrimSpace(string(text))
	}

	write(t, filepath.Join(m.folder, "user"), fmt.Sprintf(`#cloud-config
disable_root: false
users:
  - name: root
    ssh_authorized_keys: ["%[1]s"]
  - name: ops
    shell: /bin/sh
    ssh_authorized_keys: ["%[1]s"]
ssh_deletekeys: true
ssh_genkeytypes: [ed25519]
ssh_keys:
  ed25519_private: |
    %[2]s
  ed25519_public: %[3]s
`, content("key.pub"), strings.ReplaceAll(content("host"), "\n", "\n    "), content("host.pub")))

	seed := filepath.Join(m.folder, "seed.img")
	shell(t, "cloud-localds", seed, filepath.Join(m.folder, "user"))

	const port = "42222"

	serial, err := os.Create(filepath.Join(m.folder, "serial"))
	if err != nil {
		t.Fatal(err)
	}

	command := exec.Command("qemu-system-x86_64", "-enable-kvm", "-cpu", "host", "-m", "3072", "-smp", "2", "-display", "none", "-serial", "stdio",
		"-drive", "file="+disk+",if=virtio", "-drive", "file="+seed+",if=virtio,format=raw", "-nic", "user,model=virtio,hostfwd=tcp:127.0.0.1:"+port+"-:22")
	command.Stdout = serial
	command.Stderr = serial

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = command.Wait()

		if t.Failed() {
			text, _ := os.ReadFile(serial.Name())
			t.Logf("the console ends with\n%s", text[max(0, len(text)-3000):])
		}
	})

	m.configure(t, port, strings.Join(strings.Fields(content("host.pub"))[:2], " "))
	m.wait(t)

	return m
}
