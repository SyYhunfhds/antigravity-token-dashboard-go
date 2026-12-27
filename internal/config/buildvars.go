package config

import (
	"encoding/base64"
	"strings"
)

type FlagText string

const (
	FlagTrue  FlagText = "true"
	FlagFalse FlagText = "false"
)

type VersionText string

const (
	DevVersion VersionText = "dev"
)

// Compile-time override hooks populated exclusively via `-ldflags -X`.
// Always empty in open-source builds; never hardcode private URLs or certificates here.
var (
	AppVersion       = string(DevVersion)
	BuiltTeamURL     = ""
	BuiltTeamEnabled = ""
	BuiltCABase64    = ""
	BuiltTeamGroup   = ""
)

// HasBakedPrivateConfig reports whether private team settings were baked at compile time.
// Never exposes the underlying values.
func HasBakedPrivateConfig() bool {
	return strings.TrimSpace(BuiltTeamURL) != "" || strings.TrimSpace(BuiltCABase64) != ""
}

// BuiltCAPEM decodes the optional compile-time base64 CA certificate PEM.
func BuiltCAPEM() ([]byte, bool) {
	var (
		raw = strings.TrimSpace(BuiltCABase64)
	)
	if raw == "" {
		return nil, false
	}
	pemBytes, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(pemBytes) == 0 {
		return nil, false
	}
	return pemBytes, true
}

func applyBuilt(s *DashboardSettings) {
	var (
		url = strings.TrimRight(strings.TrimSpace(BuiltTeamURL), "/")
		en  = FlagText(strings.ToLower(strings.TrimSpace(BuiltTeamEnabled)))
	)
	if url != "" {
		s.Telemetry.TeamURL = url
		if en != FlagFalse {
			s.Telemetry.TeamEnabled = true
		}
	}
	if en == FlagTrue {
		s.Telemetry.TeamEnabled = true
	}
}
