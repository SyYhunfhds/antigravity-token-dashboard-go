package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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

type srvConst string

const (
	srvPrefix   srvConst = "antigravity-dashboard-go"
	loopHost    srvConst = "127.0.0.1"
	tcpNet      srvConst = "tcp"
	httpScheme  srvConst = "http://"
	themeFile   srvConst = "theme.txt"
	readyErrMsg srvConst = "HTTP 服务端口监听就绪超时"
)

type portBound int

const (
	minPort portBound = 1
	maxPort portBound = 65535
)

type waitSpan time.Duration

const (
	dialTimeout  waitSpan = waitSpan(80 * time.Millisecond)
	readyWaitMax waitSpan = waitSpan(2 * time.Second)
	readyPollGap waitSpan = waitSpan(20 * time.Millisecond)
)

var (
	srvSeq atomic.Uint64
)

// StateFunc receives HTTP server running state and active port updates.
type StateFunc func(running bool, port int)

// Server wraps the GoFrame v2 HTTP server with hot start/stop lifecycle control.
type Server struct {
	mu             sync.Mutex
	gfServer       *ghttp.Server
	running        bool
	port           int
	onState        []StateFunc
	cfg            *config.AppConfig
	cfgMgr         *config.Manager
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
	cfgMgr, err := do.Invoke[*config.Manager](i)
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
	return New(cfg, cfgMgr, log, sched, ctrl), nil
}

// Package registers Server into a samber/do injector.
var Package = do.Package(
	do.Lazy(NewServerWithInjector),
)

func New(
	cfg *config.AppConfig,
	cfgMgr *config.Manager,
	log *glog.Logger,
	sched *syncer.Scheduler,
	ctrl *dashboard.ControllerV1,
) *Server {
	var (
		srv = &Server{
			cfg:       cfg,
			cfgMgr:    cfgMgr,
			log:       log,
			themePath: filepath.Join(cfg.StateDir, string(themeFile)),
			sched:     sched,
			ctrl:      ctrl,
			dashFS:    assets.DashboardFS(),
		}
	)
	srv.lastActiveUnix.Store(time.Now().Unix())
	return srv
}

// PickPort returns requested if free on 127.0.0.1, otherwise picks an available ephemeral port.
func PickPort(requested int) int {
	var (
		preferred = config.DefaultPort
	)
	if requested >= int(minPort) && requested <= int(maxPort) {
		preferred = requested
	}
	if ln, err := net.Listen(string(tcpNet), net.JoinHostPort(string(loopHost), strconv.Itoa(preferred))); err == nil {
		_ = ln.Close()
		return preferred
	}
	ln, err := net.Listen(string(tcpNet), net.JoinHostPort(string(loopHost), "0"))
	if err != nil {
		return preferred
	}
	var (
		p = ln.Addr().(*net.TCPAddr).Port
	)
	_ = ln.Close()
	return p
}

func waitReady(port int) bool {
	var (
		addr     = net.JoinHostPort(string(loopHost), strconv.Itoa(port))
		deadline = time.Now().Add(time.Duration(readyWaitMax))
	)
	for time.Now().Before(deadline) {
		if conn, err := net.DialTimeout(string(tcpNet), addr, time.Duration(dialTimeout)); err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(time.Duration(readyPollGap))
	}
	return false
}

func (srv *Server) touchActive() {
	srv.lastActiveUnix.Store(time.Now().Unix())
	if srv.sched != nil {
		srv.sched.TouchActive()
	}
}

func (srv *Server) registerRoutes(s *ghttp.Server) {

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

// OnState registers a callback invoked whenever the HTTP server starts or stops.
func (srv *Server) OnState(fn func(running bool, port int)) {
	if fn == nil {
		return
	}
	srv.mu.Lock()
	srv.onState = append(srv.onState, fn)
	srv.mu.Unlock()
}

// Running reports whether the HTTP server is currently listening.
func (srv *Server) Running() bool {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	return srv.running
}

// Port returns the currently active HTTP port, or 0 when stopped.
func (srv *Server) Port() int {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !srv.running {
		return 0
	}
	return srv.port
}

// URL returns the base HTTP URL (http://127.0.0.1:<port>), or empty string when stopped.
func (srv *Server) URL() string {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !srv.running || srv.port <= 0 {
		return ""
	}
	return fmt.Sprintf("%s%s:%d", string(httpScheme), string(loopHost), srv.port)
}

func (srv *Server) emitState(cbs []StateFunc, running bool, port int) {
	for _, cb := range cbs {
		cb(running, port)
	}
}

// Start starts a fresh GoFrame HTTP server instance on an available local port and waits until ready.
func (srv *Server) Start() (int, error) {
	srv.mu.Lock()
	if srv.running {
		var (
			p = srv.port
		)
		srv.mu.Unlock()
		return p, nil
	}

	var (
		preferred = srv.cfg.PreferredPort
	)
	if preferred <= 0 {
		preferred = srv.cfg.Port
	}
	var (
		port = PickPort(preferred)
		name = fmt.Sprintf("%s-%d", string(srvPrefix), srvSeq.Add(1))
		s    = g.Server(name)
	)
	{
		srv.cfg.Port = port
		srv.cfg.ListeningPort = port
		s.SetAddr(fmt.Sprintf("%s:%d", string(loopHost), port))
		s.SetLogger(srv.log)
		s.SetAccessLogEnabled(false)
		s.SetErrorLogEnabled(true)
		s.SetDumpRouterMap(false)
		srv.registerRoutes(s)
	}
	if srv.cfgMgr != nil {
		srv.cfgMgr.SetListeningPort(port)
	}
	if srv.sched != nil {
		srv.sched.SetWebOn(true)
	}

	if err := s.Start(); err != nil {
		srv.cfg.ListeningPort = 0
		if srv.cfgMgr != nil {
			srv.cfgMgr.SetListeningPort(0)
		}
		if srv.sched != nil {
			srv.sched.SetWebOn(false)
		}
		srv.mu.Unlock()
		return 0, err
	}
	if !waitReady(port) {
		_ = s.Shutdown()
		srv.cfg.ListeningPort = 0
		if srv.cfgMgr != nil {
			srv.cfgMgr.SetListeningPort(0)
		}
		if srv.sched != nil {
			srv.sched.SetWebOn(false)
		}
		srv.mu.Unlock()
		return 0, errors.New(string(readyErrMsg))
	}

	var (
		cbs = append([]StateFunc(nil), srv.onState...)
	)
	{
		srv.gfServer = s
		srv.running = true
		srv.port = port
	}
	srv.mu.Unlock()

	srv.emitState(cbs, true, port)
	return port, nil
}

// Stop gracefully stops the HTTP server, releases its port and cached Web payloads, and switches back to telemetry-only mode.
func (srv *Server) Stop() error {
	srv.mu.Lock()
	if !srv.running {
		srv.mu.Unlock()
		return nil
	}
	var (
		s   = srv.gfServer
		cbs = append([]StateFunc(nil), srv.onState...)
	)
	{
		srv.gfServer = nil
		srv.running = false
		srv.port = 0
		srv.cfg.ListeningPort = 0
	}
	if srv.cfgMgr != nil {
		srv.cfgMgr.SetListeningPort(0)
	}
	var (
		err error
	)
	if s != nil {
		err = s.Shutdown()
	}
	if srv.sched != nil {
		srv.sched.SetWebOn(false)
	}
	srv.mu.Unlock()

	srv.emitState(cbs, false, 0)
	return err
}

// Shutdown aliases Stop for backward compatibility.
func (srv *Server) Shutdown() error {
	return srv.Stop()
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
