package obs

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func TestACatalogLinkNeverReachesThisPodOrThePlatform(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1": false, "::1": false, "0.0.0.0": false, "169.254.169.254": false, "fe80::1": false,
		"168.63.129.16": false, "fd00:ec2::254": false, "10.1.2.3": true, "192.0.2.10": true, "2001:db8::1": true,
	} {
		if err := linkable(netip.MustParseAddr(addr)); (err == nil) != ok {
			t.Errorf("%s: %v", addr, err)
		}
	}
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer srv.Close()
	if _, err := LinkClient(time.Second).Get(srv.URL); err == nil || reached.Load() {
		t.Errorf("a link reached this machine: %v", err)
	}
}
