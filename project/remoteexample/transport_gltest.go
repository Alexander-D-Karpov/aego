//go:build aego_gltest && linux && cgo && !aego_nonative

package remoteexample

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
)

// GLTestLoopbackClient trusts the test TLS transport while keeping origin, redirect, manifest and archive checks.
func GLTestLoopbackClient(p Policy, server *httptest.Server) (*Client, error) {
	if server == nil || server.TLS == nil {
		return nil, fmt.Errorf("TLS test server required")
	}
	u, err := url.Parse(server.URL)
	if err != nil || u.Scheme != "https" {
		return nil, fmt.Errorf("HTTPS test server required")
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("loopback test server required")
	}
	c, err := NewClient(p)
	if err != nil {
		return nil, err
	}
	testHTTP := server.Client()
	if testHTTP == nil || testHTTP.Transport == nil {
		return nil, fmt.Errorf("test TLS transport required")
	}
	c.http = &http.Client{Transport: testHTTP.Transport, Timeout: c.http.Timeout}
	return c, nil
}
