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
	"sync/atomic"
	"time"

	"antigravity-token-dashboard-go/assets"
	"antigravity-token-dashboard-go/internal/config"
	"antigravity-token-dashboard-go/internal/controller/dashboard"
	"antigravity-token-dashboard-go/internal/syncer"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/samber/do/v2"
)

type htmlTag string

const (
	themeMarker htmlTag = `<meta name="dashboard-local-theme" content="">`
)

type assetKey string

const (
	assetDataJS    assetKey = "data.js"
	assetMetaJS    assetKey = "meta.js"
	assetTurnsJS   assetKey = "turns.js"
	assetDataJSON  assetKey = "data.json"
	assetMetaJSON  assetKey = "meta.json"
	assetTurnsJSON assetKey = "turns.json"
)

type httpHdr string

const (
	hdrCacheControl   httpHdr = "Cache-Control"
	hdrContentType    httpHdr = "Content-Type"
	hdrContentEnc     httpHdr = "Content-Encoding"
	hdrAcceptEnc      httpHdr = "Accept-Encoding"
	hdrETag           httpHdr = "ETag"
	hdrIfNoneMatch    httpHdr = "If-None-Match"
	hdrVary           httpHdr = "Vary"
)

type hdrVal string

const (
	valNoStore   hdrVal = "no-store"
	valNoCache   hdrVal = "no-cache"
	valGzip      hdrVal = "gzip"
	valStar      hdrVal = "*"
	valWeakPref  hdrVal = "W/"
	valMimeJS    hdrVal = "application/javascript; charset=utf-8"
	valMimeJSON  hdrVal = "application/json; charset=utf-8"
	valMimeHTML  hdrVal = "text/html; charset=utf-8"
)

// Server wraps the GoFrame v2 HTTP server with embedded static assets and dashboard APIs.
type Server struct {
	gfServer       *ghttp.Server
	cfg            *config.AppConfig
	log            *glog.Logger
	themePath      string
	sched          *syncer.Scheduler
	ctrl           *dashboard.ControllerV1
	dashFS         fs.FS
	lastActiveUnix atomic.Int64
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
	var (
		s = g.Server("antigravity-dashboard-go")
	)
	{
		s.SetAddr(fmt.Sprintf("127.0.0.1:%d", cfg.Port))
		s.SetLogger(log)
		s.SetAccessLogEnabled(false)
		s.SetErrorLogEnabled(true)
		s.SetDumpRouterMap(false)
	}

	var (
		srv = &Server{
			gfServer:  s,
			cfg:       cfg,
			log:       log,
			themePath: filepath.Join(cfg.StateDir, "theme.txt"),
			sched:     sched,
			ctrl:      ctrl,
			dashFS:    assets.DashboardFS(),
		}
	)
	srv.lastActiveUnix.Store(time.Now().Unix())
	srv.registerRoutes()
	return srv
}

func (srv *Server) touchActive() {
	srv.lastActiveUnix.Store(time.Now().Unix())
	if srv.sched != nil {
		srv.sched.TouchActive()
	}
}

func (srv *Server) registerRoutes() {
	var (
		s = srv.gfServer
	)

	// Global middleware: Cache-Control: no-store
	s.Use(func(r *ghttp.Request) {
		r.Response.Header().Set(string(hdrCacheControl), string(valNoStore))
		r.Middleware.Next()
	})

	// Dashboard control APIs under /__dashboard bound via gf gen ctrl
	s.Group("/__dashboard", func(group *ghttp.RouterGroup) {
		group.Middleware(srv.activityMiddleware, srv.rawJSONResponseMiddleware)
		group.Bind(srv.ctrl)
	})

	// Dynamic telemetry JS/JSON endpoints with ETag/304 & transparent gzip
	{
		s.BindHandler("GET:/data.js", srv.handleLiveAsset(assetDataJS, valMimeJS))
		s.BindHandler("GET:/meta.js", srv.handleLiveAsset(assetMetaJS, valMimeJS))
		s.BindHandler("GET:/turns.js", srv.handleLiveAsset(assetTurnsJS, valMimeJS))
		s.BindHandler("GET:/data.json", srv.handleLiveAsset(assetDataJSON, valMimeJSON))
		s.BindHandler("GET:/meta.json", srv.handleLiveAsset(assetMetaJSON, valMimeJSON))
		s.BindHandler("GET:/turns.json", srv.handleLiveAsset(assetTurnsJSON, valMimeJSON))
	}

	// Embedded index.html with theme meta injection
	{
		s.BindHandler("GET:/", srv.handleIndex)
		s.BindHandler("GET:/index.html", srv.handleIndex)
	}

	// Embedded static files and SPA fallback
	s.BindHandler("GET:/*filepath", srv.handleEmbeddedStatic)
}

func (srv *Server) activityMiddleware(r *ghttp.Request) {
	srv.touchActive()
	r.Middleware.Next()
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
	var (
		res = r.GetHandlerResponse()
	)
	if res == nil {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		r.Response.WriteStatus(http.StatusInternalServerError)
		return
	}
	{
		r.Response.Header().Set(string(hdrContentType), string(valMimeJSON))
		r.Response.WriteHeader(http.StatusOK)
		r.Response.Write(raw)
	}
}

func (srv *Server) Start() error {
	return srv.gfServer.Start()
}

func (srv *Server) Shutdown() error {
	return srv.gfServer.Shutdown()
}

func (srv *Server) handleIndex(r *ghttp.Request) {
	var (
		demo = r.GetQuery("demo").String()
	)
	if demo != "1" && demo != "true" {
		srv.sched.Request(false)
	}
	page, err := assets.ReadDashboardFile("index.html")
	if err != nil {
		r.Response.WriteStatus(http.StatusInternalServerError)
		return
	}
	var (
		theme = "unset"
	)
	if raw, err := os.ReadFile(srv.themePath); err == nil {
		var (
			t = strings.TrimSpace(string(raw))
		)
		if t == "light" || t == "dark" {
			theme = t
		}
	}
	var (
		injected = fmt.Sprintf(`<meta name="dashboard-local-theme" content="%s">`, theme)
	)
	page = bytes.Replace(page, []byte(themeMarker), []byte(injected), 1)
	{
		r.Response.Header().Set(string(hdrContentType), string(valMimeHTML))
		r.Response.WriteHeader(http.StatusOK)
		r.Response.Write(page)
	}
}

func acceptsGzip(r *ghttp.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get(string(hdrAcceptEnc))), string(valGzip))
}

func etagMatches(headerVal, etag string) bool {
	if headerVal == "" || etag == "" {
		return false
	}
	for _, part := range strings.Split(headerVal, ",") {
		var (
			tag = strings.TrimSpace(part)
		)
		if tag == string(valStar) || tag == etag || strings.TrimPrefix(tag, string(valWeakPref)) == etag {
			return true
		}
	}
	return false
}

func (srv *Server) handleLiveAsset(name assetKey, contentType hdrVal) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
		if name == assetMetaJSON {
			srv.touchActive()
		}
		var (
			latest = srv.sched.Latest()
		)
		if latest == nil {
			r.Response.WriteStatus(http.StatusServiceUnavailable)
			return
		}

		var (
			etag = fmt.Sprintf("\"%s-%s\"", string(name), latest.ETag)
		)
		{
			r.Response.Header().Set(string(hdrCacheControl), string(valNoCache))
			r.Response.Header().Set(string(hdrETag), etag)
			r.Response.Header().Set(string(hdrVary), string(hdrAcceptEnc))
		}
		if etagMatches(r.Header.Get(string(hdrIfNoneMatch)), etag) {
			r.Response.WriteHeader(http.StatusNotModified)
			return
		}

		if acceptsGzip(r) {
			{
				r.Response.Header().Set(string(hdrContentType), string(contentType))
				r.Response.Header().Set(string(hdrContentEnc), string(valGzip))
				r.Response.WriteHeader(http.StatusOK)
			}
			var (
				rawW = r.Response.RawWriter()
			)
			switch name {
			case assetDataJSON:
				_, _ = rawW.Write(latest.DataJSONGzip)
			case assetTurnsJSON:
				_, _ = rawW.Write(latest.TurnsJSONGzip)
			case assetMetaJSON:
				_, _ = rawW.Write(latest.MetaJSONGzip)
			case assetDataJS:
				_ = latest.WriteDataJSGzip(rawW)
			case assetTurnsJS:
				_ = latest.WriteTurnsJSGzip(rawW)
			case assetMetaJS:
				_ = latest.WriteMetaJSGzip(rawW)
			}
			return
		}

		var (
			data []byte
			err  error
		)
		switch name {
		case assetDataJS:
			data, err = latest.DataJSBytes()
		case assetMetaJS:
			data, err = latest.MetaJSBytes()
		case assetTurnsJS:
			data, err = latest.TurnsJSBytes()
		case assetDataJSON:
			data, err = latest.DataJSON()
		case assetMetaJSON:
			data, err = latest.MetaJSON()
		case assetTurnsJSON:
			data, err = latest.TurnsJSON()
		}
		if err != nil {
			r.Response.WriteStatus(http.StatusInternalServerError)
			return
		}
		{
			r.Response.Header().Set(string(hdrContentType), string(contentType))
			r.Response.WriteHeader(http.StatusOK)
			r.Response.Write(data)
		}
	}
}

func (srv *Server) handleEmbeddedStatic(r *ghttp.Request) {
	var (
		clean = path.Clean("/" + r.URL.Path)
		rel   = strings.TrimPrefix(clean, "/")
	)
	if rel == "" {
		srv.handleIndex(r)
		return
	}
	var (
		ext = strings.ToLower(path.Ext(rel))
	)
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
	var (
		ct = mime.TypeByExtension(ext)
	)
	switch ext {
	case ".svg":
		ct = "image/svg+xml"
	case ".js":
		ct = string(valMimeJS)
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".ico":
		ct = "image/x-icon"
	case ".png":
		ct = "image/png"
	case ".html":
		ct = string(valMimeHTML)
	case ".json":
		ct = string(valMimeJSON)
	case ".woff":
		ct = "font/woff"
	case ".woff2":
		ct = "font/woff2"
	case ".webp":
		ct = "image/webp"
	}
	if ct != "" {
		r.Response.Header().Set(string(hdrContentType), ct)
	}
	{
		r.Response.WriteHeader(http.StatusOK)
		r.Response.Write(data)
	}
}
