package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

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

type compressCap int

const (
	minGzipBytes  compressCap = 1024
	maxPoolBufCap compressCap = 4 * 1024 * 1024
)

var (
	gzipWriterPool = sync.Pool{
		New: func() any {
			w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
			return w
		},
	}
	gzipBufPool = sync.Pool{
		New: func() any {
			return new(bytes.Buffer)
		},
	}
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
	srv.registerRoutes()
	return srv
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
		group.Middleware(srv.rawJSONResponseMiddleware)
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

func writeGzipped(r *ghttp.Request, contentType hdrVal, raw []byte) {
	var (
		buf = gzipBufPool.Get().(*bytes.Buffer)
		gw  = gzipWriterPool.Get().(*gzip.Writer)
	)
	buf.Reset()
	gw.Reset(buf)
	_, writeErr := gw.Write(raw)
	closeErr := gw.Close()
	gzipWriterPool.Put(gw)

	if writeErr != nil || closeErr != nil {
		if buf.Cap() <= int(maxPoolBufCap) {
			gzipBufPool.Put(buf)
		}
		{
			r.Response.Header().Set(string(hdrContentType), string(contentType))
			r.Response.WriteHeader(http.StatusOK)
			r.Response.Write(raw)
		}
		return
	}

	var (
		compressed = make([]byte, buf.Len())
	)
	copy(compressed, buf.Bytes())
	if buf.Cap() <= int(maxPoolBufCap) {
		gzipBufPool.Put(buf)
	}
	{
		r.Response.Header().Set(string(hdrContentType), string(contentType))
		r.Response.Header().Set(string(hdrContentEnc), string(valGzip))
		r.Response.WriteHeader(http.StatusOK)
		r.Response.Write(compressed)
	}
}

func (srv *Server) handleLiveAsset(name assetKey, contentType hdrVal) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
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

		var (
			wantGzip = acceptsGzip(r)
		)
		if name == assetDataJSON {
			if wantGzip && len(latest.DataJSONGzip) > 0 {
				{
					r.Response.Header().Set(string(hdrContentType), string(contentType))
					r.Response.Header().Set(string(hdrContentEnc), string(valGzip))
					r.Response.WriteHeader(http.StatusOK)
					r.Response.Write(latest.DataJSONGzip)
				}
				return
			}
			raw, err := latest.DataJSON()
			if err != nil {
				r.Response.WriteStatus(http.StatusInternalServerError)
				return
			}
			{
				r.Response.Header().Set(string(hdrContentType), string(contentType))
				r.Response.WriteHeader(http.StatusOK)
				r.Response.Write(raw)
			}
			return
		}

		var (
			data []byte
		)
		switch name {
		case assetDataJS:
			data = latest.DataJS
		case assetMetaJS:
			data = latest.MetaJS
		case assetTurnsJS:
			data = latest.TurnsJS
		case assetMetaJSON:
			data = latest.MetaJSON()
		case assetTurnsJSON:
			data = latest.TurnsJSON()
		}

		if wantGzip && len(data) >= int(minGzipBytes) {
			writeGzipped(r, contentType, data)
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
