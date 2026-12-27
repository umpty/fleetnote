//go:build lab

package lab_test

import (
	"slices"
	"testing"

	"github.com/umpty/fleetnote/internal/server"
)

// setUpHolders gives six ports to programs that start another one at a connection: the systemd of the one who asks,
// that of somebody else, the one of the whole server in two ways, and inetd. One more has its service running.
const setUpHolders = `
# Some images of a system for containers have it turned off.
systemctl unmask systemd-logind 2> /dev/null && systemctl daemon-reload && systemctl start systemd-logind
for name in ops grouped; do
  loginctl enable-linger "$name"
  mkdir -p "$(eval echo "~$name")/.config/systemd/user"
done
unit() {
  printf '[Socket]\nListenStream=%s\n' "$3" > "$1/$2.socket"
  printf '[Service]\nExecStart=/bin/sh -c "touch /tmp/started-%s; exec sleep 100000"\n' "$2" > "$1/$2.service"
}
unit ~ops/.config/systemd/user mine 853
unit ~grouped/.config/systemd/user theirs 995
unit /etc/systemd/system each 636
echo Accept=yes >> /etc/systemd/system/each.socket
mv /etc/systemd/system/each.service /etc/systemd/system/each@.service
unit /etc/systemd/system running 993
chown -R ops ~ops/.config
chown -R grouped ~grouped/.config
systemctl daemon-reload
systemctl start each.socket running.socket running.service
if [ -e /etc/inetd.conf ]; then
  echo '465 stream tcp nowait root /usr/bin/touch touch /tmp/started-inetd' > /etc/inetd.conf
  systemctl restart inetd
fi
start() {
  number=$(id -u "$1")
  for try in 1 2 3 4 5 6 7 8 9 10; do
    if [ -S "/run/user/$number/systemd/private" ]; then break; fi
    sleep 1
  done
  su "$1" -s /bin/sh -c "export XDG_RUNTIME_DIR=/run/user/$number; systemctl --user daemon-reload; systemctl --user start $2.socket"
}
start ops mine
start grouped theirs
sleep 1
rm -f /tmp/started-*`

// TestHolders looks whether the question for certificates starts a program, whoever holds the port for it.
func TestHolders(t *testing.T) {
	m := start(t)
	m.truth(t, "systemctl is-system-running --wait > /dev/null || true")

	inetd := m.truth(t, "command -v apt-get || true") != ""
	if inetd {
		m.install(t, "openbsd-inetd dbus-user-session")
	}

	m.truth(t, setUpHolders)
	for _, port := range []string{"636", "853", "993", "995", "8443"} {
		if m.truth(t, "ss -Hltn sport = :"+port) == "" {
			t.Fatalf("nothing listens on port %s", port)
		}
	}

	m.greet(t)

	var root, ops *server.Server

	m.leavesNothing(t, "with ports that others hold", func() { root, ops, _ = m.read(t) })
	same(t, "started programs", m.truth(t, "ls /tmp/started-* 2> /dev/null || true"), "")

	// Neither inetd nor the systemd of another session keeps an ordinary user from the ports of other programs.
	for _, one := range []*server.Server{root, ops} {
		same(t, "seen on port 443 by "+one.Name, slices.ContainsFunc(one.Certificates, func(certificate *server.Certificate) bool {
			return slices.Contains(certificate.Seen, "port 443")
		}), true)
	}

	const starts = "a connection would start the service behind it"

	for _, port := range []string{"636", "853", "995", "8443"} {
		says(t, root, "certificate of port "+port, starts)
	}

	// Its service runs already, so this one was asked. It is a program that never answers.
	says(t, root, "certificate of port 993", "it took too long")

	for _, port := range []string{"853", "995"} {
		// An old systemd shows an ordinary user that it is the own one that holds the port.
		says(t, ops, "certificate of port "+port, "service behind it")
	}

	for _, port := range []string{"636", "8443"} {
		says(t, ops, "certificate of port "+port, starts)
	}

	if inetd {
		says(t, root, "certificate of port 465", starts)
		says(t, ops, "certificate of port 465", "a connection could start a service behind it")
	}
}
