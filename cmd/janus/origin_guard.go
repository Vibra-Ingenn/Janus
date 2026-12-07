package main

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// originGuard stops other websites from using the owner's browser to drive Janus.
//
//  1. Host check (all requests): the Host header must be localhost, an IP
//     address, or this PC's name. A web page that points its own domain name at
//     127.0.0.1 ("DNS rebinding") sends its domain here and is refused.
//  2. Origin check (anything that changes things, i.e. not GET/HEAD/OPTIONS):
//     if the browser says which site sent the request, it must be Janus itself.
//
// Requests with no Origin header (curl, scripts, OpenAI-compatible API clients)
// are not affected by rule 2.
func originGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !hostAllowed(req.Host) {
			http.Error(w, "janus: refused, unknown Host name", http.StatusForbidden)
			return
		}
		switch req.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if o := req.Header.Get("Origin"); o != "" && !sameOrigin(o, req.Host) {
				http.Error(w, "janus: refused, request came from another website", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, req)
	})
}

func splitHost(hostport string) (host, port string) {
	h, p, err := net.SplitHostPort(hostport)
	if err != nil {
		h = hostport
	}
	return strings.ToLower(strings.Trim(h, "[]")), p
}

func isLoopbackName(h string) bool {
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func hostAllowed(hostport string) bool {
	h, _ := splitHost(hostport)
	if h == "" || isLoopbackName(h) || net.ParseIP(h) != nil {
		return true // IP addresses (incl. LAN) can't be used for DNS rebinding
	}
	if name, err := os.Hostname(); err == nil && strings.EqualFold(h, name) {
		return true
	}
	return false
}

func sameOrigin(origin, reqHost string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false // includes Origin: null
	}
	oh, op := splitHost(u.Host)
	rh, rp := splitHost(reqHost)
	if op == "" {
		op = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	if rp == "" {
		rp = "80"
	}
	if op != rp {
		return false
	}
	if oh == rh {
		return true
	}
	return isLoopbackName(oh) && isLoopbackName(rh)
}
