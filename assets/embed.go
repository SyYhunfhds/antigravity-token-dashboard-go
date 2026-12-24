package assets

import (
	"embed"
	"io/fs"
)

//go:embed all:dashboard
var dashboardRaw embed.FS

//go:embed config/*
var configRaw embed.FS

// DashboardFS returns the embedded dashboard/ static web files rooted at dashboard/.
func DashboardFS() fs.FS {
	sub, err := fs.Sub(dashboardRaw, "dashboard")
	if err != nil {
		panic(err)
	}
	return sub
}

// ConfigFS returns the embedded config/ files rooted at config/.
func ConfigFS() fs.FS {
	sub, err := fs.Sub(configRaw, "config")
	if err != nil {
		panic(err)
	}
	return sub
}

// ReadConfigFile reads a file from the embedded config/ directory.
func ReadConfigFile(name string) ([]byte, error) {
	return configRaw.ReadFile("config/" + name)
}

// ReadDashboardFile reads a file from the embedded dashboard/ directory.
func ReadDashboardFile(name string) ([]byte, error) {
	return dashboardRaw.ReadFile("dashboard/" + name)
}
