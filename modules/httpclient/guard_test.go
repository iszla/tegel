package httpclient_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/iszla/tegel/modules/httpclient"
	"github.com/iszla/tegel/tegeltest"
)

func do(c *http.Client, url string) (int, error) {
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	res, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	_ = res.Body.Close()
	return res.StatusCode, nil
}

func TestPublicAddresses(t *testing.T) {
	for addr, public := range map[string]bool{
		"8.8.8.8":              true,
		"2001:4860:4860::8888": true,
		"93.184.215.14":        true,
		"127.0.0.1":            false,
		"127.8.8.8":            false,
		"::1":                  false,
		"10.1.2.3":             false,
		"172.16.0.1":           false,
		"172.31.255.255":       false,
		"192.168.1.1":          false,
		"169.254.169.254":      false, // cloud metadata
		"fe80::1":              false,
		"fc00::1":              false,
		"fd12:3456::1":         false,
		"100.64.0.1":           false, // carrier-grade NAT
		"0.0.0.0":              false,
		"0.1.2.3":              false,
		"::":                   false,
		"224.0.0.1":            false,
		"ff02::1":              false,
		"255.255.255.255":      false,
		"198.18.0.1":           false,
		"192.0.0.8":            false,
		"::ffff:127.0.0.1":     false, // IPv4-mapped loopback
		"::ffff:8.8.8.8":       true,
		"64:ff9b::a00:1":       false, // NAT64 of 10.0.0.1
		"64:ff9b::808:808":     true,  // NAT64 of 8.8.8.8
		"2002:a00:1::":         false, // 6to4 of 10.0.0.1
	} {
		if got := httpclient.Public(netip.MustParseAddr(addr)); got != public {
			t.Errorf("%s: public %v, want %v", addr, got, public)
		}
	}
}

func TestGuardRefusesPrivateAddressesWithoutRetrying(t *testing.T) {
	var hits atomic.Int32
	s := server(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	for name, client := range map[string]func(t *testing.T) *http.Client{
		"option": func(t *testing.T) *http.Client {
			return httpclient.New(tegeltest.New(t, tegeltest.WithEnv(fast...)), "api", httpclient.WithBlockPrivate())
		},
		"config": func(t *testing.T) *http.Client {
			return httpclient.New(tegeltest.New(t, tegeltest.WithEnv(append(fast, "TEGEL_HTTPCLIENT_API_BLOCK_PRIVATE=true")...)), "api")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := client(t)
			// By IP, and by a name that resolves to loopback (the check
			// runs on the dialled address, so rebinding can't slip past).
			for _, url := range []string{s.URL, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)} {
				if _, err := do(c, url); !errors.Is(err, httpclient.ErrBlocked) {
					t.Fatalf("%s: %v", url, err)
				}
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("server hit %d times", hits.Load())
	}
}

func TestGuardOffByDefault(t *testing.T) {
	s := server(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := do(httpclient.New(tegeltest.New(t), "api"), s.URL); err != nil {
		t.Fatal(err)
	}
}

// listen starts a server on a loopback address other than 127.0.0.1.
func listen(t *testing.T, addr string, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	l, err := net.Listen("tcp", addr+":0")
	if err != nil {
		t.Skipf("can't listen on %s: %v", addr, err)
	}
	s := httptest.NewUnstartedServer(h)
	_ = s.Listener.Close()
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return s
}

func TestAllowListAndRedirects(t *testing.T) {
	var internal atomic.Int32
	hidden := listen(t, "127.0.0.2", func(http.ResponseWriter, *http.Request) { internal.Add(1) })
	allowed := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, hidden.URL, http.StatusFound)
		}
	})
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_HTTPCLIENT_API_ALLOW_PRIVATE=127.0.0.1/32,10.0.0.0/8"))
	c := httpclient.New(app, "api", httpclient.WithBlockPrivate())
	if code, err := do(c, allowed.URL); err != nil || code != http.StatusOK {
		t.Fatalf("allowed: %v", err)
	}
	if _, err := do(c, allowed.URL+"/redirect"); !errors.Is(err, httpclient.ErrBlocked) {
		t.Fatalf("redirect to a blocked address: %v", err)
	}
	if internal.Load() != 0 {
		t.Fatal("redirect reached the blocked server")
	}
}

func TestGuardConfigErrors(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_HTTPCLIENT_BAD_ALLOW_PRIVATE=not-a-net"))
	httpclient.New(app, "bad", httpclient.WithBlockPrivate())
	httpclient.New(app, "wrapped", httpclient.WithBlockPrivate(), httpclient.WithTransport(roundTripper(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unused")
	})))
	err := app.Start(context.Background())
	for _, want := range []string{"not-a-net", "wrapped"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}
