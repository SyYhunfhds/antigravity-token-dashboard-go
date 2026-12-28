//go:build !windows

package updater

import (
	"net/http"
	"net/url"
)

func sysProxy(_ *http.Request) (*url.URL, bool) {
	return nil, false
}
