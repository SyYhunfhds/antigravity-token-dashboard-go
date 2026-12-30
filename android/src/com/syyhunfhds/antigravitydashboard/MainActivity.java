package com.syyhunfhds.antigravitydashboard;

import android.annotation.SuppressLint;
import android.app.Activity;
import android.content.Intent;
import android.content.res.Configuration;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.View;
import android.view.Window;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;

/**
 * Single-Activity Android WebView shell hosting the Antigravity read-only family dashboard.
 */
public final class MainActivity extends Activity {
    private static final int COLOR_DARK_BG = Color.parseColor("#080A0F");
    private static final int COLOR_DARK_NAV = Color.parseColor("#121620");
    private static final int COLOR_LIGHT_BG = Color.parseColor("#F8FAFC");
    private static final int COLOR_LIGHT_NAV = Color.parseColor("#FFFFFF");

    private WebView webView;
    private AppPrefs prefs;
    private TeamHttpClient teamClient;
    private AndroidBridge bridge;
    private AssetInterceptor interceptor;
    private boolean hasPausedOnce = false;

    @SuppressLint("SetJavaScriptEnabled")
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        prefs = new AppPrefs(this);
        teamClient = new TeamHttpClient(prefs, BuildMeta.APP_VERSION);
        teamClient.configure(
                prefs.getTeamUrl(),
                prefs.getCaPem(),
                prefs.getDefaultGroup(),
                prefs.isUpdateEnabled(),
                prefs.getUpdateRepo()
        );
        interceptor = new AssetInterceptor(getAssets());

        boolean initialDark = resolveInitialDarkTheme();

        webView = new WebView(this);
        webView.setBackgroundColor(initialDark ? COLOR_DARK_BG : COLOR_LIGHT_BG);
        webView.setOverScrollMode(View.OVER_SCROLL_NEVER);

        WebSettings settings = webView.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setDatabaseEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setTextZoom(100);
        settings.setMediaPlaybackRequiresUserGesture(true);

        bridge = new AndroidBridge(this, webView, prefs, teamClient);
        webView.addJavascriptInterface(bridge, "__AG_ANDROID__");

        webView.setWebViewClient(new WebViewClient() {
            @Override
            public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                return interceptor.intercept(request.getUrl());
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                Uri uri = request.getUrl();
                if (uri == null) return false;
                String scheme = uri.getScheme();
                if ("agteam".equalsIgnoreCase(scheme)) {
                    dispatchBundleToJs(uri.toString());
                    return true;
                }
                if (AssetInterceptor.ASSET_HOST.equalsIgnoreCase(uri.getHost())) {
                    return false;
                }
                if ("https".equalsIgnoreCase(scheme)) {
                    try {
                        startActivity(new Intent(Intent.ACTION_VIEW, uri));
                    } catch (Exception ignored) {
                        // ignore
                    }
                    return true;
                }
                return true;
            }
        });

        FrameLayout root = new FrameLayout(this);
        root.setLayoutParams(new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.MATCH_PARENT
        ));
        root.addView(webView, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.MATCH_PARENT
        ));
        setContentView(root);
        applySystemBarsTheme(initialDark);

        captureIntentBundle(getIntent(), false);
        webView.loadUrl(AssetInterceptor.START_URL);
    }

    @Override
    protected void onPause() {
        hasPausedOnce = true;
        if (bridge != null) {
            bridge.setPaused(true);
        } else if (teamClient != null) {
            teamClient.setPaused(true);
        }
        if (webView != null) {
            webView.onPause();
        }
        super.onPause();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (bridge != null) {
            bridge.setPaused(false);
        } else if (teamClient != null) {
            teamClient.setPaused(false);
        }
        if (webView != null) {
            webView.onResume();
            if (hasPausedOnce) {
                hasPausedOnce = false;
                dispatchResumeToJs();
            }
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        captureIntentBundle(intent, true);
    }

    @Override
    @SuppressWarnings("deprecation")
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
            return;
        }
        super.onBackPressed();
    }

    @Override
    protected void onDestroy() {
        if (bridge != null) {
            bridge.shutdown();
        }
        if (webView != null) {
            webView.removeJavascriptInterface("__AG_ANDROID__");
            webView.destroy();
            webView = null;
        }
        super.onDestroy();
    }

    public void applySystemBarsTheme(boolean dark) {
        try {
            Window window = getWindow();
            if (window == null) return;
            window.addFlags(WindowManager.LayoutParams.FLAG_DRAWS_SYSTEM_BAR_BACKGROUNDS);

            int statusColor = dark ? COLOR_DARK_BG : COLOR_LIGHT_BG;
            int navColor = dark ? COLOR_DARK_NAV : COLOR_LIGHT_NAV;
            window.setStatusBarColor(statusColor);
            window.setNavigationBarColor(navColor);
            if (webView != null) {
                webView.setBackgroundColor(statusColor);
            }

            View decor = window.getDecorView();
            if (decor == null) return;

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                WindowInsetsController ctrl = window.getInsetsController();
                if (ctrl != null) {
                    int mask = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
                            | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
                    ctrl.setSystemBarsAppearance(dark ? 0 : mask, mask);
                }
            } else {
                @SuppressWarnings("deprecation")
                int flags = decor.getSystemUiVisibility();
                if (dark) {
                    flags &= ~View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
                    flags &= ~View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
                } else {
                    flags |= View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
                    flags |= View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
                }
                @SuppressWarnings("deprecation")
                final int nextFlags = flags;
                decor.setSystemUiVisibility(nextFlags);
            }
        } catch (Throwable ignored) {
            // Never allow OEM system-bar quirks to crash Activity startup
        }
    }

    private boolean resolveInitialDarkTheme() {
        String saved = prefs.getTheme();
        if ("dark".equals(saved)) return true;
        if ("light".equals(saved)) return false;
        int mode = getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK;
        return mode == Configuration.UI_MODE_NIGHT_YES;
    }

    private void captureIntentBundle(Intent intent, boolean dispatchImmediately) {
        if (intent == null) return;
        Uri data = intent.getData();
        if (data == null || !"agteam".equalsIgnoreCase(data.getScheme())) return;
        String raw = data.toString();
        bridge.setPendingBundle(raw);
        if (dispatchImmediately) {
            dispatchBundleToJs(raw);
        }
    }

    private void dispatchBundleToJs(String uri) {
        if (webView == null || uri == null || uri.isEmpty()) return;
        String js = "window.dispatchEvent(new CustomEvent('ag-android-bundle', { detail: "
                + MiniJson.quote(uri) + " }));";
        webView.post(() -> {
            if (webView != null) {
                webView.evaluateJavascript(js, null);
            }
        });
    }

    private void dispatchResumeToJs() {
        if (webView == null) return;
        String js = "(function(){try{"
                + "window.dispatchEvent(new CustomEvent('ag-android-resume'));"
                + "if(typeof document!=='undefined'&&!document.hidden){"
                + "document.dispatchEvent(new Event('visibilitychange'));"
                + "}"
                + "}catch(e){}})();";
        webView.post(() -> {
            if (webView != null) {
                webView.evaluateJavascript(js, null);
            }
        });
    }
}
