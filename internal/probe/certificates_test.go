package probe_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

// certificate returns the body of a certificate for these names, the way the script sends it.
func certificate(t *testing.T, names ...string) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}

	starts := moment(t, "2026-01-01T00:00:00Z")
	template := x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names, NotBefore: starts, NotAfter: starts.AddDate(1, 0, 0),
	}

	data, err := x509.CreateCertificate(rand.Reader, &template, &template, key.Public(), key)
	if err != nil {
		t.Fatalf("certificate: %v", err)
	}

	var lines bytes.Buffer

	const width = 64
	for text := base64.StdEncoding.EncodeToString(data); text != ""; text = text[min(width, len(text)):] {
		lines.WriteString(text[:min(width, len(text))] + "\n")
	}

	return lines.String()
}

const (
	noCertificates = "\n@= certificates\n"
	asked          = "\n@= shown\n"
)

func TestReadsCertificates(t *testing.T) {
	t.Parallel()

	shop, kept := certificate(t, "shop.example", "www.shop.example"), certificate(t, "kept.example")

	got := read(t, rootHead+`
@= certificates

@> search

@> settings
parsed

@> file /etc/ssl/shop.pem
`+shop+`
@> file /etc/ssl/only-a-key.pem

@> kept /etc/letsencrypt/live/kept.example/cert.pem
`+kept+`
@> file /etc/ssl/broken.pem
!!

@> file /etc/ssl/other.pem
AAAA
`+asked+`
@> port 443 -
@. 1

@> port 443 shop.example
`+shop+`
@> port 443 www.shop.example
`+shop+tail)

	if len(got.Certificates) != 2 {
		t.Fatalf("certificates = %+v, want two", got.Certificates)
	}

	for _, one := range got.Certificates {
		switch one.Name() {
		case "shop.example":
			equal(t, "seen", one.Seen, `["/etc/ssl/shop.pem","port 443"]`)
			equal(t, "names", one.Names, `["shop.example","www.shop.example"]`)
			equal(t, "in use", []bool{one.InUse, one.SelfSigned, one.Shown()}, "[true,true,true]")
			equal(t, "ends", one.Ends, `"2027-01-01T00:00:00Z"`)
		default:
			equal(t, "in use", []bool{one.InUse, one.Shown()}, "[false,false]")
		}
	}

	expectUnread(t, got, "certificate in /etc/ssl/broken.pem: it does not have the form of one", "certificate in /etc/ssl/other.pem: it does not have the form of one")
}

func TestNamesTheCertificatesThatAreNotRead(t *testing.T) {
	t.Parallel()

	got := read(t, rootHead+`
@= certificates

@> folder /etc/letsencrypt
@. 44

@> search
@. 1

@> settings
closed 45 /etc/nginx/conf.d/link.conf
closed 52 /etc/nginx/huge.conf
closed x /etc/nginx/x.conf
outside /srv/web/nginx.conf
vague $config_directory/mail.pem
vague data:
vague -
parsed

@> file /home/eve/pipe
@. 43

@> file /home/eve/zero
@. 43

@> file /home/eve/link
@. 45

@> file /etc/ssl/late.pem
@. 126
`+asked+`
@> port 443 -
@. 124

@> port 443 a.example
@. 51

@> port 443 b.example
@. 51

@> port 853 -
@. 1

@> port 993 -
@. 50

@> port 8443 -
@. 126

@> port 8443 a.example
@. 126
`+tail)

	equal(t, "certificates", got.Certificates, "[]")
	expectUnread(t, got,
		"certificates in /etc/letsencrypt: it was refused, also to root",
		"some settings of web and mail servers: it gave an error",
		"settings in /etc/nginx/conf.d/link.conf: a user made it lead to a file of somebody else",
		"settings in /etc/nginx/huge.conf: it is too large",
		"settings in /etc/nginx/x.conf: it gave an error",
		"settings in /srv/web/nginx.conf: only the usual folders are read",
		"certificate $config_directory/mail.pem: the setting is not a plain path",
		"certificate data:: the setting is not a plain path",
		"a certificate in the settings: the setting is not a plain path",
		"certificate /home/eve/pipe: it is not a file",
		"certificate /home/eve/zero: it is not a file",
		"certificate /home/eve/link: a user made it lead to a file of somebody else",
		"certificate /etc/ssl/late.pem: the time was over",
		"certificate of port 443 for a.example, b.example: it gave no answer in time",
		"certificate of port 443: it took too long",
		"certificate of port 8443: the time was over",
		"certificate of port 853: it shows none without a name, and site=NAME in the list gives one",
		"certificate of port 993: a connection would start the service behind it")
}

func TestSaysWhenTheSettingsCouldNotBeSearched(t *testing.T) {
	t.Parallel()

	got := read(t, head+noCertificates+"\n@> search\n@. 1\n\n@> settings\n"+asked+tail)
	expectUnread(t, got, "some settings of web and mail servers: it needs root", "settings of web and mail servers: they could not be searched")

	if got := read(t, head+noCertificates+tail); got.Certificates != nil {
		t.Errorf("certificates = %+v without a look at the ports, want none known", got.Certificates)
	}
}

func TestReadsHundredsOfCertificates(t *testing.T) {
	t.Parallel()

	const count = 300

	var files strings.Builder
	for i := range count {
		files.WriteString("\n@> file /etc/ssl/" + strconv.Itoa(i) + ".pem\n" + certificate(t, "n"+strconv.Itoa(i)+".example"))
	}

	if got := read(t, rootHead+noCertificates+files.String()+asked+tail); len(got.Certificates) != count {
		t.Errorf("%d certificates, want %d", len(got.Certificates), count)
	}
}
