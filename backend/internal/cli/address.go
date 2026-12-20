package cli

import (
	"fmt"
	"net"
	"strconv"
)

// EnvAddr is the single binary's listen address from the environment:
// RINGI_HTTP_ADDR, then PORT (set by many hosting platforms), then :8080.
func EnvAddr(getenv func(string) string) (string, error) {
	if a := getenv("RINGI_HTTP_ADDR"); a != "" {
		return a, nil
	}
	if p := getenv("PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("PORT %q is not a port number", p)
		}
		return ":" + strconv.Itoa(n), nil
	}
	return ":8080", nil
}

// LocalURL is the address people open when no public URL is configured.
func LocalURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://localhost:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// defaultPublicURL is where emailed and printed links point when
// RINGI_PUBLIC_URL is unset: the web container for the dedicated processes,
// the binary's own address for the single binary.
func defaultPublicURL(mode Mode, getenv func(string) string) string {
	if mode == Single {
		if addr, err := EnvAddr(getenv); err == nil {
			return LocalURL(addr)
		}
	}
	return "http://localhost:3000"
}
