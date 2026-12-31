package config

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"antigravity-token-dashboard-go/internal/telemetry"
	"github.com/creasty/defaults"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gcfg"
	"github.com/samber/do/v2"
	"go.yaml.in/yaml/v3"
)

const DefaultPort = 18765

type ServerSettings struct {
	Port            int    `yaml:"port" json:"port" default:"18765"`
	IntervalSeconds int    `yaml:"interval_seconds" json:"interval_seconds" default:"60"`
	AntigravityDir  string `yaml:"antigravity_dir" json:"antigravity_dir" default:""`
	Headless        bool   `yaml:"headless" json:"headless" default:"false"`
}

type LoggerSettings struct {
	Path                 string `yaml:"path" json:"path" default:""`
	RotateSizeMB         int    `yaml:"rotate_size_mb" json:"rotate_size_mb" default:"10"`
	RotateExpireDays     int    `yaml:"rotate_expire_days" json:"rotate_expire_days" default:"7"`
	RotateBackupCompress int    `yaml:"rotate_backup_compress" json:"rotate_backup_compress" default:"9"`
}

type UpdateLimit int

const (
	MinUpdateIntervalMinutes UpdateLimit = 15
)

type RepoRule string

const (
	RepoPattern RepoRule = `^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`
)

type ProxyScheme string

const (
	ProxyHTTP    ProxyScheme = "http"
	ProxyHTTPS   ProxyScheme = "https"
	ProxySocks5  ProxyScheme = "socks5"
	ProxySocks5H ProxyScheme = "socks5h"
)

var repoRegexp = regexp.MustCompile(string(RepoPattern))

func validProxy(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return false
	}
	switch ProxyScheme(strings.ToLower(u.Scheme)) {
	case ProxyHTTP, ProxyHTTPS, ProxySocks5, ProxySocks5H:
		return true
	default:
		return false
	}
}

type TelemetrySettings struct {
	TeamEnabled bool   `yaml:"team_enabled" json:"team_enabled" default:"false"`
	TeamURL     string `yaml:"team_url" json:"team_url" default:""`
	CAFile      string `yaml:"ca_file" json:"ca_file" default:""`
}

type UpdateSettings struct {
	Enabled              bool   `yaml:"enabled" json:"enabled" default:"true"`
	Repo                 string `yaml:"repo" json:"repo" default:"SyYhunfhds/antigravity-token-dashboard-go"`
	CheckIntervalMinutes int    `yaml:"check_interval_minutes" json:"check_interval_minutes" default:"360"`
	APIBase              string `yaml:"api_base" json:"api_base" default:"https://api.github.com"`
	Proxy                string `yaml:"proxy" json:"proxy" default:""`
}

type DashboardSettings struct {
	Server    ServerSettings    `yaml:"server" json:"server"`
	Logger    LoggerSettings    `yaml:"logger" json:"logger"`
	Telemetry TelemetrySettings `yaml:"telemetry" json:"telemetry"`
	Update    UpdateSettings    `yaml:"update" json:"update"`
}

// DefaultSettings populates a fresh DashboardSettings via creasty/defaults,
// overlaid with optional compile-time `-ldflags -X` hooks when present.
func DefaultSettings() DashboardSettings {
	var (
		s DashboardSettings
	)
	{
		_ = defaults.Set(&s)
		applyBuilt(&s)
	}
	return s
}

// LoadFromGCfg loads DashboardSettings using creasty/defaults overlaid with GoFrame gcfg YAML if available.
// Starting with zero config files is completely valid and returns the defaulted settings without error.
func LoadFromGCfg(ctx context.Context) (DashboardSettings, string, bool) {
	settings := DefaultSettings()
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	targetPath := filepath.Join(cwd, "config.yaml")

	cfg := g.Cfg()
	if cfg == nil || !cfg.Available(ctx) {
		return settings, targetPath, false
	}

	var filePath string
	if af, ok := cfg.GetAdapter().(*gcfg.AdapterFile); ok {
		if fp, err := af.GetFilePath(); err == nil && fp != "" {
			filePath = fp
		}
	}

	if filePath != "" {
		targetPath = filePath
		if raw, err := os.ReadFile(filePath); err == nil && len(raw) > 0 {
			var doc struct {
				Dashboard yaml.Node `yaml:"dashboard"`
				Server    yaml.Node `yaml:"server"`
				Logger    yaml.Node `yaml:"logger"`
				Telemetry yaml.Node `yaml:"telemetry"`
				Update    yaml.Node `yaml:"update"`
			}
			if yaml.Unmarshal(raw, &doc) == nil {
				if doc.Dashboard.Kind == yaml.MappingNode {
					_ = doc.Dashboard.Decode(&settings)
				} else {
					if doc.Server.Kind == yaml.MappingNode {
						_ = doc.Server.Decode(&settings.Server)
					}
					if doc.Logger.Kind == yaml.MappingNode {
						_ = doc.Logger.Decode(&settings.Logger)
					}
					if doc.Telemetry.Kind == yaml.MappingNode {
						_ = doc.Telemetry.Decode(&settings.Telemetry)
					}
					if doc.Update.Kind == yaml.MappingNode {
						_ = doc.Update.Decode(&settings.Update)
					}
				}
			}
		}
		return settings, targetPath, true
	}

	return settings, targetPath, false
}

// AppConfig holds runtime configuration resolved from creasty/defaults, GoFrame gcfg YAML, and explicit CLI flags.
type AppConfig struct {
	Port           int
	PreferredPort  int
	ListeningPort  int
	Headless       bool
	Interval       time.Duration
	Once           bool
	NoOpen         bool
	AntigravityDir string
	ExtraDirs      []string
	OutputDir      string
	StateDir       string
	TeamURL        string
	TeamCAPath     string
	DisableTeam    bool
	ConfigPath     string
	ConfigExists   bool
	Settings       DashboardSettings
	OnStop         func()
}

// EffectiveAntigravityDir returns the configured AntigravityDir or falls back to ~/.gemini/antigravity.
func EffectiveAntigravityDir(configured string) string {
	s := strings.TrimSpace(configured)
	if s != "" {
		return s
	}
	return telemetry.DefaultAntigravityDir()
}

// DefaultAppConfig returns an AppConfig populated from creasty/defaults and GoFrame gcfg.
func DefaultAppConfig() *AppConfig {
	home, _ := os.UserHomeDir()
	settings, cfgPath, cfgExists := LoadFromGCfg(context.Background())
	return &AppConfig{
		Port:           settings.Server.Port,
		PreferredPort:  settings.Server.Port,
		Headless:       settings.Server.Headless,
		Interval:       time.Duration(settings.Server.IntervalSeconds) * time.Second,
		AntigravityDir: EffectiveAntigravityDir(settings.Server.AntigravityDir),
		StateDir:       filepath.Join(home, ".antigravity-token-dashboard"),
		TeamURL:        settings.Telemetry.TeamURL,
		TeamCAPath:     settings.Telemetry.CAFile,
		DisableTeam:    !settings.Telemetry.TeamEnabled,
		ConfigPath:     cfgPath,
		ConfigExists:   cfgExists,
		Settings:       settings,
	}
}

// NewAppConfigWithInjector provides a default AppConfig via samber/do.
func NewAppConfigWithInjector(i do.Injector) (*AppConfig, error) {
	return DefaultAppConfig(), nil
}

// Manager provides thread-safe read/validate/save access to DashboardSettings backed by GoFrame YAML config.
type Manager struct {
	mu            sync.RWMutex
	appCfg        *AppConfig
	settings      DashboardSettings
	defaults      DashboardSettings
	configPath    string
	configExists  bool
	listeningPort int
}

// NewManagerWithInjector creates a config Manager from AppConfig via samber/do.
func NewManagerWithInjector(i do.Injector) (*Manager, error) {
	cfg, err := do.Invoke[*AppConfig](i)
	if err != nil {
		return nil, err
	}
	return &Manager{
		appCfg:        cfg,
		settings:      cfg.Settings,
		defaults:      DefaultSettings(),
		configPath:    cfg.ConfigPath,
		configExists:  cfg.ConfigExists,
		listeningPort: cfg.ListeningPort,
	}, nil
}

// Package registers AppConfig and Manager into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewAppConfigWithInjector),
	do.Lazy(NewManagerWithInjector),
)

func (m *Manager) Settings() DashboardSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.settings
}

func (m *Manager) Defaults() DashboardSettings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.defaults
}

func (m *Manager) ConfigPath() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configPath
}

func (m *Manager) ConfigExists() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configExists
}

func (m *Manager) SetListeningPort(port int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeningPort = port
	if m.appCfg != nil {
		m.appCfg.ListeningPort = port
	}
}

func (m *Manager) RestartRequired() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.listeningPort > 0 && m.settings.Server.Port != m.listeningPort
}

// Validate checks all user-supplied settings constraints.
func (m *Manager) Validate(s DashboardSettings) error {
	if s.Server.Port < 1 || s.Server.Port > 65535 {
		return fmt.Errorf("server.port 必须在 1 到 65535 之间")
	}
	if s.Server.IntervalSeconds < 5 {
		return fmt.Errorf("server.interval_seconds 不能小于 5 秒")
	}
	if s.Logger.RotateSizeMB < 1 {
		return fmt.Errorf("logger.rotate_size_mb 不能小于 1 MB")
	}
	if s.Logger.RotateExpireDays < 1 {
		return fmt.Errorf("logger.rotate_expire_days 不能小于 1 天")
	}
	if s.Logger.RotateBackupCompress < 0 || s.Logger.RotateBackupCompress > 9 {
		return fmt.Errorf("logger.rotate_backup_compress 必须在 0 到 9 之间")
	}
	teamURL := strings.TrimSpace(s.Telemetry.TeamURL)
	if teamURL != "" {
		u, err := url.Parse(teamURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("telemetry.team_url 必须是有效的 http:// 或 https:// 地址")
		}
	}
	caFile := strings.TrimSpace(s.Telemetry.CAFile)
	if caFile != "" {
		if _, err := os.ReadFile(caFile); err != nil {
			return fmt.Errorf("telemetry.ca_file 无法读取：%v", err)
		}
	}
	var (
		repo    = strings.TrimSpace(s.Update.Repo)
		apiBase = strings.TrimSpace(s.Update.APIBase)
		proxy   = strings.TrimSpace(s.Update.Proxy)
	)
	if !repoRegexp.MatchString(repo) {
		return fmt.Errorf("update.repo 必须符合 owner/repo 格式")
	}
	if s.Update.CheckIntervalMinutes < int(MinUpdateIntervalMinutes) {
		return fmt.Errorf("update.check_interval_minutes 不能小于 %d 分钟", int(MinUpdateIntervalMinutes))
	}
	if apiBase != "" {
		u, err := url.Parse(apiBase)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("update.api_base 必须是有效的 http:// 或 https:// 地址")
		}
	}
	if proxy != "" && !validProxy(proxy) {
		return fmt.Errorf("update.proxy 必须是有效的 http://、https://、socks5:// 或 socks5h:// 地址")
	}
	return nil
}

// Save atomically persists DashboardSettings under the top-level `dashboard:` YAML key,
// preserving any unrelated top-level keys already present in the config file.
func (m *Manager) Save(s DashboardSettings) error {
	{
		s.Server.AntigravityDir = strings.TrimSpace(s.Server.AntigravityDir)
		s.Logger.Path = strings.TrimSpace(s.Logger.Path)
		s.Telemetry.TeamURL = strings.TrimRight(strings.TrimSpace(s.Telemetry.TeamURL), "/")
		s.Telemetry.CAFile = strings.TrimSpace(s.Telemetry.CAFile)
		s.Update.Repo = strings.TrimSpace(s.Update.Repo)
		s.Update.APIBase = strings.TrimRight(strings.TrimSpace(s.Update.APIBase), "/")
		s.Update.Proxy = strings.TrimSpace(s.Update.Proxy)
	}
	if s.Update.APIBase == "" {
		s.Update.APIBase = m.defaults.Update.APIBase
	}

	if err := m.Validate(s); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	root := make(map[string]any)
	if raw, err := os.ReadFile(m.configPath); err == nil && len(raw) > 0 {
		_ = yaml.Unmarshal(raw, &root)
	}
	root["dashboard"] = s

	out, err := yaml.Marshal(root)
	if err != nil {
		return fmt.Errorf("序列化 YAML 配置失败：%w", err)
	}

	if err := os.MkdirAll(filepath.Dir(m.configPath), 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败：%w", err)
	}
	tmp := m.configPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return fmt.Errorf("写入临时配置文件失败：%w", err)
	}
	if err := os.Rename(tmp, m.configPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("保存配置文件失败：%w", err)
	}

	m.settings = s
	m.configExists = true
	if m.appCfg != nil {
		m.appCfg.Settings = s
		m.appCfg.ConfigExists = true
		m.appCfg.PreferredPort = s.Server.Port
		m.appCfg.Headless = s.Server.Headless
		m.appCfg.Interval = time.Duration(s.Server.IntervalSeconds) * time.Second
		m.appCfg.AntigravityDir = EffectiveAntigravityDir(s.Server.AntigravityDir)
		m.appCfg.TeamURL = s.Telemetry.TeamURL
		m.appCfg.TeamCAPath = s.Telemetry.CAFile
		m.appCfg.DisableTeam = !s.Telemetry.TeamEnabled
	}
	return nil
}
