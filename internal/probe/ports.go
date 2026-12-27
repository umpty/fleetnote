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
	section, still := r.answer.get("ports"), r.answer.get("still")
	if section == nil || still == nil {
		return
	}

	if !r.whole(section.main(), "ports") || !r.whole(still.main(), "ports") {
		return
	}

	// Only what is there at the start and at the end counts, so that a question on its way to a name server does not.
	remains := map[string]bool{}
	for _, socket := range sockets(still.main().text()) {
		remains[socket.kind+socket.address] = true
	}

	programs := map[string]string{}

	for _, line := range lines(section.find("programs").text()) {
		inode, rest, _ := strings.Cut(line, " ")
		_, name, _ := strings.Cut(rest, " ")
		programs[inode] = name
	}

	users := map[string]string{}
	for name, id := range r.ids() {
		if known, exists := users[id]; !exists || name < known {
			users[id] = name
		}
	}

	order := byteOrder(r.server.System.Architecture)
	known := map[string]*server.Port{}
	hidden := false

	for _, socket := range sockets(section.main().text()) {
		at, valid := endpoint(socket.address, order)
		if !valid || !remains[socket.kind+socket.address] {
			continue
		}

		port := &server.Port{
			Protocol:  strings.TrimSuffix(socket.kind, "6"),
			Port:      int(at.Port()),
			Addresses: []string{at.Addr().String()},
			Open:      !at.Addr().IsLoopback(),
			Program:   safe.Line(programs[socket.inode]),
			User:      safe.Line(users[socket.user]),
		}
		hidden = hidden || port.Program == ""

		key := port.Protocol + strconv.Itoa(port.Port)
		if known[key] == nil {
			known[key] = port
		} else {
			join(known[key], port)
		}
	}

	if hidden {
		r.unread("programs behind some ports", r.closedOrMissing("the system does not tell"))
	}

	found := make([]server.Port, 0, len(known))
	for _, port := range known {
		slices.Sort(port.Addresses)
		found = append(found, *port)
	}

	slices.SortFunc(found, func(a, b server.Port) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), cmp.Compare(a.Protocol, b.Protocol))
	})
	r.server.Ports = found
}

// closedOrMissing returns the reason why something is not there, which for root is not a lack of rights.
func (r *reader) closedOrMissing(reason string) string {
	if r.server.Login.Root {
		return reason
	}

	return needsRoot
}

func join(known, other *server.Port) {
	known.Open = known.Open || other.Open
	known.Program = cmp.Or(known.Program, other.Program)
	known.User = cmp.Or(known.User, other.User)

	if !slices.Contains(known.Addresses, other.Addresses[0]) {
		known.Addresses = append(known.Addresses, other.Addresses...)
	}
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
