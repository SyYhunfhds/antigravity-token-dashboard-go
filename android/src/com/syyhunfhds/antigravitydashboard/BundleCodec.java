package com.syyhunfhds.antigravitydashboard;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.security.cert.Certificate;
import java.security.cert.CertificateFactory;
import java.util.Base64;
import java.util.Collection;
import java.util.Map;
import java.util.regex.Pattern;
import java.util.zip.GZIPInputStream;

/**
 * Exact byte-for-byte decoder for agteam:// URIs matching fork-go/internal/config/bundle.go.
 */
public final class BundleCodec {
    public static final String BUNDLE_PREFIX = "agteam://";
    public static final int BUNDLE_V1 = 1;
    public static final int MAX_RAW_URI = 64 * 1024;
    public static final int MAX_RAW_JSON = 128 * 1024;
    private static final Pattern GROUP_PATTERN = Pattern.compile("^[a-z0-9][a-z0-9_-]{0,31}$");

    private BundleCodec() {}

    public static final class BundleData {
        public final int version;
        public final String url;
        public final String caPem;
        public final String group;

        public BundleData(int version, String url, String caPem, String group) {
            this.version = version;
            this.url = url;
            this.caPem = caPem;
            this.group = group;
        }
    }

    public static BundleData decode(String uri) {
        String trimmed = uri == null ? "" : uri.trim();
        if (trimmed.length() > MAX_RAW_URI) {
            throw new IllegalArgumentException("连接串过长（上限 64 KiB）");
        }
        if (!trimmed.startsWith(BUNDLE_PREFIX)) {
            throw new IllegalArgumentException("连接串必须以 " + BUNDLE_PREFIX + " 开头");
        }

        String encoded = trimmed.substring(BUNDLE_PREFIX.length());
        byte[] compressed;
        try {
            compressed = Base64.getUrlDecoder().decode(encoded);
        } catch (IllegalArgumentException e) {
            throw new IllegalArgumentException("连接串 Base64 解码失败", e);
        }

        byte[] raw = gunzipLimited(compressed, MAX_RAW_JSON);
        String jsonText = new String(raw, StandardCharsets.UTF_8);

        Map<String, Object> obj;
        try {
            obj = MiniJson.parseObject(jsonText);
        } catch (RuntimeException e) {
            throw new IllegalArgumentException("连接串 JSON 格式无效", e);
        }

        int version = MiniJson.optInt(obj, "v", 0);
        if (version != BUNDLE_V1) {
            throw new IllegalArgumentException("不支持的连接串版本：" + version);
        }

        String url = trimRightSlashes(MiniJson.optString(obj, "url", "").trim());
        String caPem = MiniJson.optString(obj, "ca_pem", "").trim();
        String group = MiniJson.optString(obj, "group", "").trim();

        validateUrl(url);
        if (!caPem.isEmpty()) {
            validateCaPem(caPem);
        }
        if (!group.isEmpty() && !GROUP_PATTERN.matcher(group).matches()) {
            throw new IllegalArgumentException("连接串内的家庭组 ID 无效");
        }

        return new BundleData(version, url, caPem, group);
    }

    public static void validateUrl(String url) {
        if (url == null || url.isEmpty()) {
            throw new IllegalArgumentException("连接串缺少服务端地址");
        }
        try {
            URI parsed = new URI(url);
            String scheme = parsed.getScheme();
            String host = parsed.getHost();
            if ((!"http".equals(scheme) && !"https".equals(scheme)) || host == null || host.isEmpty()) {
                throw new IllegalArgumentException("连接串服务端地址无效（仅支持 http:// 或 https://）");
            }
        } catch (IllegalArgumentException e) {
            throw e;
        } catch (Exception e) {
            throw new IllegalArgumentException("连接串服务端地址无效（仅支持 http:// 或 https://）", e);
        }
    }

    public static void validateCaPem(String caPem) {
        try {
            CertificateFactory cf = CertificateFactory.getInstance("X.509");
            Collection<? extends Certificate> certs = cf.generateCertificates(
                    new ByteArrayInputStream(caPem.getBytes(StandardCharsets.UTF_8)));
            if (certs == null || certs.isEmpty()) {
                throw new IllegalArgumentException("连接串内包含无效的 PEM CA 证书");
            }
        } catch (IllegalArgumentException e) {
            throw e;
        } catch (Exception e) {
            throw new IllegalArgumentException("连接串内包含无效的 PEM CA 证书", e);
        }
    }

    public static boolean isValidGroupId(String group) {
        return group != null && GROUP_PATTERN.matcher(group).matches();
    }

    public static String trimRightSlashes(String value) {
        if (value == null) return "";
        int end = value.length();
        while (end > 0 && value.charAt(end - 1) == '/') {
            end--;
        }
        return value.substring(0, end);
    }

    private static byte[] gunzipLimited(byte[] compressed, int maxBytes) {
        try (GZIPInputStream gz = new GZIPInputStream(new ByteArrayInputStream(compressed));
             ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buf = new byte[4096];
            int total = 0;
            int n;
            while ((n = gz.read(buf)) >= 0) {
                total += n;
                if (total > maxBytes) {
                    throw new IllegalArgumentException("连接串解压内容超过 128 KiB 限制");
                }
                out.write(buf, 0, n);
            }
            return out.toByteArray();
        } catch (IllegalArgumentException e) {
            throw e;
        } catch (IOException e) {
            throw new IllegalArgumentException("连接串 Gzip 解压失败", e);
        }
    }
}
