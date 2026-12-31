package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/joho/godotenv"
	"github.com/miekg/dns"
)

type DNSBootstrap struct {
	Services [][][]string `json:"services"`
}

type IANA struct {
	Description string       `json:"description"`
	Publication string       `json:"publication"`
	Version     string       `json:"version"`
	Services    [][][]string `json:"services"`
}

func main() {

	if err := godotenv.Load(); err != nil {
		log.Printf("could not load .env file: %v", err)
	}

	httpPort := os.Getenv("PORT")
	if httpPort == "" {
		httpPort = "8080"
	}

	loadDNSServers()

	allowedOrigins := strings.Split(os.Getenv("CORS_ORIGINS"), ",")

	mux := http.NewServeMux()
	mux.HandleFunc("/domains", func(w http.ResponseWriter, r *http.Request) {

		// CORS
		header_origin := r.Header.Get("Origin")

		if header_origin == "" {
			w.WriteHeader(http.StatusForbidden)
			log.Printf("%s is not allowed", header_origin)
			return
		}

		for _, o := range allowedOrigins {
			log.Printf("%s", o)
			if strings.TrimSpace(o) == header_origin {
				w.Header().Set("Access-Control-Allow-Origin", header_origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
				log.Printf("%s is allowed", header_origin)
				break
			}
		}

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		data, err := os.ReadFile("../iana/dns.json")
		if err != nil {
			log.Fatal(err)
		}

		var dns DNSBootstrap
		if err := json.Unmarshal(data, &dns); err != nil {
			log.Fatal(err)
		}

		search_tlds := strings.TrimSpace(r.URL.Query().Get("tld"))

		urls := []string{}

		for _, service := range dns.Services {
			tlds := service[0]

			for _, tld := range tlds {
				if tld == search_tlds {
					urls = service[1]
					break
				}
			}

			if len(urls) > 0 {
				break
			}
		}

		if len(urls) == 0 {
			w.WriteHeader(http.StatusNotFound)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("TLD %s not found", search_tlds),
				"i_code":  "TLD_NOT_FOUND",
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				log.Printf("failed to encode response: %v", err)
			}
			return
		}

		now := time.Now()

		response := map[string]any{
			"success": true,
			"tld":     search_tlds,
			"tld_url": urls[0],
			"time":    now,
		}
		log.Printf("Request for TLD: %s, URL: %s", search_tlds, urls[0])

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(response); err != nil {
			log.Printf("failed to encode response: %v", err)
		}
	})
	mux.HandleFunc("/ips", func(w http.ResponseWriter, r *http.Request) {

		// CORS
		header_origin := r.Header.Get("Origin")

		if header_origin == "" {
			w.WriteHeader(http.StatusForbidden)
			log.Printf("%s is not allowed", header_origin)
			return
		}

		for _, o := range allowedOrigins {
			log.Printf("%s", o)
			if strings.TrimSpace(o) == header_origin {
				w.Header().Set("Access-Control-Allow-Origin", header_origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
				log.Printf("%s is allowed", header_origin)
				break
			}
		}

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		searchIP := strings.TrimSpace(r.URL.Query().Get("ip"))

		ipType := ValidateIP(searchIP)

		if ipType == Invalid {
			w.WriteHeader(http.StatusBadRequest)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("IP %s is invalid", searchIP),
				"i_code":  "IP_INVALID",
			}
			_ = json.NewEncoder(w).Encode(response)
			return
		}

		// Load correct IANA database
		file := "../iana/ipv4.json"
		ip_full := searchIP
		if ipType == IPv6 {
			var err error
			ip_full, err = ipv6_full(searchIP)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				response := map[string]any{
					"success": false,
					"message": fmt.Sprintf("IP %s is invalid", searchIP),
					"i_code":  "IP_INVALID",
				}
				_ = json.NewEncoder(w).Encode(response)
				return
			}

			file = "../iana/ipv6.json"
		}

		data, err := os.ReadFile(file)
		if err != nil {
			log.Printf("failed to read %s: %v", file, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		// Parse JSON
		var iana IANA
		if err := json.Unmarshal(data, &iana); err != nil {
			log.Printf("failed to parse %s: %v", file, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		// Find RDAP URL
		url, err := LookupRDAPURL(iana, searchIP)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("No RDAP server found for %s", searchIP),
				"i_code":  "IP_NOT_FOUND",
			}
			_ = json.NewEncoder(w).Encode(response)
			return
		}

		now := time.Now()

		response := map[string]any{
			"success": true,
			"ip":      searchIP,
			"ip_full": ip_full,
			"ip_url":  url,
			"time":    now,
			"ip_type": ipType,
		}

		log.Printf("Request for IP: %s, URL: %s", searchIP, url)

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)

		if err := json.NewEncoder(w).Encode(response); err != nil {
			log.Printf("failed to encode response: %v", err)
		}
	})
	mux.HandleFunc("/whois", func(w http.ResponseWriter, r *http.Request) {

		// CORS
		header_origin := r.Header.Get("Origin")

		if header_origin == "" {
			w.WriteHeader(http.StatusForbidden)
			log.Printf("%s is not allowed", header_origin)
			return
		}

		for _, o := range allowedOrigins {
			log.Printf("%s", o)
			if strings.TrimSpace(o) == header_origin {
				w.Header().Set("Access-Control-Allow-Origin", header_origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
				log.Printf("%s is allowed", header_origin)
				break
			}
		}

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		domain := r.URL.Query().Get("domain")
		whoisDomain, err := whoisGetServer(domain)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("Failed to get WHOIS server for domain %s", domain),
				"i_code":  "WHOIS_SERVER_NOT_FOUND",
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				log.Printf("failed to encode response: %v", err)
			}
			return
		}

		fmt.Println("WHOIS server:", whoisDomain)

		result, err := whoisServer(domain, whoisDomain)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("WHOIS lookup failed for domain %s", domain),
				"i_code":  "WHOIS_LOOKUP_FAILED",
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				log.Printf("failed to encode response: %v", err)
			}
			return
		}

		now := time.Now()

		response := map[string]any{
			"success": true,
			"domain":  domain,
			"whois":   result,
			"time":    now,
		}

		log.Printf("Request for WHOIS: %s", domain)

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)

		if err := json.NewEncoder(w).Encode(response); err != nil {
			log.Printf("failed to encode response: %v", err)
		}

	})

	mux.HandleFunc("/dns", func(w http.ResponseWriter, r *http.Request) {

		// CORS
		header_origin := r.Header.Get("Origin")

		if header_origin == "" {
			w.WriteHeader(http.StatusForbidden)
			log.Printf("%s is not allowed", header_origin)
			return
		}

		for _, o := range allowedOrigins {
			log.Printf("%s", o)
			if strings.TrimSpace(o) == header_origin {
				w.Header().Set("Access-Control-Allow-Origin", header_origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
				log.Printf("%s is allowed", header_origin)
				break
			}
		}

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		domain := r.URL.Query().Get("domain")
		recordType := strings.ToUpper(r.URL.Query().Get("type"))

		if domain == "" {
			http.Error(w, "Missing domain", http.StatusBadRequest)
			return
		}

		if recordType == "" {
			http.Error(w, "Missing type", http.StatusBadRequest)
			return
		}

		results := make(map[string]interface{})

		for _, server := range dnsServers {

			records, err := dnsLookup(
				server,
				domain,
				recordType,
			)

			if err != nil {
				results[server] = map[string]interface{}{
					"error": err.Error(),
				}

				continue
			}

			results[server] = map[string]interface{}{
				"records": records,
			}
		}

		w.Header().Set("Content-Type", "application/json")

		json.NewEncoder(w).Encode(results)
	})

	mux.HandleFunc("/mail", func(w http.ResponseWriter, r *http.Request) {

		// CORS
		header_origin := r.Header.Get("Origin")

		if header_origin == "" {
			w.WriteHeader(http.StatusForbidden)
			log.Printf("%s is not allowed", header_origin)
			return
		}

		for _, o := range allowedOrigins {
			log.Printf("%s", o)
			if strings.TrimSpace(o) == header_origin {
				w.Header().Set("Access-Control-Allow-Origin", header_origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Add("Vary", "Origin")
				log.Printf("%s is allowed", header_origin)
				break
			}
		}

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain"))), ".")
		checkType := strings.ToLower(r.URL.Query().Get("type"))

		if len(domain) > 253 || !domainRe.MatchString(domain) {
			w.WriteHeader(http.StatusBadRequest)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("Domain %s is invalid", domain),
				"i_code":  "DOMAIN_INVALID",
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				log.Printf("failed to encode response: %v", err)
			}
			return
		}

		var result any

		switch checkType {
		case "mx":
			result = checkMX(domain)
		case "spf":
			result = checkSPF(domain)
		case "dmarc":
			result = checkDMARC(domain)
		case "dkim":
			result = checkDKIM(domain, strings.Split(r.URL.Query().Get("selector"), ","))
		default:
			w.WriteHeader(http.StatusBadRequest)
			response := map[string]any{
				"success": false,
				"message": fmt.Sprintf("Type %s is invalid, use mx, spf, dmarc or dkim", checkType),
				"i_code":  "TYPE_INVALID",
			}
			if err := json.NewEncoder(w).Encode(response); err != nil {
				log.Printf("failed to encode response: %v", err)
			}
			return
		}

		now := time.Now()

		response := map[string]any{
			"success": true,
			"domain":  domain,
			checkType: result,
			"time":    now,
		}

		log.Printf("Request for mail %s: %s", checkType, domain)

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)

		if err := json.NewEncoder(w).Encode(response); err != nil {
			log.Printf("failed to encode response: %v", err)
		}
	})

	var wg sync.WaitGroup
	servers := []struct {
		addr    string
		handler http.Handler
	}{
		{addr: ":" + httpPort, handler: mux},
	}

	for _, server := range servers {
		wg.Add(1)
		go func(addr string, handler http.Handler) {
			defer wg.Done()
			log.Printf("starting server on %s", addr)
			if err := http.ListenAndServe(addr, handler); err != nil {
				log.Printf("server on %s stopped: %v", addr, err)
			}
		}(server.addr, server.handler)
	}
	wg.Wait()
}

type IPType string

const (
	Invalid IPType = "invalid"
	IPv4    IPType = "ipv4"
	IPv6    IPType = "ipv6"
)

func ValidateIP(ip string) IPType {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return Invalid
	}

	if parsed.To4() != nil {
		return IPv4
	}

	return IPv6
}

func GetClientIP(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}

	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return strings.TrimSpace(strings.Split(ip, ",")[0])
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}

	return r.RemoteAddr
}

func LookupRDAPURL(data IANA, ip string) (string, error) {
	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return "", fmt.Errorf("invalid IP")
	}

	for _, service := range data.Services {
		if len(service) < 2 {
			continue
		}

		prefixes := service[0]
		urls := service[1]

		for _, prefix := range prefixes {
			_, network, err := net.ParseCIDR(prefix)
			if err != nil {
				continue
			}

			if network.Contains(parsedIP) {
				if len(urls) > 0 {
					return urls[0], nil
				}
			}
		}
	}

	return "", fmt.Errorf("no RDAP server found")
}

func ipv6_full(searchIP string) (string, error) {
	ip := net.ParseIP(searchIP)
	if ip == nil {
		return "", fmt.Errorf("invalid IP address")
	}

	ip = ip.To16()
	if ip == nil || ip.To4() != nil {
		return "", fmt.Errorf("not an IPv6 address")
	}

	return fmt.Sprintf(
		"%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x:%02x%02x",
		ip[0], ip[1], ip[2], ip[3],
		ip[4], ip[5], ip[6], ip[7],
		ip[8], ip[9], ip[10], ip[11],
		ip[12], ip[13], ip[14], ip[15],
	), nil
}

func whoisGetServer(domain string) (string, error) {
	conn, err := net.DialTimeout("tcp", "whois.iana.org:43", 5*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	if _, err := fmt.Fprintf(conn, "%s\r\n", domain); err != nil {
		return "", err
	}

	scanner := bufio.NewScanner(conn)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if strings.HasPrefix(strings.ToLower(line), "whois:") {
			server := strings.TrimSpace(strings.TrimPrefix(line, "whois:"))

			if server != "" {
				return server, nil
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return "", err
	}

	return "", fmt.Errorf("no WHOIS server found for %s", domain)
}

// Queries the given WHOIS server.
func whoisServer(domain string, whoisDomain string) (map[string]any, error) {
	conn, err := net.DialTimeout("tcp", whoisDomain+":43", 5*time.Second)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	if _, err := fmt.Fprintf(conn, "%s\r\n", domain); err != nil {
		return nil, err
	}

	data, err := io.ReadAll(conn)
	if err != nil {
		return nil, err
	}

	return parseWhois(string(data)), nil
}

func parseWhois(raw string) map[string]any {
	result := make(map[string]any)

	lines := strings.Split(raw, "\n")

	for _, line := range lines {
		line = strings.TrimSpace(line)

		// Ignore comments / empty lines
		if line == "" || strings.HasPrefix(line, "%") || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		if key == "" || value == "" {
			continue
		}

		// WHOIS can contain the same field multiple times
		if existing, ok := result[key]; ok {
			switch v := existing.(type) {
			case []string:
				result[key] = append(v, value)

			case string:
				result[key] = []string{v, value}
			}
		} else {
			result[key] = value
		}
	}

	return result
}

var dnsServers []string

func loadDNSServers() {
	raw := os.Getenv("DNS_LOOKUP")

	if raw == "" {
		log.Fatal("DNS_LOOKUP is not set")
	}

	for _, server := range strings.Split(raw, ",") {
		server = strings.TrimSpace(server)

		if server != "" {
			dnsServers = append(dnsServers, server)
		}
	}

	if len(dnsServers) == 0 {
		log.Fatal("DNS_LOOKUP contains no DNS servers")
	}

	log.Printf("DNS lookup servers: %v", dnsServers)
}

func dnsLookup(server string, domain string, recordType string) ([]DNSRecord, error) {
	recordType = strings.ToUpper(recordType)

	qtype, ok := dns.StringToType[recordType]
	if !ok {
		return nil, fmt.Errorf("unsupported DNS record type: %s", recordType)
	}

	response, err := dnsExchange(server, domain, qtype)

	if err != nil {
		return nil, err
	}

	records := make([]DNSRecord, 0)

	for _, answer := range response.Answer {

		header := answer.Header()

		record := DNSRecord{
			Name: header.Name,
			TTL:  header.Ttl,
			Type: dns.TypeToString[header.Rrtype],
		}

		switch rr := answer.(type) {

		case *dns.A:
			record.IP = rr.A.String()

		case *dns.AAAA:
			record.IP = rr.AAAA.String()

		default:
			continue
		}

		records = append(records, record)
	}

	return records, nil
}

// dnsExchange sends one DNS question to server, shared by /dns and the mail checks.
func dnsExchange(server string, domain string, qtype uint16) (*dns.Msg, error) {
	msg := new(dns.Msg)

	msg.SetQuestion(
		dns.Fqdn(domain),
		qtype,
	)
	msg.SetEdns0(4096, false)

	// DNS_LOOKUP entries may carry a port, e.g. the local test DNS on 127.0.0.1:8053
	address := server
	if _, _, err := net.SplitHostPort(server); err != nil {
		address = net.JoinHostPort(server, "53")
	}

	client := new(dns.Client)
	client.Timeout = 5 * time.Second

	response, _, err := client.Exchange(msg, address)

	// Long answers (e.g. big TXT records) only fit over TCP
	if err == nil && response.Truncated {
		client.Net = "tcp"
		response, _, err = client.Exchange(msg, address)
	}

	return response, err
}

type dnsError struct {
	message string
}

func (e *dnsError) Error() string {
	return e.message
}

type DNSRecord struct {
	Name string `json:"name"`
	TTL  uint32 `json:"ttl"`
	Type string `json:"type"`
	IP   string `json:"ip,omitempty"`
}
