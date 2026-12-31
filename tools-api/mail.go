package main

import (
	"bufio"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/publicsuffix"
)

// Mail checks behind /mail: MX and the port 25 check, SPF, DMARC and DKIM. All DNS queries
// and SMTP connections run on this server, so the visitor's browser never talks to a third party.

type finding struct {
	Level   string `json:"level"` // error | warning | success | info
	Domain  string `json:"domain"`
	Message string `json:"message"`
}

type findingList []finding

func (l *findingList) add(level, domain, format string, args ...any) {
	*l = append(*l, finding{level, domain, fmt.Sprintf(format, args...)})
}

// dnsQuery asks the DNS_LOOKUP servers in order and returns the first usable answer.
func dnsQuery(name string, qtype uint16) ([]dns.RR, int, error) {
	var lastErr error
	for _, server := range dnsServers {
		response, err := dnsExchange(server, name, qtype)
		if err == nil && response.Rcode == dns.RcodeServerFailure {
			err = errors.New("SERVFAIL")
		}
		if err != nil {
			lastErr = err
			continue
		}
		return response.Answer, response.Rcode, nil
	}
	return nil, 0, lastErr
}

// txtRecords returns the TXT records of name, each with its strings joined.
func txtRecords(name string) ([]string, int, error) {
	answers, rcode, err := dnsQuery(name, dns.TypeTXT)
	var out []string
	for _, rr := range answers {
		if txt, ok := rr.(*dns.TXT); ok {
			out = append(out, strings.Join(txt.Txt, ""))
		}
	}
	return out, rcode, err
}

// addresses returns the A and AAAA addresses of host and whether the name is a CNAME alias.
func addresses(host string) (ips []netip.Addr, alias bool, err error) {
	for _, qt := range []uint16{dns.TypeA, dns.TypeAAAA} {
		answers, _, err := dnsQuery(host, qt)
		if err != nil {
			return nil, false, err
		}
		for _, rr := range answers {
			switch rr := rr.(type) {
			case *dns.CNAME:
				alias = true
			case *dns.A:
				ips = append(ips, netip.AddrFrom4([4]byte(rr.A.To4())))
			case *dns.AAAA:
				ips = append(ips, netip.AddrFrom16([16]byte(rr.AAAA.To16())))
			}
		}
	}
	return ips, alias, nil
}

var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
}

// isPublic reports whether ip is reachable on the public internet. The SMTP probe only
// connects to such addresses, so a domain cannot point it at internal hosts.
func isPublic(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range reservedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// SPF check (RFC 7208). All DNS queries run here through the DNS_LOOKUP servers,
// so the visitor's browser never talks to a third-party resolver.

const (
	spfMaxLookups = 10 // RFC 7208 4.6.4
	spfMaxVoids   = 2  // RFC 7208 4.6.4
	spfMaxQueries = 60 // our cap per check, so one request cannot fan out without bound
)

var (
	domainRe     = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	spfMacroRe   = regexp.MustCompile(`%\{[slodiphcrtv][0-9]*r?[-.+,/_=]*\}|%[%_-]`)
	spfCIDRRe    = regexp.MustCompile(`^(?:/([0-9]{1,2}))?(?://([0-9]{1,3}))?$`)
	spfModNameRe = regexp.MustCompile(`^[a-z][a-z0-9_.-]*$`)

	errSPFStopped = errors.New("check stopped")
)

type spfNode struct {
	Domain   string     `json:"domain"`
	Via      string     `json:"via"` // root | include | redirect
	Record   string     `json:"record"`
	Lookups  int        `json:"lookups"` // lookups caused by this record's own terms
	Children []*spfNode `json:"children"`
}

type spfReport struct {
	Domain      string      `json:"domain"`
	Lookups     int         `json:"lookups"`
	VoidLookups int         `json:"void_lookups"`
	Findings    findingList `json:"findings"`
	Tree        *spfNode    `json:"tree"`
}

type spfChecker struct {
	report   spfReport
	seen     map[string]bool // domains followed anywhere in the tree
	chain    map[string]bool // domains on the current include path, for loop detection
	queries  int
	deadline time.Time
}

func checkSPF(domain string) spfReport {
	c := &spfChecker{
		report:   spfReport{Domain: domain, Findings: findingList{}},
		seen:     map[string]bool{},
		chain:    map[string]bool{},
		deadline: time.Now().Add(20 * time.Second),
	}
	c.report.Tree = c.check(domain, "root", 0)
	if c.report.Tree.Record != "" {
		c.summarize()
	}
	return c.report
}

func (c *spfChecker) add(level, domain, format string, args ...any) {
	c.report.Findings.add(level, domain, format, args...)
}

func (c *spfChecker) query(name string, qtype uint16) ([]dns.RR, int, error) {
	c.queries++
	if c.queries > spfMaxQueries || time.Now().After(c.deadline) {
		return nil, 0, errSPFStopped
	}
	return dnsQuery(name, qtype)
}

func (c *spfChecker) countLookup(node *spfNode) {
	node.Lookups++
	c.report.Lookups++
}

// check fetches and analyses the SPF record of one domain, then follows its includes.
func (c *spfChecker) check(domain, via string, depth int) *spfNode {
	node := &spfNode{Domain: domain, Via: via, Children: []*spfNode{}}
	root := via == "root"
	ref := via + ":" + domain

	if c.chain[domain] {
		c.add("error", domain, "%s loops back to a domain already on this path; receivers return permerror", ref)
		return node
	}
	if c.seen[domain] {
		c.add("warning", domain, "%s is referenced more than once; every reference costs DNS lookups again", domain)
	}
	c.seen[domain] = true
	c.chain[domain] = true
	defer delete(c.chain, domain)

	answers, rcode, err := c.query(domain, dns.TypeTXT)
	switch {
	case errors.Is(err, errSPFStopped):
		return node
	case err != nil:
		c.add("error", domain, "DNS lookup for %s failed (%v); receivers return temperror", domain, err)
		return node
	case rcode == dns.RcodeNameError && root:
		c.add("error", domain, "%s does not exist in DNS", domain)
		return node
	case rcode == dns.RcodeNameError:
		c.report.VoidLookups++
		c.add("error", domain, "%s does not exist; receivers return permerror", ref)
		return node
	case rcode != dns.RcodeSuccess:
		c.add("error", domain, "DNS server answered %s for %s; receivers return temperror", dns.RcodeToString[rcode], domain)
		return node
	}

	var records []string
	for _, rr := range answers {
		txt, ok := rr.(*dns.TXT)
		if !ok {
			continue
		}
		s := strings.Join(txt.Txt, "") // RFC 7208 3.3: strings are joined without spaces
		l := strings.ToLower(s)
		switch {
		case l == "v=spf1" || strings.HasPrefix(l, "v=spf1 "):
			records = append(records, s)
		case strings.Contains(l, "v=spf") || strings.HasPrefix(l, "spf"):
			c.add("warning", domain, "TXT record looks like SPF but does not start with \"v=spf1 \", so receivers ignore it: %q", s)
		}
	}

	switch {
	case len(records) == 0 && root:
		c.add("error", domain, "No SPF record found: receivers cannot tell real mail from forged mail sent as @%s. If this domain sends no mail, publish \"v=spf1 -all\"", domain)
		return node
	case len(records) == 0:
		if len(answers) == 0 {
			c.report.VoidLookups++
		}
		c.add("error", domain, "%s has no SPF record; receivers return permerror", ref)
		return node
	case len(records) > 1:
		c.add("error", domain, "%d SPF records found, there must be exactly one; receivers return permerror", len(records))
	case root:
		c.add("success", domain, "SPF record found")
	}

	node.Record = records[0]
	if len(node.Record) > 450 {
		c.add("warning", domain, "Record is %d characters; keep it under 450 so the DNS answer fits in one UDP packet", len(node.Record))
	}
	c.parse(node, depth)
	return node
}

func (c *spfChecker) parse(node *spfNode, depth int) {
	d := node.Domain
	policy := node.Via != "include" // the root or redirect target's "all" decides the final result
	var redirect, exp string
	allSeen := false

	for _, term := range strings.Fields(node.Record)[1:] {
		t := strings.ToLower(term)
		qual, hasQual := "+", strings.ContainsRune("+-~?", rune(t[0]))
		if hasQual {
			qual, t = t[:1], t[1:]
		}
		name, rest := t, ""
		if i := strings.IndexAny(t, ":/="); i >= 0 {
			name, rest = t[:i], t[i:]
		}

		if strings.HasPrefix(rest, "=") {
			if hasQual {
				c.add("error", d, "%q: modifiers cannot have a qualifier; receivers return permerror", term)
				continue
			}
			c.modifier(d, term, name, rest[1:], &redirect, &exp)
			continue
		}
		if allSeen {
			c.add("warning", d, "%q comes after \"all\" and is never evaluated", term)
			continue
		}

		switch name {
		case "all":
			if rest != "" {
				c.add("error", d, "%q: \"all\" takes no argument; receivers return permerror", term)
				continue
			}
			allSeen = true
			c.checkAll(d, qual, policy)

		case "include", "exists":
			arg := strings.TrimPrefix(rest, ":")
			if !strings.HasPrefix(rest, ":") || arg == "" {
				c.add("error", d, "%q needs a domain, e.g. %s:_spf.example.com; receivers return permerror", term, name)
				continue
			}
			if !validDomainSpec(arg) {
				c.add("error", d, "%q: invalid domain; receivers return permerror", term)
				continue
			}
			c.countLookup(node)
			switch {
			case name == "exists":
				// depends on the sending IP, nothing to check here
			case strings.Contains(arg, "%"):
				c.add("info", d, "%q uses macros that depend on the sender, so it was not followed", term)
			default:
				node.Children = append(node.Children, c.check(strings.TrimSuffix(arg, "."), "include", depth+1))
			}

		case "a", "mx", "ptr":
			target, cidr := d, rest
			if strings.HasPrefix(rest, ":") {
				target, cidr = rest[1:], ""
				if i := strings.IndexByte(target, '/'); i >= 0 {
					target, cidr = target[:i], target[i:]
				}
				if !validDomainSpec(target) {
					c.add("error", d, "%q: invalid domain; receivers return permerror", term)
					continue
				}
				target = strings.TrimSuffix(target, ".")
			}
			if cidr != "" && (name == "ptr" || !validDualCIDR(cidr)) {
				c.add("error", d, "%q: invalid prefix length; receivers return permerror", term)
				continue
			}
			c.countLookup(node)
			switch {
			case name == "ptr":
				c.add("warning", d, "%q: ptr is slow, unreliable and deprecated (RFC 7208 5.5); many receivers ignore it. List ip4/ip6 ranges instead", term)
			case strings.Contains(target, "%"):
				// depends on the sender, nothing to check here
			case name == "a":
				c.checkA(d, term, target)
			default:
				c.checkMX(d, term, target)
			}

		case "ip4", "ip6":
			c.checkIP(d, term, name, strings.TrimPrefix(rest, ":"), policy)

		default:
			c.add("error", d, "%q is not a valid SPF mechanism; receivers return permerror", term)
		}
	}

	if redirect != "" {
		if allSeen {
			c.add("warning", d, "redirect=%s is ignored because the record already has \"all\"", redirect)
		} else {
			c.countLookup(node)
			if !strings.Contains(redirect, "%") {
				node.Children = append(node.Children, c.check(redirect, "redirect", depth+1))
			}
		}
	}
	if policy && !allSeen && redirect == "" {
		c.add("warning", d, "No \"all\" at the end: unlisted senders get neutral, the same as ?all. End the record with ~all or -all")
	}
}

func (c *spfChecker) modifier(d, term, name, value string, redirect, exp *string) {
	switch name {
	case "redirect", "exp":
		target := redirect
		if name == "exp" {
			target = exp
		}
		switch {
		case *target != "":
			c.add("error", d, "%s= appears more than once; receivers return permerror", name)
		case !validDomainSpec(value):
			c.add("error", d, "%q: invalid domain; receivers return permerror", term)
		default:
			*target = strings.TrimSuffix(value, ".")
		}
	case "v":
		c.add("warning", d, "%q appears again inside the record; two records were probably merged into one", term)
	case "all", "include", "a", "mx", "ptr", "exists", "ip4", "ip6":
		c.add("error", d, "%q uses \"=\" instead of \":\"; receivers treat it as an unknown modifier and silently ignore it", term)
	default:
		if spfModNameRe.MatchString(name) {
			c.add("info", d, "Unknown modifier %q is ignored by receivers", term)
		} else {
			c.add("error", d, "%q is not valid SPF syntax; receivers return permerror", term)
		}
	}
}

func (c *spfChecker) checkAll(d, qual string, policy bool) {
	switch {
	case qual == "+" && policy:
		c.add("error", d, "+all lets every server on the internet send mail as this domain")
	case qual == "+":
		c.add("error", d, "This included record ends in +all, so the include matches every sender and they all pass")
	case !policy:
		// an included record's own "all" does not change the parent's result
	case qual == "?":
		c.add("warning", d, "?all (neutral) gives no protection: unlisted senders are neither accepted nor rejected")
	case qual == "~":
		c.add("success", d, "~all (softfail): mail from unlisted servers is marked as suspicious")
	default:
		c.add("success", d, "-all (fail): mail from unlisted servers is rejected")
	}
}

func (c *spfChecker) checkA(d, term, target string) {
	found := 0
	for _, qt := range []uint16{dns.TypeA, dns.TypeAAAA} {
		answers, _, err := c.query(target, qt)
		if errors.Is(err, errSPFStopped) {
			return
		}
		if err != nil {
			c.add("warning", d, "%q: could not resolve %s (%v)", term, target, err)
			return
		}
		for _, rr := range answers {
			if rr.Header().Rrtype == qt {
				found++
			}
		}
	}
	if found == 0 {
		c.report.VoidLookups++
		c.add("warning", d, "%q: %s has no A or AAAA record (void lookup), so it never matches", term, target)
	}
}

func (c *spfChecker) checkMX(d, term, target string) {
	answers, _, err := c.query(target, dns.TypeMX)
	if errors.Is(err, errSPFStopped) {
		return
	}
	if err != nil {
		c.add("warning", d, "%q: could not resolve %s (%v)", term, target, err)
		return
	}
	n := 0
	for _, rr := range answers {
		if _, ok := rr.(*dns.MX); ok {
			n++
		}
	}
	switch {
	case n == 0:
		c.report.VoidLookups++
		c.add("warning", d, "%q: %s has no MX record (void lookup), so it never matches", term, target)
	case n > 10:
		c.add("error", d, "%q: %s has %d MX records, the limit is 10; receivers return permerror", term, target, n)
	}
}

// own is false for included records: their ranges belong to the provider, so only hard errors are reported.
func (c *spfChecker) checkIP(d, term, name, arg string, own bool) {
	bits, family := 32, "IPv4"
	if name == "ip6" {
		bits, family = 128, "IPv6"
	}
	addr, prefix := arg, bits
	if i := strings.IndexByte(arg, '/'); i >= 0 {
		p, err := strconv.Atoi(arg[i+1:])
		if err != nil || p < 0 || p > bits {
			c.add("error", d, "%q: invalid prefix length; receivers return permerror", term)
			return
		}
		addr, prefix = arg[:i], p
	}
	ip := net.ParseIP(addr)
	if ip == nil || (name == "ip4") == strings.Contains(addr, ":") {
		c.add("error", d, "%q is not a valid %s address; receivers return permerror", term, family)
		return
	}
	switch {
	case prefix == 0:
		c.add("error", d, "%q matches every address on the internet", term)
	case !own:
	case (bits == 32 && prefix < 16) || (bits == 128 && prefix < 32):
		c.add("warning", d, "%q authorizes a very large range; make sure all of it is really yours", term)
	case ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified():
		c.add("warning", d, "%q is a private or local address and never sends mail on the public internet", term)
	}
}

func (c *spfChecker) summarize() {
	r := &c.report
	if c.queries > spfMaxQueries || time.Now().After(c.deadline) {
		c.add("error", r.Domain, "Check stopped early: the record needs far more DNS queries than allowed, or DNS is too slow")
	}
	switch {
	case r.Lookups > spfMaxLookups:
		c.add("error", r.Domain, "%d DNS lookups, the limit is %d: receivers return permerror and SPF fails for all mail", r.Lookups, spfMaxLookups)
	case r.Lookups >= 8:
		c.add("warning", r.Domain, "%d of %d DNS lookups used: little room left for another provider", r.Lookups, spfMaxLookups)
	default:
		c.add("success", r.Domain, "%d of %d DNS lookups used", r.Lookups, spfMaxLookups)
	}
	switch {
	case r.VoidLookups > spfMaxVoids:
		c.add("error", r.Domain, "%d void lookups (names that do not exist or have no records), the limit is %d: receivers may return permerror", r.VoidLookups, spfMaxVoids)
	case r.VoidLookups == 0:
		c.add("success", r.Domain, "No void lookups")
	}
}

func validDomainSpec(s string) bool {
	s = strings.TrimSuffix(s, ".")
	if strings.Contains(s, "%") {
		rest := spfMacroRe.ReplaceAllString(s, "")
		return !strings.Contains(rest, "%")
	}
	return len(s) <= 253 && domainRe.MatchString(s)
}

func validDualCIDR(s string) bool {
	m := spfCIDRRe.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	v4, _ := strconv.Atoi(m[1])
	v6, _ := strconv.Atoi(m[2])
	return v4 <= 32 && v6 <= 128
}

// DMARC check (RFC 7489).

type dmarcReport struct {
	Domain   string      `json:"domain"`
	Source   string      `json:"source"` // domain whose _dmarc record applies: the domain itself or its organizational domain
	Record   string      `json:"record"`
	Findings findingList `json:"findings"`
}

var dmarcTags = map[string]bool{"v": true, "p": true, "sp": true, "np": true, "pct": true, "rua": true, "ruf": true,
	"adkim": true, "aspf": true, "fo": true, "rf": true, "ri": true, "t": true, "psd": true}

func checkDMARC(domain string) dmarcReport {
	r := dmarcReport{Domain: domain, Findings: findingList{}}
	org := orgDomain(domain)
	names := []string{domain}
	if org != domain {
		names = append(names, org) // RFC 7489 6.6.3: no record at the domain, use the organizational domain's
	}

	var records []string
	for _, d := range names {
		txts, _, err := txtRecords("_dmarc." + d)
		if err != nil {
			r.Findings.add("error", domain, "DNS lookup for _dmarc.%s failed (%v)", d, err)
			return r
		}
		for _, t := range txts {
			if strings.HasPrefix(strings.ToLower(t), "v=dmarc1") {
				records = append(records, t)
			}
		}
		if len(records) > 0 {
			r.Source = d
			break
		}
	}

	switch {
	case len(records) == 0:
		r.Findings.add("error", domain, "No DMARC record at _dmarc.%s: receivers get no policy for forged mail, and Gmail and Yahoo require DMARC from bulk senders", domain)
		return r
	case len(records) > 1:
		r.Findings.add("error", r.Source, "%d DMARC records found, there must be exactly one; receivers ignore DMARC entirely", len(records))
		return r
	case r.Source != domain:
		r.Findings.add("info", domain, "No record at _dmarc.%s, so the record of %s applies, with its sp= policy if set", domain, r.Source)
	default:
		r.Findings.add("success", domain, "DMARC record found")
	}
	r.Record = records[0]

	tags := map[string]string{}
	var order []string
	for _, part := range strings.Split(r.Record, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch _, dup := tags[k]; {
		case !ok:
			r.Findings.add("error", r.Source, "%q is not a tag=value pair; receivers may ignore the record", part)
		case dup:
			r.Findings.add("error", r.Source, "%s= appears more than once; receivers may ignore the record", k)
		default:
			tags[k] = v
			order = append(order, k)
		}
	}

	valid := map[string]bool{"none": true, "quarantine": true, "reject": true}
	switch p := tags["p"]; {
	case p == "":
		r.Findings.add("error", r.Source, "p= is missing; receivers treat the record as p=none or ignore it")
	case !valid[p]:
		r.Findings.add("error", r.Source, "p=%s is not valid; use none, quarantine or reject", p)
	}
	if sp, ok := tags["sp"]; ok && !valid[sp] {
		r.Findings.add("error", r.Source, "sp=%s is not valid; use none, quarantine or reject", sp)
	}

	policy, which := tags["p"], "p"
	if r.Source != domain && tags["sp"] != "" {
		policy, which = tags["sp"], "sp"
	}
	switch policy {
	case "none":
		r.Findings.add("warning", domain, "%s=none only monitors: mail that fails DMARC is still delivered. Move to quarantine or reject once the reports look clean", which)
	case "quarantine":
		r.Findings.add("success", domain, "%s=quarantine: mail that fails DMARC goes to spam", which)
	case "reject":
		r.Findings.add("success", domain, "%s=reject: mail that fails DMARC is rejected", which)
	}
	if r.Source == domain && tags["sp"] == "none" && valid[tags["p"]] && tags["p"] != "none" {
		r.Findings.add("warning", domain, "sp=none leaves subdomains unprotected: anyone can send as anything.%s", domain)
	}

	if pct, ok := tags["pct"]; ok {
		n, err := strconv.Atoi(pct)
		switch {
		case err != nil || n < 0 || n > 100:
			r.Findings.add("error", r.Source, "pct=%s must be a number from 0 to 100", pct)
		case n < 100 && policy != "none":
			r.Findings.add("warning", r.Source, "pct=%d: the policy applies to only %d%% of failing mail", n, n)
		}
	}
	for _, k := range []string{"adkim", "aspf"} {
		if v, ok := tags[k]; ok && v != "r" && v != "s" {
			r.Findings.add("error", r.Source, "%s=%s is not valid; use r (relaxed) or s (strict)", k, v)
		}
	}

	if rua, ok := tags["rua"]; ok {
		r.checkReportURIs("rua", rua)
	} else {
		r.Findings.add("warning", r.Source, "No rua= address: you get no reports about who sends mail as %s", r.Source)
	}
	if ruf, ok := tags["ruf"]; ok {
		r.checkReportURIs("ruf", ruf)
	}
	for _, k := range order {
		if !dmarcTags[k] {
			r.Findings.add("warning", r.Source, "Unknown tag %s= is ignored by receivers", k)
		}
	}
	return r
}

func (r *dmarcReport) checkReportURIs(tag, value string) {
	for _, uri := range strings.Split(value, ",") {
		uri = strings.TrimSpace(uri)
		addr, isMail := strings.CutPrefix(strings.ToLower(uri), "mailto:")
		addr, _, _ = strings.Cut(addr, "!") // optional size limit, e.g. !10m
		_, host, hasAt := strings.Cut(addr, "@")
		if !isMail || !hasAt || !domainRe.MatchString(host) {
			r.Findings.add("error", r.Source, "%s=%s is not a valid mailto: address", tag, uri)
			continue
		}
		if orgDomain(host) == orgDomain(r.Source) {
			continue
		}
		// RFC 7489 7.1: an outside report address must opt in with <policy domain>._report._dmarc.<host>
		name := r.Source + "._report._dmarc." + host
		txts, _, err := txtRecords(name)
		if err != nil {
			r.Findings.add("warning", r.Source, "Could not check whether %s accepts reports for %s (%v)", host, r.Source, err)
			continue
		}
		authorized := false
		for _, t := range txts {
			authorized = authorized || strings.HasPrefix(strings.ToLower(t), "v=dmarc1")
		}
		if !authorized {
			r.Findings.add("error", r.Source, "Reports go to %s, but %s has not agreed to receive them (no \"v=DMARC1\" TXT at %s); receivers drop these reports", addr, host, name)
		}
	}
}

func orgDomain(domain string) string {
	if org, err := publicsuffix.EffectiveTLDPlusOne(domain); err == nil {
		return org
	}
	return domain
}

// DKIM check (RFC 6376). Selectors cannot be listed from DNS, so we try the ones
// common providers use, plus any the visitor enters.

var dkimSelectors = []string{
	"default", "dkim", "mail", "smtp", "google", "selector1", "selector2", "k1", "k2", "k3",
	"s1", "s2", "sig1", "mandrill", "mxvault", "zoho", "protonmail", "protonmail2", "protonmail3",
	"fm1", "fm2", "fm3", "everlytickey1", "everlytickey2", "hs1", "hs2", "cm", "mailjet", "key1", "dkim1",
}

var dkimSelectorRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,62})$`)

type dkimKey struct {
	Selector string `json:"selector"`
	Record   string `json:"record"`
	KeyType  string `json:"key_type"`
	Bits     int    `json:"bits"`
}

type dkimReport struct {
	Domain   string      `json:"domain"`
	Tried    int         `json:"tried"`
	Keys     []dkimKey   `json:"keys"`
	Findings findingList `json:"findings"`
}

func checkDKIM(domain string, entered []string) dkimReport {
	r := dkimReport{Domain: domain, Keys: []dkimKey{}, Findings: findingList{}}

	var mine []string // selectors the visitor entered: these must exist
	for _, s := range entered {
		s = strings.ToLower(strings.TrimSpace(s))
		switch {
		case s == "" || slices.Contains(mine, s):
		case !dkimSelectorRe.MatchString(s):
			r.Findings.add("error", domain, "%q is not a valid DKIM selector", s)
		default:
			mine = append(mine, s)
		}
	}
	selectors := slices.Clone(mine)
	for _, s := range dkimSelectors {
		if !slices.Contains(selectors, s) {
			selectors = append(selectors, s)
		}
	}
	r.Tried = len(selectors)

	records := make([][]string, len(selectors))
	errs := make([]error, len(selectors))
	var wg sync.WaitGroup
	for i, sel := range selectors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			records[i], _, errs[i] = txtRecords(sel + "._domainkey." + domain)
		}()
	}
	wg.Wait()

	failed := 0
	for i, sel := range selectors {
		if errs[i] != nil {
			failed++
			continue
		}
		found := false
		for _, rec := range records[i] {
			if strings.Contains(rec, "p=") {
				found = true
				r.checkKey(sel, rec)
			}
		}
		if !found && slices.Contains(mine, sel) {
			r.Findings.add("error", sel, "No DKIM key at %s._domainkey.%s", sel, domain)
		}
	}
	if failed > 0 {
		r.Findings.add("warning", domain, "%d selector lookups failed because of DNS errors", failed)
	}
	if len(r.Keys) == 0 && len(mine) == 0 {
		r.Findings.add("warning", domain, "No DKIM key found on %d common selectors. DKIM keys cannot be listed from DNS: find the selector in the s= part of the DKIM-Signature header of a mail you sent, and enter it", r.Tried)
	}
	return r
}

func (r *dkimReport) checkKey(sel, rec string) {
	tags := map[string]string{}
	for _, part := range strings.Split(rec, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok {
			tags[strings.TrimSpace(k)] = strings.Join(strings.Fields(v), "") // values may be folded with spaces
		}
	}
	key := dkimKey{Selector: sel, Record: rec, KeyType: "rsa"}
	if k, ok := tags["k"]; ok {
		key.KeyType = k
	}
	if v, ok := tags["v"]; ok && v != "DKIM1" {
		r.Findings.add("error", sel, "v=%s is not valid, it must be DKIM1; receivers ignore this key", v)
	}

	p := tags["p"]
	switch {
	case p == "":
		r.Findings.add("warning", sel, "Key is revoked (empty p=): mail signed with selector %s fails DKIM", sel)
	case key.KeyType == "rsa":
		der, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			r.Findings.add("error", sel, "p= is not valid base64; mail signed with selector %s fails DKIM", sel)
			break
		}
		pub, err := x509.ParsePKIXPublicKey(der)
		rsaKey, ok := pub.(*rsa.PublicKey)
		if err != nil || !ok {
			rsaKey, err = x509.ParsePKCS1PublicKey(der) // some publish the bare PKCS#1 key
			ok = err == nil
		}
		if !ok {
			r.Findings.add("error", sel, "p= is not a valid RSA public key; mail signed with selector %s fails DKIM", sel)
			break
		}
		key.Bits = rsaKey.N.BitLen()
		switch {
		case key.Bits < 1024:
			r.Findings.add("error", sel, "RSA key is only %d bits; receivers treat its signatures as invalid. Use 2048 bits", key.Bits)
		case key.Bits < 2048:
			r.Findings.add("warning", sel, "RSA key is %d bits; 2048 bits is recommended", key.Bits)
		default:
			r.Findings.add("success", sel, "Valid RSA %d-bit key", key.Bits)
		}
	case key.KeyType == "ed25519":
		if raw, err := base64.StdEncoding.DecodeString(p); err != nil || len(raw) != 32 {
			r.Findings.add("error", sel, "p= is not a valid Ed25519 key; mail signed with selector %s fails DKIM", sel)
			break
		}
		key.Bits = 256
		r.Findings.add("success", sel, "Valid Ed25519 key. Not every receiver checks Ed25519 yet, so also sign with an RSA key")
	default:
		r.Findings.add("error", sel, "k=%s is not a supported key type; use rsa or ed25519", key.KeyType)
	}

	if strings.Contains(tags["t"], "y") {
		r.Findings.add("warning", sel, "t=y: testing mode, receivers may ignore DKIM failures for this key")
	}
	if h, ok := tags["h"]; ok && !strings.Contains(h, "sha256") {
		r.Findings.add("warning", sel, "h=%s allows only SHA-1, which receivers no longer accept", h)
	}
	r.Keys = append(r.Keys, key)
}

// MX check: which servers receive mail for a domain, and whether they answer on port 25.

const (
	smtpHELO      = "tools.ignore-me.com" // name we greet mail servers with
	smtpMaxProbes = 5                     // mail servers probed per check
	smtpCacheTTL  = 10 * time.Minute      // repeated checks reuse results instead of reconnecting
)

type smtpResult struct {
	Address    string `json:"address"`
	Reachable  bool   `json:"reachable"`
	Banner     string `json:"banner"`
	StartTLS   bool   `json:"starttls"`
	TLSVersion string `json:"tls_version"`
	CertValid  bool   `json:"cert_valid"`
	CertError  string `json:"cert_error"`
	CertExpiry string `json:"cert_expiry"`
	Error      string `json:"error"`
}

type mxHost struct {
	Host     string      `json:"host"`
	Priority uint16      `json:"priority"`
	IPs      []string    `json:"ips"`
	PTR      string      `json:"ptr"`
	SMTP     *smtpResult `json:"smtp"`
}

type mxReport struct {
	Domain   string      `json:"domain"`
	Hosts    []mxHost    `json:"hosts"`
	Findings findingList `json:"findings"`
}

// smtpProbeFunc runs the port 25 check; tests replace it so they need no network.
var smtpProbeFunc = cachedSMTPProbe

func checkMX(domain string) mxReport {
	r := mxReport{Domain: domain, Hosts: []mxHost{}, Findings: findingList{}}
	answers, rcode, err := dnsQuery(domain, dns.TypeMX)
	switch {
	case err != nil:
		r.Findings.add("error", domain, "DNS lookup for the MX records of %s failed (%v)", domain, err)
		return r
	case rcode == dns.RcodeNameError:
		r.Findings.add("error", domain, "%s does not exist in DNS", domain)
		return r
	}
	var mxs []*dns.MX
	for _, rr := range answers {
		if mx, ok := rr.(*dns.MX); ok {
			mxs = append(mxs, mx)
		}
	}
	sort.SliceStable(mxs, func(i, j int) bool { return mxs[i].Preference < mxs[j].Preference })

	switch {
	case len(mxs) == 0:
		if ips, _, err := addresses(domain); err == nil && len(ips) > 0 {
			r.Findings.add("warning", domain, "No MX record: senders fall back to the address of %s itself. Publish an MX record that names your mail server", domain)
		} else {
			r.Findings.add("error", domain, "No MX record and no address: %s cannot receive mail", domain)
		}
		return r
	case len(mxs) == 1 && mxs[0].Mx == ".":
		r.Findings.add("info", domain, "Null MX (RFC 7505): %s declares that it accepts no mail", domain)
		return r
	}

	for _, mx := range mxs {
		r.Hosts = append(r.Hosts, mxHost{Host: strings.ToLower(strings.TrimSuffix(mx.Mx, ".")), Priority: mx.Preference, IPs: []string{}})
	}
	hostFindings := make([]findingList, len(r.Hosts))
	var wg sync.WaitGroup
	for i := range r.Hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hostFindings[i] = checkMXHost(&r.Hosts[i], i < smtpMaxProbes)
		}()
	}
	wg.Wait()
	for _, f := range hostFindings {
		r.Findings = append(r.Findings, f...)
	}

	probed, reachable := 0, 0
	for _, h := range r.Hosts {
		if h.SMTP != nil {
			probed++
			if h.SMTP.Reachable {
				reachable++
			}
		}
	}
	if probed > 0 && reachable == 0 {
		r.Findings.add("info", domain, "No mail server answered on port 25. If this happens for every domain, the network running this check blocks outbound port 25")
	}
	return r
}

func checkMXHost(h *mxHost, doProbe bool) findingList {
	f := findingList{}
	if h.Host == "" {
		f.add("error", h.Host, "A null MX (.) is mixed with other MX records; senders may treat the domain as not accepting mail")
		return f
	}
	if _, err := netip.ParseAddr(h.Host); err == nil {
		f.add("error", h.Host, "MX %s is an IP address; MX records must name a host, so most senders cannot deliver", h.Host)
		return f
	}
	ips, alias, err := addresses(h.Host)
	if err != nil {
		f.add("error", h.Host, "Could not resolve %s (%v)", h.Host, err)
		return f
	}
	if alias {
		f.add("warning", h.Host, "%s is an alias (CNAME); RFC 5321 does not allow MX records to point to aliases and some senders refuse them", h.Host)
	}
	if len(ips) == 0 {
		f.add("error", h.Host, "%s has no A or AAAA record: mail for this server cannot be delivered", h.Host)
		return f
	}
	target := ips[0]
	for _, ip := range ips {
		h.IPs = append(h.IPs, ip.String())
		if ip.Is4() && !target.Is4() {
			target = ip // probe over IPv4 when we can: not every host running this has IPv6
		}
	}
	if !isPublic(target) {
		f.add("error", h.Host, "%s resolves to %s, which is not a public address; nobody on the internet can deliver to it", h.Host, target)
		return f
	}
	f = append(f, checkPTR(h, target)...)
	if !doProbe {
		return f
	}

	res := smtpProbeFunc(netip.AddrPortFrom(target, 25).String(), h.Host)
	h.SMTP = &res
	switch {
	case !res.Reachable:
		f.add("error", h.Host, "%s (%s) does not answer on port 25: %s", h.Host, target, res.Error)
	case !strings.HasPrefix(res.Banner, "220"):
		f.add("error", h.Host, "%s greets with %q instead of 220, so it does not accept mail", h.Host, res.Banner)
	case !res.StartTLS:
		f.add("warning", h.Host, "%s does not offer STARTTLS: mail to it travels unencrypted", h.Host)
	case res.TLSVersion == "":
		f.add("error", h.Host, "%s offers STARTTLS but the TLS handshake failed (%s); many senders then fall back to sending unencrypted", h.Host, res.Error)
	default:
		expiry, _ := time.Parse(time.DateOnly, res.CertExpiry)
		switch {
		case !res.CertValid:
			f.add("warning", h.Host, "%s: TLS certificate problem (%s); senders that require TLS (MTA-STS, DANE) will not deliver", h.Host, res.CertError)
		case time.Until(expiry) < 14*24*time.Hour:
			f.add("warning", h.Host, "%s: TLS certificate expires on %s", h.Host, res.CertExpiry)
		default:
			f.add("success", h.Host, "%s accepts mail on port 25 with STARTTLS (%s, valid certificate)", h.Host, res.TLSVersion)
		}
		if res.TLSVersion == "TLS 1.0" || res.TLSVersion == "TLS 1.1" {
			f.add("warning", h.Host, "%s negotiates %s, which is outdated; enable TLS 1.2 or newer", h.Host, res.TLSVersion)
		}
	}
	return f
}

// checkPTR looks up the reverse DNS of ip and whether it points back to ip.
func checkPTR(h *mxHost, ip netip.Addr) findingList {
	f := findingList{}
	rev, err := dns.ReverseAddr(ip.String())
	if err != nil {
		return f
	}
	answers, _, err := dnsQuery(rev, dns.TypePTR)
	if err != nil {
		return f
	}
	for _, rr := range answers {
		if p, ok := rr.(*dns.PTR); ok {
			h.PTR = strings.ToLower(strings.TrimSuffix(p.Ptr, "."))
			break
		}
	}
	if h.PTR == "" {
		f.add("warning", h.Host, "%s (%s) has no reverse DNS (PTR); if this server also sends mail, receivers may reject it", h.Host, ip)
		return f
	}
	if back, _, err := addresses(h.PTR); err == nil && !slices.Contains(back, ip) {
		f.add("warning", h.Host, "Reverse DNS of %s is %s, which does not point back to it; if this server also sends mail, receivers may treat it as suspicious", ip, h.PTR)
	}
	return f
}

var (
	smtpCacheMu sync.Mutex
	smtpCache   = map[string]struct {
		res  smtpResult
		when time.Time
	}{}
)

// cachedSMTPProbe limits how often we connect to the same mail server, so the
// API cannot be used to hammer one, and our own IP does not look like a scanner.
func cachedSMTPProbe(addr, host string) smtpResult {
	key := addr + " " + host
	smtpCacheMu.Lock()
	c, ok := smtpCache[key]
	smtpCacheMu.Unlock()
	if ok && time.Since(c.when) < smtpCacheTTL {
		return c.res
	}
	res := smtpProbe(addr, host)
	smtpCacheMu.Lock()
	for k, v := range smtpCache {
		if time.Since(v.when) >= smtpCacheTTL {
			delete(smtpCache, k)
		}
	}
	smtpCache[key] = struct {
		res  smtpResult
		when time.Time
	}{res, time.Now()}
	smtpCacheMu.Unlock()
	return res
}

// smtpProbe greets the server, asks for STARTTLS and checks its certificate. It never sends mail.
func smtpProbe(addr, host string) smtpResult {
	res := smtpResult{Address: addr}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	res.Reachable = true
	rd := bufio.NewReader(conn)

	banner, err := smtpReply(rd)
	res.Banner, _, _ = strings.Cut(banner, "\n")
	if len(res.Banner) > 200 {
		res.Banner = res.Banner[:200]
	}
	if err != nil || !strings.HasPrefix(banner, "220") {
		return res
	}
	fmt.Fprintf(conn, "EHLO %s\r\n", smtpHELO)
	ehlo, err := smtpReply(rd)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.StartTLS = strings.Contains(strings.ToUpper(ehlo), "STARTTLS")
	if !res.StartTLS {
		fmt.Fprintf(conn, "QUIT\r\n")
		return res
	}
	fmt.Fprintf(conn, "STARTTLS\r\n")
	if reply, err := smtpReply(rd); err != nil || !strings.HasPrefix(reply, "220") {
		res.Error = "server refused STARTTLS: " + reply
		return res
	}

	// Verified by hand below, so a bad certificate is reported instead of ending the check.
	tc := tls.Client(conn, &tls.Config{ServerName: host, InsecureSkipVerify: true})
	if err := tc.Handshake(); err != nil {
		res.Error = err.Error()
		return res
	}
	state := tc.ConnectionState()
	res.TLSVersion = tls.VersionName(state.Version)
	leaf := state.PeerCertificates[0]
	res.CertExpiry = leaf.NotAfter.Format(time.DateOnly)
	pool := x509.NewCertPool()
	for _, c := range state.PeerCertificates[1:] {
		pool.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: pool}); err != nil {
		res.CertError = certProblem(err, host, leaf)
	} else {
		res.CertValid = true
	}
	fmt.Fprintf(tc, "QUIT\r\n")
	return res
}

// certProblem turns Go's certificate errors into one short sentence.
func certProblem(err error, host string, leaf *x509.Certificate) string {
	var hostErr x509.HostnameError
	var authErr x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &hostErr):
		return fmt.Sprintf("certificate is not valid for %s, only for %s", host, strings.Join(leaf.DNSNames[:min(len(leaf.DNSNames), 3)], ", "))
	case errors.As(err, &authErr):
		return "certificate is not signed by a trusted authority, e.g. self-signed"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "certificate expired on " + leaf.NotAfter.Format(time.DateOnly)
	}
	return err.Error()
}

// smtpReply reads one SMTP reply, which may span several "250-" lines.
func smtpReply(rd *bufio.Reader) (string, error) {
	var lines []string
	for len(lines) < 100 {
		line, err := rd.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if err != nil {
			return strings.Join(append(lines, line), "\n"), err
		}
		lines = append(lines, line)
		if len(line) < 4 || line[3] != '-' {
			return strings.Join(lines, "\n"), nil
		}
	}
	return strings.Join(lines, "\n"), errors.New("reply too long")
}
