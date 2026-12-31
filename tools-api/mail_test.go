package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type zone map[string][]string // name -> RR data, e.g. `TXT "v=spf1 -all"` or `A 192.0.2.1`

var testZone zone // what the test DNS server answers right now

// TestMain starts a DNS server on localhost that answers from testZone and points the checks at it.
func TestMain(m *testing.M) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go (&dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		reply := new(dns.Msg)
		reply.SetReply(req)
		reply.Answer, reply.Rcode = fakeDNS(testZone, req.Question[0].Name, req.Question[0].Qtype)
		w.WriteMsg(reply)
	})}).ActivateAndServe()
	dnsServers = []string{conn.LocalAddr().String()}
	os.Exit(m.Run())
}

// fakeDNS answers from the zone like a resolver: names not in it are NXDOMAIN, CNAMEs are followed.
func fakeDNS(z zone, name string, qtype uint16) ([]dns.RR, int) {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	data, ok := z[name]
	if !ok {
		return nil, dns.RcodeNameError
	}
	var out []dns.RR
	for _, d := range data {
		rr, err := dns.NewRR(name + ". 300 IN " + d)
		if err != nil {
			panic(err)
		}
		if rr.Header().Rrtype == qtype {
			out = append(out, rr)
		} else if c, ok := rr.(*dns.CNAME); ok {
			more, _ := fakeDNS(z, c.Target, qtype)
			out = append(append(out, rr), more...)
		}
	}
	return out, dns.RcodeSuccess
}

// assertFindings checks for "level:substring" entries; "noerror"/"nowarning" assert none of that level.
func assertFindings(t *testing.T, got findingList, want []string) {
	t.Helper()
	for _, w := range want {
		if w == "noerror" || w == "nowarning" {
			for _, f := range got {
				if f.Level == w[2:] {
					t.Errorf("unexpected %s: %s", f.Level, f.Message)
				}
			}
			continue
		}
		level, substr, _ := strings.Cut(w, ":")
		found := false
		for _, f := range got {
			found = found || (f.Level == level && strings.Contains(f.Message, substr))
		}
		if !found {
			t.Errorf("missing %s finding containing %q; got %+v", level, substr, got)
		}
	}
}

func spf(record string) []string { return []string{fmt.Sprintf("TXT %q", record)} }

func TestCheckSPF(t *testing.T) {
	tooMany := zone{}
	var includes []string
	for i := range 11 {
		host := fmt.Sprintf("i%d.test", i)
		includes = append(includes, "include:"+host)
		tooMany[host] = spf("v=spf1 -all")
	}
	tooMany["a.test"] = spf("v=spf1 " + strings.Join(includes, " ") + " -all")

	tests := []struct {
		name    string
		zone    zone
		lookups int      // -1: not checked
		want    []string // "level:substring" that must be in the findings; "noerror"/"nowarning" = none of that level
	}{
		{"good record", zone{
			"a.test":      spf("v=spf1 include:_spf.b.test ip4:192.0.2.0/24 -all"),
			"_spf.b.test": spf("v=spf1 ip4:198.51.100.1 ~all"),
		}, 1, []string{"noerror", "success:SPF record found", "success:-all", "success:1 of 10", "success:No void"}},
		{"no record", zone{"a.test": {`TXT "google-site-verification=x"`}}, 0, []string{"error:No SPF record"}},
		{"domain missing", zone{}, 0, []string{"error:does not exist"}},
		{"two records", zone{"a.test": {`TXT "v=spf1 -all"`, `TXT "v=spf1 ~all"`}}, 0, []string{"error:2 SPF records"}},
		{"spf typo record", zone{"a.test": {`TXT "v=spf1 -all"`, `TXT "v=spf2 -all"`}}, 0, []string{"warning:looks like SPF"}},
		{"plus all", zone{"a.test": spf("v=spf1 +all")}, 0, []string{"error:+all lets every"}},
		{"bare all is plus all", zone{"a.test": spf("v=spf1 all")}, 0, []string{"error:+all lets every"}},
		{"neutral all", zone{"a.test": spf("v=spf1 ip4:192.0.2.1 ?all")}, 0, []string{"warning:?all"}},
		{"no all", zone{"a.test": spf("v=spf1 ip4:192.0.2.1")}, 0, []string{"warning:No \"all\""}},
		{"split strings are joined", zone{"a.test": {`TXT "v=spf1 ip4:192.0.2.1 " "-all"`}}, 0, []string{"noerror", "success:-all"}},
		{"too many lookups", tooMany, 11, []string{"error:11 DNS lookups"}},
		{"loop", zone{"a.test": spf("v=spf1 include:b.test -all"), "b.test": spf("v=spf1 include:a.test -all")}, 2, []string{"error:loops back"}},
		{"duplicate include", zone{
			"a.test": spf("v=spf1 include:b.test include:c.test -all"),
			"b.test": spf("v=spf1 include:c.test -all"),
			"c.test": spf("v=spf1 ip4:192.0.2.1 -all"),
		}, 3, []string{"warning:referenced more than once"}},
		{"include missing", zone{"a.test": spf("v=spf1 include:gone.test -all")}, 1, []string{"error:include:gone.test does not exist"}},
		{"include without spf", zone{"a.test": spf("v=spf1 include:b.test -all"), "b.test": {`TXT "hello"`}}, 1, []string{"error:has no SPF record"}},
		{"include with equals", zone{"a.test": spf("v=spf1 include=_spf.b.test -all")}, 0, []string{"error:instead of \":\""}},
		{"include plus all", zone{"a.test": spf("v=spf1 include:b.test -all"), "b.test": spf("v=spf1 +all")}, 1, []string{"error:ends in +all"}},
		{"include needs domain", zone{"a.test": spf("v=spf1 include -all")}, 0, []string{"error:needs a domain"}},
		{"terms after all", zone{"a.test": spf("v=spf1 -all ip4:192.0.2.1")}, 0, []string{"warning:never evaluated"}},
		{"bad ip4", zone{"a.test": spf("v=spf1 ip4:300.1.1.1 -all")}, 0, []string{"error:not a valid IPv4"}},
		{"ip4 in ip6", zone{"a.test": spf("v=spf1 ip6:192.0.2.1 -all")}, 0, []string{"error:not a valid IPv6"}},
		{"bad prefix", zone{"a.test": spf("v=spf1 ip4:192.0.2.0/33 -all")}, 0, []string{"error:invalid prefix"}},
		{"ip4 everything", zone{"a.test": spf("v=spf1 ip4:0.0.0.0/0 -all")}, 0, []string{"error:every address"}},
		{"ip4 huge range", zone{"a.test": spf("v=spf1 ip4:10.0.0.0/8 -all")}, 0, []string{"warning:very large range"}},
		{"ip4 private", zone{"a.test": spf("v=spf1 ip4:192.168.1.1 -all")}, 0, []string{"warning:private or local"}},
		{"provider range is quiet", zone{"a.test": spf("v=spf1 include:b.test -all"), "b.test": spf("v=spf1 ip4:40.92.0.0/15 -all")}, 1, []string{"noerror", "nowarning"}},
		{"ip6 ok", zone{"a.test": spf("v=spf1 ip6:2001:db8::/48 -all")}, 0, []string{"noerror"}},
		{"redirect", zone{"a.test": spf("v=spf1 redirect=b.test"), "b.test": spf("v=spf1 ip4:192.0.2.1 -all")}, 1, []string{"noerror", "success:-all"}},
		{"redirect ignored", zone{"a.test": spf("v=spf1 -all redirect=b.test")}, 0, []string{"warning:is ignored"}},
		{"redirect twice", zone{"a.test": spf("v=spf1 redirect=b.test redirect=c.test")}, -1, []string{"error:appears more than once"}},
		{"modifier with qualifier", zone{"a.test": spf("v=spf1 -redirect=b.test -all")}, 0, []string{"error:cannot have a qualifier"}},
		{"merged records", zone{"a.test": spf("v=spf1 -all v=spf1 ~all")}, 0, []string{"warning:merged"}},
		{"unknown modifier", zone{"a.test": spf("v=spf1 foo=bar -all")}, 0, []string{"noerror", "info:Unknown modifier"}},
		{"ptr", zone{"a.test": spf("v=spf1 ptr -all")}, 1, []string{"warning:ptr is slow"}},
		{"unknown mechanism", zone{"a.test": spf("v=spf1 ip:192.0.2.1 -all")}, 0, []string{"error:not a valid SPF mechanism"}},
		{"a and mx resolve", zone{"a.test": append(spf("v=spf1 a mx a:b.test/24 -all"), "A 192.0.2.1", "MX 10 mx.a.test."), "b.test": {"AAAA 2001:db8::1"}}, 3, []string{"noerror", "success:No void"}},
		{"bad a prefix", zone{"a.test": spf("v=spf1 a/40 -all")}, 0, []string{"error:invalid prefix"}},
		{"a void", zone{"a.test": spf("v=spf1 a:nohost.test -all")}, 1, []string{"warning:void lookup"}},
		{"void limit", zone{"a.test": spf("v=spf1 a:x.test a:y.test mx:z.test -all")}, 3, []string{"error:3 void lookups"}},
		{"macro include", zone{"a.test": spf("v=spf1 include:%{d}.spf.b.test -all")}, 1, []string{"info:macros"}},
		{"exists macro", zone{"a.test": spf("v=spf1 exists:%{i}._spf.b.test -all")}, 1, []string{"noerror"}},
		{"bad macro", zone{"a.test": spf("v=spf1 exists:%{z}.b.test -all")}, 0, []string{"error:invalid domain"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testZone = tc.zone
			r := checkSPF("a.test")
			if tc.lookups >= 0 && r.Lookups != tc.lookups {
				t.Errorf("lookups = %d, want %d", r.Lookups, tc.lookups)
			}
			assertFindings(t, r.Findings, tc.want)
		})
	}
}

// txt builds TXT record data, split into the 255-byte strings DNS requires.
func txt(s string) []string {
	var parts []string
	for len(s) > 255 {
		parts, s = append(parts, fmt.Sprintf("%q", s[:255])), s[255:]
	}
	return []string{"TXT " + strings.Join(append(parts, fmt.Sprintf("%q", s)), " ")}
}

// rsaKey returns a base64 public key with a modulus of the given size. Only its size matters here.
func rsaKey(bits int) string {
	n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	der, err := x509.MarshalPKIXPublicKey(&rsa.PublicKey{N: n.Add(n, big.NewInt(1)), E: 65537})
	if err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(der)
}

func TestCheckDMARC(t *testing.T) {
	tests := []struct {
		name   string
		domain string
		zone   zone
		want   []string
	}{
		{"reject", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; rua=mailto:dmarc@a.test")}, []string{"noerror", "nowarning", "success:p=reject"}},
		{"quarantine", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=quarantine; rua=mailto:d@a.test")}, []string{"noerror", "success:p=quarantine"}},
		{"missing", "a.test", zone{}, []string{"error:No DMARC record"}},
		{"other txt only", "a.test", zone{"_dmarc.a.test": txt("hello")}, []string{"error:No DMARC record"}},
		{"two records", "a.test", zone{"_dmarc.a.test": append(txt("v=DMARC1; p=none"), txt("v=DMARC1; p=reject")...)}, []string{"error:2 DMARC records"}},
		{"p=none", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=none; rua=mailto:d@a.test")}, []string{"warning:p=none only monitors"}},
		{"no p", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; rua=mailto:d@a.test")}, []string{"error:p= is missing"}},
		{"bad p", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=block")}, []string{"error:p=block is not valid"}},
		{"bad sp", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; sp=yes")}, []string{"error:sp=yes is not valid"}},
		{"sp none", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; sp=none; rua=mailto:d@a.test")}, []string{"warning:subdomains unprotected"}},
		{"pct", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=quarantine; pct=25")}, []string{"warning:only 25% of failing"}},
		{"bad pct", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; pct=all")}, []string{"error:pct=all"}},
		{"bad adkim", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; adkim=x")}, []string{"error:adkim=x"}},
		{"duplicate tag", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; p=none")}, []string{"error:more than once"}},
		{"no rua", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject")}, []string{"warning:No rua="}},
		{"bad rua", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; rua=dmarc@a.test")}, []string{"error:not a valid mailto"}},
		{"outside rua not allowed", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; rua=mailto:x@reports.test")}, []string{"error:has not agreed"}},
		{"outside rua allowed", "a.test", zone{
			"_dmarc.a.test":                      txt("v=DMARC1; p=reject; rua=mailto:x@reports.test!10m"),
			"a.test._report._dmarc.reports.test": txt("v=DMARC1"),
		}, []string{"noerror", "nowarning"}},
		{"unknown tag", "a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; rua=mailto:d@a.test; foo=1")}, []string{"warning:Unknown tag foo="}},
		{"subdomain uses parent sp", "mail.a.test", zone{"_dmarc.a.test": txt("v=DMARC1; p=reject; sp=none; rua=mailto:d@a.test")}, []string{"info:record of a.test applies", "warning:sp=none only monitors"}},
		{"subdomain own record", "mail.a.test", zone{"_dmarc.mail.a.test": txt("v=DMARC1; p=reject; rua=mailto:d@a.test")}, []string{"noerror", "nowarning", "success:DMARC record found"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testZone = tc.zone
			assertFindings(t, checkDMARC(tc.domain).Findings, tc.want)
		})
	}
}

func TestCheckDKIM(t *testing.T) {
	tests := []struct {
		name     string
		selector string
		zone     zone
		keys     int
		want     []string
	}{
		{"rsa 2048 on common selector", "", zone{"google._domainkey.a.test": txt("v=DKIM1; k=rsa; p=" + rsaKey(2048))}, 1, []string{"noerror", "nowarning", "success:RSA 2048-bit"}},
		{"rsa 1024", "", zone{"selector1._domainkey.a.test": txt("v=DKIM1; p=" + rsaKey(1024))}, 1, []string{"warning:1024 bits"}},
		{"rsa 512", "", zone{"s1._domainkey.a.test": txt("p=" + rsaKey(512))}, 1, []string{"error:only 512 bits"}},
		{"folded key", "", zone{"k1._domainkey.a.test": txt("v=DKIM1; p=" + rsaKey(2048)[:100] + " " + rsaKey(2048)[100:])}, 1, []string{"success:RSA 2048-bit"}},
		{"selector via cname", "", zone{"selector2._domainkey.a.test": {"CNAME key.provider.test."}, "key.provider.test": txt("p=" + rsaKey(2048))}, 1, []string{"success:RSA 2048-bit"}},
		{"entered selector", "MySel", zone{"mysel._domainkey.a.test": txt("v=DKIM1; p=" + rsaKey(2048))}, 1, []string{"noerror", "success:RSA 2048-bit"}},
		{"entered selector missing", "nope", zone{}, 0, []string{"error:No DKIM key at nope._domainkey.a.test"}},
		{"invalid selector", "bad sel!", zone{}, 0, []string{"error:not a valid DKIM selector"}},
		{"nothing found", "", zone{}, 0, []string{"warning:No DKIM key found on 30 common selectors"}},
		{"revoked", "", zone{"default._domainkey.a.test": txt("v=DKIM1; p=")}, 1, []string{"warning:revoked"}},
		{"testing mode", "", zone{"dkim._domainkey.a.test": txt("v=DKIM1; t=y; p=" + rsaKey(2048))}, 1, []string{"warning:testing mode"}},
		{"sha1 only", "", zone{"dkim._domainkey.a.test": txt("v=DKIM1; h=sha1; p=" + rsaKey(2048))}, 1, []string{"warning:SHA-1"}},
		{"bad base64", "", zone{"mail._domainkey.a.test": txt("v=DKIM1; p=***")}, 1, []string{"error:not valid base64"}},
		{"not a key", "", zone{"mail._domainkey.a.test": txt("v=DKIM1; p=" + base64.StdEncoding.EncodeToString([]byte("hello")))}, 1, []string{"error:not a valid RSA public key"}},
		{"bad version", "", zone{"mail._domainkey.a.test": txt("v=DKIM2; p=" + rsaKey(2048))}, 1, []string{"error:v=DKIM2"}},
		{"ed25519", "", zone{"smtp._domainkey.a.test": txt("v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(make([]byte, 32)))}, 1, []string{"noerror", "success:Ed25519"}},
		{"unknown key type", "", zone{"smtp._domainkey.a.test": txt("v=DKIM1; k=dsa; p=AAAA")}, 1, []string{"error:k=dsa"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testZone = tc.zone
			r := checkDKIM("a.test", strings.Split(tc.selector, ","))
			if len(r.Keys) != tc.keys {
				t.Errorf("keys = %d, want %d", len(r.Keys), tc.keys)
			}
			assertFindings(t, r.Findings, tc.want)
		})
	}
}

func TestCheckMX(t *testing.T) {
	t.Cleanup(func() { smtpProbeFunc = cachedSMTPProbe })
	ok := smtpResult{Reachable: true, Banner: "220 mx ESMTP", StartTLS: true, TLSVersion: "TLS 1.3", CertValid: true,
		CertExpiry: time.Now().AddDate(1, 0, 0).Format(time.DateOnly)}
	with := func(change func(*smtpResult)) smtpResult { r := ok; change(&r); return r }
	mx1 := zone{
		"a.test":                    {"MX 10 mx1.a.test."},
		"mx1.a.test":                {"A 203.0.113.10"},
		"10.113.0.203.in-addr.arpa": {"PTR mx1.a.test."},
	}
	extend := func(z zone, more zone) zone {
		out := zone{}
		for k, v := range z {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}

	tests := []struct {
		name string
		zone zone
		smtp smtpResult
		want []string
	}{
		{"good", mx1, ok, []string{"noerror", "nowarning", "success:accepts mail on port 25 with STARTTLS (TLS 1.3"}},
		{"domain missing", zone{}, ok, []string{"error:does not exist"}},
		{"no mx but address", zone{"a.test": {"A 203.0.113.1"}}, ok, []string{"warning:No MX record"}},
		{"no mx no address", zone{"a.test": txt("hello")}, ok, []string{"error:cannot receive mail"}},
		{"null mx", zone{"a.test": {"MX 0 ."}}, ok, []string{"noerror", "info:Null MX"}},
		{"null mx mixed", extend(mx1, zone{"a.test": {"MX 0 .", "MX 10 mx1.a.test."}}), ok, []string{"error:null MX (.) is mixed"}},
		{"ip literal", zone{"a.test": {"MX 10 192.0.2.1."}}, ok, []string{"error:is an IP address"}},
		{"cname", extend(mx1, zone{"a.test": {"MX 10 alias.a.test."}, "alias.a.test": {"CNAME mx1.a.test."}}), ok, []string{"warning:alias (CNAME)"}},
		{"host without address", zone{"a.test": {"MX 10 gone.a.test."}}, ok, []string{"error:no A or AAAA"}},
		{"private address", extend(mx1, zone{"mx1.a.test": {"A 10.0.0.5"}}), ok, []string{"error:not a public address"}},
		{"no ptr", zone{"a.test": {"MX 10 mx1.a.test."}, "mx1.a.test": {"A 203.0.113.10"}}, ok, []string{"warning:no reverse DNS"}},
		{"ptr mismatch", extend(mx1, zone{"10.113.0.203.in-addr.arpa": {"PTR other.a.test."}, "other.a.test": {"A 203.0.113.99"}}), ok, []string{"warning:does not point back"}},
		{"unreachable", mx1, smtpResult{Error: "i/o timeout"}, []string{"error:does not answer on port 25: i/o timeout", "info:blocks outbound port 25"}},
		{"refuses mail", mx1, with(func(r *smtpResult) { r.Banner = "554 go away" }), []string{"error:instead of 220"}},
		{"no starttls", mx1, with(func(r *smtpResult) { r.StartTLS = false }), []string{"warning:does not offer STARTTLS"}},
		{"tls fails", mx1, with(func(r *smtpResult) { r.TLSVersion, r.Error = "", "handshake failure" }), []string{"error:TLS handshake failed (handshake failure)"}},
		{"bad cert", mx1, with(func(r *smtpResult) { r.CertValid, r.CertError = false, "x509: unknown authority" }), []string{"warning:certificate problem (x509: unknown authority)"}},
		{"cert expiring", mx1, with(func(r *smtpResult) { r.CertExpiry = time.Now().AddDate(0, 0, 5).Format(time.DateOnly) }), []string{"warning:certificate expires"}},
		{"old tls", mx1, with(func(r *smtpResult) { r.TLSVersion = "TLS 1.0" }), []string{"warning:outdated"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			probe := func(addr, host string) smtpResult {
				if addr != "203.0.113.10:25" {
					t.Errorf("probed %s, want only the public MX address", addr)
				}
				return tc.smtp
			}
			testZone, smtpProbeFunc = tc.zone, probe
			assertFindings(t, checkMX("a.test").Findings, tc.want)
		})
	}

	t.Run("probes at most 5 servers", func(t *testing.T) {
		z := zone{}
		for i := range 7 {
			host := fmt.Sprintf("mx%d.a.test", i)
			z["a.test"] = append(z["a.test"], fmt.Sprintf("MX %d %s.", i, host))
			z[host] = []string{fmt.Sprintf("A 203.0.113.%d", i+1)}
		}
		probed := 0
		testZone, smtpProbeFunc = z, func(string, string) smtpResult { return ok }
		for _, h := range checkMX("a.test").Hosts {
			if h.SMTP != nil {
				probed++
			}
		}
		if probed != smtpMaxProbes {
			t.Errorf("probed %d servers, want %d", probed, smtpMaxProbes)
		}
	})
}

// fakeSMTP serves one SMTP session on localhost, with or without STARTTLS and a self-signed certificate.
func fakeSMTP(t *testing.T, starttls bool) string {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"mx.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		rd := bufio.NewReader(conn)
		fmt.Fprint(conn, "220 mx.test ESMTP\r\n")
		rd.ReadString('\n') // EHLO
		if !starttls {
			fmt.Fprint(conn, "250-mx.test\r\n250 SIZE 1000\r\n")
			rd.ReadString('\n') // QUIT
			return
		}
		fmt.Fprint(conn, "250-mx.test\r\n250-SIZE 1000\r\n250 STARTTLS\r\n")
		rd.ReadString('\n') // STARTTLS
		fmt.Fprint(conn, "220 go ahead\r\n")
		tc := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
		if tc.Handshake() == nil {
			bufio.NewReader(tc).ReadString('\n') // QUIT
		}
	}()
	return ln.Addr().String()
}

func TestSMTPProbe(t *testing.T) {
	res := smtpProbe(fakeSMTP(t, true), "mx.test")
	if !res.Reachable || res.Banner != "220 mx.test ESMTP" || !res.StartTLS || res.TLSVersion != "TLS 1.3" || res.CertValid || !strings.Contains(res.CertError, "not signed by a trusted authority") {
		t.Errorf("with STARTTLS: %+v", res)
	}
	res = smtpProbe(fakeSMTP(t, false), "mx.test")
	if !res.Reachable || res.StartTLS || res.TLSVersion != "" {
		t.Errorf("without STARTTLS: %+v", res)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	if res = smtpProbe(closed, "mx.test"); res.Reachable || res.Error == "" {
		t.Errorf("closed port: %+v", res)
	}
}

func TestIsPublic(t *testing.T) {
	for ip, want := range map[string]bool{"203.0.113.1": true, "8.8.8.8": true, "2001:4860::1": true, "10.1.2.3": false, "127.0.0.1": false,
		"169.254.1.1": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false, "fd00::1": false, "fe80::1": false} {
		if got := isPublic(netip.MustParseAddr(ip)); got != want {
			t.Errorf("isPublic(%s) = %v, want %v", ip, got, want)
		}
	}
}
