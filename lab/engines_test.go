//go:build lab

package lab_test

import (
	"testing"
)

// TestEngines installs engines for containers that do not run, and looks whether a question starts or makes anything.
func TestEngines(t *testing.T) {
	m := start(t)

	m.truth(t, "systemctl is-system-running --wait > /dev/null || true")
	m.greet(t)

	if m.truth(t, "command -v apt-get || true") != "" {
		m.install(t, "docker.io")
		m.truth(t, "systemctl start docker.socket; systemctl stop docker.service containerd.service")
		same(t, "docker before", m.truth(t, "systemctl is-active docker.socket docker.service || true"), "active\ninactive")

		m.leavesNothing(t, "with docker stopped and its socket open", func() {
			one := m.look(t)
			says(t, one, "containers of docker", "its service does not run, and a question could start it")
			same(t, "containers", one.Containers, nil)
			m.read(t)
		})

		same(t, "docker after", m.truth(t, "systemctl is-active docker.socket docker.service || true"), "active\ninactive")
		m.truth(t, "apt-get purge -y docker.io > /dev/null 2>&1")
	}

	m.install(t, "podman podman-docker")
	m.truth(t, "systemctl start podman.socket")

	// The program docker is a script here that starts podman, and podman makes its storage at the first question.
	check := func(when string) {
		m.leavesNothing(t, when, func() {
			same(t, "containers", len(m.look(t).Containers), 0)
			m.read(t)
		})
	}

	m.truth(t, "rm -rf /var/lib/containers/storage; mkdir -p /var/lib/containers/storage")
	check("with podman in the place of docker and an empty storage")
	m.truth(t, "podman info > /dev/null; sleep 6")
	check("with podman in the place of docker after its first start")
}

func (m machine) install(t *testing.T, packages string) {
	t.Helper()

	m.truth(t, `( if command -v apt-get; then
		DEBIAN_FRONTEND=noninteractive apt-get install -y -o DPkg::Lock::Timeout=300 `+packages+`
	elif command -v dnf; then
		dnf -y install `+packages+`
	else
		pacman -S --noconfirm `+packages+`
	fi ) > /tmp/log 2>&1 || { tail -n 30 /tmp/log >&2; exit 1; }
	rm -f /tmp/log`)
}
