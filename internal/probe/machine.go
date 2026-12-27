package probe

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

func (r *reader) memory() {
	const unit = 1024

	values := map[string]uint64{}

	for _, line := range lines(r.answer.get("memory").main().text()) {
		name, amount, _ := strings.Cut(line, ": ")
		if value, valid := number64(amount); valid {
			values[name] = value * unit
		}
	}

	if values["MemTotal"] == 0 {
		return
	}

	available, known := values["MemAvailable"]
	if !known {
		available = values["MemFree"] + values["Buffers"] + values["Cached"]
	}

	r.server.Memory = &server.Memory{
		Total:         values["MemTotal"],
		Available:     available,
		SwapTotal:     values["SwapTotal"],
		SwapAvailable: values["SwapFree"],
	}
}

func (r *reader) disks() {
	section := r.answer.get("disks")
	if section == nil {
		return
	}

	found := []server.Disk{}
	closed := map[string]server.Unread{}

	for _, item := range section.items[1:] {
		rows := lines(item.body)
		words := strings.Fields(item.name)

		const place, wordCount = 2, 3
		if len(rows) < place || len(words) != wordCount {
			continue
		}

		mount, device := safe.Line(unescape(rows[1])), safe.Line(unescape(rows[0]))

		if words[0] == "network" {
			r.unread("disk "+mount, "it is on the network")

			continue
		}

		var numbers string
		if len(rows) > place {
			numbers = rows[place]
		}

		disk, valid := space(numbers)
		if !valid {
			closed[device] = server.Unread{Topic: r.topic, What: "disk " + mount, Why: r.closedDisk(item, numbers)}

			continue
		}

		disk.Mount, disk.Device, disk.Kind = mount, device, safe.Line(words[1])
		disk.ReadOnly = slices.Contains(strings.Split(words[2], ","), "ro")
		found = append(found, disk)
	}

	r.server.Disks = withoutRepeats(found)

	// A disk that is mounted twice is known when one of its places could be read.
	for _, disk := range found {
		delete(closed, disk.Device)
	}

	for _, device := range slices.Sorted(maps.Keys(closed)) {
		r.unread(closed[device].What, closed[device].Why)
	}
}

// closedDisk tells why the numbers of a disk are missing. The program that gives them answers every error with the same code.
func (r *reader) closedDisk(item *item, numbers string) string {
	switch why := item.fault(); {
	case item.is(codeNothing) && !r.server.Login.Root:
		return needsRoot
	case why == "" && numbers != "":
		return "its numbers make no sense"
	case why == "":
		return "it gave no answer"
	default:
		return why
	}
}

// space reads the numbers of the file system: size of a block, blocks, free, available, files, files free.
func space(row string) (server.Disk, bool) {
	const fields = 6

	words := strings.Fields(row)
	if len(words) != fields {
		return server.Disk{}, false
	}

	values := make([]uint64, fields)

	for i, word := range words {
		value, valid := number64(word)
		if !valid {
			return server.Disk{}, false
		}

		values[i] = value
	}

	const block, all, free, available, files, filesFree = 0, 1, 2, 3, 4, 5
	if values[all] == 0 || values[free] > values[all] {
		return server.Disk{}, false
	}

	return server.Disk{
		Size:      values[all] * values[block],
		Used:      (values[all] - values[free]) * values[block],
		Available: values[available] * values[block],
		Files:     values[files],
		FilesFree: min(values[filesFree], values[files]),
	}, true
}

// withoutRepeats keeps one mount of each file system, the one with the shortest path.
func withoutRepeats(disks []server.Disk) []server.Disk {
	slices.SortStableFunc(disks, func(a, b server.Disk) int { return len(a.Mount) - len(b.Mount) })

	seen := map[string]bool{}
	kept := []server.Disk{}

	for _, disk := range disks {
		if disk.Kind == "overlay" && disk.Mount != "/" || seen[disk.Device] {
			continue
		}

		seen[disk.Device] = true

		kept = append(kept, disk)
	}

	slices.SortFunc(kept, func(a, b server.Disk) int { return strings.Compare(a.Mount, b.Mount) })

	return kept
}

// unescape undoes what the kernel writes for a space in a path, which is \040.
func unescape(path string) string {
	var plain strings.Builder

	const digits = 3

	for at := 0; at < len(path); at++ {
		if path[at] == '\\' && at+digits < len(path) {
			if value, valid := octal(path[at+1 : at+1+digits]); valid {
				plain.WriteByte(value)

				at += digits

				continue
			}
		}

		plain.WriteByte(path[at])
	}

	return plain.String()
}

func octal(digits string) (byte, bool) {
	const base = 8

	value := 0

	for _, digit := range digits {
		if digit < '0' || digit > '7' {
			return 0, false
		}

		value = value*base + int(digit-'0')
	}

	return byte(value), value <= math.MaxUint8
}
