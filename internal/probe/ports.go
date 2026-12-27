package probe

import (
	"cmp"
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

func (r *reader) ports() {
	section := r.answer.get("ports")
	still := r.answer.get("still")

	if section == nil || still == nil {
		return
	}

	// Only what is there at the start and at the end counts, so that a question on its way to a name server does not.
	remains := map[string]bool{}
	for _, socket := range sockets(still.main()) {
		remains[socket.kind+socket.address] = true
	}

	programs := pairs(section.item("programs"))
	users := pairs(section.item("names"))
	order := byteOrder(r.server.System.Architecture)

	found := []server.Port{}
	hidden := false

	for _, socket := range sockets(section.main()) {
		at, valid := endpoint(socket.address, order)
		if !valid || !remains[socket.kind+socket.address] {
			continue
		}

		port := server.Port{
			Protocol: strings.TrimSuffix(socket.kind, "6"),
			Port:     int(at.Port()),
			Open:     !at.Addr().IsLoopback(),
			Program:  safe.Line(programs[socket.inode]),
			User:     safe.Line(users[socket.user]),
		}
		hidden = hidden || port.Program == ""
		port.Addresses = []string{at.Addr().String()}
		found = addPort(found, &port)
	}

	if hidden {
		why := needsRoot
		if r.server.Login.Root {
			why = "the system does not tell"
		}

		r.unread("programs behind some ports", why)
	}

	slices.SortFunc(found, func(a, b server.Port) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), cmp.Compare(a.Protocol, b.Protocol))
	})
	r.server.Ports = found
}

type socket struct {
	kind, address, user, inode string
}

func sockets(text string) []socket {
	var found []socket

	for _, line := range lines(text) {
		words := strings.Fields(line)

		const kind, address, user, inode, count = 0, 1, 2, 3, 4
		if len(words) == count {
			found = append(found, socket{words[kind], words[address], words[user], words[inode]})
		}
	}

	return found
}

func pairs(text string) map[string]string {
	found := map[string]string{}

	for _, line := range lines(text) {
		key, value, _ := strings.Cut(line, " ")
		found[key] = value
	}

	return found
}

func addPort(all []server.Port, one *server.Port) []server.Port {
	at := slices.IndexFunc(all, func(other server.Port) bool { return other.Port == one.Port && other.Protocol == one.Protocol })
	if at < 0 {
		return append(all, *one)
	}

	known := &all[at]
	known.Open = known.Open || one.Open
	known.Program = cmp.Or(known.Program, one.Program)
	known.User = cmp.Or(known.User, one.User)

	if !slices.Contains(known.Addresses, one.Addresses[0]) {
		known.Addresses = append(known.Addresses, one.Addresses...)
	}

	return all
}

// byteOrder returns the order in which this machine writes a number.
func byteOrder(architecture string) binary.ByteOrder {
	switch architecture {
	case "s390x", "ppc64", "mips", "mips64":
		return binary.BigEndian
	default:
		return binary.LittleEndian
	}
}

// endpoint reads an address as /proc/net writes it: words of 32 bits in the byte order of the machine.
func endpoint(text string, order binary.ByteOrder) (netip.AddrPort, bool) {
	address, port, _ := strings.Cut(text, ":")

	const base, bits, word = 16, 16, 4

	number, err := strconv.ParseUint(port, base, bits)
	if err != nil {
		return netip.AddrPort{}, false
	}

	bytes, err := hex.DecodeString(address)
	if err != nil {
		return netip.AddrPort{}, false
	}

	for at := 0; at+word <= len(bytes); at += word {
		binary.BigEndian.PutUint32(bytes[at:], order.Uint32(bytes[at:]))
	}

	parsed, valid := netip.AddrFromSlice(bytes)

	return netip.AddrPortFrom(parsed.Unmap(), uint16(number)), valid
}
