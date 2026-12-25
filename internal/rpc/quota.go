package rpc

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"antigravity-token-dashboard-go/internal/telemetry"
)

type ConnCap int

const (
	LoopMaxIdle  ConnCap = 4
	LoopHostIdle ConnCap = 2
	LoopHostMax  ConnCap = 4
)

type TimeCap time.Duration

const (
	LoopIdleTTL  TimeCap = TimeCap(10 * time.Second)
	LoopTLSCap   TimeCap = TimeCap(2 * time.Second)
	ProbeTimeCap TimeCap = TimeCap(1 * time.Second)
)

type ByteCap int64

const (
	ProbeReadCap  ByteCap = 512
	ProbeDrainCap ByteCap = 64 * 1024
)

type Scheme string

const (
	SchemeHTTP  Scheme = "http"
	SchemeHTTPS Scheme = "https"
)

type HeaderKey string

const (
	HeaderType HeaderKey = "Content-Type"
	HeaderCSRF HeaderKey = "X-Codeium-Csrf-Token"
)

type MimeType string

const (
	MimeJSON MimeType = "application/json"
)

type BodyText string

const (
	EmptyJSON  BodyText = "{}"
	RespMarker BodyText = `"response"`
)

var (
	loopSchemes = []Scheme{SchemeHTTP, SchemeHTTPS}

	loopNet = &http.Transport{
		Proxy:               nil,
		MaxIdleConns:        int(LoopMaxIdle),
		MaxIdleConnsPerHost: int(LoopHostIdle),
		MaxConnsPerHost:     int(LoopHostMax),
		IdleConnTimeout:     time.Duration(LoopIdleTTL),
		TLSHandshakeTimeout: time.Duration(LoopTLSCap),
		ForceAttemptHTTP2:   false,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // Loopback 127.0.0.1 self-signed local language server
		},
	}

	loopCli = &http.Client{
		Transport: loopNet,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

// CloseIdle closes any idle keep-alive sockets held by the shared loopback RPC transport.
func CloseIdle() {
	loopNet.CloseIdleConnections()
}

const (
	QuotaSummaryMethod = "/exa.language_server_pb.LanguageServerService/RetrieveUserQuotaSummary"
	UserStatusMethod   = "/exa.language_server_pb.LanguageServerService/GetUserStatus"
)

// EndpointCredentials holds loopback port and CSRF token for a local Language Server.
type EndpointCredentials struct {
	PID       int
	Port      int
	CSRFToken string
}

// QuotaBucket holds parsed remaining fraction and reset time for one quota bucket.
type QuotaBucket struct {
	BucketID          string  `json:"bucket_id"`
	DisplayName       string  `json:"display_name"`
	Description       string  `json:"description"`
	Window            string  `json:"window"`
	RemainingFraction float64 `json:"remaining_fraction"`
	RemainingPct      float64 `json:"remaining_pct"`
	UsedFraction      float64 `json:"used_fraction"`
	UsedPct           float64 `json:"used_pct"`
	ResetTime         string  `json:"reset_time"`
}

// LiveQuotaSummary holds the normalized output of RetrieveUserQuotaSummary.
type LiveQuotaSummary struct {
	Available    bool         `json:"available"`
	Source       string       `json:"source"`
	Description  string       `json:"description"`
	GeminiWeekly *QuotaBucket `json:"gemini_weekly"`
	Gemini5h     *QuotaBucket `json:"gemini_5h"`
	ClaudeWeekly *QuotaBucket `json:"claude_weekly"`
	Claude5h     *QuotaBucket `json:"claude_5h"`
	ObservedAt   time.Time    `json:"-"`
}

func drainClose(body io.ReadCloser, limit ByteCap) {
	if body == nil {
		return
	}
	{
		_, _ = io.Copy(io.Discard, io.LimitReader(body, int64(limit)))
		_ = body.Close()
	}
}

// DiscoverEndpoints scans hub_*.json across all Antigravity daemon directories and probes live loopback endpoints.
func DiscoverEndpoints(primaryDir string, extraDirs []string) []EndpointCredentials {
	roots := telemetry.AntigravityDataRoots(primaryDir, extraDirs)
	type hubFile struct {
		path  string
		mtime int64
	}
	var candidates []hubFile
	for _, root := range roots {
		matches, err := filepath.Glob(filepath.Join(root, "daemon", "hub_*.json"))
		if err != nil {
			continue
		}
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil {
				candidates = append(candidates, hubFile{path: m, mtime: st.ModTime().UnixNano()})
			}
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].mtime > candidates[j].mtime
	})

	var results []EndpointCredentials
	seenPorts := make(map[int]bool)
	for _, c := range candidates {
		raw, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		var payload struct {
			PID       int    `json:"pid"`
			HTTPPort  int    `json:"httpPort"`
			HTTPSPort int    `json:"httpsPort"`
			CSRFToken string `json:"csrfToken"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			continue
		}
		port := payload.HTTPPort
		if port <= 0 {
			port = payload.HTTPSPort
		}
		if port < 1 || port > 65535 || seenPorts[port] {
			continue
		}
		if probeQuotaEndpoint(port, payload.CSRFToken) {
			seenPorts[port] = true
			results = append(results, EndpointCredentials{
				PID:       payload.PID,
				Port:      port,
				CSRFToken: payload.CSRFToken,
			})
		}
	}
	return results
}

func probeQuotaEndpoint(port int, csrf string) bool {
	for _, scheme := range loopSchemes {
		var (
			url    = fmt.Sprintf("%s://127.0.0.1:%d%s", scheme, port, QuotaSummaryMethod)
			ctx, cancel = context.WithTimeout(context.Background(), time.Duration(ProbeTimeCap))
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader([]byte(EmptyJSON)))
		if err != nil {
			cancel()
			continue
		}
		{
			req.Header.Set(string(HeaderType), string(MimeJSON))
			req.Header.Set(string(HeaderCSRF), csrf)
		}
		resp, err := loopCli.Do(req)
		if err != nil {
			cancel()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, int64(ProbeReadCap)))
		{
			drainClose(resp.Body, ProbeDrainCap)
			cancel()
		}
		if resp.StatusCode == http.StatusOK && bytes.Contains(body, []byte(RespMarker)) {
			return true
		}
	}
	return false
}

func fetchRPCJSON(ep EndpointCredentials, method string, reqBody []byte, timeout time.Duration, maxBytes int64) (map[string]any, error) {
	if len(reqBody) == 0 {
		reqBody = []byte(EmptyJSON)
	}
	var (
		lastErr error
	)
	for _, scheme := range loopSchemes {
		var (
			url         = fmt.Sprintf("%s://127.0.0.1:%d%s", scheme, ep.Port, method)
			ctx, cancel = context.WithTimeout(context.Background(), timeout)
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		{
			req.Header.Set(string(HeaderType), string(MimeJSON))
			req.Header.Set(string(HeaderCSRF), ep.CSRFToken)
		}
		resp, err := loopCli.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		{
			drainClose(resp.Body, ProbeDrainCap)
			cancel()
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if int64(len(raw)) > maxBytes {
			return nil, fmt.Errorf("response exceeds size limit")
		}
		var (
			out map[string]any
		)
		if err := json.Unmarshal(raw, &out); err != nil {
			lastErr = err
			continue
		}
		return out, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no loopback RPC response")
	}
	return nil, lastErr
}

// FetchLiveQuotaSummary queries RetrieveUserQuotaSummary from the newest active local language server.
func FetchLiveQuotaSummary(primaryDir string, extraDirs []string) (*LiveQuotaSummary, []EndpointCredentials) {
	eps := DiscoverEndpoints(primaryDir, extraDirs)
	if len(eps) == 0 {
		return nil, nil
	}
	data, err := fetchRPCJSON(eps[0], QuotaSummaryMethod, nil, 2*time.Second, 2*1024*1024)
	if err != nil || data == nil {
		return nil, eps
	}
	rawResp, _ := data["response"].(map[string]any)
	if rawResp == nil {
		return nil, eps
	}

	summary := &LiveQuotaSummary{
		Available:   true,
		Source:      "live_rpc",
		Description: asStr(rawResp["description"]),
		ObservedAt:  time.Now().UTC(),
	}

	groups, _ := rawResp["groups"].([]any)
	for _, gItem := range groups {
		g, ok := gItem.(map[string]any)
		if !ok {
			continue
		}
		dName := strings.ToLower(asStr(g["displayName"]))
		buckets, _ := g["buckets"].([]any)
		for _, bItem := range buckets {
			b, ok := bItem.(map[string]any)
			if !ok {
				continue
			}
			remFrac, ok := b["remainingFraction"].(float64)
			if !ok || remFrac < 0 || remFrac > 1 {
				continue
			}
			bID := asStr(b["bucketId"])
			window := asStr(b["window"])
			resetTime := asStr(b["resetTime"])
			if remFrac >= 1 {
				resetTime = ""
			}
			info := &QuotaBucket{
				BucketID:          bID,
				DisplayName:       asStr(b["displayName"]),
				Description:       asStr(b["description"]),
				Window:            window,
				RemainingFraction: remFrac,
				RemainingPct:      math.Round(remFrac*10000) / 100,
				UsedFraction:      math.Round(math.Max(0, 1-remFrac)*10000) / 10000,
				UsedPct:           math.Round(math.Max(0, 100-remFrac*100)*100) / 100,
				ResetTime:         resetTime,
			}
			combined := strings.ToLower(dName + " " + bID)
			isGemini := strings.Contains(combined, "gemini")
			isClaude := strings.Contains(combined, "claude") || strings.Contains(combined, "gpt") || strings.Contains(combined, "3p")

			if isGemini {
				if window == "weekly" || bID == "gemini-weekly" {
					summary.GeminiWeekly = info
				} else if window == "5h" || bID == "gemini-5h" {
					summary.Gemini5h = info
				}
			} else if isClaude {
				if window == "weekly" || bID == "3p-weekly" {
					summary.ClaudeWeekly = info
				} else if window == "5h" || bID == "3p-5h" {
					summary.Claude5h = info
				}
			}
		}
	}
	return summary, eps
}

func asStr(v any) string {
	s, _ := v.(string)
	return s
}
