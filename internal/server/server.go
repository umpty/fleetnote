// Package server holds what is known about one server after it was read.
//
// A pointer or a list that is nil was not read. An empty list was read and is empty.
package server

import (
	"slices"
	"time"
)

// Server is everything that was read from one server.
type Server struct {
	Name     string  `json:"name"`
	Reached  bool    `json:"reached"`
	Complete bool    `json:"complete"`
	Failure  string  `json:"failure,omitempty"`
	Advice   string  `json:"advice,omitempty"`
	Login    *Login  `json:"login"`
	Clock    *Clock  `json:"clock"`
	System   *System `json:"system"`
	Memory   *Memory `json:"memory"`
	Disks    []Disk  `json:"disks"`

	Updates      *Updates       `json:"updates"`
	Restart      *Restart       `json:"restart"`
	Certificates []*Certificate `json:"certificates"`
	FailedUnits  []Unit         `json:"failed_units"`
	Jobs         []Job          `json:"jobs"`
	Containers   []Container    `json:"containers"`
	Ports        []Port         `json:"ports"`
	Users        []User         `json:"users"`
	SSH          *SSH           `json:"ssh"`
	Backups      []Backup       `json:"backups"`

	Unread   []Unread  `json:"unread"`
	Findings []Finding `json:"findings"`

	ComparedWith *time.Time `json:"compared_with"`
	Changes      []Change   `json:"changes"`
}

// Login says as whom the server was read.
type Login struct {
	User string `json:"user"`
	Root bool   `json:"root"`
}

// Clock holds the time of the server and the time here at the moment it was read.
type Clock struct {
	Server   time.Time  `json:"server"`
	Here     time.Time  `json:"here"`
	BootedAt *time.Time `json:"booted_at"`
	BootID   string     `json:"boot_id,omitempty"`
}

// System is the installed operating system.
type System struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	Name         string `json:"name"`
	Kernel       string `json:"kernel"`
	Architecture string `json:"architecture"`
	Container    string `json:"container,omitempty"`
	Rolling      bool   `json:"rolling"`
	// SupportEnds is the first day without security updates for everybody.
	SupportEnds *Date `json:"support_ends"`
	// ExtendedEnds is the first day without the security updates that this server is set up to get beyond that.
	ExtendedEnds *Date  `json:"extended_ends"`
	Support      string `json:"support,omitempty"`
	// SupportSold says that somebody sells support after the end, and that the server does not tell whether it has that.
	SupportSold bool `json:"support_sold"`
}

// Memory is counted in bytes.
type Memory struct {
	Total         uint64 `json:"total"`
	Available     uint64 `json:"available"`
	SwapTotal     uint64 `json:"swap_total"`
	SwapAvailable uint64 `json:"swap_available"`
}

// Disk is a mounted file system on this machine. Sizes are in bytes.
type Disk struct {
	Mount     string `json:"mount"`
	Device    string `json:"device"`
	Kind      string `json:"kind"`
	ReadOnly  bool   `json:"read_only"`
	Size      uint64 `json:"size"`
	Used      uint64 `json:"used"`
	Available uint64 `json:"available"`
	Files     uint64 `json:"files"`
	FilesFree uint64 `json:"files_free"`
}

// Updates are the packages for which the server knows a newer version.
type Updates struct {
	Manager string `json:"manager"`
	// ListedAt is when the server last refreshed its list of packages.
	ListedAt *time.Time `json:"listed_at"`
	// SecurityKnown says whether the system tells which updates are for security.
	SecurityKnown bool `json:"security_known"`
	// Missing names the lists of packages that the server should have and does not. There may be more waiting then.
	Missing []string `json:"missing"`
	Waiting []Update `json:"waiting"`
}

// Update is one waiting package.
type Update struct {
	Name      string `json:"name"`
	Installed string `json:"installed,omitempty"`
	Available string `json:"available"`
	Security  bool   `json:"security"`
}

// Restart says whether the server has to restart to use what is installed.
type Restart struct {
	Needed  bool     `json:"needed"`
	Reasons []string `json:"reasons"`
}

// Certificate is one certificate that is configured or shown by a port.
type Certificate struct {
	Names       []string  `json:"names"`
	Issuer      string    `json:"issuer"`
	SelfSigned  bool      `json:"self_signed"`
	Starts      time.Time `json:"starts"`
	Ends        time.Time `json:"ends"`
	Fingerprint string    `json:"fingerprint"`
	// InUse is false for a certificate that lies in the store of certbot, and that nothing was seen to use.
	InUse bool     `json:"in_use"`
	Seen  []string `json:"seen"`
}

// Unit is a failed service.
type Unit struct {
	Name   string     `json:"name"`
	Result string     `json:"result,omitempty"`
	Since  *time.Time `json:"since"`
}

// Job is something that runs by itself at set times.
type Job struct {
	Kind string     `json:"kind"`
	Name string     `json:"name"`
	When string     `json:"when,omitempty"`
	User string     `json:"user,omitempty"`
	Last *time.Time `json:"last"`
	Next *time.Time `json:"next"`
	// Result is ok, failed or empty when it is not known.
	Result string `json:"result,omitempty"`
	// Digest changes with the command, or with the contents of a script. It is made with a secret of this machine,
	// because a command can hold a password.
	Digest string `json:"digest,omitempty"`
}

// Container is a container on the server, running or not.
type Container struct {
	Engine  string     `json:"engine"`
	Owner   string     `json:"owner"`
	Name    string     `json:"name"`
	Image   string     `json:"image"`
	State   string     `json:"state"`
	Health  string     `json:"health,omitempty"`
	Built   *time.Time `json:"image_built"`
	Started *time.Time `json:"started"`
}

// Port is a port on which somebody can reach a program.
type Port struct {
	Protocol  string   `json:"protocol"`
	Port      int      `json:"port"`
	Addresses []string `json:"addresses"`
	// Open says that it listens on more than the server itself. A firewall may still be in front of it.
	Open    bool   `json:"open"`
	Program string `json:"program,omitempty"`
	User    string `json:"user,omitempty"`
}

// User is an account with a login shell.
type User struct {
	Name  string `json:"name"`
	ID    uint64 `json:"id"`
	Shell string `json:"shell"`
	// Admin is what makes the account an administrator, such as a group.
	Admin string `json:"admin,omitempty"`
	// Rules changes with the rules for sudo that hold for the user.
	Rules string `json:"rules,omitempty"`
	// Password is set, locked, none or empty when it is not known.
	Password string `json:"password,omitempty"`
	Expired  bool   `json:"expired"`
	// SSHPassword says whether the user may use a password over SSH. Nil when it is not known.
	SSHPassword *bool `json:"ssh_password"`
	// SSHKey says whether SSH takes a key from the user. Nil when it is not known.
	SSHKey *bool `json:"ssh_key"`
	Keys   []Key `json:"keys"`
}

// The states of a password.
const (
	PasswordSet    = "set"
	PasswordLocked = "locked"
	PasswordNone   = "none"
)

// Key is a public key that may log in.
type Key struct {
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment,omitempty"`
	// Limited says that options stand in front of the key, such as a command. Digest changes with them.
	Limited bool   `json:"limited"`
	Digest  string `json:"digest,omitempty"`
}

// SSH holds the settings of the SSH server that decide who gets in.
type SSH struct {
	Passwords bool   `json:"passwords"`
	Root      string `json:"root"`
	// Limits are the settings that let only some users in, or keep some out.
	Limits []string `json:"limits"`
}

// Backup is a sign of a backup.
type Backup struct {
	Name string `json:"name"`
	// Last is when the newest one was finished.
	Last   *time.Time `json:"last"`
	Failed bool       `json:"failed"`
	Note   string     `json:"note,omitempty"`
}

// Unread names something that was looked for and could not be read.
type Unread struct {
	Topic Topic  `json:"topic,omitempty"`
	What  string `json:"what"`
	Why   string `json:"why"`
}

// Missed reports whether a part of a topic could not be read, so that there can be more than what is known.
func (s *Server) Missed(topic Topic) bool {
	return slices.ContainsFunc(s.Unread, func(one Unread) bool { return one.Topic == topic })
}

// Level says how certain it is that a finding needs work.
type Level string

// A fault is wrong now. A notice will be, or may be.
const (
	Fault  Level = "fault"
	Notice Level = "notice"
)

// Finding is something about a server that asks for attention.
type Finding struct {
	Level Level  `json:"level"`
	Topic Topic  `json:"topic"`
	Text  string `json:"text"`
}

// Change is a difference with the last time the server was read.
type Change struct {
	Topic Topic  `json:"topic"`
	Text  string `json:"text"`
}

// Topic is one line of the report about a server.
type Topic string

// The topics in the order of the report.
const (
	TopicSupport      Topic = "support"
	TopicUpdates      Topic = "updates"
	TopicRestart      Topic = "restart"
	TopicCertificates Topic = "certificates"
	TopicJobs         Topic = "jobs"
	TopicDisk         Topic = "disk"
	TopicMemory       Topic = "memory"
	TopicContainers   Topic = "containers"
	TopicPorts        Topic = "ports"
	TopicUsers        Topic = "users"
	TopicBackup       Topic = "backup"
	TopicClock        Topic = "clock"
)
