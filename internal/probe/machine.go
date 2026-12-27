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
		one, numbers, valid := mounted(item)

		switch {
		case !valid:
		case strings.HasPrefix(item.name, "network "):
			r.unread("disk "+one.Mount, "it is on the network")
		default:
			if space(&one, numbers) {
				found = append(found, one)
			} else {
				closed[one.Device] = server.Unread{Topic: r.topic, What: "disk " + one.Mount, Why: r.closedDisk(item, numbers)}
			}
		}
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

// mounted reads the name of an item, such as "local ext4 rw,relatime", and the lines with the device, the path and the
// numbers of the file system. The disk of a container lies on another one that is counted already.
func mounted(item *item) (disk server.Disk, numbers string, valid bool) {
	const device, path, sizes, wordCount = 0, 1, 2, 3

	rows, words := lines(item.body), strings.Fields(item.name)
	if len(rows) <= path || len(words) != wordCount {
		return disk, "", false
	}

	disk.Mount, disk.Device = safe.Line(unescape(rows[path])), safe.Line(unescape(rows[device]))
	disk.Kind = safe.Line(words[1])
	disk.ReadOnly = slices.Contains(strings.Split(words[2], ","), "ro")

	if len(rows) > sizes {
		numbers = rows[sizes]
	}

	return disk, numbers, disk.Kind != "overlay" || disk.Mount == "/"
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
func space(disk *server.Disk, row string) bool {
	const fields = 6

	words := strings.Fields(row)
	if len(words) != fields {
		return false
	}

	values := make([]uint64, fields)

	for i, word := range words {
		value, valid := number64(word)
		if !valid {
			return false
		}

		values[i] = value
	}

	const block, all, free, available, files, filesFree = 0, 1, 2, 3, 4, 5
	if values[all] == 0 || values[free] > values[all] {
		return false
	}

	disk.Size = values[all] * values[block]
	disk.Used = (values[all] - values[free]) * values[block]
	disk.Available = values[available] * values[block]
	disk.Files = values[files]
	disk.FilesFree = min(values[filesFree], values[files])

	return true
}

// withoutRepeats keeps one mount of each file system, the one with the shortest path.
func withoutRepeats(disks []server.Disk) []server.Disk {
	slices.SortStableFunc(disks, func(a, b server.Disk) int { return len(a.Mount) - len(b.Mount) })

	seen := map[string]bool{}
	kept := []server.Disk{}

	for _, disk := range disks {
		if seen[disk.Device] {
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
