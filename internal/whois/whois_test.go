package whois_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/whois"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/testutil/fakenet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefault_Process(t *testing.T) {
	const (
		nl             = "\n"
		city           = "Nonreal"
		country        = "Imagiland"
		orgname        = "FakeOrgLLC"
		referralserver = "whois.example.net"
	)

	ip := netip.MustParseAddr("1.2.3.4")

	testCases := []struct {
		want *whois.Info
		name string
		data string
	}{{
		want: nil,
		name: "empty",
		data: "",
	}, {
		want: nil,
		name: "comments",
		data: "%\n#",
	}, {
		want: nil,
		name: "no_colon",
		data: "city",
	}, {
		want: nil,
		name: "no_value",
		data: "city:",
	}, {
		want: &whois.Info{
			City: city,
		},
		name: "city",
		data: "city: " + city,
	}, {
		want: &whois.Info{
			Country: country,
		},
		name: "country",
		data: "country: " + country,
	}, {
		want: &whois.Info{
			Orgname: orgname,
		},
		name: "orgname",
		data: "orgname: " + orgname,
	}, {
		want: &whois.Info{
			Orgname: orgname,
		},
		name: "orgname_hyphen",
		data: "org-name: " + orgname,
	}, {
		want: &whois.Info{
			Orgname: orgname,
		},
		name: "orgname_descr",
		data: "descr: " + orgname,
	}, {
		want: &whois.Info{
			Orgname: orgname,
		},
		name: "orgname_netname",
		data: "netname: " + orgname,
	}, {
		want: &whois.Info{
			City:    city,
			Country: country,
			Orgname: orgname,
		},
		name: "full",
		data: "OrgName: " + orgname + nl + "City: " + city + nl + "Country: " + country,
	}, {
		want: nil,
		name: "whois",
		data: "whois: " + referralserver,
	}, {
		want: nil,
		name: "referralserver",
		data: "referralserver: whois://" + referralserver,
	}, {
		want: nil,
		name: "other",
		data: "other: value",
	}}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			hit := 0

			fakeConn := &fakenet.Conn{
				OnRead: func(b []byte) (n int, err error) {
					hit++

					return copy(b, tc.data), io.EOF
				},
				OnWrite:       func(b []byte) (n int, err error) { return len(b), nil },
				OnClose:       func() (err error) { return nil },
				OnSetDeadline: func(t time.Time) (err error) { return nil },
			}

			w := whois.New(&whois.Config{
				Logger:  slogutil.NewDiscardLogger(),
				Timeout: 5 * time.Second,
				DialContext: func(_ context.Context, _, _ string) (_ net.Conn, _ error) {
					hit = 0

					return fakeConn, nil
				},
				MaxConnReadSize: 1024,
				MaxRedirects:    3,
				MaxInfoLen:      250,
				CacheSize:       100,
				CacheTTL:        time.Hour,
			})

			got, changed := w.Process(context.Background(), ip)
			require.True(t, changed)

			assert.Equal(t, tc.want, got)
			assert.Equal(t, 1, hit)

			// From cache.
			got, changed = w.Process(context.Background(), ip)
			require.False(t, changed)

			assert.Equal(t, tc.want, got)
			assert.Equal(t, 1, hit)
		})
	}
}

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func httpJSONResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestDefault_Process_geoIP(t *testing.T) {
	ip := netip.MustParseAddr("8.8.8.8")

	t.Run("ipwhois_primary", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "ipwho.is", req.URL.Host)

				return httpJSONResp(http.StatusOK, `{
					"success": true,
					"country": "United States",
					"country_code": "us",
					"region": "California",
					"city": "Mountain View",
					"connection": {"asn": 15169, "org": "Google LLC", "isp": "Google Fiber"}
				}`), nil
			}),
		}

		w := whois.New(&whois.Config{
			Logger:      slogutil.NewDiscardLogger(),
			EnableGeoIP: true,
			GeoIPClient: client,
			CacheSize:   10,
			CacheTTL:    time.Hour,
			MaxInfoLen:  100,
		})

		got, changed := w.Process(context.Background(), ip)
		require.True(t, changed)
		assert.Equal(t, &whois.Info{
			City:        "Mountain View",
			Country:     "United States",
			CountryCode: "US",
			Region:      "California",
			Orgname:     "Google LLC",
			ISP:         "Google Fiber",
			ASN:         "AS15169",
		}, got)
	})

	t.Run("ipapi_fallback", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "ipwho.is" {
					return httpJSONResp(http.StatusTooManyRequests, `{"success":false}`), nil
				}
				require.Equal(t, "ip-api.com", req.URL.Host)

				return httpJSONResp(http.StatusOK, `{
					"status": "success",
					"country": "Vietnam",
					"countryCode": "VN",
					"regionName": "Ho Chi Minh",
					"city": "Ho Chi Minh City",
					"isp": "Viettel Group",
					"org": "",
					"as": "AS7552 Viettel Group"
				}`), nil
			}),
		}

		w := whois.New(&whois.Config{
			Logger:      slogutil.NewDiscardLogger(),
			EnableGeoIP: true,
			GeoIPClient: client,
			CacheSize:   10,
			CacheTTL:    time.Hour,
			MaxInfoLen:  100,
		})

		got, changed := w.Process(context.Background(), ip)
		require.True(t, changed)
		assert.Equal(t, &whois.Info{
			City:        "Ho Chi Minh City",
			Country:     "Vietnam",
			CountryCode: "VN",
			Region:      "Ho Chi Minh",
			Orgname:     "Viettel Group",
			ISP:         "Viettel Group",
			ASN:         "AS7552",
		}, got)
	})

	t.Run("geoip_fails_whois_fallback", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
				return httpJSONResp(http.StatusBadGateway, `{}`), nil
			}),
		}

		fakeConn := &fakenet.Conn{
			OnRead: func(b []byte) (int, error) {
				return copy(b, "OrgName: Quad9\nCity: Berkeley\nCountry: US\n"), io.EOF
			},
			OnWrite:       func(b []byte) (int, error) { return len(b), nil },
			OnClose:       func() error { return nil },
			OnSetDeadline: func(time.Time) error { return nil },
		}

		w := whois.New(&whois.Config{
			Logger:      slogutil.NewDiscardLogger(),
			EnableGeoIP: true,
			GeoIPClient: client,
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return fakeConn, nil
			},
			ServerAddr:      "whois.arin.net",
			Port:            43,
			Timeout:         time.Second,
			MaxConnReadSize: 1024,
			MaxRedirects:    2,
			MaxInfoLen:      100,
			CacheSize:       10,
			CacheTTL:        time.Hour,
		})

		got, changed := w.Process(context.Background(), ip)
		require.True(t, changed)
		assert.Equal(t, &whois.Info{
			City:        "Berkeley",
			Country:     "US",
			CountryCode: "US",
			Orgname:     "Quad9",
		}, got)
	})

	t.Run("ipsb_third_fallback", func(t *testing.T) {
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Host {
				case "ipwho.is", "ip-api.com":
					return httpJSONResp(http.StatusTooManyRequests, `{}`), nil
				case "api.ip.sb":
					return httpJSONResp(http.StatusOK, `{
						"country": "Singapore",
						"country_code": "sg",
						"region": "Central Singapore",
						"city": "Singapore",
						"isp": "Cloudflare, Inc.",
						"organization": "Cloudflare, Inc.",
						"asn": 13335
					}`), nil
				default:
					t.Fatalf("unexpected host %s", req.URL.Host)
					return nil, nil
				}
			}),
		}

		w := whois.New(&whois.Config{
			Logger:      slogutil.NewDiscardLogger(),
			EnableGeoIP: true,
			GeoIPClient: client,
			CacheSize:   10,
			CacheTTL:    time.Hour,
			MaxInfoLen:  100,
		})

		got, changed := w.Process(context.Background(), ip)
		require.True(t, changed)
		assert.Equal(t, &whois.Info{
			City:        "Singapore",
			Country:     "Singapore",
			CountryCode: "SG",
			Region:      "Central Singapore",
			Orgname:     "Cloudflare, Inc.",
			ISP:         "Cloudflare, Inc.",
			ASN:         "AS13335",
		}, got)
	})

	t.Run("clone", func(t *testing.T) {
		orig := &whois.Info{
			City:        "Hanoi",
			Country:     "Vietnam",
			CountryCode: "VN",
			Region:      "Hanoi",
			Orgname:     "VNPT",
			ISP:         "VNPT Corp",
			ASN:         "AS45899",
		}
		cloned := orig.Clone()
		assert.Equal(t, orig, cloned)
		assert.NotSame(t, orig, cloned)
	})
}
