// Package whois provides WHOIS functionality.
package whois

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghnet"
	"github.com/AdguardTeam/golibs/errors"
	"github.com/AdguardTeam/golibs/ioutil"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/netutil"
	"github.com/bluele/gcache"
	"github.com/c2h5oh/datasize"
)

const (
	// DefaultServer is the default WHOIS server.
	DefaultServer = "whois.arin.net"

	// DefaultPort is the default port for WHOIS requests.
	DefaultPort = 43
)

// Interface provides WHOIS functionality.
type Interface interface {
	// Process makes WHOIS request and returns WHOIS information or nil.
	// changed indicates that Info was updated since last request.
	Process(ctx context.Context, ip netip.Addr) (info *Info, changed bool)
}

// Empty is an empty [Interface] implementation which does nothing.
type Empty struct{}

// type check
var _ Interface = (*Empty)(nil)

// Process implements the [Interface] interface for Empty.
func (Empty) Process(_ context.Context, _ netip.Addr) (info *Info, changed bool) {
	return nil, false
}

// Config is the configuration structure for Default.
type Config struct {
	// Logger is used for logging the operation of the WHOIS lookup queries.  It
	// must not be nil.
	Logger *slog.Logger

	// DialContext is used to create TCP connections to WHOIS servers.
	DialContext aghnet.DialContextFunc

	// GeoIPClient is an optional HTTP client used for GeoIP lookups when
	// EnableGeoIP is true.  If nil, a default client using DialContext is
	// created.
	GeoIPClient *http.Client

	// ServerAddr is the address of the WHOIS server.
	ServerAddr string

	// Timeout is the timeout for WHOIS requests.
	Timeout time.Duration

	// CacheTTL is the Time to Live duration for cached IP addresses.
	CacheTTL time.Duration

	// MaxConnReadSize is an upper limit in bytes for reading from net.Conn.
	MaxConnReadSize uint64

	// MaxRedirects is the maximum redirects count.
	MaxRedirects int

	// MaxInfoLen is the maximum length of Info fields returned by Process.
	MaxInfoLen int

	// CacheSize is the maximum size of the cache.  It must be greater than
	// zero.
	CacheSize int

	// Port is the port for WHOIS requests.
	Port uint16

	// EnableGeoIP enables HTTP/HTTPS GeoIP enrichment in addition to TCP
	// WHOIS lookups.
	EnableGeoIP bool
}

// Default is the default WHOIS information processor.
type Default struct {
	// logger is used for logging the operation of the WHOIS lookup queries.  It
	// must not be nil.
	logger *slog.Logger

	// cache is the cache containing IP addresses of clients.  An active IP
	// address is resolved once again after it expires.  If IP address couldn't
	// be resolved, it stays here for some time to prevent further attempts to
	// resolve the same IP.
	cache gcache.Cache

	// dialContext is used to create TCP connections to WHOIS servers.
	dialContext aghnet.DialContextFunc

	// geoIPClient performs GeoIP HTTP/HTTPS requests when enableGeoIP is true.
	geoIPClient *http.Client

	// serverAddr is the address of the WHOIS server.
	serverAddr string

	// portStr is the port for WHOIS requests.
	portStr string

	// timeout is the timeout for WHOIS requests.
	timeout time.Duration

	// cacheTTL is the Time to Live duration for cached IP addresses.
	cacheTTL time.Duration

	// maxConnReadSize is an upper limit in bytes for reading from net.Conn.
	maxConnReadSize uint64

	// maxRedirects is the maximum redirects count.
	maxRedirects int

	// maxInfoLen is the maximum length of Info fields returned by Process.
	maxInfoLen int

	// enableGeoIP enables HTTP/HTTPS GeoIP enrichment.
	enableGeoIP bool
}

// New returns a new default WHOIS information processor.  conf must not be
// nil.
func New(conf *Config) (w *Default) {
	var geoIPClient *http.Client
	if conf.EnableGeoIP {
		geoIPClient = cmp.Or(conf.GeoIPClient, newGeoIPHTTPClient(conf.Timeout, conf.DialContext))
	}

	return &Default{
		logger:          conf.Logger,
		serverAddr:      conf.ServerAddr,
		dialContext:     conf.DialContext,
		geoIPClient:     geoIPClient,
		enableGeoIP:     conf.EnableGeoIP,
		timeout:         conf.Timeout,
		cache:           gcache.New(conf.CacheSize).LRU().Build(),
		maxConnReadSize: conf.MaxConnReadSize,
		maxRedirects:    conf.MaxRedirects,
		portStr:         strconv.Itoa(int(conf.Port)),
		maxInfoLen:      conf.MaxInfoLen,
		cacheTTL:        conf.CacheTTL,
	}
}

// trimValue trims s and replaces the last 3 characters of the cut with "..."
// to fit into max.  If max <= 3, s is returned unchanged.
func trimValue(s string, max int) string {
	if max <= 3 || len(s) <= max {
		return s
	}

	return s[:max-3] + "..."
}

// isWHOISComment returns true if the data is empty or is a WHOIS comment.
func isWHOISComment(data []byte) (ok bool) {
	return len(data) == 0 || data[0] == '#' || data[0] == '%'
}

// whoisParse parses a subset of plain-text data from the WHOIS response into a
// string map.  It trims values of the returned map to maxLen.
func whoisParse(data []byte, maxLen int) (info map[string]string) {
	info = map[string]string{}

	var orgname string
	// TODO(a.garipov):  Consider using [bytes.Lines].
	for l := range bytes.SplitSeq(data, []byte("\n")) {
		if isWHOISComment(l) {
			continue
		}

		before, after, found := bytes.Cut(l, []byte(":"))
		if !found {
			continue
		}

		key := strings.ToLower(string(before))
		val := strings.TrimSpace(string(after))
		if val == "" {
			continue
		}

		switch key {
		case "orgname", "org-name":
			key = "orgname"
			val = trimValue(val, maxLen)
			orgname = val
		case "city", "country":
			val = trimValue(val, maxLen)
		case "descr", "netname":
			key = "orgname"
			val = cmp.Or(orgname, val)
			orgname = val
		case "whois":
			key = "whois"
		case "referralserver":
			key = "whois"
			val = strings.TrimPrefix(val, "whois://")
		default:
			continue
		}

		info[key] = val
	}

	return info
}

// query sends request to a server and returns the response or error.
func (w *Default) query(ctx context.Context, target, serverAddr string) (data []byte, err error) {
	addr, _, _ := net.SplitHostPort(serverAddr)
	if addr == DefaultServer {
		// Display type flags for query.
		//
		// See https://www.arin.net/resources/registry/whois/rws/api/#nicname-whois-queries.
		target = "n + " + target
	}

	conn, err := w.dialContext(ctx, "tcp", serverAddr)
	if err != nil {
		// Don't wrap the error since it's informative enough as is.
		return nil, err
	}
	defer func() { err = errors.WithDeferred(err, conn.Close()) }()

	r := ioutil.LimitReader(conn, w.maxConnReadSize)

	_ = conn.SetDeadline(time.Now().Add(w.timeout))
	_, err = io.WriteString(conn, target+"\r\n")
	if err != nil {
		// Don't wrap the error since it's informative enough as is.
		return nil, err
	}

	// This use of ReadAll is now safe, because we limited the conn Reader.
	data, err = io.ReadAll(r)
	if err != nil {
		// Don't wrap the error since it's informative enough as is.
		return nil, err
	}

	return data, nil
}

// queryAll queries WHOIS server and handles redirects.
func (w *Default) queryAll(ctx context.Context, target string) (info map[string]string, err error) {
	server := net.JoinHostPort(w.serverAddr, w.portStr)

	for range w.maxRedirects {
		var data []byte
		data, err = w.query(ctx, target, server)
		if err != nil {
			// Don't wrap the error since it's informative enough as is.
			return nil, err
		}

		w.logger.DebugContext(
			ctx,
			"received response",
			"size", datasize.ByteSize(len(data)),
			"source", server,
			"target", target,
		)

		info = whoisParse(data, w.maxInfoLen)
		redir, ok := info["whois"]
		if !ok {
			return info, nil
		}

		redir = strings.ToLower(redir)

		_, _, err = net.SplitHostPort(redir)
		if err != nil {
			server = net.JoinHostPort(redir, w.portStr)
		} else {
			server = redir
		}

		w.logger.DebugContext(ctx, "redirected", "destination", redir, "target", target)
	}

	return nil, fmt.Errorf("whois: redirect loop")
}

// type check
var _ Interface = (*Default)(nil)

// Process makes WHOIS request and returns WHOIS information or nil.  changed
// indicates that Info was updated since last request.
func (w *Default) Process(ctx context.Context, ip netip.Addr) (wi *Info, changed bool) {
	if netutil.IsSpecialPurpose(ip) {
		return nil, false
	}

	wi, expired := w.findInCache(ctx, ip)
	if wi != nil && !expired {
		// Don't return an empty struct so that the frontend doesn't get
		// confused.
		if (*wi == Info{}) {
			return nil, false
		}

		return wi, false
	}

	return w.requestInfo(ctx, ip, wi)
}

// requestInfo makes WHOIS request and returns WHOIS info.  changed is false if
// received information is equal to cached.
func (w *Default) requestInfo(
	ctx context.Context,
	ip netip.Addr,
	cached *Info,
) (wi *Info, changed bool) {
	var info Info

	defer func() {
		ttl := w.cacheTTL
		// Don't lock out transient lookup failures (rate limit, Docker startup
		// network init, timeout) for a full hour.
		if (info == Info{}) {
			if cached != nil && (*cached != Info{}) {
				info = *cached
			} else if shortTTL := 2 * time.Minute; shortTTL < ttl {
				ttl = shortTTL
			}
		}

		item := toCacheItem(info, ttl)
		err := w.cache.Set(ip, item)
		if err != nil {
			w.logger.DebugContext(ctx, "adding item to cache", "key", ip, slogutil.KeyError, err)
		}
	}()

	if w.enableGeoIP && w.geoIPClient != nil {
		geoInfo, geoErr := LookupGeoIP(ctx, w.geoIPClient, ip)
		if geoErr != nil {
			w.logger.DebugContext(ctx, "geoip lookup", "target", ip, slogutil.KeyError, geoErr)
		} else if geoInfo != nil {
			info = *geoInfo
			info.trimFields(w.maxInfoLen)
		}
	}

	needWHOIS := !w.enableGeoIP || info.Country == "" || info.Orgname == ""
	if needWHOIS && w.dialContext != nil {
		kv, err := w.queryAll(ctx, ip.String())
		if err != nil {
			w.logger.DebugContext(ctx, "querying", "target", ip, slogutil.KeyError, err)
			if (info == Info{}) {
				return nil, true
			}
		} else {
			info.City = cmp.Or(info.City, kv["city"])
			info.Country = cmp.Or(info.Country, kv["country"])
			if info.CountryCode == "" && isCountryCode(kv["country"]) {
				info.CountryCode = strings.ToUpper(kv["country"])
			}
			info.Orgname = cmp.Or(info.Orgname, kv["orgname"])
		}
	}

	changed = cached == nil || info != *cached

	// Don't return an empty struct so that the frontend doesn't get confused.
	if (info == Info{}) {
		return nil, changed
	}

	return &info, changed
}

// findInCache finds Info in the cache.  expired indicates that Info is valid.
func (w *Default) findInCache(ctx context.Context, ip netip.Addr) (wi *Info, expired bool) {
	val, err := w.cache.Get(ip)
	if err != nil {
		if !errors.Is(err, gcache.KeyNotFoundError) {
			w.logger.DebugContext(
				ctx,
				"retrieving item from cache",
				"key", ip,
				slogutil.KeyError, err,
			)
		}

		return nil, false
	}

	return fromCacheItem(val.(*cacheItem))
}

// Info is the filtered WHOIS and GeoIP data for a runtime client.
type Info struct {
	City        string `json:"city,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	Region      string `json:"region,omitempty"`
	Orgname     string `json:"orgname,omitempty"`
	ISP         string `json:"isp,omitempty"`
	ASN         string `json:"asn,omitempty"`
}

// Clone returns a deep copy of the WHOIS info.
func (i *Info) Clone() (c *Info) {
	if i == nil {
		return nil
	}

	return &Info{
		City:        i.City,
		Country:     i.Country,
		CountryCode: i.CountryCode,
		Region:      i.Region,
		Orgname:     i.Orgname,
		ISP:         i.ISP,
		ASN:         i.ASN,
	}
}

func (i *Info) trimFields(maxLen int) {
	if maxLen <= 3 {
		return
	}

	i.City = trimValue(i.City, maxLen)
	i.Country = trimValue(i.Country, maxLen)
	i.Region = trimValue(i.Region, maxLen)
	i.Orgname = trimValue(i.Orgname, maxLen)
	i.ISP = trimValue(i.ISP, maxLen)
	i.ASN = trimValue(i.ASN, maxLen)
}

func isCountryCode(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

const geoIPMaxResponseSize = 16 * 1024

func newGeoIPHTTPClient(timeout time.Duration, dialCtx aghnet.DialContextFunc) *http.Client {
	reqTimeout := 5 * time.Second
	if timeout > 0 && timeout < reqTimeout {
		reqTimeout = timeout
	}

	tr := &http.Transport{
		TLSHandshakeTimeout: reqTimeout,
		IdleConnTimeout:     30 * time.Second,
	}
	if dialCtx != nil {
		tr.DialContext = dialCtx
	}

	return &http.Client{
		Timeout:   reqTimeout,
		Transport: tr,
	}
}

type ipWhoIsResp struct {
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Region      string `json:"region"`
	City        string `json:"city"`
	Connection  struct {
		Org string `json:"org"`
		ISP string `json:"isp"`
		ASN int    `json:"asn"`
	} `json:"connection"`
	Success bool `json:"success"`
}

type ipAPIResp struct {
	Status      string `json:"status"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	RegionName  string `json:"regionName"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	Org         string `json:"org"`
	AS          string `json:"as"`
}

type ipSBResp struct {
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Region      string `json:"region"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	Org         string `json:"organization"`
	ASN         int    `json:"asn"`
}

const geoIPPerProviderTimeout = 2500 * time.Millisecond

// LookupGeoIP queries public GeoIP providers for non-special-purpose ip using
// client (falling back to a short-timeout client when client is nil).
func LookupGeoIP(ctx context.Context, client *http.Client, ip netip.Addr) (*Info, error) {
	if !ip.IsValid() || netutil.IsSpecialPurpose(ip) {
		return nil, nil
	}

	if client == nil {
		client = newGeoIPHTTPClient(5*time.Second, nil)
	}

	ipStr := ip.String()
	providers := []func(context.Context, *http.Client, string) (*Info, error){
		fetchIPWhoIs,
		fetchIPAPI,
		fetchIPSB,
	}

	var errs []error
	for _, lookup := range providers {
		pCtx, cancel := context.WithTimeout(ctx, geoIPPerProviderTimeout)
		info, err := lookup(pCtx, client, ipStr)
		cancel()
		if err == nil && info != nil {
			return info, nil
		}
		if err != nil {
			errs = append(errs, err)
		}
	}

	return nil, errors.Join(errs...)
}

func fetchJSON[T any](ctx context.Context, client *http.Client, urlStr string) (out T, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "AdGuardHome-GeoIP/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.WithDeferred(err, resp.Body.Close()) }()

	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("unexpected status %d from %s", resp.StatusCode, urlStr)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, geoIPMaxResponseSize))
	if err != nil {
		return out, err
	}

	err = json.Unmarshal(body, &out)
	return out, err
}

func fetchIPWhoIs(ctx context.Context, client *http.Client, ipStr string) (*Info, error) {
	resp, err := fetchJSON[ipWhoIsResp](ctx, client, "https://ipwho.is/"+ipStr)
	if err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, fmt.Errorf("ipwho.is unsuccessful")
	}

	var asn string
	if resp.Connection.ASN > 0 {
		asn = "AS" + strconv.Itoa(resp.Connection.ASN)
	}

	return &Info{
		City:        strings.TrimSpace(resp.City),
		Country:     strings.TrimSpace(resp.Country),
		CountryCode: strings.ToUpper(strings.TrimSpace(resp.CountryCode)),
		Region:      strings.TrimSpace(resp.Region),
		Orgname:     strings.TrimSpace(cmp.Or(resp.Connection.Org, resp.Connection.ISP)),
		ISP:         strings.TrimSpace(resp.Connection.ISP),
		ASN:         asn,
	}, nil
}

func fetchIPAPI(ctx context.Context, client *http.Client, ipStr string) (*Info, error) {
	urlStr := "http://ip-api.com/json/" + ipStr + "?fields=status,country,countryCode,regionName,city,isp,org,as"
	resp, err := fetchJSON[ipAPIResp](ctx, client, urlStr)
	if err != nil {
		return nil, err
	}
	if resp.Status != "success" {
		return nil, fmt.Errorf("ip-api unsuccessful")
	}

	asn := strings.TrimSpace(resp.AS)
	if before, _, found := strings.Cut(asn, " "); found {
		asn = before
	}

	return &Info{
		City:        strings.TrimSpace(resp.City),
		Country:     strings.TrimSpace(resp.Country),
		CountryCode: strings.ToUpper(strings.TrimSpace(resp.CountryCode)),
		Region:      strings.TrimSpace(resp.RegionName),
		Orgname:     strings.TrimSpace(cmp.Or(resp.Org, resp.ISP)),
		ISP:         strings.TrimSpace(resp.ISP),
		ASN:         asn,
	}, nil
}

func fetchIPSB(ctx context.Context, client *http.Client, ipStr string) (*Info, error) {
	resp, err := fetchJSON[ipSBResp](ctx, client, "https://api.ip.sb/geoip/"+ipStr)
	if err != nil {
		return nil, err
	}

	cc := strings.ToUpper(strings.TrimSpace(resp.CountryCode))
	if cc == "" && resp.Country == "" && resp.City == "" {
		return nil, fmt.Errorf("api.ip.sb empty response")
	}

	var asn string
	if resp.ASN > 0 {
		asn = "AS" + strconv.Itoa(resp.ASN)
	}

	return &Info{
		City:        strings.TrimSpace(resp.City),
		Country:     strings.TrimSpace(resp.Country),
		CountryCode: cc,
		Region:      strings.TrimSpace(resp.Region),
		Orgname:     strings.TrimSpace(cmp.Or(resp.Org, resp.ISP)),
		ISP:         strings.TrimSpace(resp.ISP),
		ASN:         asn,
	}, nil
}

// cacheItem represents an item that we will store in the cache.
type cacheItem struct {
	// expiry is the time when cacheItem will expire.
	expiry time.Time

	// info is the WHOIS data for a runtime client.
	info *Info
}

// toCacheItem creates a cached item from a WHOIS info and Time to Live
// duration.
func toCacheItem(info Info, ttl time.Duration) (item *cacheItem) {
	return &cacheItem{
		expiry: time.Now().Add(ttl),
		info:   &info,
	}
}

// fromCacheItem creates a WHOIS info from the cached item.  expired indicates
// that WHOIS info is valid.  item must not be nil.
func fromCacheItem(item *cacheItem) (info *Info, expired bool) {
	if time.Now().After(item.expiry) {
		return item.info, true
	}

	return item.info, false
}
