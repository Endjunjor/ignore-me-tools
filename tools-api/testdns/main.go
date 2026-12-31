// Test DNS server for the mail checks. Answers *.test (a TLD reserved for testing)
// from testzone.db and forwards every other name upstream, so real domains still work.
//
//	go run ./testdns     then start the API with DNS_LOOKUP=127.0.0.1:8053
package main

import (
	"flag"
	"log"
	"os"
	"sort"
	"strings"

	"github.com/miekg/dns"
)

const origin = "test."

type zoneData map[string][]dns.RR

func main() {
	listen := flag.String("listen", "127.0.0.1:8053", "address to listen on (UDP and TCP)")
	zoneFile := flag.String("zone", "testdns/testzone.db", "zone file with the test records")
	upstream := flag.String("upstream", "9.9.9.9:53", "resolver for names outside ."+origin)
	flag.Parse()

	f, err := os.Open(*zoneFile)
	if err != nil {
		log.Fatal(err)
	}
	zone := zoneData{}
	zp := dns.NewZoneParser(f, origin, *zoneFile)
	for rr, ok := zp.Next(); ok; rr, ok = zp.Next() {
		name := strings.ToLower(rr.Header().Name)
		zone[name] = append(zone[name], rr)
	}
	if err := zp.Err(); err != nil {
		log.Fatal(err)
	}
	f.Close()

	dns.HandleFunc(".", func(w dns.ResponseWriter, req *dns.Msg) {
		if len(req.Question) == 0 {
			return
		}
		q := req.Question[0]
		m := new(dns.Msg).SetReply(req)
		m.RecursionAvailable = true
		m.Answer, m.Rcode = zone.answer(q.Name, q.Qtype, *upstream, 0)
		_ = w.WriteMsg(m)
	})
	for _, proto := range []string{"udp", "tcp"} {
		go func() { log.Fatal((&dns.Server{Addr: *listen, Net: proto}).ListenAndServe()) }()
	}

	var domains []string
	for name := range zone {
		if strings.Count(name, ".") == 2 && !strings.HasPrefix(name, "_") {
			domains = append(domains, strings.TrimSuffix(name, "."))
		}
	}
	sort.Strings(domains)
	log.Printf("test DNS on %s, other names via %s. Test domains:\n  %s", *listen, *upstream, strings.Join(domains, "\n  "))
	select {}
}

// answer acts like a resolver: test names come from the zone with aliases followed, the rest from upstream.
func (z zoneData) answer(name string, qtype uint16, upstream string, depth int) ([]dns.RR, int) {
	name = strings.ToLower(name)
	if !dns.IsSubDomain(origin, name) {
		q := new(dns.Msg).SetQuestion(name, qtype)
		q.SetEdns0(4096, false)
		resp, err := dns.Exchange(q, upstream)
		if err != nil {
			return nil, dns.RcodeServerFailure
		}
		return resp.Answer, resp.Rcode
	}
	rrs, ok := z[name]
	if !ok {
		return nil, dns.RcodeNameError
	}
	var out []dns.RR
	for _, rr := range rrs {
		if rr.Header().Rrtype == qtype {
			out = append(out, rr)
		} else if c, ok := rr.(*dns.CNAME); ok && depth < 8 {
			more, _ := z.answer(c.Target, qtype, upstream, depth+1)
			out = append(append(out, rr), more...)
		}
	}
	return out, dns.RcodeSuccess
}
