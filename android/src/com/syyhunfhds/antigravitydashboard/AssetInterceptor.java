package com.syyhunfhds.antigravitydashboard;

import android.content.res.AssetManager;
import android.net.Uri;
import android.webkit.WebResourceResponse;

import java.io.IOException;
import java.io.InputStream;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;

/**
 * Intercepts https://appassets.androidplatform.net/* requests and serves assets/dashboard/* directly.
 */
public final class AssetInterceptor {
    public static final String ASSET_HOST = "appassets.androidplatform.net";
    public static final String START_URL = "https://" + ASSET_HOST + "/index.html";
    private static final String ASSET_ROOT = "dashboard";

    private final AssetManager assets;

    public AssetInterceptor(AssetManager assets) {
        this.assets = assets;
    }

    public WebResourceResponse intercept(Uri uri) {
        if (uri == null || !ASSET_HOST.equalsIgnoreCase(uri.getHost())) {
            return null;
        }

        String path = uri.getPath();
        if (path == null || path.isEmpty() || "/".equals(path)) {
            path = "/index.html";
        }

        // Prevent path traversal
        String cleanPath = path.startsWith("/") ? path.substring(1) : path;
        if (cleanPath.contains("..")) {
            return null;
        }

        String assetPath = ASSET_ROOT + "/" + cleanPath;
        InputStream stream = openAssetQuietly(assetPath);
        if (stream == null && !hasFileExtension(cleanPath)) {
            // SPA fallback to index.html
            cleanPath = "index.html";
            stream = openAssetQuietly(ASSET_ROOT + "/index.html");
        }
        if (stream == null) {
            return null;
        }

        String mime = guessMime(cleanPath);
        String encoding = isTextMime(mime) ? "utf-8" : null;
        Map<String, String> headers = new HashMap<>();
        headers.put("Cache-Control", cleanPath.startsWith("assets/") ? "public, max-age=31536000" : "no-cache");

        return new WebResourceResponse(mime, encoding, 200, "OK", headers, stream);
    }

    private InputStream openAssetQuietly(String assetPath) {
        try {
            return assets.open(assetPath);
        } catch (IOException e) {
            return null;
        }
    }

    private static boolean hasFileExtension(String path) {
        int slash = path.lastIndexOf('/');
        int dot = path.lastIndexOf('.');
        return dot > slash && dot < path.length() - 1;
    }

    private static boolean isTextMime(String mime) {
        return mime.startsWith("text/")
                || "application/javascript".equals(mime)
                || "application/json".equals(mime)
                || "image/svg+xml".equals(mime);
    }

    private static String guessMime(String path) {
        String lower = path.toLowerCase(Locale.ROOT);
        if (lower.endsWith(".html") || lower.endsWith(".htm")) return "text/html";
        if (lower.endsWith(".js") || lower.endsWith(".mjs")) return "application/javascript";
        if (lower.endsWith(".css")) return "text/css";
        if (lower.endsWith(".json")) return "application/json";
        if (lower.endsWith(".svg")) return "image/svg+xml";
        if (lower.endsWith(".png")) return "image/png";
        if (lower.endsWith(".ico")) return "image/x-icon";
        if (lower.endsWith(".jpg") || lower.endsWith(".jpeg")) return "image/jpeg";
        if (lower.endsWith(".webp")) return "image/webp";
        if (lower.endsWith(".woff2")) return "font/woff2";
        if (lower.endsWith(".woff")) return "font/woff";
        if (lower.endsWith(".ttf")) return "font/ttf";
        return "application/octet-stream";
    }
}
