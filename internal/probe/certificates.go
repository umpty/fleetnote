package probe

import (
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

const mostNames = 50

func (r *reader) certificates() {
	section := r.answer.get("certificates")
	if section == nil {
		return
	}

	for _, note := range section.notes {
		r.unread(certificateNote(note))
	}

	found := []*server.Certificate{}
	shown := map[string]bool{}

	for _, item := range section.items[1:] {
		kind, rest, _ := strings.Cut(item.name, " ")

		place := rest
		if kind == "port" {
			port, _, _ := strings.Cut(rest, " ")
			place = "port " + port
			shown[place] = shown[place] || strings.TrimSpace(item.body) != ""
		}

		if strings.TrimSpace(item.body) == "" {
			continue
		}

		one, err := certificate(item.body)
		if err != nil {
			r.unread("certificate in "+safe.Line(place), "it does not have the form of one")

			continue
		}

		one.InUse = kind != "kept"
		found = merge(found, one, safe.Line(place))
	}

	for _, place := range slices.Sorted(maps.Keys(shown)) {
		if !shown[place] {
			r.unread("certificate of "+safe.Line(place), "it shows none without a name, and site=NAME in the list gives one")
		}
	}

	slices.SortStableFunc(found, func(a, b *server.Certificate) int { return a.Ends.Compare(b.Ends) })
	r.server.Certificates = found
}

func certificateNote(note note) (what, why string) {
	switch note.topic {
	case "openssl":
		return "certificate of port " + safe.Line(note.code), "the server has no openssl to ask for it"
	case "configs":
		return "certificates named in" + safe.Line(note.code), "the settings there could not be searched"
	case "folder":
		return "certificates in " + safe.Line(note.code), needsRoot
	default:
		return "certificate " + safe.Line(note.code), needsRoot
	}
}

const needsRoot = "it needs root"

func merge(all []*server.Certificate, one *server.Certificate, place string) []*server.Certificate {
	at := slices.IndexFunc(all, func(other *server.Certificate) bool { return other.Fingerprint == one.Fingerprint })
	if at < 0 {
		all = append(all, one)
		at = len(all) - 1
	}

	all[at].InUse = all[at].InUse || one.InUse

	if !slices.Contains(all[at].Seen, place) {
		all[at].Seen = append(all[at].Seen, place)
	}

	return all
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
		if !slices.Contains(names, name) {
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
		Names:       safe.Lines(names[:min(len(names), mostNames)]),
		Issuer:      safe.Line(issuer),
		SelfSigned:  slices.Equal(parsed.RawIssuer, parsed.RawSubject),
		Starts:      parsed.NotBefore.UTC(),
		Ends:        parsed.NotAfter.UTC(),
		Fingerprint: hex.EncodeToString(sum[:]),
	}, nil
}
