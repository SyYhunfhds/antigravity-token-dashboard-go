package config

import (
	"bytes"
	"compress/gzip"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
)

type BundleTag string

const (
	BundlePrefix BundleTag = "agteam://"
)

type BundleVer int

const (
	BundleV1 BundleVer = 1
)

type BundleCap int64

const (
	MaxRawURI  BundleCap = 64 * 1024
	MaxRawJSON BundleCap = 128 * 1024
)

type SchemeKind string

const (
	SchemeHTTP  SchemeKind = "http"
	SchemeHTTPS SchemeKind = "https"
)

var (
	reBundleGroup = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

// TeamBundle holds portable team telemetry connection settings encoded into an `agteam://` URI.
type TeamBundle struct {
	Version int    `json:"v"`
	URL     string `json:"url"`
	CAPEM   string `json:"ca_pem,omitempty"`
	Group   string `json:"group,omitempty"`
}

// EncodeBundle validates and encodes a TeamBundle into `agteam://<base64url(gzip(json))>`.
func EncodeBundle(b TeamBundle) (string, error) {
	if b.Version == 0 {
		b.Version = int(BundleV1)
	}
	if err := checkBundle(&b); err != nil {
		return "", err
	}

	raw, err := json.Marshal(b)
	if err != nil {
		return "", fmt.Errorf("编码连接串失败：%w", err)
	}

	var (
		buf bytes.Buffer
		gz  = gzip.NewWriter(&buf)
	)
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return "", fmt.Errorf("压缩连接串失败：%w", err)
	}
	if err := gz.Close(); err != nil {
		return "", fmt.Errorf("完成压缩失败：%w", err)
	}

	return string(BundlePrefix) + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

// DecodeBundle validates size bounds, decodes `agteam://...`, and validates URL, PEM, and group.
func DecodeBundle(uri string) (TeamBundle, error) {
	var (
		trimmed = strings.TrimSpace(uri)
		empty   TeamBundle
	)
	if int64(len(trimmed)) > int64(MaxRawURI) {
		return empty, fmt.Errorf("连接串过长（上限 64 KiB）")
	}
	if !strings.HasPrefix(trimmed, string(BundlePrefix)) {
		return empty, fmt.Errorf("连接串必须以 %s 开头", BundlePrefix)
	}

	var (
		encoded = strings.TrimPrefix(trimmed, string(BundlePrefix))
	)
	compressed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return empty, fmt.Errorf("连接串 Base64 解码失败")
	}

	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return empty, fmt.Errorf("连接串 Gzip 解压失败")
	}
	defer gz.Close()

	raw, err := io.ReadAll(io.LimitReader(gz, int64(MaxRawJSON)+1))
	if err != nil {
		return empty, fmt.Errorf("读取连接串内容失败")
	}
	if int64(len(raw)) > int64(MaxRawJSON) {
		return empty, fmt.Errorf("连接串解压内容超过 128 KiB 限制")
	}

	var (
		bundle TeamBundle
	)
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return empty, fmt.Errorf("连接串 JSON 格式无效")
	}
	if err := checkBundle(&bundle); err != nil {
		return empty, err
	}
	return bundle, nil
}

func checkBundle(b *TeamBundle) error {
	if b.Version != int(BundleV1) {
		return fmt.Errorf("不支持的连接串版本：%d", b.Version)
	}
	{
		b.URL = strings.TrimRight(strings.TrimSpace(b.URL), "/")
		b.CAPEM = strings.TrimSpace(b.CAPEM)
		b.Group = strings.TrimSpace(b.Group)
	}
	if b.URL == "" {
		return fmt.Errorf("连接串缺少服务端地址")
	}
	u, err := url.Parse(b.URL)
	if err != nil || (SchemeKind(u.Scheme) != SchemeHTTP && SchemeKind(u.Scheme) != SchemeHTTPS) || u.Host == "" {
		return fmt.Errorf("连接串服务端地址无效（仅支持 http:// 或 https://）")
	}
	if b.CAPEM != "" {
		var (
			pool = x509.NewCertPool()
		)
		if !pool.AppendCertsFromPEM([]byte(b.CAPEM)) {
			return fmt.Errorf("连接串内包含无效的 PEM CA 证书")
		}
	}
	if b.Group != "" && !reBundleGroup.MatchString(b.Group) {
		return fmt.Errorf("连接串内的家庭组 ID 无效")
	}
	return nil
}
