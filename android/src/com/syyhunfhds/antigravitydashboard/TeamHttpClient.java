package com.syyhunfhds.antigravitydashboard;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.UnsupportedEncodingException;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URL;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.security.cert.Certificate;
import java.security.cert.CertificateFactory;
import java.time.Instant;
import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.regex.Pattern;
import java.util.zip.GZIPInputStream;

import javax.net.ssl.HttpsURLConnection;
import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLException;
import javax.net.ssl.SSLSocketFactory;
import javax.net.ssl.TrustManagerFactory;

/**
 * Strictly read-only HTTP client for Android WebView shell.
 * ONLY executes GET /v1/usage (never POST) and anonymous GitHub Releases checks.
 */
public final class TeamHttpClient {
    private static final String HEADER_USAGE = "X-Antigravity-Usage";
    private static final String HEADER_USAGE_VAL = "1";
    private static final String HEADER_HOURLY_ONLY = "X-Antigravity-Hourly-Only";
    private static final String HEADER_HOURLY_ONLY_VAL = "1";
    private static final String HEADER_HISTORY = "X-Antigravity-History";
    private static final String HEADER_ACCEPT_ENCODING = "Accept-Encoding";
    private static final String HEADER_IF_NONE_MATCH = "If-None-Match";
    private static final String HEADER_ETAG = "ETag";
    private static final String HEADER_CURSOR = "X-Antigravity-Cursor";
    private static final String HEADER_CURSOR_MODE = "X-Antigravity-Cursor-Mode";

    private static final long HOUR_SECONDS = 3600L;
    private static final long RETENTION_HOURS = 30L * 24L;
    private static final int MAX_DRAIN_BYTES = 64 * 1024;
    private static final char[] HEX_LOWER = "0123456789abcdef".toCharArray();

    private static final String MODE_FULL = "full";
    private static final String MODE_DELTA = "delta";
    private static final String DEFAULT_GROUP_KEY = "default";

    private static final int CONNECT_TIMEOUT_MS = 10_000;
    private static final int READ_TIMEOUT_MS = 20_000;
    private static final int MAX_BODY_BYTES = 32 * 1024 * 1024;
    private static final int MAX_RELEASE_BYTES = 2 * 1024 * 1024;
    private static final long MIN_POLL_GAP_MS = 4_000L;

    private static final Pattern GITHUB_REPO_PATTERN = Pattern.compile("^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$");

    private final SnapshotStore store;
    private final String appVersion;
    private final ConcurrentHashMap<String, GroupState> states = new ConcurrentHashMap<>();

    private volatile String teamUrl = "";
    private volatile String caPem = "";
    private volatile String defaultGroup = "";
    private volatile String updateRepo = AppPrefs.DEFAULT_UPDATE_REPO;
    private volatile boolean updateEnabled = true;
    private volatile SSLSocketFactory customSslFactory;
    private volatile String sslErrorNote = "";
    private volatile List<Map<String, Object>> knownGroups = Collections.emptyList();

    private volatile String releaseEtag = "";
    private volatile Map<String, Object> lastUpdatePayload;
    private volatile boolean paused = false;

    public TeamHttpClient(SnapshotStore store, String appVersion) {
        this.store = store;
        this.appVersion = (appVersion == null || appVersion.trim().isEmpty()) ? "dev" : appVersion.trim();
    }

    public void setPaused(boolean paused) {
        this.paused = paused;
    }

    public boolean isPaused() {
        return this.paused;
    }

    public synchronized void configure(
            String teamUrl,
            String caPem,
            String defaultGroup,
            boolean updateEnabled,
            String updateRepo
    ) {
        String cleanUrl = BundleCodec.trimRightSlashes(teamUrl == null ? "" : teamUrl.trim());
        String cleanPem = caPem == null ? "" : caPem.trim();
        String cleanGroup = defaultGroup == null ? "" : defaultGroup.trim();
        String cleanRepo = (updateRepo == null || updateRepo.trim().isEmpty())
                ? AppPrefs.DEFAULT_UPDATE_REPO
                : updateRepo.trim();

        boolean endpointChanged = !cleanUrl.equals(this.teamUrl) || !cleanPem.equals(this.caPem);
        boolean repoChanged = !cleanRepo.equals(this.updateRepo);

        this.teamUrl = cleanUrl;
        this.caPem = cleanPem;
        this.defaultGroup = cleanGroup;
        this.updateEnabled = updateEnabled;
        this.updateRepo = cleanRepo;

        rebuildSslFactory(cleanPem);

        if (endpointChanged) {
            states.clear();
            knownGroups = Collections.emptyList();
        }
        if (repoChanged) {
            releaseEtag = "";
            lastUpdatePayload = null;
        }
    }

    public synchronized void clearCache() {
        states.clear();
        knownGroups = Collections.emptyList();
        if (store != null) {
            store.clearAll();
        }
    }

    private void rebuildSslFactory(String pem) {
        if (pem == null || pem.isEmpty()) {
            this.customSslFactory = null;
            this.sslErrorNote = "";
            return;
        }
        try {
            CertificateFactory cf = CertificateFactory.getInstance("X.509");
            Collection<? extends Certificate> certs = cf.generateCertificates(
                    new ByteArrayInputStream(pem.getBytes(StandardCharsets.UTF_8)));
            if (certs == null || certs.isEmpty()) {
                this.customSslFactory = null;
                this.sslErrorNote = "自定义 CA 证书 PEM 无效";
                return;
            }
            KeyStore ks = KeyStore.getInstance(KeyStore.getDefaultType());
            ks.load(null, null);
            int idx = 0;
            for (Certificate cert : certs) {
                ks.setCertificateEntry("ag_ca_" + (idx++), cert);
            }
            TrustManagerFactory tmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
            tmf.init(ks);
            SSLContext sslCtx = SSLContext.getInstance("TLS");
            sslCtx.init(null, tmf.getTrustManagers(), null);
            this.customSslFactory = sslCtx.getSocketFactory();
            this.sslErrorNote = "";
        } catch (Exception e) {
            this.customSslFactory = null;
            this.sslErrorNote = "自定义 CA 证书加载失败";
        }
    }

    /**
     * Fetches a group's read-only usage snapshot via GET /v1/usage.
     * Returns { "status": 200 | 304, "data": TeamUsagePayload | null }.
     */
    public Map<String, Object> fetchGroup(String requestedGroup, String knownRev, boolean force) {
        String baseUrl = this.teamUrl;
        String targetGroup = (requestedGroup == null || requestedGroup.trim().isEmpty())
                ? this.defaultGroup
                : requestedGroup.trim();
        String stateKey = targetGroup.isEmpty() ? DEFAULT_GROUP_KEY : targetGroup;

        if (baseUrl.isEmpty()) {
            Map<String, Object> out = new LinkedHashMap<>();
            out.put("status", 200);
            out.put("data", buildEmptyPayload(targetGroup, "未配置遥测服务端地址"));
            return out;
        }

        GroupState state = states.computeIfAbsent(stateKey, this::hydrateState);
        long nowMs = System.currentTimeMillis();

        synchronized (state) {
            if (!force && this.paused) {
                return buildFetchResult(state, targetGroup, knownRev);
            }

            if (!force && state.hasSnap && (nowMs - state.lastFetchMs) < MIN_POLL_GAP_MS) {
                return buildFetchResult(state, targetGroup, knownRev);
            }

            if (!sslErrorNote.isEmpty()) {
                state.status = sslErrorNote;
                return buildFetchResult(state, targetGroup, knownRev);
            }

            String prevEtag = force ? "" : state.etag;
            String prevCursor = (!force && state.hasSnap) ? state.cursor : "";
            HistoryRequest historyReq = null;
            if (!force && prevCursor.isEmpty() && state.hasSnap && state.hourly != null && !state.hourly.isEmpty()) {
                historyReq = computeUsageHistory(state.hourly, nowMs / 1000L);
            }

            try {
                HttpResp resp = doUsageGet(
                        baseUrl,
                        targetGroup,
                        prevEtag,
                        prevCursor,
                        historyReq != null ? historyReq.digest : ""
                );
                if (!prevCursor.isEmpty() && (resp.code == 400 || resp.code == 410)) {
                    state.cursor = "";
                    prevCursor = "";
                    historyReq = null;
                    resp = doUsageGet(baseUrl, targetGroup, "", "", "");
                }

                long nowSec = System.currentTimeMillis() / 1000L;
                state.lastFetchMs = System.currentTimeMillis();

                if (resp.code == 304) {
                    state.lastSync = nowSec;
                    state.status = "只读同步";
                    if (!resp.etag.isEmpty()) state.etag = resp.etag;
                    if (!resp.cursor.isEmpty()) state.cursor = resp.cursor;
                    return buildFetchResult(state, targetGroup, knownRev);
                }

                if (resp.code == 404) {
                    state.status = "所选家庭组不可用";
                    return buildFetchResult(state, targetGroup, knownRev);
                }

                if (resp.code != 200) {
                    state.status = "同步失败 (HTTP " + resp.code + ")";
                    return buildFetchResult(state, targetGroup, knownRev);
                }

                Map<String, Object> wire = MiniJson.parseObject(resp.body);
                if (!resolveHistoryAndHourlyOnly(wire, resp.hourlyOnly, historyReq)) {
                    // Range/history mismatch: retry once with a clean full GET (no ETag/cursor/history)
                    historyReq = null;
                    resp = doUsageGet(baseUrl, targetGroup, "", "", "");
                    nowSec = System.currentTimeMillis() / 1000L;
                    state.lastFetchMs = System.currentTimeMillis();
                    if (resp.code == 404) {
                        state.status = "所选家庭组不可用";
                        return buildFetchResult(state, targetGroup, knownRev);
                    }
                    if (resp.code != 200) {
                        state.status = "同步失败 (HTTP " + resp.code + ")";
                        return buildFetchResult(state, targetGroup, knownRev);
                    }
                    wire = MiniJson.parseObject(resp.body);
                    if (!resolveHistoryAndHourlyOnly(wire, resp.hourlyOnly, null)) {
                        throw new IOException("Invalid snapshot range after full retry");
                    }
                }

                boolean isDelta = isDeltaResponse(resp.cursorMode, wire, state.hasSnap);
                applyWireSnap(state, wire, isDelta);

                state.etag = !resp.etag.isEmpty() ? resp.etag : ("android-" + nowSec);
                state.cursor = resp.cursor;
                state.lastSync = nowSec;
                state.hasSnap = true;
                state.status = "只读同步";

                if (state.groups != null && !state.groups.isEmpty()) {
                    knownGroups = state.groups;
                }
                persistState(stateKey, state);
                return buildFetchResult(state, targetGroup, knownRev);
            } catch (SSLException e) {
                state.lastFetchMs = System.currentTimeMillis();
                state.status = "TLS 证书未受信任，请在「设置」页导入连接串或 CA 证书";
                return buildFetchResult(state, targetGroup, knownRev);
            } catch (Exception e) {
                state.lastFetchMs = System.currentTimeMillis();
                state.status = state.hasSnap ? "网络同步失败，显示上次缓存数据" : "连接服务端失败，请检查网络或地址";
                return buildFetchResult(state, targetGroup, knownRev);
            }
        }
    }

    /**
     * Checks GitHub Releases API anonymously for the latest Android APK.
     */
    public Map<String, Object> checkGithubRelease(boolean force) {
        if (!force && lastUpdatePayload != null) {
            return lastUpdatePayload;
        }
        String repo = this.updateRepo;
        boolean isDev = isDevVersion(this.appVersion);

        if (!GITHUB_REPO_PATTERN.matcher(repo).matches()) {
            return buildUpdatePayload(
                    "", false, isDev, "", "", "", "", 0L,
                    "error", "GitHub 仓库格式无效", Instant.now().toString()
            );
        }

        String apiUrl = "https://api.github.com/repos/" + repo + "/releases/latest";
        HttpURLConnection conn = null;
        try {
            conn = openConnection(apiUrl, false);
            conn.setRequestMethod("GET");
            conn.setRequestProperty("Accept", "application/vnd.github+json");
            conn.setRequestProperty("User-Agent", "antigravity-dashboard-android/" + this.appVersion);
            conn.setRequestProperty(HEADER_ACCEPT_ENCODING, "gzip");
            if (!force && !releaseEtag.isEmpty()) {
                conn.setRequestProperty(HEADER_IF_NONE_MATCH, releaseEtag);
            }

            int code = conn.getResponseCode();
            if (code == 304 && lastUpdatePayload != null) {
                drainAndCloseQuietly(conn, code);
                Map<String, Object> refreshed = new LinkedHashMap<>(lastUpdatePayload);
                refreshed.put("checked_at", Instant.now().toString());
                lastUpdatePayload = refreshed;
                return refreshed;
            }
            if (code != 200) {
                drainAndCloseQuietly(conn, code);
                return buildUpdatePayload(
                        "", false, isDev, "", "", "", "", 0L,
                        "error", "检查更新失败 (HTTP " + code + ")", Instant.now().toString()
                );
            }

            String etag = safeHeader(conn, HEADER_ETAG);
            if (!etag.isEmpty()) {
                releaseEtag = etag;
            }
            String body = readResponseBody(conn, MAX_RELEASE_BYTES);
            conn = null; // Stream fully read & closed; connection returned to Keep-Alive pool.
            Map<String, Object> rel = MiniJson.parseObject(body);

            String tagName = MiniJson.optString(rel, "tag_name", "").trim();
            String htmlUrl = sanitizeGithubUrl(MiniJson.optString(rel, "html_url", ""));
            String notes = MiniJson.optString(rel, "body", "");
            String publishedAt = MiniJson.optString(rel, "published_at", "");

            String assetName = "";
            long assetSize = 0L;
            String apkUrl = "";

            List<Object> assets = MiniJson.optList(rel, "assets");
            if (assets != null) {
                for (Object item : assets) {
                    if (!(item instanceof Map)) continue;
                    @SuppressWarnings("unchecked")
                    Map<String, Object> asset = (Map<String, Object>) item;
                    String name = MiniJson.optString(asset, "name", "");
                    if (name.toLowerCase(Locale.ROOT).endsWith(".apk")) {
                        String dl = sanitizeGithubUrl(MiniJson.optString(asset, "browser_download_url", ""));
                        if (!dl.isEmpty()) {
                            assetName = name;
                            assetSize = MiniJson.optLong(asset, "size", 0L);
                            apkUrl = dl;
                            break;
                        }
                    }
                }
            }

            String releaseUrl = !apkUrl.isEmpty() ? apkUrl : htmlUrl;
            boolean hasUpdate = !tagName.isEmpty() && compareSemver(this.appVersion, tagName) < 0;
            String state = hasUpdate ? "available" : "up_to_date";

            Map<String, Object> payload = buildUpdatePayload(
                    tagName, hasUpdate, isDev, releaseUrl, notes, publishedAt,
                    assetName, assetSize, state, "", Instant.now().toString()
            );
            lastUpdatePayload = payload;
            return payload;
        } catch (Exception e) {
            if (conn != null) {
                conn.disconnect();
            }
            return buildUpdatePayload(
                    "", false, isDev, "", "", "", "", 0L,
                    "error", "无法连接 GitHub Releases 检查更新", Instant.now().toString()
            );
        }
    }

    public Map<String, Object> getCachedUpdateStatus() {
        if (lastUpdatePayload != null) {
            return lastUpdatePayload;
        }
        return buildUpdatePayload(
                "", false, isDevVersion(this.appVersion), "", "", "", "", 0L,
                "idle", "", ""
        );
    }

    private Map<String, Object> buildUpdatePayload(
            String latestVersion,
            boolean hasUpdate,
            boolean isDev,
            String releaseUrl,
            String releaseNotes,
            String publishedAt,
            String assetName,
            long assetSize,
            String state,
            String error,
            String checkedAt
    ) {
        Map<String, Object> map = new LinkedHashMap<>();
        map.put("current_version", this.appVersion);
        map.put("latest_version", latestVersion);
        map.put("has_update", hasUpdate);
        map.put("is_dev", isDev);
        map.put("can_self_update", false);
        map.put("baked_private_warning", false);
        map.put("release_url", releaseUrl);
        map.put("release_notes", releaseNotes);
        map.put("published_at", publishedAt);
        map.put("asset_name", assetName);
        map.put("asset_size", assetSize);
        map.put("state", state);
        map.put("progress", 0);
        map.put("error", error);
        map.put("checked_at", checkedAt);
        map.put("update_enabled", this.updateEnabled);
        map.put("update_repo", this.updateRepo);
        return map;
    }

    private HttpResp doUsageGet(
            String baseUrl,
            String groupId,
            String prevEtag,
            String prevCursor,
            String historyDigest
    ) throws IOException {
        String urlStr = buildUsageUrl(baseUrl, groupId, prevCursor);
        HttpURLConnection conn = openConnection(urlStr, true);
        boolean success = false;
        try {
            conn.setRequestMethod("GET"); // STRICT READ-ONLY: NEVER POST!
            conn.setRequestProperty(HEADER_USAGE, HEADER_USAGE_VAL);
            conn.setRequestProperty(HEADER_HOURLY_ONLY, HEADER_HOURLY_ONLY_VAL);
            conn.setRequestProperty(HEADER_ACCEPT_ENCODING, "gzip");
            if (prevEtag != null && !prevEtag.isEmpty()) {
                conn.setRequestProperty(HEADER_IF_NONE_MATCH, prevEtag);
            }
            if (historyDigest != null && !historyDigest.isEmpty()) {
                conn.setRequestProperty(HEADER_HISTORY, historyDigest);
            }

            int code = conn.getResponseCode();
            String etag = safeHeader(conn, HEADER_ETAG);
            String cursor = safeHeader(conn, HEADER_CURSOR);
            String cursorMode = safeHeader(conn, HEADER_CURSOR_MODE);
            boolean hourlyOnly = HEADER_HOURLY_ONLY_VAL.equals(safeHeader(conn, HEADER_HOURLY_ONLY));
            String body;
            if (code == 200) {
                body = readResponseBody(conn, MAX_BODY_BYTES);
            } else {
                drainAndCloseQuietly(conn, code);
                body = "";
            }
            success = true;
            return new HttpResp(code, etag, cursor, cursorMode, hourlyOnly, body);
        } finally {
            // Only disconnect on abnormal/incomplete reads so healthy Keep-Alive TLS sockets stay pooled.
            if (!success) {
                conn.disconnect();
            }
        }
    }

    private HttpURLConnection openConnection(String urlStr, boolean useCustomCa) throws IOException {
        URL url = new URL(urlStr);
        HttpURLConnection conn = (HttpURLConnection) url.openConnection();
        conn.setConnectTimeout(CONNECT_TIMEOUT_MS);
        conn.setReadTimeout(READ_TIMEOUT_MS);
        conn.setInstanceFollowRedirects(true);
        conn.setUseCaches(false);
        if (useCustomCa && conn instanceof HttpsURLConnection) {
            SSLSocketFactory factory = this.customSslFactory;
            if (factory != null) {
                ((HttpsURLConnection) conn).setSSLSocketFactory(factory);
            }
        }
        return conn;
    }

    private static String buildUsageUrl(String baseUrl, String groupId, String cursor) {
        StringBuilder q = new StringBuilder();
        if (groupId != null && !groupId.isEmpty() && !DEFAULT_GROUP_KEY.equals(groupId)) {
            q.append("group=").append(urlEncode(groupId));
        }
        if (cursor != null && !cursor.isEmpty()) {
            if (q.length() > 0) q.append('&');
            q.append("cursor=").append(urlEncode(cursor));
        }
        if (q.length() == 0) {
            return baseUrl + "/v1/usage";
        }
        return baseUrl + "/v1/usage?" + q;
    }

    private static String urlEncode(String value) {
        try {
            return URLEncoder.encode(value, "UTF-8");
        } catch (UnsupportedEncodingException e) {
            throw new IllegalStateException("UTF-8 encoding unavailable", e);
        }
    }

    private static String safeHeader(HttpURLConnection conn, String name) {
        String v = conn.getHeaderField(name);
        return v == null ? "" : v.trim();
    }

    private static String readResponseBody(HttpURLConnection conn, int maxBytes) throws IOException {
        InputStream raw = conn.getErrorStream() != null && conn.getResponseCode() >= 400
                ? conn.getErrorStream()
                : conn.getInputStream();
        if (raw == null) return "";
        String enc = safeHeader(conn, "Content-Encoding").toLowerCase(Locale.ROOT);
        try (InputStream in = enc.contains("gzip") ? new GZIPInputStream(raw) : raw;
             ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buf = new byte[8192];
            int total = 0;
            int n;
            while ((n = in.read(buf)) >= 0) {
                total += n;
                if (total > maxBytes) {
                    throw new IOException("Response exceeds max size limit");
                }
                out.write(buf, 0, n);
            }
            return new String(out.toByteArray(), StandardCharsets.UTF_8);
        }
    }

    private static void drainAndCloseQuietly(HttpURLConnection conn, int code) {
        if (conn == null) return;
        InputStream stream = null;
        boolean drained = false;
        try {
            stream = (code >= 400) ? conn.getErrorStream() : conn.getInputStream();
            if (stream == null) {
                drained = true;
            } else {
                byte[] buf = new byte[4096];
                int remaining = MAX_DRAIN_BYTES;
                int n;
                while (remaining > 0 && (n = stream.read(buf, 0, Math.min(buf.length, remaining))) >= 0) {
                    remaining -= n;
                }
                drained = (stream.read() < 0);
            }
        } catch (IOException ignored) {
            drained = false;
        } finally {
            if (stream != null) {
                try {
                    stream.close();
                } catch (IOException ignored) {
                    drained = false;
                }
            }
            if (!drained) {
                conn.disconnect();
            }
        }
    }

    /**
     * Computes Release 42 X-Antigravity-History bounds, filtered history rows, and SHA-256 hex digest.
     * Byte-for-byte identical to Python team_usage.py:usage_history(hourly, now).
     */
    static HistoryRequest computeUsageHistory(List<Object> hourly, long nowSec) {
        long newest = Math.floorDiv(nowSec, HOUR_SECONDS) * HOUR_SECONDS;
        long oldest = newest - (RETENTION_HOURS - 1L) * HOUR_SECONDS;
        List<Object> history = new ArrayList<>();
        if (hourly != null) {
            for (Object item : hourly) {
                if (!(item instanceof List)) continue;
                List<?> row = (List<?>) item;
                if (row.size() < 2 || !(row.get(1) instanceof Number)) continue;
                long hour = ((Number) row.get(1)).longValue();
                if (hour >= oldest && hour < newest) {
                    history.add(item);
                }
            }
        }
        String canonicalJson = serializeHistoryPayload(newest, history);
        String digest = sha256Hex(canonicalJson.getBytes(StandardCharsets.UTF_8));
        return new HistoryRequest(newest, history, digest);
    }

    static String serializeHistoryPayload(long newest, List<Object> history) {
        StringBuilder sb = new StringBuilder(Math.max(64, history.size() * 64));
        sb.append('[').append(newest).append(',');
        writeCanonicalJson(sb, history);
        sb.append(']');
        return sb.toString();
    }

    private static void writeCanonicalJson(StringBuilder sb, Object value) {
        if (value == null) {
            sb.append("null");
        } else if (value instanceof String) {
            writeCanonicalString(sb, (String) value);
        } else if (value instanceof Boolean) {
            sb.append(((Boolean) value) ? "true" : "false");
        } else if (value instanceof Long || value instanceof Integer || value instanceof Short || value instanceof Byte) {
            sb.append(((Number) value).longValue());
        } else if (value instanceof Number) {
            double d = ((Number) value).doubleValue();
            if (Double.isNaN(d) || Double.isInfinite(d)) {
                sb.append("null");
            } else {
                sb.append(value);
            }
        } else if (value instanceof List<?>) {
            sb.append('[');
            List<?> list = (List<?>) value;
            for (int i = 0; i < list.size(); i++) {
                if (i > 0) sb.append(',');
                writeCanonicalJson(sb, list.get(i));
            }
            sb.append(']');
        } else if (value instanceof Map<?, ?>) {
            sb.append('{');
            boolean first = true;
            for (Map.Entry<?, ?> entry : ((Map<?, ?>) value).entrySet()) {
                if (!first) sb.append(',');
                first = false;
                writeCanonicalString(sb, String.valueOf(entry.getKey()));
                sb.append(':');
                writeCanonicalJson(sb, entry.getValue());
            }
            sb.append('}');
        } else {
            writeCanonicalString(sb, String.valueOf(value));
        }
    }

    private static void writeCanonicalString(StringBuilder sb, String s) {
        sb.append('"');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': sb.append("\\\""); break;
                case '\\': sb.append("\\\\"); break;
                case '\b': sb.append("\\b"); break;
                case '\f': sb.append("\\f"); break;
                case '\n': sb.append("\\n"); break;
                case '\r': sb.append("\\r"); break;
                case '\t': sb.append("\\t"); break;
                default:
                    if (c < 0x20) {
                        sb.append(String.format(Locale.ROOT, "\\u%04x", (int) c));
                    } else {
                        sb.append(c);
                    }
            }
        }
        sb.append('"');
    }

    private static String sha256Hex(byte[] input) {
        try {
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            byte[] hash = md.digest(input);
            char[] hex = new char[hash.length * 2];
            for (int i = 0; i < hash.length; i++) {
                int v = hash[i] & 0xFF;
                hex[i * 2] = HEX_LOWER[v >>> 4];
                hex[i * 2 + 1] = HEX_LOWER[v & 0x0F];
            }
            return new String(hex);
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException("SHA-256 unavailable", e);
        }
    }

    /**
     * Resolves Release 42 history_before delta splicing and X-Antigravity-Hourly-Only row derivation.
     * Returns false if history_before validation fails so caller can retry a clean full GET.
     */
    private static boolean resolveHistoryAndHourlyOnly(
            Map<String, Object> wire,
            boolean hourlyOnly,
            HistoryRequest historyReq
    ) throws IOException {
        if (wire == null) {
            throw new IOException("Empty usage payload");
        }
        boolean hasHistoryBefore = wire.containsKey("history_before");
        if (hourlyOnly || hasHistoryBefore) {
            List<Object> hourly = MiniJson.optList(wire, "hourly");
            if (hourly == null) {
                throw new IOException("Invalid hourly snapshot");
            }
            for (Object item : hourly) {
                if (!(item instanceof List)) {
                    throw new IOException("Invalid hourly row");
                }
            }
            if (hasHistoryBefore) {
                if (historyReq == null
                        || !isExactLong(wire.get("history_before"), historyReq.newest)
                        || !isValidHistoryDeltaHourly(hourly, historyReq.newest)) {
                    return false;
                }
                List<Object> combined = new ArrayList<>(hourly.size() + historyReq.history.size());
                combined.addAll(hourly);
                combined.addAll(historyReq.history);
                wire.put("hourly", combined);
                hourly = combined;
            }
            if (hourlyOnly || !wire.containsKey("rows")) {
                wire.put("rows", deriveRowsFromHourly(hourly));
            }
        }
        return true;
    }

    private static boolean isExactLong(Object obj, long expected) {
        if (obj instanceof Long) {
            return ((Long) obj).longValue() == expected;
        }
        if (obj instanceof Integer) {
            return ((Integer) obj).longValue() == expected;
        }
        return false;
    }

    private static boolean isValidHistoryDeltaHourly(List<Object> hourly, long expectedNewest) {
        if (hourly == null) return false;
        for (Object item : hourly) {
            if (!(item instanceof List)) return false;
            List<?> row = (List<?>) item;
            if (row.size() != 9 || !isExactLong(row.get(1), expectedNewest)) {
                return false;
            }
        }
        return true;
    }

    private static List<Object> deriveRowsFromHourly(List<Object> hourly) {
        if (hourly == null || hourly.isEmpty()) {
            return new ArrayList<>();
        }
        List<Object> rows = new ArrayList<>(hourly.size());
        for (Object item : hourly) {
            if (!(item instanceof List)) continue;
            List<?> cols = (List<?>) item;
            if (cols.size() < 4) continue;
            List<Object> row = new ArrayList<>(4);
            row.add(cols.get(0));
            row.add(cols.get(1));
            row.add(cols.get(2));
            row.add(cols.get(3));
            rows.add(row);
        }
        return rows;
    }

    private static boolean isDeltaResponse(String modeHeader, Map<String, Object> wire, boolean hasBase) {
        if (!hasBase) return false;
        String mode = modeHeader == null ? "" : modeHeader.trim();
        if (MODE_FULL.equals(mode)) return false;
        return MODE_DELTA.equals(mode) || MiniJson.optBoolean(wire, "delta", false);
    }

    private void applyWireSnap(GroupState state, Map<String, Object> wire, boolean delta) {
        String wireGroup = MiniJson.optString(wire, "group", "").trim();
        if (!wireGroup.isEmpty()) {
            state.group = wireGroup;
        }

        List<Object> members = MiniJson.optList(wire, "members");
        if (members != null) state.members = members;

        List<Object> cycleSplits = MiniJson.optList(wire, "cycle_splits");
        if (cycleSplits != null) state.cycleSplits = cycleSplits;

        Map<String, Object> colors = MiniJson.optObject(wire, "member_colors");
        if (colors != null) state.memberColors = colors;

        Object accountQuota = wire.get("account_quota");
        if (accountQuota != null) {
            state.accountQuota = accountQuota;
        } else if (!delta) {
            state.accountQuota = null;
        }

        List<Object> wireGroups = MiniJson.optList(wire, "groups");
        if (wireGroups != null && !wireGroups.isEmpty()) {
            List<Map<String, Object>> normalized = new ArrayList<>();
            for (Object item : wireGroups) {
                if (!(item instanceof Map)) continue;
                @SuppressWarnings("unchecked")
                Map<String, Object> g = (Map<String, Object>) item;
                String id = MiniJson.optString(g, "id", "").trim();
                String name = MiniJson.optString(g, "name", "").trim();
                if (BundleCodec.isValidGroupId(id) && !name.isEmpty()) {
                    Map<String, Object> entry = new LinkedHashMap<>();
                    entry.put("id", id);
                    entry.put("name", name);
                    normalized.add(entry);
                }
            }
            if (!normalized.isEmpty()) {
                state.groups = normalized;
            }
        }

        List<Object> incomingRows = MiniJson.optList(wire, "rows");
        List<Object> incomingHourly = MiniJson.optList(wire, "hourly");
        long oldestHour = MiniJson.optLong(wire, "oldest_hour", 0L);

        if (delta) {
            state.rows = mergeTuples(state.rows, incomingRows, oldestHour);
            state.hourly = mergeTuples(state.hourly, incomingHourly, oldestHour);
        } else {
            state.rows = incomingRows != null ? incomingRows : new ArrayList<>();
            state.hourly = incomingHourly != null ? incomingHourly : new ArrayList<>();
        }
    }

    private static List<Object> mergeTuples(List<Object> base, List<Object> incoming, long oldestHour) {
        Map<TupleKey, Object> merged = new LinkedHashMap<>();
        ingestTuples(merged, base, oldestHour);
        ingestTuples(merged, incoming, oldestHour);

        List<Map.Entry<TupleKey, Object>> entries = new ArrayList<>(merged.entrySet());
        entries.sort(Comparator
                .comparingLong((Map.Entry<TupleKey, Object> e) -> e.getKey().hour).reversed()
                .thenComparing(e -> e.getKey().member)
                .thenComparing(e -> e.getKey().model));

        List<Object> out = new ArrayList<>(entries.size());
        for (Map.Entry<TupleKey, Object> entry : entries) {
            out.add(entry.getValue());
        }
        return out;
    }

    private static void ingestTuples(Map<TupleKey, Object> map, List<Object> source, long oldestHour) {
        if (source == null) return;
        for (Object item : source) {
            TupleKey key = parseTupleKey(item);
            if (key == null) continue;
            if (oldestHour > 0 && key.hour < oldestHour) continue;
            map.put(key, item);
        }
    }

    private static TupleKey parseTupleKey(Object raw) {
        if (!(raw instanceof List)) return null;
        List<?> cols = (List<?>) raw;
        if (cols.size() < 3) return null;
        if (!(cols.get(0) instanceof String) || !(cols.get(1) instanceof Number) || !(cols.get(2) instanceof String)) {
            return null;
        }
        return new TupleKey((String) cols.get(0), ((Number) cols.get(1)).longValue(), (String) cols.get(2));
    }

    private Map<String, Object> buildFetchResult(GroupState state, String requestedGroup, String knownRev) {
        Map<String, Object> result = new LinkedHashMap<>();
        if (knownRev != null && !knownRev.isEmpty() && knownRev.equals(state.etag) && state.hasSnap) {
            result.put("status", 304);
            result.put("data", null);
            return result;
        }
        result.put("status", 200);
        result.put("data", buildPayload(state, requestedGroup));
        return result;
    }

    private Map<String, Object> buildPayload(GroupState state, String requestedGroup) {
        String effectiveGroup = !state.group.isEmpty()
                ? state.group
                : (!requestedGroup.isEmpty() ? requestedGroup : this.defaultGroup);
        String ownGroup = !this.defaultGroup.isEmpty() ? this.defaultGroup : effectiveGroup;
        List<Map<String, Object>> groups = (state.groups != null && !state.groups.isEmpty())
                ? state.groups
                : knownGroups;

        Map<String, Object> payload = new LinkedHashMap<>();
        payload.put("enabled", !this.teamUrl.isEmpty());
        payload.put("nickname", "移动端只读");
        payload.put("member", "");
        payload.put("group", effectiveGroup);
        payload.put("own_group", ownGroup);
        payload.put("is_peeking", true);
        payload.put("groups", groups.isEmpty() ? null : groups);
        payload.put("revision", state.etag);
        payload.put("status", state.status);
        payload.put("lastSync", state.lastSync > 0 ? state.lastSync : null);
        payload.put("members", state.members);
        payload.put("member_colors", state.memberColors);
        payload.put("rows", state.rows);
        payload.put("hourly", state.hourly);
        payload.put("cycle_splits", state.cycleSplits);
        payload.put("account_quota", state.accountQuota);
        return payload;
    }

    private Map<String, Object> buildEmptyPayload(String group, String status) {
        Map<String, Object> payload = new LinkedHashMap<>();
        payload.put("enabled", false);
        payload.put("nickname", "移动端只读");
        payload.put("member", "");
        payload.put("group", group);
        payload.put("own_group", group);
        payload.put("is_peeking", true);
        payload.put("groups", null);
        payload.put("revision", "");
        payload.put("status", status);
        payload.put("lastSync", null);
        payload.put("members", Collections.emptyList());
        payload.put("member_colors", Collections.emptyMap());
        payload.put("rows", Collections.emptyList());
        payload.put("hourly", Collections.emptyList());
        payload.put("cycle_splits", Collections.emptyList());
        payload.put("account_quota", null);
        return payload;
    }

    private GroupState hydrateState(String stateKey) {
        GroupState state = new GroupState();
        if (store == null) return state;
        String raw = store.load(stateKey);
        if (raw == null || raw.isEmpty()) return state;
        try {
            Map<String, Object> saved = MiniJson.parseObject(raw);
            state.group = MiniJson.optString(saved, "group", "");
            state.etag = MiniJson.optString(saved, "etag", "");
            state.cursor = MiniJson.optString(saved, "cursor", "");
            state.lastSync = MiniJson.optLong(saved, "lastSync", 0L);
            state.status = "缓存数据";
            List<Object> members = MiniJson.optList(saved, "members");
            if (members != null) state.members = members;
            List<Object> hourly = MiniJson.optList(saved, "hourly");
            List<Object> rows = MiniJson.optList(saved, "rows");
            if (hourly != null && !hourly.isEmpty()) {
                state.hourly = hourly;
                state.rows = deriveRowsFromHourly(hourly);
            } else if (rows != null) {
                state.rows = rows;
                state.hourly = hourly != null ? hourly : new ArrayList<>();
            } else {
                state.hourly = new ArrayList<>();
                state.rows = new ArrayList<>();
            }
            List<Object> splits = MiniJson.optList(saved, "cycle_splits");
            if (splits != null) state.cycleSplits = splits;
            Map<String, Object> colors = MiniJson.optObject(saved, "member_colors");
            if (colors != null) state.memberColors = colors;
            state.accountQuota = saved.get("account_quota");
            List<Object> groups = MiniJson.optList(saved, "groups");
            if (groups != null) {
                List<Map<String, Object>> normalized = new ArrayList<>();
                for (Object item : groups) {
                    if (item instanceof Map) {
                        @SuppressWarnings("unchecked")
                        Map<String, Object> g = (Map<String, Object>) item;
                        normalized.add(g);
                    }
                }
                if (!normalized.isEmpty()) {
                    state.groups = normalized;
                    if (knownGroups.isEmpty()) knownGroups = normalized;
                }
            }
            state.hasSnap = true;
        } catch (RuntimeException ignored) {
            // Ignore corrupted cache
        }
        return state;
    }

    private void persistState(String stateKey, GroupState state) {
        if (store == null) return;
        Map<String, Object> saved = new LinkedHashMap<>();
        saved.put("group", state.group);
        saved.put("etag", state.etag);
        saved.put("cursor", state.cursor);
        saved.put("lastSync", state.lastSync);
        saved.put("members", state.members);
        if ((state.hourly == null || state.hourly.isEmpty()) && state.rows != null && !state.rows.isEmpty()) {
            saved.put("rows", state.rows);
        }
        saved.put("hourly", state.hourly);
        saved.put("cycle_splits", state.cycleSplits);
        saved.put("member_colors", state.memberColors);
        saved.put("account_quota", state.accountQuota);
        saved.put("groups", state.groups);
        store.save(stateKey, MiniJson.stringify(saved));
    }

    private static boolean isDevVersion(String ver) {
        if (ver == null) return true;
        String clean = ver.trim().toLowerCase(Locale.ROOT);
        return clean.isEmpty() || "dev".equals(clean) || !clean.matches("^v?\\d+\\.\\d+\\.\\d+.*");
    }

    private static int compareSemver(String cur, String latest) {
        int[] a = parseSemver(cur);
        int[] b = parseSemver(latest);
        if (a == null || b == null) return 0;
        for (int i = 0; i < 3; i++) {
            if (a[i] != b[i]) return Integer.compare(a[i], b[i]);
        }
        return 0;
    }

    private static int[] parseSemver(String raw) {
        if (raw == null) return null;
        String clean = raw.trim();
        if (clean.startsWith("v") || clean.startsWith("V")) {
            clean = clean.substring(1);
        }
        int dash = clean.indexOf('-');
        if (dash >= 0) clean = clean.substring(0, dash);
        String[] parts = clean.split("\\.");
        if (parts.length < 3) return null;
        try {
            return new int[]{
                    Integer.parseInt(parts[0]),
                    Integer.parseInt(parts[1]),
                    Integer.parseInt(parts[2])
            };
        } catch (NumberFormatException e) {
            return null;
        }
    }

    private static String sanitizeGithubUrl(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "";
        try {
            URI u = new URI(raw.trim());
            if (!"https".equalsIgnoreCase(u.getScheme())) return "";
            String host = u.getHost() == null ? "" : u.getHost().toLowerCase(Locale.ROOT);
            if ("github.com".equals(host) || host.endsWith(".github.com") || host.endsWith(".githubusercontent.com")) {
                return u.toString();
            }
            return "";
        } catch (Exception e) {
            return "";
        }
    }

    static final class HistoryRequest {
        final long newest;
        final List<Object> history;
        final String digest;

        HistoryRequest(long newest, List<Object> history, String digest) {
            this.newest = newest;
            this.history = history;
            this.digest = digest;
        }
    }

    private static final class HttpResp {
        final int code;
        final String etag;
        final String cursor;
        final String cursorMode;
        final boolean hourlyOnly;
        final String body;

        HttpResp(int code, String etag, String cursor, String cursorMode, boolean hourlyOnly, String body) {
            this.code = code;
            this.etag = etag;
            this.cursor = cursor;
            this.cursorMode = cursorMode;
            this.hourlyOnly = hourlyOnly;
            this.body = body;
        }
    }

    private static final class TupleKey {
        final String member;
        final long hour;
        final String model;

        TupleKey(String member, long hour, String model) {
            this.member = member;
            this.hour = hour;
            this.model = model;
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof TupleKey)) return false;
            TupleKey other = (TupleKey) o;
            return hour == other.hour && member.equals(other.member) && model.equals(other.model);
        }

        @Override
        public int hashCode() {
            int h = member.hashCode();
            h = 31 * h + Long.hashCode(hour);
            h = 31 * h + model.hashCode();
            return h;
        }
    }

    private static final class GroupState {
        String group = "";
        String etag = "";
        String cursor = "";
        long lastSync = 0L;
        long lastFetchMs = 0L;
        boolean hasSnap = false;
        String status = "等待首次同步";
        List<Object> members = new ArrayList<>();
        List<Object> rows = new ArrayList<>();
        List<Object> hourly = new ArrayList<>();
        List<Object> cycleSplits = new ArrayList<>();
        Map<String, Object> memberColors = new LinkedHashMap<>();
        Object accountQuota = null;
        List<Map<String, Object>> groups = Collections.emptyList();
    }
}
