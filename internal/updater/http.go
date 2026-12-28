package updater

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type SchemeName string

const (
	SchemeHTTPS   SchemeName = "https"
	SchemeHTTP    SchemeName = "http"
	SchemeSocks5  SchemeName = "socks5"
	SchemeSocks5H SchemeName = "socks5h"
)

type HostName string

const (
	HostAPIGitHub     HostName = "api.github.com"
	HostGitHub        HostName = "github.com"
	HostObjectsGH     HostName = "objects.githubusercontent.com"
	HostReleaseAssets HostName = "release-assets.githubusercontent.com"
	HostGHReleases    HostName = "github-releases.githubusercontent.com"
	HostLoopIP        HostName = "127.0.0.1"
	HostLocalhost     HostName = "localhost"
	HostLoopV6        HostName = "::1"
)

func isLoopbackBase(rawBase string) bool {
	u, err := url.Parse(strings.TrimSpace(rawBase))
	if err != nil || u.Host == "" {
		return false
	}
	var (
		scheme = strings.ToLower(u.Scheme)
		host   = strings.ToLower(u.Hostname())
	)
	if scheme != string(SchemeHTTP) && scheme != string(SchemeHTTPS) {
		return false
	}
	return host == string(HostLoopIP) || host == string(HostLocalhost)
}

func isAllowedHost(host string) bool {
	switch HostName(host) {
	case HostAPIGitHub, HostGitHub, HostObjectsGH, HostReleaseAssets, HostGHReleases:
		return true
	default:
		return false
	}
}

func validateURL(u *url.URL, allowLoopback bool) error {
	if u == nil || u.Host == "" {
		return errors.New(string(ErrBadHost))
	}
	var (
		scheme = strings.ToLower(u.Scheme)
		host   = strings.ToLower(u.Hostname())
	)
	if allowLoopback && (host == string(HostLoopIP) || host == string(HostLocalhost)) {
		if scheme == string(SchemeHTTP) || scheme == string(SchemeHTTPS) {
			return nil
		}
		return errors.New(string(ErrBadHost))
	}
	if scheme != string(SchemeHTTPS) || !isAllowedHost(host) {
		return errors.New(string(ErrBadHost))
	}
	return nil
}

func newHTTPClient(timeout time.Duration, allowLoopback bool, userAgent string, rawProxy string) *http.Client {
	var (
		tr = &http.Transport{
			Proxy:               newProxyFn(rawProxy),
			IdleConnTimeout:     time.Duration(IdleTimeout),
			TLSHandshakeTimeout: time.Duration(TLSTimeout),
		}
	)
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= int(MaxRedirects) {
				return errors.New(string(ErrBadHost))
			}
			if err := validateURL(req.URL, allowLoopback); err != nil {
				return err
			}
			var (
				clean = make(http.Header)
			)
			clean.Set(string(HeaderUserAgent), userAgent)
			if len(via) > 0 {
				var (
					prev = via[len(via)-1]
				)
				if acc := prev.Header.Get(string(HeaderAccept)); acc != "" {
					clean.Set(string(HeaderAccept), acc)
				}
				if strings.EqualFold(prev.URL.Host, req.URL.Host) {
					if etag := prev.Header.Get(string(HeaderIfNoneMatch)); etag != "" {
						clean.Set(string(HeaderIfNoneMatch), etag)
					}
				}
			}
			req.Header = clean
			return nil
		},
	}
}

func newCleanReq(
	ctx context.Context,
	rawURL string,
	userAgent string,
	etag string,
	acceptJSON bool,
	allowLoopback bool,
) (*http.Request, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, errors.New(string(ErrBadHost))
	}
	if err := validateURL(parsed, allowLoopback); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header = make(http.Header)
	req.Header.Set(string(HeaderUserAgent), userAgent)
	if acceptJSON {
		req.Header.Set(string(HeaderAccept), string(AcceptGitHub))
	}
	if etag != "" {
		req.Header.Set(string(HeaderIfNoneMatch), etag)
	}
	return req, nil
}
