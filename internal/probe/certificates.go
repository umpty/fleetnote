package probe

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/umpty/fleetnote/internal/safe"
	"github.com/umpty/fleetnote/internal/server"
)

// certificates come from the files that settings name, from the store of certbot, and from what the ports show.
func (r *reader) certificates() {
	section := r.answer.get("certificates")
	shown := r.answer.get("shown")

	if section == nil || shown == nil {
		return
	}

	list := &certificateList{prints: map[string]*server.Certificate{}, seen: map[string]bool{}}

	for _, item := range section.items[1:] {
		r.placed(list, item)
	}

	r.shown(shown, list)

	if list.left > 0 {
		r.unread("some certificates", "there are too many")
	}

	slices.SortStableFunc(list.all, func(a, b *server.Certificate) int { return a.Ends.Compare(b.Ends) })
	r.server.Certificates = append([]*server.Certificate{}, list.all...)
}

// placed reads one answer about the files of the server.
func (r *reader) placed(list *certificateList, item *item) {
	kind, place, _ := strings.Cut(item.name, " ")

	switch kind {
	case "search":
		why := item.fault()
		if item.is(codeNothing) && !r.server.Login.Root {
			// The only code that find has, which it gives when it could not enter a folder.
			why = needsRoot
		}

		if why != "" {
			r.unread("some settings of web and mail servers", why)
		}
	case "settings":
		r.unreadSettings(item)
	case "folder":
		r.whole(item, "certificates in "+safe.Line(place))
	case wordFile, "kept":
		if r.whole(item, "certificate "+safe.Line(place)) {
			r.addCertificate(list, item, place, kind == wordFile)
		}
	}
}

type certificateList struct {
	all    []*server.Certificate
	prints map[string]*server.Certificate
	seen   map[string]bool
	left   int
}

func (r *reader) addCertificate(list *certificateList, item *item, place string, inUse bool) {
	if strings.TrimSpace(item.body) == "" {
		// A file can hold a key only, as in a folder of HAProxy.
		return
	}

	one, err := certificate(item.body)
	if err != nil {
		r.unread("certificate in "+safe.Line(place), "it does not have the form of one")

		return
	}

	known := list.prints[one.Fingerprint]
	if known == nil {
		if len(list.all) == mostRows {
			list.left++

			return
		}

		known = one
		list.prints[one.Fingerprint] = one
		list.all = append(list.all, one)
	}

	known.InUse = known.InUse || inUse

	place = safe.Line(place)
	if at := one.Fingerprint + place; !list.seen[at] {
		list.seen[at] = true
		known.Seen = append(known.Seen, place)
	}
}

// unreadSettings names the settings that could not be opened, and those that lie where the script does not look.
func (r *reader) unreadSettings(item *item) {
	parsed := false

	for _, line := range r.rows(item, "some settings of web and mail servers") {
		kind, rest, _ := strings.Cut(line, " ")

		switch kind {
		case "parsed":
			parsed = true
		case "vague":
			what := "certificate " + safe.Line(rest)
			if rest == "-" {
				what = "a certificate in the settings"
			}

			r.unread(what, "the setting is not a plain path")
		case "outside":
			r.unread("settings in "+safe.Line(rest), "only the usual folders are read")
		case "closed":
			code, place, _ := strings.Cut(rest, " ")

			// Whatever is not one of the codes counts as an error.
			number, err := strconv.Atoi(code)
			if err != nil || number == codeOK {
				number = codeNothing
			}

			r.unread("settings in "+safe.Line(place), reasonOf(number))
		}
	}

	if !parsed {
		r.unread("settings of web and mail servers", "they could not be searched")
	}
}

// shownPort is what one port answered. The names for which it gave no answer are kept by the reason.
type shownPort struct {
	found  bool
	closed map[string][]string
}

// shown reads what the ports answered, without a name and for each name.
func (r *reader) shown(section *section, list *certificateList) {
	ports := map[string]*shownPort{}

	for _, item := range section.items[1:] {
		_, rest, _ := strings.Cut(item.name, " ")
		port, name, _ := strings.Cut(rest, " ")
		place := "port " + safe.Line(port)

		one := ports[place]
		if one == nil {
			one = &shownPort{closed: map[string][]string{}}
			ports[place] = one
		}

		// The program ends with an error as well when the port speaks another language, or does not know the name.
		if why := item.fault(); why != "" && !item.is(codeNothing) {
			one.closed[why] = append(one.closed[why], safe.Line(name))
		} else if strings.TrimSpace(item.body) != "" {
			one.found = true
			r.addCertificate(list, item, place, true)
		}
	}

	for _, place := range slices.Sorted(maps.Keys(ports)) {
		one := ports[place]

		for _, why := range slices.Sorted(maps.Keys(one.closed)) {
			r.unread("certificate of "+place+forNames(one.closed[why]), why)
		}

		if !one.found && len(one.closed) == 0 {
			r.unread("certificate of "+place, "it shows none without a name, and site=NAME in the list gives one")
		}
	}
}

// forNames tells for which names a port was not asked. The one without a name comes first and stands for the port.
func forNames(names []string) string {
	if names[0] == "-" {
		return ""
	}

	return " for " + some(names)
}

func certificate(body string) (*server.Certificate, error) {
	data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(body), ""))
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller only asks whether there is one
	}

	parsed, err := x509.ParseCertificate(data)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller only asks whether there is one
	}

	names := []string{}
	if parsed.Subject.CommonName != "" {
		names = append(names, parsed.Subject.CommonName)
	}

	for _, name := range parsed.DNSNames {
		if name != parsed.Subject.CommonName {
			names = append(names, name)
		}
	}

	for _, address := range parsed.IPAddresses {
		names = append(names, address.String())
	}

	issuer := parsed.Issuer.CommonName
	if organization := parsed.Issuer.Organization; len(organization) > 0 {
		issuer = strings.TrimSpace(organization[0] + " " + issuer)
	}

	sum := sha256.Sum256(data)

	return &server.Certificate{
		Names:       safe.Lines(names),
		Issuer:      safe.Line(issuer),
		SelfSigned:  slices.Equal(parsed.RawIssuer, parsed.RawSubject),
		Starts:      parsed.NotBefore.UTC(),
		Ends:        parsed.NotAfter.UTC(),
		Fingerprint: hex.EncodeToString(sum[:]),
	}, nil
}
