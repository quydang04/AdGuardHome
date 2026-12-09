package home

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghhttp"
	"github.com/AdguardTeam/AdGuardHome/internal/whois"
	"github.com/AdguardTeam/dnsproxy/upstream"
	"github.com/AdguardTeam/golibs/errors"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/netutil"
	"github.com/miekg/dns"
)

const (
	upstreamInfoCacheTTL        = 30 * time.Minute
	upstreamInfoFailureCacheTTL = 1 * time.Minute
	upstreamInfoProbeTimeout    = 7 * time.Second
	upstreamInfoStepTimeout     = 2500 * time.Millisecond
	upstreamInfoGeoTimeout      = 3500 * time.Millisecond
	upstreamInfoMaxBatch        = 24
	upstreamInfoMaxConcurrent   = 6
	upstreamInfoMaxBodyBytes    = 16 * 1024
)

type upstreamInfoReq struct {
	Upstreams []string `json:"upstreams"`
}

type upstreamInfoResp struct {
	Upstreams map[string]*upstreamInfoJSON `json:"upstreams"`
}

type upstreamInfoJSON struct {
	Upstream    string `json:"upstream"`
	Provider    string `json:"provider,omitempty"`
	PoP         string `json:"pop,omitempty"`
	ServerID    string `json:"server_id,omitempty"`
	City        string `json:"city,omitempty"`
	Region      string `json:"region,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	ISP         string `json:"isp,omitempty"`
	ASN         string `json:"asn,omitempty"`
	ResolvedIP  string `json:"resolved_ip,omitempty"`
	Method      string `json:"method,omitempty"`
}

func (u *upstreamInfoJSON) clone() *upstreamInfoJSON {
	if u == nil {
		return nil
	}
	c := *u
	return &c
}

type cachedUpstreamInfo struct {
	info      *upstreamInfoJSON
	expiresAt time.Time
}

type upstreamInfoCache struct {
	mu      sync.RWMutex
	entries map[string]cachedUpstreamInfo
}

var defaultUpstreamCache = &upstreamInfoCache{
	entries: map[string]cachedUpstreamInfo{},
}

func (c *upstreamInfoCache) get(key string) (*upstreamInfoJSON, bool) {
	c.mu.RLock()
	item, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(item.expiresAt) {
		return nil, false
	}

	return item.info.clone(), true
}

func (c *upstreamInfoCache) set(key string, info *upstreamInfoJSON, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.entries) >= 512 {
		now := time.Now()
		for k, v := range c.entries {
			if now.After(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= 512 {
			clear(c.entries)
		}
	}

	c.entries[key] = cachedUpstreamInfo{
		info:      info.clone(),
		expiresAt: time.Now().Add(ttl),
	}
}

type iataLocation struct {
	city        string
	country     string
	countryCode string
}

var iataLocations = map[string]iataLocation{
	// Asia-Pacific & Middle East
	"SGN": {city: "Ho Chi Minh City", country: "Vietnam", countryCode: "VN"},
	"HAN": {city: "Hanoi", country: "Vietnam", countryCode: "VN"},
	"DAD": {city: "Da Nang", country: "Vietnam", countryCode: "VN"},
	"SIN": {city: "Singapore", country: "Singapore", countryCode: "SG"},
	"SGP": {city: "Singapore", country: "Singapore", countryCode: "SG"},
	"HKG": {city: "Hong Kong", country: "Hong Kong", countryCode: "HK"},
	"MFM": {city: "Macau", country: "Macau", countryCode: "MO"},
	"TPE": {city: "Taipei", country: "Taiwan", countryCode: "TW"},
	"KHH": {city: "Kaohsiung", country: "Taiwan", countryCode: "TW"},
	"NRT": {city: "Tokyo", country: "Japan", countryCode: "JP"},
	"HND": {city: "Tokyo", country: "Japan", countryCode: "JP"},
	"TYO": {city: "Tokyo", country: "Japan", countryCode: "JP"},
	"TOK": {city: "Tokyo", country: "Japan", countryCode: "JP"},
	"KIX": {city: "Osaka", country: "Japan", countryCode: "JP"},
	"OSA": {city: "Osaka", country: "Japan", countryCode: "JP"},
	"FUK": {city: "Fukuoka", country: "Japan", countryCode: "JP"},
	"OKA": {city: "Okinawa", country: "Japan", countryCode: "JP"},
	"CTS": {city: "Sapporo", country: "Japan", countryCode: "JP"},
	"ICN": {city: "Seoul", country: "South Korea", countryCode: "KR"},
	"SEL": {city: "Seoul", country: "South Korea", countryCode: "KR"},
	"PUS": {city: "Busan", country: "South Korea", countryCode: "KR"},
	"BKK": {city: "Bangkok", country: "Thailand", countryCode: "TH"},
	"CNX": {city: "Chiang Mai", country: "Thailand", countryCode: "TH"},
	"KUL": {city: "Kuala Lumpur", country: "Malaysia", countryCode: "MY"},
	"PEN": {city: "Penang", country: "Malaysia", countryCode: "MY"},
	"JHB": {city: "Johor Bahru", country: "Malaysia", countryCode: "MY"},
	"CGK": {city: "Jakarta", country: "Indonesia", countryCode: "ID"},
	"DPS": {city: "Denpasar", country: "Indonesia", countryCode: "ID"},
	"SUB": {city: "Surabaya", country: "Indonesia", countryCode: "ID"},
	"MNL": {city: "Manila", country: "Philippines", countryCode: "PH"},
	"CEB": {city: "Cebu", country: "Philippines", countryCode: "PH"},
	"PNH": {city: "Phnom Penh", country: "Cambodia", countryCode: "KH"},
	"VTE": {city: "Vientiane", country: "Laos", countryCode: "LA"},
	"RGN": {city: "Yangon", country: "Myanmar", countryCode: "MM"},
	"KTM": {city: "Kathmandu", country: "Nepal", countryCode: "NP"},
	"SZX": {city: "Shenzhen", country: "China", countryCode: "CN"},
	"CAN": {city: "Guangzhou", country: "China", countryCode: "CN"},
	"PVG": {city: "Shanghai", country: "China", countryCode: "CN"},
	"SHA": {city: "Shanghai", country: "China", countryCode: "CN"},
	"PEK": {city: "Beijing", country: "China", countryCode: "CN"},
	"CTU": {city: "Chengdu", country: "China", countryCode: "CN"},
	"BOM": {city: "Mumbai", country: "India", countryCode: "IN"},
	"DEL": {city: "New Delhi", country: "India", countryCode: "IN"},
	"BLR": {city: "Bengaluru", country: "India", countryCode: "IN"},
	"MAA": {city: "Chennai", country: "India", countryCode: "IN"},
	"HYD": {city: "Hyderabad", country: "India", countryCode: "IN"},
	"CCU": {city: "Kolkata", country: "India", countryCode: "IN"},
	"SYD": {city: "Sydney", country: "Australia", countryCode: "AU"},
	"MEL": {city: "Melbourne", country: "Australia", countryCode: "AU"},
	"BNE": {city: "Brisbane", country: "Australia", countryCode: "AU"},
	"PER": {city: "Perth", country: "Australia", countryCode: "AU"},
	"AKL": {city: "Auckland", country: "New Zealand", countryCode: "NZ"},
	"DXB": {city: "Dubai", country: "UAE", countryCode: "AE"},
	"DOH": {city: "Doha", country: "Qatar", countryCode: "QA"},
	"RUH": {city: "Riyadh", country: "Saudi Arabia", countryCode: "SA"},
	"JED": {city: "Jeddah", country: "Saudi Arabia", countryCode: "SA"},
	"BAH": {city: "Manama", country: "Bahrain", countryCode: "BH"},
	"KWI": {city: "Kuwait City", country: "Kuwait", countryCode: "KW"},
	"MCT": {city: "Muscat", country: "Oman", countryCode: "OM"},
	"AMM": {city: "Amman", country: "Jordan", countryCode: "JO"},
	"TLV": {city: "Tel Aviv", country: "Israel", countryCode: "IL"},
	"DAC": {city: "Dhaka", country: "Bangladesh", countryCode: "BD"},
	"KHI": {city: "Karachi", country: "Pakistan", countryCode: "PK"},
	"ISB": {city: "Islamabad", country: "Pakistan", countryCode: "PK"},
	"LHE": {city: "Lahore", country: "Pakistan", countryCode: "PK"},
	"CMB": {city: "Colombo", country: "Sri Lanka", countryCode: "LK"},
	"TAS": {city: "Tashkent", country: "Uzbekistan", countryCode: "UZ"},
	"ALA": {city: "Almaty", country: "Kazakhstan", countryCode: "KZ"},
	"EVN": {city: "Yerevan", country: "Armenia", countryCode: "AM"},
	"TBS": {city: "Tbilisi", country: "Georgia", countryCode: "GE"},
	"GYD": {city: "Baku", country: "Azerbaijan", countryCode: "AZ"},

	// Europe
	"LHR": {city: "London", country: "United Kingdom", countryCode: "GB"},
	"LON": {city: "London", country: "United Kingdom", countryCode: "GB"},
	"MAN": {city: "Manchester", country: "United Kingdom", countryCode: "GB"},
	"AMS": {city: "Amsterdam", country: "Netherlands", countryCode: "NL"},
	"FRA": {city: "Frankfurt", country: "Germany", countryCode: "DE"},
	"MUC": {city: "Munich", country: "Germany", countryCode: "DE"},
	"BER": {city: "Berlin", country: "Germany", countryCode: "DE"},
	"DUS": {city: "Dusseldorf", country: "Germany", countryCode: "DE"},
	"HAM": {city: "Hamburg", country: "Germany", countryCode: "DE"},
	"FSN": {city: "Falkenstein", country: "Germany", countryCode: "DE"},
	"NBG": {city: "Nuremberg", country: "Germany", countryCode: "DE"},
	"CDG": {city: "Paris", country: "France", countryCode: "FR"},
	"PAR": {city: "Paris", country: "France", countryCode: "FR"},
	"MRS": {city: "Marseille", country: "France", countryCode: "FR"},
	"LYS": {city: "Lyon", country: "France", countryCode: "FR"},
	"LUX": {city: "Luxembourg", country: "Luxembourg", countryCode: "LU"},
	"ZRH": {city: "Zurich", country: "Switzerland", countryCode: "CH"},
	"GVA": {city: "Geneva", country: "Switzerland", countryCode: "CH"},
	"VIE": {city: "Vienna", country: "Austria", countryCode: "AT"},
	"WAW": {city: "Warsaw", country: "Poland", countryCode: "PL"},
	"PRG": {city: "Prague", country: "Czechia", countryCode: "CZ"},
	"MAD": {city: "Madrid", country: "Spain", countryCode: "ES"},
	"BCN": {city: "Barcelona", country: "Spain", countryCode: "ES"},
	"MXP": {city: "Milan", country: "Italy", countryCode: "IT"},
	"MIL": {city: "Milan", country: "Italy", countryCode: "IT"},
	"FCO": {city: "Rome", country: "Italy", countryCode: "IT"},
	"ROM": {city: "Rome", country: "Italy", countryCode: "IT"},
	"ARN": {city: "Stockholm", country: "Sweden", countryCode: "SE"},
	"OSL": {city: "Oslo", country: "Norway", countryCode: "NO"},
	"CPH": {city: "Copenhagen", country: "Denmark", countryCode: "DK"},
	"HEL": {city: "Helsinki", country: "Finland", countryCode: "FI"},
	"DUB": {city: "Dublin", country: "Ireland", countryCode: "IE"},
	"BRU": {city: "Brussels", country: "Belgium", countryCode: "BE"},
	"LIS": {city: "Lisbon", country: "Portugal", countryCode: "PT"},
	"ATH": {city: "Athens", country: "Greece", countryCode: "GR"},
	"OTP": {city: "Bucharest", country: "Romania", countryCode: "RO"},
	"SOF": {city: "Sofia", country: "Bulgaria", countryCode: "BG"},
	"BUD": {city: "Budapest", country: "Hungary", countryCode: "HU"},
	"IST": {city: "Istanbul", country: "Turkey", countryCode: "TR"},
	"VNO": {city: "Vilnius", country: "Lithuania", countryCode: "LT"},
	"RIX": {city: "Riga", country: "Latvia", countryCode: "LV"},
	"TLL": {city: "Tallinn", country: "Estonia", countryCode: "EE"},
	"KBP": {city: "Kyiv", country: "Ukraine", countryCode: "UA"},
	"ZAG": {city: "Zagreb", country: "Croatia", countryCode: "HR"},
	"BEG": {city: "Belgrade", country: "Serbia", countryCode: "RS"},

	// Americas
	"IAD": {city: "Ashburn", country: "United States", countryCode: "US"},
	"WAS": {city: "Ashburn", country: "United States", countryCode: "US"},
	"DCA": {city: "Washington", country: "United States", countryCode: "US"},
	"EWR": {city: "Newark", country: "United States", countryCode: "US"},
	"JFK": {city: "New York", country: "United States", countryCode: "US"},
	"NYC": {city: "New York", country: "United States", countryCode: "US"},
	"ORD": {city: "Chicago", country: "United States", countryCode: "US"},
	"CHI": {city: "Chicago", country: "United States", countryCode: "US"},
	"ATL": {city: "Atlanta", country: "United States", countryCode: "US"},
	"MIA": {city: "Miami", country: "United States", countryCode: "US"},
	"DFW": {city: "Dallas", country: "United States", countryCode: "US"},
	"DAL": {city: "Dallas", country: "United States", countryCode: "US"},
	"IAH": {city: "Houston", country: "United States", countryCode: "US"},
	"DEN": {city: "Denver", country: "United States", countryCode: "US"},
	"LAX": {city: "Los Angeles", country: "United States", countryCode: "US"},
	"SJC": {city: "San Jose", country: "United States", countryCode: "US"},
	"SFO": {city: "San Francisco", country: "United States", countryCode: "US"},
	"SEA": {city: "Seattle", country: "United States", countryCode: "US"},
	"BOS": {city: "Boston", country: "United States", countryCode: "US"},
	"PHX": {city: "Phoenix", country: "United States", countryCode: "US"},
	"LAS": {city: "Las Vegas", country: "United States", countryCode: "US"},
	"SLC": {city: "Salt Lake City", country: "United States", countryCode: "US"},
	"DTW": {city: "Detroit", country: "United States", countryCode: "US"},
	"MSP": {city: "Minneapolis", country: "United States", countryCode: "US"},
	"CLT": {city: "Charlotte", country: "United States", countryCode: "US"},
	"RDU": {city: "Raleigh", country: "United States", countryCode: "US"},
	"TPA": {city: "Tampa", country: "United States", countryCode: "US"},
	"SAN": {city: "San Diego", country: "United States", countryCode: "US"},
	"PDX": {city: "Portland", country: "United States", countryCode: "US"},
	"HNL": {city: "Honolulu", country: "United States", countryCode: "US"},
	"YYZ": {city: "Toronto", country: "Canada", countryCode: "CA"},
	"YTO": {city: "Toronto", country: "Canada", countryCode: "CA"},
	"YUL": {city: "Montreal", country: "Canada", countryCode: "CA"},
	"BHS": {city: "Beauharnois", country: "Canada", countryCode: "CA"},
	"YVR": {city: "Vancouver", country: "Canada", countryCode: "CA"},
	"YYC": {city: "Calgary", country: "Canada", countryCode: "CA"},
	"MEX": {city: "Mexico City", country: "Mexico", countryCode: "MX"},
	"QRO": {city: "Queretaro", country: "Mexico", countryCode: "MX"},
	"PTY": {city: "Panama City", country: "Panama", countryCode: "PA"},
	"SJO": {city: "San Jose", country: "Costa Rica", countryCode: "CR"},
	"GRU": {city: "Sao Paulo", country: "Brazil", countryCode: "BR"},
	"GIG": {city: "Rio de Janeiro", country: "Brazil", countryCode: "BR"},
	"SCL": {city: "Santiago", country: "Chile", countryCode: "CL"},
	"BOG": {city: "Bogota", country: "Colombia", countryCode: "CO"},
	"LIM": {city: "Lima", country: "Peru", countryCode: "PE"},
	"EZE": {city: "Buenos Aires", country: "Argentina", countryCode: "AR"},

	// Africa
	"JNB": {city: "Johannesburg", country: "South Africa", countryCode: "ZA"},
	"CPT": {city: "Cape Town", country: "South Africa", countryCode: "ZA"},
	"CAI": {city: "Cairo", country: "Egypt", countryCode: "EG"},
	"NBO": {city: "Nairobi", country: "Kenya", countryCode: "KE"},
	"LOS": {city: "Lagos", country: "Nigeria", countryCode: "NG"},
}

type dnsServerBootstrap struct{}

func (dnsServerBootstrap) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if srv := globalContext.dnsServer; srv != nil {
		if ips, err := srv.Resolve(ctx, network, host); err == nil && len(ips) > 0 {
			return ips, nil
		}
	}

	return net.DefaultResolver.LookupNetIP(ctx, network, host)
}

type upstreamResolverDeps struct {
	httpClient   *http.Client
	queryID      func(ctx context.Context, ups string) (string, error)
	queryGoogle  func(ctx context.Context, ups string) (netip.Addr, error)
	lookupGeo    func(ctx context.Context, ip netip.Addr) (*whois.Info, error)
	resolveIP    func(ctx context.Context, host string) (netip.Addr, error)
	resolvePTR   func(ctx context.Context, ip netip.Addr) string
	cache        *upstreamInfoCache
}

func defaultUpstreamResolverDeps(tlsMgr *tlsManager) *upstreamResolverDeps {
	dialContext := (&net.Dialer{Timeout: upstreamInfoStepTimeout}).DialContext
	if globalContext.dnsServer != nil {
		dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if srv := globalContext.dnsServer; srv != nil {
				return srv.DialContext(ctx, network, addr)
			}
			return (&net.Dialer{Timeout: upstreamInfoStepTimeout}).DialContext(ctx, network, addr)
		}
	}

	var rootCAs *x509.CertPool
	if tlsMgr != nil {
		rootCAs = tlsMgr.rootCerts
	}

	tr := &http.Transport{
		DialContext:         dialContext,
		Proxy:               httpProxy,
		TLSHandshakeTimeout: upstreamInfoStepTimeout,
		IdleConnTimeout:     30 * time.Second,
	}
	if rootCAs != nil {
		tr.TLSClientConfig = &tls.Config{
			RootCAs:    rootCAs,
			MinVersion: tls.VersionTLS12,
		}
	}

	hc := &http.Client{
		Timeout:   5 * time.Second,
		Transport: tr,
	}

	return &upstreamResolverDeps{
		httpClient: hc,
		queryID: func(ctx context.Context, ups string) (string, error) {
			return queryUpstreamServerID(ctx, ups, rootCAs)
		},
		queryGoogle: func(ctx context.Context, ups string) (netip.Addr, error) {
			return queryGoogleEgressIPViaUpstream(ctx, ups, rootCAs)
		},
		lookupGeo: func(ctx context.Context, ip netip.Addr) (*whois.Info, error) {
			return whois.LookupGeoIP(ctx, hc, ip)
		},
		resolveIP:  resolveUpstreamHostIP,
		resolvePTR: resolveIPPTR,
		cache:      defaultUpstreamCache,
	}
}

// handleUpstreamsInfo handles POST /control/upstreams/info and returns
// datacenter/PoP and GeoIP metadata for the requested upstream servers.
func (web *webAPI) handleUpstreamsInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := web.logger

	var req upstreamInfoReq
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, upstreamInfoMaxBodyBytes)).Decode(&req)
	if err != nil {
		aghhttp.ErrorAndLog(ctx, l, r, w, http.StatusBadRequest, "decoding request: %s", err)
		return
	}

	out := resolveUpstreamsInfo(ctx, req.Upstreams, defaultUpstreamResolverDeps(web.tlsManager))
	aghhttp.WriteJSONResponseOK(ctx, l, w, r, upstreamInfoResp{Upstreams: out})
}

func resolveUpstreamsInfo(
	ctx context.Context,
	upstreams []string,
	deps *upstreamResolverDeps,
) map[string]*upstreamInfoJSON {
	unique := make([]string, 0, min(len(upstreams), upstreamInfoMaxBatch))
	seen := make(map[string]struct{}, len(upstreams))
	for _, u := range upstreams {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		unique = append(unique, u)
		if len(unique) >= upstreamInfoMaxBatch {
			break
		}
	}

	result := make(map[string]*upstreamInfoJSON, len(unique))
	var pending []string
	for _, u := range unique {
		if deps.cache != nil {
			if cached, ok := deps.cache.get(u); ok {
				result[u] = cached
				continue
			}
		}
		pending = append(pending, u)
	}

	if len(pending) == 0 {
		return result
	}

	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, upstreamInfoMaxConcurrent)
	)

	for _, u := range pending {
		wg.Add(1)
		go func(ups string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			probeCtx, cancel := context.WithTimeout(ctx, upstreamInfoProbeTimeout)
			defer cancel()

			info := probeSingleUpstream(probeCtx, ups, deps)
			if deps.cache != nil && info != nil {
				ttl := upstreamInfoCacheTTL
				if info.City == "" && info.CountryCode == "" && info.PoP == "" && info.ISP == "" {
					ttl = upstreamInfoFailureCacheTTL
				}
				deps.cache.set(ups, info, ttl)
			}

			mu.Lock()
			result[ups] = info
			mu.Unlock()
		}(u)
	}

	wg.Wait()

	return result
}

func probeSingleUpstream(
	ctx context.Context,
	rawUpstream string,
	deps *upstreamResolverDeps,
) *upstreamInfoJSON {
	host := extractUpstreamHost(rawUpstream)
	provider := detectUpstreamProvider(host, rawUpstream)

	info := &upstreamInfoJSON{
		Upstream: rawUpstream,
		Provider: provider,
	}

	// 1. Provider-specific live PoP probes (best accuracy for Anycast resolvers).
	stepCtx, stepCancel := context.WithTimeout(ctx, upstreamInfoStepTimeout)
	switch provider {
	case "NextDNS":
		probeNextDNS(stepCtx, deps.httpClient, info)
	case "Cloudflare":
		probeCloudflareTrace(stepCtx, deps.httpClient, info)
	case "Google DNS":
		probeGoogleDNS(stepCtx, rawUpstream, deps, info)
	}
	stepCancel()

	// 2. Try CHAOS `id.server` TXT query for servers where PoP isn't known yet.
	if info.PoP == "" && deps.queryID != nil {
		idCtx, idCancel := context.WithTimeout(ctx, upstreamInfoStepTimeout)
		if serverID, err := deps.queryID(idCtx, rawUpstream); err == nil && serverID != "" {
			info.ServerID = serverID
			if pop, loc, ok := extractPoPFromServerID(serverID); ok {
				info.PoP = pop
				info.City = cmp.Or(info.City, loc.city)
				info.Country = cmp.Or(info.Country, loc.country)
				info.CountryCode = cmp.Or(info.CountryCode, loc.countryCode)
				info.Method = cmp.Or(info.Method, "chaos-id")
			}
		}
		idCancel()
	}

	// 3. Ensure ResolvedIP is populated for GeoIP enrichment or non-Anycast upstreams.
	var resolvedAddr netip.Addr
	if info.ResolvedIP != "" {
		resolvedAddr, _ = netip.ParseAddr(info.ResolvedIP)
	}
	if !resolvedAddr.IsValid() && host != "" {
		if parsed, err := netip.ParseAddr(host); err == nil {
			resolvedAddr = parsed
		} else if deps.resolveIP != nil {
			ipCtx, ipCancel := context.WithTimeout(ctx, upstreamInfoStepTimeout)
			if resolved, err := deps.resolveIP(ipCtx, host); err == nil {
				resolvedAddr = resolved
			}
			ipCancel()
		}
		if resolvedAddr.IsValid() {
			info.ResolvedIP = resolvedAddr.String()
		}
	}

	// 4. Lookup GeoIP for city/country (only if PoP wasn't already resolved) and
	// for ISP/ASN metadata when missing.
	if resolvedAddr.IsValid() && !netutil.IsSpecialPurpose(resolvedAddr) && deps.lookupGeo != nil {
		needGeo := info.City == "" || info.ISP == "" || info.ASN == ""
		if needGeo {
			geoCtx, geoCancel := context.WithTimeout(ctx, upstreamInfoGeoTimeout)
			if geo, err := deps.lookupGeo(geoCtx, resolvedAddr); err == nil && geo != nil {
				if info.PoP == "" {
					info.City = cmp.Or(info.City, geo.City)
					info.Region = cmp.Or(info.Region, geo.Region)
					info.Country = cmp.Or(info.Country, geo.Country)
					info.CountryCode = cmp.Or(info.CountryCode, geo.CountryCode)
					info.Method = cmp.Or(info.Method, "geoip")
				}
				info.ISP = cmp.Or(info.ISP, geo.ISP, geo.Orgname)
				info.ASN = cmp.Or(info.ASN, geo.ASN)
			}
			geoCancel()
		}
	}

	return info
}

func extractUpstreamHost(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "sdns://") {
		return ""
	}

	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}

	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().String()
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.String()
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return strings.Trim(h, "[]")
	}

	return strings.Trim(s, "[]")
}

func detectUpstreamProvider(host, raw string) string {
	h := strings.ToLower(host)
	r := strings.ToLower(raw)

	switch {
	case h == "nextdns.io" || strings.HasSuffix(h, ".nextdns.io") || strings.Contains(r, "nextdns.io"):
		return "NextDNS"
	case strings.HasSuffix(h, ".quad9.net") || h == "quad9.net" ||
		strings.HasPrefix(h, "9.9.9.") || strings.HasPrefix(h, "149.112.112.") || strings.HasPrefix(h, "2620:fe:"):
		return "Quad9"
	case strings.Contains(h, "cloudflare") || strings.HasSuffix(h, "one.one.one.one") ||
		strings.HasPrefix(h, "1.1.1.") || strings.HasPrefix(h, "1.0.0.") || strings.HasPrefix(h, "2606:4700:"):
		return "Cloudflare"
	case h == "dns.google" || strings.HasSuffix(h, ".dns.google") ||
		h == "8.8.8.8" || h == "8.8.4.4" || strings.HasPrefix(h, "2001:4860:4860:"):
		return "Google DNS"
	case strings.Contains(h, "adguard") || strings.HasPrefix(h, "94.140.14.") ||
		strings.HasPrefix(h, "94.140.15.") || strings.HasPrefix(h, "2a10:50c0:"):
		return "AdGuard DNS"
	case strings.Contains(h, "controld") || strings.HasPrefix(h, "76.76.2.") || strings.HasPrefix(h, "76.76.10."):
		return "ControlD"
	case strings.Contains(h, "opendns") || strings.HasPrefix(h, "208.67.222.") || strings.HasPrefix(h, "208.67.220."):
		return "OpenDNS"
	case strings.Contains(h, "mullvad"):
		return "Mullvad"
	case strings.Contains(h, "cleanbrowsing"):
		return "CleanBrowsing"
	default:
		return ""
	}
}

// extractPoPFromServerID extracts an IATA PoP code and location from server
// identifiers returned by id.server or provider trace endpoints (e.g.
// "viettel-sgn-1", "res724.qsin6", "hkg13", "sgp1").
func extractPoPFromServerID(serverID string) (pop string, loc iataLocation, ok bool) {
	upper := strings.ToUpper(strings.TrimSpace(serverID))
	if upper == "" {
		return "", iataLocation{}, false
	}

	tokens := strings.FieldsFunc(upper, func(r rune) bool {
		return r == '-' || r == '.' || r == '_' || r == '/' || r == ' '
	})

	for _, tok := range tokens {
		// Exact 3-letter IATA token (e.g., "SGN" in "viettel-sgn-1").
		if len(tok) == 3 {
			if l, found := iataLocations[tok]; found {
				return normalizePoPCode(tok), l, true
			}
		}

		// Strip digits (e.g., "HKG13" -> "HKG", "QSIN6" -> "QSIN" -> "SIN").
		letters := trimDigits(tok)
		if len(letters) == 3 {
			if l, found := iataLocations[letters]; found {
				return normalizePoPCode(letters), l, true
			}
		}
		if len(letters) == 4 && letters[0] == 'Q' {
			sub := letters[1:]
			if l, found := iataLocations[sub]; found {
				return normalizePoPCode(sub), l, true
			}
		}
	}

	return "", iataLocation{}, false
}

func normalizePoPCode(code string) string {
	switch code {
	case "SGP":
		return "SIN"
	case "TYO", "TOK":
		return "NRT"
	default:
		return code
	}
}

func trimDigits(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

type nextDNSTestResp struct {
	Status string `json:"status"`
	DestIP string `json:"destIP"`
	Server string `json:"server"`
}

func probeNextDNS(ctx context.Context, client *http.Client, info *upstreamInfoJSON) {
	body, err := httpGetLimited(ctx, client, "https://test.nextdns.io/", "application/json")
	if err != nil {
		return
	}

	var resp nextDNSTestResp
	if err := json.Unmarshal(body, &resp); err != nil || resp.Server == "" {
		return
	}

	info.ServerID = resp.Server
	info.ResolvedIP = resp.DestIP
	if pop, loc, ok := extractPoPFromServerID(resp.Server); ok {
		info.PoP = pop
		info.City = loc.city
		info.Country = loc.country
		info.CountryCode = loc.countryCode
	}
	info.Method = "nextdns-test"
}

func probeCloudflareTrace(ctx context.Context, client *http.Client, info *upstreamInfoJSON) {
	body, err := httpGetLimited(ctx, client, "https://cloudflare-dns.com/cdn-cgi/trace", "text/plain")
	if err != nil {
		// Fallback to direct IPv4 trace when DNS resolution inside Docker fails.
		body, err = httpGetLimited(ctx, client, "https://1.1.1.1/cdn-cgi/trace", "text/plain")
		if err != nil {
			return
		}
	}

	for line := range strings.SplitSeq(string(body), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "colo":
			colo := strings.ToUpper(strings.TrimSpace(v))
			if colo == "" {
				continue
			}
			info.ServerID = colo
			info.PoP = normalizePoPCode(colo)
			if l, found := iataLocations[colo]; found {
				info.City = l.city
				info.Country = l.country
				info.CountryCode = l.countryCode
			}
			info.Method = "cloudflare-trace"
		case "ip":
			// Only informational if needed; trace returns client IP, not edge IP.
		}
	}
}

type googleDoHResp struct {
	Answer []struct {
		Data string `json:"data"`
	} `json:"Answer"`
}

func probeGoogleDNS(ctx context.Context, rawUpstream string, deps *upstreamResolverDeps, info *upstreamInfoJSON) {
	var egressIP netip.Addr
	if deps.queryGoogle != nil {
		if ip, err := deps.queryGoogle(ctx, rawUpstream); err == nil && ip.IsValid() {
			egressIP = ip
		}
	}

	if !egressIP.IsValid() && deps.httpClient != nil {
		urlStr := "https://dns.google/resolve?name=o-o.myaddr.l.google.com&type=TXT"
		if body, err := httpGetLimited(ctx, deps.httpClient, urlStr, "application/dns-json"); err == nil {
			var resp googleDoHResp
			if err := json.Unmarshal(body, &resp); err == nil {
				for _, ans := range resp.Answer {
					raw := strings.Trim(strings.TrimSpace(ans.Data), `"`)
					if addr, err := netip.ParseAddr(raw); err == nil {
						egressIP = addr
						break
					}
				}
			}
		}
	}

	if !egressIP.IsValid() {
		return
	}

	info.ResolvedIP = egressIP.String()
	info.Method = "google-edns-ip"

	if deps.resolvePTR != nil {
		if ptrHost := deps.resolvePTR(ctx, egressIP); ptrHost != "" {
			if pop, loc, ok := extractGoogle1e100PoP(ptrHost); ok {
				info.ServerID = ptrHost
				info.PoP = pop
				info.City = loc.city
				info.Country = loc.country
				info.CountryCode = loc.countryCode
				info.Method = "google-ptr"
			}
		}
	}
}

func extractGoogle1e100PoP(host string) (pop string, loc iataLocation, ok bool) {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if !strings.HasSuffix(h, ".1e100.net") {
		return "", iataLocation{}, false
	}
	label, _, _ := strings.Cut(h, ".")
	if len(label) < 4 {
		return "", iataLocation{}, false
	}
	code := strings.ToUpper(label[:3])
	if l, found := iataLocations[code]; found {
		return normalizePoPCode(code), l, true
	}
	return "", iataLocation{}, false
}

func resolveIPPTR(ctx context.Context, ip netip.Addr) string {
	names, err := net.DefaultResolver.LookupAddr(ctx, ip.String())
	if err != nil || len(names) == 0 {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSpace(names[0]), ".")
}

func queryGoogleEgressIPViaUpstream(ctx context.Context, rawUpstream string, rootCAs *x509.CertPool) (netip.Addr, error) {
	u, err := newProbeUpstream(rawUpstream, rootCAs)
	if err != nil {
		return netip.Addr{}, err
	}
	defer func() { _ = u.Close() }()

	req := &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:               dns.Id(),
			RecursionDesired: true,
		},
		Question: []dns.Question{{
			Name:   "o-o.myaddr.l.google.com.",
			Qtype:  dns.TypeTXT,
			Qclass: dns.ClassINET,
		}},
	}

	reply, err := u.Exchange(ctx, req)
	if err != nil || reply == nil {
		return netip.Addr{}, err
	}

	for _, rr := range reply.Answer {
		if txt, ok := rr.(*dns.TXT); ok && len(txt.Txt) > 0 {
			raw := strings.Trim(strings.TrimSpace(strings.Join(txt.Txt, "")), `"`)
			if addr, parseErr := netip.ParseAddr(raw); parseErr == nil {
				return addr, nil
			}
		}
	}

	return netip.Addr{}, nil
}

func httpGetLimited(ctx context.Context, client *http.Client, urlStr, accept string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: upstreamInfoProbeTimeout}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "AdGuardHome-UpstreamProbe/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.WithDeferred(err, resp.Body.Close()) }()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.Error("unexpected http status")
	}

	return io.ReadAll(io.LimitReader(resp.Body, upstreamInfoMaxBodyBytes))
}

func newProbeUpstream(rawUpstream string, rootCAs *x509.CertPool) (upstream.Upstream, error) {
	opts := &upstream.Options{
		Logger:    slogutil.NewDiscardLogger(),
		Timeout:   upstreamInfoStepTimeout,
		Bootstrap: dnsServerBootstrap{},
		RootCAs:   rootCAs,
	}

	return upstream.AddressToUpstream(rawUpstream, opts)
}

func queryUpstreamServerID(ctx context.Context, rawUpstream string, rootCAs *x509.CertPool) (string, error) {
	u, err := newProbeUpstream(rawUpstream, rootCAs)
	if err != nil {
		return "", err
	}
	defer func() { _ = u.Close() }()

	req := &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:               dns.Id(),
			RecursionDesired: true,
		},
		Question: []dns.Question{{
			Name:   "id.server.",
			Qtype:  dns.TypeTXT,
			Qclass: dns.ClassCHAOS,
		}},
	}

	reply, err := u.Exchange(ctx, req)
	if err != nil {
		return "", err
	}

	if reply == nil {
		return "", nil
	}

	for _, rr := range reply.Answer {
		if txt, ok := rr.(*dns.TXT); ok && len(txt.Txt) > 0 {
			return strings.TrimSpace(strings.Join(txt.Txt, "")), nil
		}
	}

	return "", nil
}

func resolveUpstreamHostIP(ctx context.Context, host string) (netip.Addr, error) {
	if srv := globalContext.dnsServer; srv != nil {
		if ips, err := srv.Resolve(ctx, "ip4", host); err == nil && len(ips) > 0 {
			return ips[0], nil
		}
		if ips, err := srv.Resolve(ctx, "ip", host); err == nil && len(ips) > 0 {
			return ips[0], nil
		}
	}

	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err == nil && len(ips) > 0 {
		return ips[0], nil
	}

	ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return netip.Addr{}, err
	}

	return ips[0], nil
}
