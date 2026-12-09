package gonvif

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

var errCrossOriginRedirect = errors.New("onvif redirect to a different origin is not allowed")

func newSOAPHTTPClient(verbose bool) *http.Client {
	base := http.DefaultClient
	if verbose {
		base = verboseHTTPClient
	}
	client := *base
	checkRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if checkRedirect != nil {
			if err := checkRedirect(req, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			// Preserve net/http's default redirect limit.
			return errors.New("stopped after 10 redirects")
		}
		// SOAP credentials may be in the request body, not just HTTP headers.
		if httpOrigin(req.URL) != httpOrigin(via[0].URL) {
			return errCrossOriginRedirect
		}
		return nil
	}
	return &client
}

func httpOrigin(u *url.URL) string {
	host := u.Hostname()
	if addr, err := netip.ParseAddr(host); err == nil {
		host = addr.String()
	} else {
		// Fold only ASCII letters in DNS names.
		host = strings.Map(func(ch rune) rune {
			if ch >= 'A' && ch <= 'Z' {
				return ch + ('a' - 'A')
			}
			return ch
		}, host)
	}
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port)
}
