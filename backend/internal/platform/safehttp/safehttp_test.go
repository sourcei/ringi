package safehttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestPublicAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"142.250.80.10": true, "2607:f8b0:4005::200e": true,
		"10.1.2.3": false, "172.17.0.1": false, "192.168.1.1": false, "127.0.0.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "::1": false, "fe80::1": false,
		"fd00::1": false, "0.0.0.0": false, "::ffff:10.0.0.1": false,
	} {
		if got := PublicAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("PublicAddr(%s) = %v, want %v", addr, got, want)
		}
	}
}

// The client refuses to connect to a server on a private address.
func TestPublicOnlyBlocksPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(201) }))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL, nil)
	_, err := PublicOnly(5 * time.Second).Do(req)
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("request to %s: %v, want blocked", srv.URL, err)
	}
	res, err := Any(5 * time.Second).Do(req.Clone(context.Background()))
	if err != nil || res.StatusCode != 201 {
		t.Fatalf("Any: %v %v", res, err)
	}
	_ = res.Body.Close()
}
