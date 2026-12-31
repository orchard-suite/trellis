package obs

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// platformAddresses answer a machine about itself, outside the link-local
// ranges.
var platformAddresses = []netip.Addr{netip.MustParseAddr("168.63.129.16"), netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("100.100.100.200")}

// LinkClient is a client for an address somebody wrote in the catalog. It
// reaches the estate's own hosts and the internet, and never this pod or
// what answers a machine about itself. The address the connection reaches is
// judged, so neither a name nor a redirect gets around it.
func LinkClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return linkable(at.Addr().Unmap())
	}}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy, transport.DialContext = nil, dialer.DialContext
	return &http.Client{Timeout: timeout, Transport: otelhttp.NewTransport(transport)}
}

func linkable(ip netip.Addr) error {
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return fmt.Errorf("a catalog link may not reach %s", ip)
	}
	for _, p := range platformAddresses {
		if ip.WithZone("") == p {
			return fmt.Errorf("a catalog link may not reach %s", ip)
		}
	}
	return nil
}
