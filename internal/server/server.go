package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"antigravity-token-dashboard-go/assets"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/controller/dashboard"
	"antigravity-token-dashboard-go/internal/syncer"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

const (
	themeMarker = `<meta name="dashboard-local-theme" content="">`
)

// Server wraps the GoFrame v2 HTTP server with embedded static assets and dashboard APIs.
type Server struct {
	gfServer  *ghttp.Server
	cfg       *config.AppConfig
	log       *glog.Logger
	themePath string
	sched     *syncer.Scheduler
	ctrl      *dashboard.ControllerV1
	dashFS    fs.FS
}

// NewServerWithInjector constructs the HTTP Server via samber/do.
func NewServerWithInjector(i do.Injector) (*Server, error) {
	cfg, err := do.Invoke[*config.AppConfig](i)
	if err != nil {
		return nil, err
	}
	log, err := do.Invoke[*glog.Logger](i)
	if err != nil {
		return nil, err
	}
	sched, err := do.Invoke[*syncer.Scheduler](i)
	if err != nil {
		return nil, err
	}
	ctrl, err := do.Invoke[*dashboard.ControllerV1](i)
	if err != nil {
		return nil, err
	}
	return New(cfg, log, sched, ctrl), nil
}

// Package registers Server into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewServerWithInjector),
)

func New(
	cfg *config.AppConfig,
	log *glog.Logger,
	sched *syncer.Scheduler,
	ctrl *dashboard.ControllerV1,
) *Server {
	s := g.Server("antigravity-dashboard-go")
	s.SetAddr(fmt.Sprintf("127.0.0.1:%d", cfg.Port))
	s.SetLogger(log)
	s.SetAccessLogEnabled(false)
	s.SetErrorLogEnabled(true)
	s.SetDumpRouterMap(false)

	srv := &Server{
		gfServer:  s,
		cfg:       cfg,
		log:       log,
		themePath: filepath.Join(cfg.StateDir, "theme.txt"),
		sched:     sched,
		ctrl:      ctrl,
		dashFS:    assets.DashboardFS(),
	}
	srv.registerRoutes()
	return srv
}

func (srv *Server) registerRoutes() {
	s := srv.gfServer

	// Global middleware: Cache-Control: no-store
	s.Use(func(r *ghttp.Request) {
		r.Response.Header().Set("Cache-Control", "no-store")
		r.Middleware.Next()
	})

	// Dashboard control APIs under /__dashboard bound via gf gen ctrl
	s.Group("/__dashboard", func(group *ghttp.RouterGroup) {
		group.Middleware(srv.rawJSONResponseMiddleware)
		group.Bind(srv.ctrl)
	})

	// Dynamic telemetry JS/JSON endpoints
	s.BindHandler("GET:/data.js", srv.handleLiveAsset("data.js", "application/javascript; charset=utf-8"))
	s.BindHandler("GET:/meta.js", srv.handleLiveAsset("meta.js", "application/javascript; charset=utf-8"))
	s.BindHandler("GET:/turns.js", srv.handleLiveAsset("turns.js", "application/javascript; charset=utf-8"))
	s.BindHandler("GET:/data.json", srv.handleLiveAsset("data.json", "application/json; charset=utf-8"))
	s.BindHandler("GET:/meta.json", srv.handleLiveAsset("meta.json", "application/json; charset=utf-8"))
	s.BindHandler("GET:/turns.json", srv.handleLiveAsset("turns.json", "application/json; charset=utf-8"))

	// Embedded index.html with theme meta injection
	s.BindHandler("GET:/", srv.handleIndex)
	s.BindHandler("GET:/index.html", srv.handleIndex)

	// Embedded static files and SPA fallback
	s.BindHandler("GET:/*filepath", srv.handleEmbeddedStatic)
}

func (srv *Server) rawJSONResponseMiddleware(r *ghttp.Request) {
	r.Middleware.Next()
	if r.Response.BufferLength() > 0 {
		return
	}
	if r.Response.Status != 0 && r.Response.Status != http.StatusOK {
		return
	}
	if err := r.GetError(); err != nil {
		r.Response.WriteStatus(http.StatusBadRequest)
		return
	}
	res := r.GetHandlerResponse()
	if res == nil {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		r.Response.WriteStatus(http.StatusInternalServerError)
		return
	}
	r.Response.Header().Set("Content-Type", "application/json; charset=utf-8")
	r.Response.WriteHeader(http.StatusOK)
	r.Response.Write(raw)
}

func (srv *Server) Start() error {
	return srv.gfServer.Start()
}

func (srv *Server) Shutdown() error {
	return srv.gfServer.Shutdown()
}

func (srv *Server) handleIndex(r *ghttp.Request) {
	demo := r.GetQuery("demo").String()
	if demo != "1" && demo != "true" {
		srv.sched.Request(false)
	}
	page, err := assets.ReadDashboardFile("index.html")
	if err != nil {
		r.Response.WriteStatus(http.StatusInternalServerError)
		return
	}
	theme := "unset"
	if raw, err := os.ReadFile(srv.themePath); err == nil {
		t := strings.TrimSpace(string(raw))
		if t == "light" || t == "dark" {
			theme = t
		}
	}
	injected := fmt.Sprintf(`<meta name="dashboard-local-theme" content="%s">`, theme)
	page = bytes.Replace(page, []byte(themeMarker), []byte(injected), 1)
	r.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
	r.Response.WriteHeader(http.StatusOK)
	r.Response.Write(page)
}

func (srv *Server) handleLiveAsset(name, contentType string) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
		latest := srv.sched.Latest()
		if latest == nil {
			r.Response.WriteStatus(http.StatusServiceUnavailable)
			return
		}
		var data []byte
		switch name {
		case "data.js":
			data = latest.DataJS
		case "meta.js":
			data = latest.MetaJS
		case "turns.js":
			data = latest.TurnsJS
		case "data.json":
			data = latest.DataJSON
		case "meta.json":
			data = latest.MetaJSON
		case "turns.json":
			data = latest.TurnsJSON
		}
		r.Response.Header().Set("Content-Type", contentType)
		r.Response.WriteHeader(http.StatusOK)
		r.Response.Write(data)
	}
}

func (srv *Server) handleEmbeddedStatic(r *ghttp.Request) {
	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		srv.handleIndex(r)
		return
	}
	ext := strings.ToLower(path.Ext(rel))
	if ext == "" {
		// SPA client-side route fallback (e.g., /sessions, /calls, /team)
		srv.handleIndex(r)
		return
	}
	switch ext {
	case ".html", ".js", ".css", ".ico", ".png", ".svg", ".woff", ".woff2", ".webp", ".json", ".map":
	default:
		r.Response.WriteStatus(http.StatusNotFound)
		return
	}

	data, err := fs.ReadFile(srv.dashFS, rel)
	if err != nil {
		r.Response.WriteStatus(http.StatusNotFound)
		return
	}
	ct := mime.TypeByExtension(ext)
	switch ext {
	case ".svg":
		ct = "image/svg+xml"
	case ".js":
		ct = "application/javascript; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".ico":
		ct = "image/x-icon"
	case ".png":
		ct = "image/png"
	case ".html":
		ct = "text/html; charset=utf-8"
	case ".json":
		ct = "application/json; charset=utf-8"
	case ".woff":
		ct = "font/woff"
	case ".woff2":
		ct = "font/woff2"
	case ".webp":
		ct = "image/webp"
	}
	if ct != "" {
		r.Response.Header().Set("Content-Type", ct)
	}
	r.Response.WriteHeader(http.StatusOK)
	r.Response.Write(data)
}
