package com.syyhunfhds.antigravitydashboard;

import android.content.Context;
import android.content.SharedPreferences;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;

/**
 * App-private SharedPreferences and cache file store for Android settings and group snapshots.
 */
public final class AppPrefs implements SnapshotStore {
    private static final String PREFS_NAME = "ag_dashboard_prefs";
    private static final String KEY_TEAM_URL = "team_url";
    private static final String KEY_CA_PEM = "ca_pem";
    private static final String KEY_DEFAULT_GROUP = "default_group";
    private static final String KEY_THEME = "theme";
    private static final String KEY_UPDATE_ENABLED = "update_enabled";
    private static final String KEY_UPDATE_REPO = "update_repo";

    public static final String DEFAULT_UPDATE_REPO = "SyYhunfhds/antigravity-token-dashboard-go";
    private static final String CACHE_PREFIX = "cached_team_";
    private static final String CACHE_SUFFIX = ".json";

    private final SharedPreferences prefs;
    private final File cacheDir;

    public AppPrefs(Context context) {
        Context appCtx = context.getApplicationContext();
        this.prefs = appCtx.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE);
        this.cacheDir = appCtx.getCacheDir();
    }

    public String getTeamUrl() {
        return prefs.getString(KEY_TEAM_URL, "");
    }

    public String getCaPem() {
        return prefs.getString(KEY_CA_PEM, "");
    }

    public String getDefaultGroup() {
        return prefs.getString(KEY_DEFAULT_GROUP, "");
    }

    public String getTheme() {
        return prefs.getString(KEY_THEME, "");
    }

    public boolean isUpdateEnabled() {
        return prefs.getBoolean(KEY_UPDATE_ENABLED, true);
    }

    public String getUpdateRepo() {
        String repo = prefs.getString(KEY_UPDATE_REPO, DEFAULT_UPDATE_REPO);
        return (repo == null || repo.trim().isEmpty()) ? DEFAULT_UPDATE_REPO : repo.trim();
    }

    public void saveTeamSettings(String teamUrl, String caPem, String defaultGroup, boolean updateEnabled, String updateRepo) {
        String cleanUrl = BundleCodec.trimRightSlashes(teamUrl == null ? "" : teamUrl.trim());
        String cleanPem = caPem == null ? "" : caPem.trim();
        String cleanGroup = defaultGroup == null ? "" : defaultGroup.trim();
        String cleanRepo = (updateRepo == null || updateRepo.trim().isEmpty())
                ? DEFAULT_UPDATE_REPO
                : updateRepo.trim();

        prefs.edit()
                .putString(KEY_TEAM_URL, cleanUrl)
                .putString(KEY_CA_PEM, cleanPem)
                .putString(KEY_DEFAULT_GROUP, cleanGroup)
                .putBoolean(KEY_UPDATE_ENABLED, updateEnabled)
                .putString(KEY_UPDATE_REPO, cleanRepo)
                .apply();
    }

    public void saveTheme(String theme) {
        if ("dark".equals(theme) || "light".equals(theme)) {
            prefs.edit().putString(KEY_THEME, theme).apply();
        }
    }

    @Override
    public String load(String groupKey) {
        File file = cacheFile(groupKey);
        if (!file.isFile()) return null;
        try (FileInputStream in = new FileInputStream(file);
             ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buf = new byte[4096];
            int n;
            while ((n = in.read(buf)) >= 0) {
                out.write(buf, 0, n);
            }
            return new String(out.toByteArray(), StandardCharsets.UTF_8);
        } catch (IOException e) {
            return null;
        }
    }

    @Override
    public void save(String groupKey, String json) {
        if (json == null) return;
        File file = cacheFile(groupKey);
        File tmp = new File(cacheDir, file.getName() + ".tmp");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(json.getBytes(StandardCharsets.UTF_8));
            out.flush();
        } catch (IOException e) {
            return;
        }
        if (!tmp.renameTo(file)) {
            // Fallback overwrite
            try (FileOutputStream out = new FileOutputStream(file)) {
                out.write(json.getBytes(StandardCharsets.UTF_8));
                out.flush();
            } catch (IOException ignored) {
                // ignore
            } finally {
                //noinspection ResultOfMethodCallIgnored
                tmp.delete();
            }
        }
    }

    @Override
    public void clearAll() {
        File[] files = cacheDir.listFiles();
        if (files == null) return;
        for (File f : files) {
            String name = f.getName();
            if (name.startsWith(CACHE_PREFIX) && name.endsWith(CACHE_SUFFIX)) {
                //noinspection ResultOfMethodCallIgnored
                f.delete();
            }
        }
    }

    private File cacheFile(String groupKey) {
        String safe = sanitizeKey(groupKey);
        return new File(cacheDir, CACHE_PREFIX + safe + CACHE_SUFFIX);
    }

    private static String sanitizeKey(String raw) {
        if (raw == null || raw.isEmpty()) return "default";
        StringBuilder sb = new StringBuilder(raw.length());
        for (int i = 0; i < raw.length(); i++) {
            char c = raw.charAt(i);
            if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
                sb.append(c);
            }
        }
        return sb.length() == 0 ? "default" : sb.toString();
    }
}
