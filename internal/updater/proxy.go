package updater

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

type ProxyMark string

const (
	MarkSchemeSep ProxyMark = "://"
	MarkSemi      ProxyMark = ";"
	MarkEqual     ProxyMark = "="
	MarkLocal     ProxyMark = "<local>"
	MarkSocks     ProxyMark = "socks"
)

type GlobByte byte

const (
	StarByte GlobByte = '*'
)

func isLoopHost(host string) bool {
	var (
		clean = strings.ToLower(strings.TrimSpace(host))
	)
	if clean == string(HostLoopIP) || clean == string(HostLocalhost) || clean == string(HostLoopV6) {
		return true
	}
	if ip := net.ParseIP(clean); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func isProxyScheme(s string) bool {
	switch SchemeName(strings.ToLower(s)) {
	case SchemeHTTP, SchemeHTTPS, SchemeSocks5, SchemeSocks5H:
		return true
	default:
		return false
	}
}

func parseProxyURL(raw string, defScheme SchemeName) *url.URL {
	var (
		s = strings.TrimSpace(raw)
	)
	if s == "" {
		return nil
	}
	if !strings.Contains(s, string(MarkSchemeSep)) {
		s = string(defScheme) + string(MarkSchemeSep) + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return nil
	}
	if !isProxyScheme(u.Scheme) {
		return nil
	}
	return u
}

func matchGlob(pat string, text string) bool {
	var (
		pi   = 0
		ti   = 0
		star = -1
		mark = 0
	)
	for ti < len(text) {
		if pi < len(pat) && pat[pi] == text[ti] {
			{
				pi++
				ti++
			}
		} else if pi < len(pat) && pat[pi] == byte(StarByte) {
			{
				star = pi
				mark = ti
				pi++
			}
		} else if star >= 0 {
			{
				pi = star + 1
				mark++
				ti = mark
			}
		} else {
			return false
		}
	}
	for pi < len(pat) && pat[pi] == byte(StarByte) {
		pi++
	}
	return pi == len(pat)
}

func matchSkip(host string, override string) bool {
	var (
		clean = strings.ToLower(strings.TrimSpace(host))
		raw   = strings.TrimSpace(override)
	)
	if clean == "" || raw == "" {
		return false
	}
	var (
		parts = strings.Split(raw, string(MarkSemi))
	)
	for _, part := range parts {
		var (
			rule = strings.ToLower(strings.TrimSpace(part))
		)
		if rule == "" {
			continue
		}
		if rule == string(MarkLocal) {
			if !strings.Contains(clean, string(DotSep)) || isLoopHost(clean) {
				return true
			}
			continue
		}
		if idx := strings.Index(rule, string(MarkSchemeSep)); idx >= 0 {
			rule = rule[idx+len(string(MarkSchemeSep)):]
		}
		if idx := strings.Index(rule, string(PathSlash)); idx >= 0 {
			rule = rule[:idx]
		}
		if matchGlob(rule, clean) {
			return true
		}
	}
	return false
}

func parseWinProxy(target *url.URL, server string, override string) (*url.URL, bool) {
	if target == nil {
		return nil, false
	}
	if matchSkip(target.Hostname(), override) {
		return nil, true
	}
	var (
		raw = strings.TrimSpace(server)
	)
	if raw == "" {
		return nil, false
	}
	if !strings.Contains(raw, string(MarkEqual)) {
		return parseProxyURL(raw, SchemeHTTP), false
	}
	var (
		httpVal  string
		httpsVal string
		socksVal string
		bareVal  string
		entries  = strings.Split(raw, string(MarkSemi))
	)
	for _, entry := range entries {
		var (
			item = strings.TrimSpace(entry)
		)
		if item == "" {
			continue
		}
		var (
			idx = strings.Index(item, string(MarkEqual))
		)
		if idx < 0 {
			if bareVal == "" {
				bareVal = item
			}
			continue
		}
		var (
			key = strings.ToLower(strings.TrimSpace(item[:idx]))
			val = strings.TrimSpace(item[idx+1:])
		)
		if val == "" {
			continue
		}
		switch key {
		case string(SchemeHTTP):
			httpVal = val
		case string(SchemeHTTPS):
			httpsVal = val
		case string(MarkSocks), string(SchemeSocks5), string(SchemeSocks5H):
			socksVal = val
		}
	}
	var (
		want = SchemeName(strings.ToLower(target.Scheme))
	)
	if want == SchemeHTTPS && httpsVal != "" {
		if u := parseProxyURL(httpsVal, SchemeHTTP); u != nil {
			return u, false
		}
	}
	if want == SchemeHTTP && httpVal != "" {
		if u := parseProxyURL(httpVal, SchemeHTTP); u != nil {
			return u, false
		}
	}
	if socksVal != "" {
		if u := parseProxyURL(socksVal, SchemeSocks5); u != nil {
			return u, false
		}
	}
	if bareVal != "" {
		if u := parseProxyURL(bareVal, SchemeHTTP); u != nil {
			return u, false
		}
	}
	return nil, false
}

func newProxyFn(rawProxy string) func(*http.Request) (*url.URL, error) {
	var (
		fixed = parseProxyURL(rawProxy, SchemeHTTP)
	)
	return func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil {
			return nil, nil
		}
		if isLoopHost(req.URL.Hostname()) {
			return nil, nil
		}
		if fixed != nil {
			return fixed, nil
		}
		if u, ok := sysProxy(req); ok {
			return u, nil
		}
		return http.ProxyFromEnvironment(req)
	}
}
