package probe

import (
	"cmp"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"slices"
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
		kind, place, _ := strings.Cut(item.name, " ")

		switch kind {
		case "search":
			if item.fault() != "" {
				r.unread("some settings of web and mail servers", cmp.Or(reasonForSearch(item, r.server.Login.Root), item.fault()))
			}
		case "settings":
			r.unreadSettings(item)
		case "folder":
			r.whole(item, "certificates in "+safe.Line(place))
		case "file", "kept":
			if r.whole(item, "certificate "+safe.Line(place)) {
				r.addCertificate(list, item, place, kind == "file")
			}
		}
	}

	r.shown(shown, list)

	if list.left > 0 {
		r.unread("some certificates", "there are too many")
	}

	slices.SortStableFunc(list.all, func(a, b *server.Certificate) int { return a.Ends.Compare(b.Ends) })
	r.server.Certificates = append([]*server.Certificate{}, list.all...)
}

type certificateList struct {
	all    []*server.Certificate
	prints map[string]*server.Certificate
	seen   map[string]bool
	left   int
}

// reasonForSearch explains the only code that find has, which it gives when it could not enter a folder.
func reasonForSearch(item *item, root bool) string {
	if item.is(codeNothing) && !root {
		return needsRoot
	}

	return ""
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
		case "outside":
			r.unread("settings in "+safe.Line(rest), "only the usual folders are read")
		case "closed":
			code, place, _ := strings.Cut(rest, " ")
			number, _ := number64(code)
			r.unread("settings in "+safe.Line(place), cmp.Or(reasonOf(int(min(number, codeStopped))), "it gave an error"))
		}
	}

	if !parsed {
		r.unread("settings of web and mail servers", "they could not be searched")
	}
}

// shown reads what the ports answered, without a name and for each name.
func (r *reader) shown(section *section, list *certificateList) {
	type outcome struct {
		found bool
		names []string
	}

	ports := map[string]*outcome{}
	closed := map[string]map[string]*outcome{}

	for _, item := range section.items[1:] {
		_, rest, _ := strings.Cut(item.name, " ")
		port, name, _ := strings.Cut(rest, " ")
		place := "port " + safe.Line(port)

		if ports[place] == nil {
			ports[place] = &outcome{}
		}

		// The program ends with an error as well when the port speaks another language, or does not know the name.
		if why := item.fault(); why != "" && !item.is(codeNothing) {
			if closed[place] == nil {
				closed[place] = map[string]*outcome{}
			}

			if closed[place][why] == nil {
				closed[place][why] = &outcome{}
			}

			closed[place][why].names = append(closed[place][why].names, safe.Line(name))

			continue
		}

		if strings.TrimSpace(item.body) != "" {
			ports[place].found = true
			r.addCertificate(list, item, place, true)
		}
	}

	for _, place := range slices.Sorted(maps.Keys(ports)) {
		for _, why := range slices.Sorted(maps.Keys(closed[place])) {
			r.unread("certificate of "+place+forNames(closed[place][why].names), why)
		}

		if !ports[place].found && len(closed[place]) == 0 {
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
