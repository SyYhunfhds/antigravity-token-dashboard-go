package com.syyhunfhds.antigravitydashboard;

import android.content.Intent;
import android.net.Uri;
import android.webkit.JavascriptInterface;
import android.webkit.WebView;

import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicReference;

/**
 * JavascriptInterface bridge between the embedded React SPA and native Android HTTP/storage/system bars.
 */
public final class AndroidBridge {
    private final MainActivity activity;
    private final WebView webView;
    private final AppPrefs prefs;
    private final TeamHttpClient client;
    private final ExecutorService executor = Executors.newFixedThreadPool(4);
    private final AtomicReference<String> pendingBundle = new AtomicReference<>("");

    public AndroidBridge(MainActivity activity, WebView webView, AppPrefs prefs, TeamHttpClient client) {
        this.activity = activity;
        this.webView = webView;
        this.prefs = prefs;
        this.client = client;
    }

    public void setPendingBundle(String uri) {
        if (uri != null && uri.trim().startsWith(BundleCodec.BUNDLE_PREFIX)) {
            pendingBundle.set(uri.trim());
        }
    }

    public void setPaused(boolean paused) {
        client.setPaused(paused);
    }

    public void shutdown() {
        executor.shutdownNow();
    }

    @JavascriptInterface
    public boolean isAndroid() {
        return true;
    }

    @JavascriptInterface
    public String getVersion() {
        return BuildMeta.APP_VERSION;
    }

    @JavascriptInterface
    public void invoke(String reqId, String action, String payloadJson) {
        executor.execute(() -> {
            String resultJson;
            try {
                Map<String, Object> req = (payloadJson == null || payloadJson.trim().isEmpty())
                        ? Collections.emptyMap()
                        : MiniJson.parseObject(payloadJson);
                Object res = dispatch(action, req);
                Map<String, Object> envelope = new LinkedHashMap<>();
                envelope.put("ok", true);
                envelope.put("data", res);
                resultJson = MiniJson.stringify(envelope);
            } catch (Exception e) {
                Map<String, Object> envelope = new LinkedHashMap<>();
                envelope.put("ok", false);
                envelope.put("error", e.getMessage() != null ? e.getMessage() : "操作失败");
                resultJson = MiniJson.stringify(envelope);
            }
            String js = "window.__AG_ANDROID_RESOLVE__ && window.__AG_ANDROID_RESOLVE__("
                    + MiniJson.quote(reqId) + "," + MiniJson.quote(resultJson) + ");";
            webView.post(() -> webView.evaluateJavascript(js, null));
        });
    }

    private Object dispatch(String action, Map<String, Object> req) {
        if (action == null) {
            throw new IllegalArgumentException("Missing action");
        }
        switch (action) {
            case "get_team_usage":
                return handleGetTeamUsage(req);
            case "get_settings":
                return buildSettingsResponse();
            case "save_settings":
                return handleSaveSettings(req);
            case "import_bundle":
                return handleImportBundle(req);
            case "clear_cache":
                client.clearCache();
                return Collections.singletonMap("cleared", true);
            case "get_update":
                return client.getCachedUpdateStatus();
            case "check_update":
                return client.checkGithubRelease(true);
            case "set_theme":
                return handleSetTheme(req);
            case "open_external":
                return handleOpenExternal(req);
            case "get_pending_bundle":
                String uri = pendingBundle.getAndSet("");
                return Collections.singletonMap("uri", uri);
            default:
                throw new IllegalArgumentException("Unsupported action: " + action);
        }
    }

    private Object handleGetTeamUsage(Map<String, Object> req) {
        String group = MiniJson.optString(req, "group", "");
        String revision = MiniJson.optString(req, "revision", "");
        boolean force = MiniJson.optBoolean(req, "force", false);
        return client.fetchGroup(group, revision, force);
    }

    private Object handleSaveSettings(Map<String, Object> req) {
        Map<String, Object> telemetry = MiniJson.optObject(req, "telemetry");
        Map<String, Object> update = MiniJson.optObject(req, "update");

        String teamUrl = telemetry != null ? MiniJson.optString(telemetry, "team_url", "") : prefs.getTeamUrl();
        String caPem = telemetry != null && telemetry.containsKey("ca_pem")
                ? MiniJson.optString(telemetry, "ca_pem", "")
                : prefs.getCaPem();
        String defaultGroup = telemetry != null && telemetry.containsKey("default_group")
                ? MiniJson.optString(telemetry, "default_group", "")
                : prefs.getDefaultGroup();
        boolean updateEnabled = update != null ? MiniJson.optBoolean(update, "enabled", true) : prefs.isUpdateEnabled();
        String updateRepo = update != null ? MiniJson.optString(update, "repo", AppPrefs.DEFAULT_UPDATE_REPO) : prefs.getUpdateRepo();

        String cleanUrl = BundleCodec.trimRightSlashes(teamUrl.trim());
        String cleanPem = caPem.trim();
        String cleanGroup = defaultGroup.trim();

        if (!cleanUrl.isEmpty()) {
            BundleCodec.validateUrl(cleanUrl);
        }
        if (!cleanPem.isEmpty()) {
            BundleCodec.validateCaPem(cleanPem);
        }
        if (!cleanGroup.isEmpty() && !BundleCodec.isValidGroupId(cleanGroup)) {
            throw new IllegalArgumentException("默认家庭组 ID 格式无效");
        }

        prefs.saveTeamSettings(cleanUrl, cleanPem, cleanGroup, updateEnabled, updateRepo);
        client.configure(cleanUrl, cleanPem, cleanGroup, updateEnabled, updateRepo);
        client.clearCache();

        Map<String, Object> res = buildSettingsResponse();
        res.put("reloaded", Collections.singletonList("telemetry"));
        return res;
    }

    private Object handleImportBundle(Map<String, Object> req) {
        String uri = MiniJson.optString(req, "uri", "");
        boolean applyGroup = MiniJson.optBoolean(req, "apply_group", true);
        BundleCodec.BundleData bundle = BundleCodec.decode(uri);

        String nextGroup = (applyGroup && !bundle.group.isEmpty()) ? bundle.group : prefs.getDefaultGroup();
        prefs.saveTeamSettings(
                bundle.url,
                bundle.caPem,
                nextGroup,
                prefs.isUpdateEnabled(),
                prefs.getUpdateRepo()
        );
        client.configure(bundle.url, bundle.caPem, nextGroup, prefs.isUpdateEnabled(), prefs.getUpdateRepo());
        client.clearCache();

        Map<String, Object> res = new LinkedHashMap<>();
        res.put("ok", true);
        res.put("url", bundle.url);
        res.put("team_url", bundle.url);
        res.put("has_ca", !bundle.caPem.isEmpty());
        res.put("ca_file", "");
        res.put("group", bundle.group);
        res.put("group_applied", applyGroup && !bundle.group.isEmpty());
        res.put("settings_response", buildSettingsResponse());
        return res;
    }

    private Object handleSetTheme(Map<String, Object> req) {
        String theme = MiniJson.optString(req, "theme", "light");
        prefs.saveTheme(theme);
        activity.runOnUiThread(() -> activity.applySystemBarsTheme("dark".equals(theme)));
        return Collections.singletonMap("theme", theme);
    }

    private Object handleOpenExternal(Map<String, Object> req) {
        String url = MiniJson.optString(req, "url", "").trim();
        if (!url.startsWith("https://")) {
            throw new IllegalArgumentException("仅允许打开 HTTPS 外部链接");
        }
        activity.runOnUiThread(() -> {
            try {
                Intent intent = new Intent(Intent.ACTION_VIEW, Uri.parse(url));
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception ignored) {
                // ignore if no browser installed
            }
        });
        return Collections.singletonMap("opened", true);
    }

    private Map<String, Object> buildSettingsResponse() {
        String teamUrl = prefs.getTeamUrl();
        String caPem = prefs.getCaPem();
        String defaultGroup = prefs.getDefaultGroup();
        boolean updateEnabled = prefs.isUpdateEnabled();
        String updateRepo = prefs.getUpdateRepo();

        Map<String, Object> res = new LinkedHashMap<>();
        res.put("config_path", "Android App SharedPreferences");
        res.put("config_exists", !teamUrl.isEmpty());
        res.put("restart_required", false);
        res.put("settings", buildSettingsObj(teamUrl, caPem, defaultGroup, updateEnabled, updateRepo));
        res.put("defaults", buildSettingsObj("", "", "", true, AppPrefs.DEFAULT_UPDATE_REPO));
        return res;
    }

    private static Map<String, Object> buildSettingsObj(
            String teamUrl,
            String caPem,
            String defaultGroup,
            boolean updateEnabled,
            String updateRepo
    ) {
        Map<String, Object> server = new LinkedHashMap<>();
        server.put("port", 18765);
        server.put("interval_seconds", 60);
        server.put("antigravity_dir", "");

        Map<String, Object> logger = new LinkedHashMap<>();
        logger.put("path", "");
        logger.put("rotate_size_mb", 10);
        logger.put("rotate_expire_days", 7);
        logger.put("rotate_backup_compress", 9);

        Map<String, Object> telemetry = new LinkedHashMap<>();
        telemetry.put("team_enabled", !teamUrl.isEmpty());
        telemetry.put("team_url", teamUrl);
        telemetry.put("ca_file", "");
        telemetry.put("ca_pem", caPem);
        telemetry.put("default_group", defaultGroup);

        Map<String, Object> update = new LinkedHashMap<>();
        update.put("enabled", updateEnabled);
        update.put("repo", updateRepo);
        update.put("check_interval_minutes", 360);

        Map<String, Object> root = new LinkedHashMap<>();
        root.put("server", server);
        root.put("logger", logger);
        root.put("telemetry", telemetry);
        root.put("update", update);
        return root;
    }
}
