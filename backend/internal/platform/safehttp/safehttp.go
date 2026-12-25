// Package safehttp builds HTTP clients for calling addresses that users
// supply (push endpoints, identity providers). Without such a guard, a user
// could make the server send requests into the private network.
package safehttp

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// ErrBlockedAddress is returned when a host resolves to an address the
// server must not call.
var ErrBlockedAddress = errors.New("safehttp: address is not public")

// PublicOnly returns a client that connects only to public addresses, uses
// no proxy and never follows redirects. The check runs on the resolved
// address at connect time, so DNS tricks can't get around it.
func PublicOnly(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	dialer.Control = func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !PublicAddr(ip) {
			return ErrBlockedAddress
		}
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dialer.DialContext
	return &http.Client{
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Any returns a client with the same timeout and redirect rule but no address
// check, for operators who allow private addresses explicitly.
func Any(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// PublicAddr reports whether ip is a globally routable unicast address.
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	// Carrier-grade NAT (100.64.0.0/10) is not covered by IsPrivate.
	return !netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}
