package com.botc.aistoryteller;

import android.Manifest;
import android.annotation.SuppressLint;
import android.app.AlertDialog;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.PermissionRequest;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.Toast;

import androidx.annotation.NonNull;
import androidx.appcompat.app.AppCompatActivity;
import androidx.core.app.ActivityCompat;
import androidx.core.content.ContextCompat;
import androidx.core.content.FileProvider;
import androidx.core.graphics.Insets;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowInsetsCompat;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.BufferedInputStream;
import java.io.BufferedReader;
import java.io.File;
import java.io.FileInputStream;
import java.security.MessageDigest;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public class MainActivity extends AppCompatActivity {

    private static final String PREFS_NAME = "botc_android_prefs";
    private static final String KEY_SERVER_URL = "server_url";
    private static final int REQ_WEB_MEDIA = 1001;
    private static final int REQ_FILE_CHOOSER = 1002;

    private WebView webView;
    private PermissionRequest pendingWebPermission;
    private ValueCallback<Uri[]> filePathCallback;
    private long lastBackPressMs = 0L;
    private final ExecutorService ioPool = Executors.newSingleThreadExecutor();
    private final Handler mainHandler = new Handler(Looper.getMainLooper());

    @SuppressLint("SetJavaScriptEnabled")
    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        // Keep screen awake during nights & discussions
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);

        // Wrap WebView in a dark FrameLayout and apply systemBars + IME WindowInsets padding
        // so Android 15 (targetSdk 35) edge-to-edge mode physically shrinks the WebView above the soft keyboard.
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#14141e"));

        webView = new WebView(this);
        webView.setBackgroundColor(Color.parseColor("#14141e"));
        root.addView(webView, new FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.MATCH_PARENT
        ));
        setContentView(root);

        ViewCompat.setOnApplyWindowInsetsListener(root, (v, windowInsets) -> {
            Insets bars = windowInsets.getInsets(WindowInsetsCompat.Type.systemBars());
            Insets ime = windowInsets.getInsets(WindowInsetsCompat.Type.ime());
            int bottom = Math.max(bars.bottom, ime.bottom);
            v.setPadding(bars.left, bars.top, bars.right, bottom);
            return WindowInsetsCompat.CONSUMED;
        });
        ViewCompat.requestApplyInsets(root);

        WebSettings settings = webView.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setDatabaseEnabled(true);
        settings.setMediaPlaybackRequiresUserGesture(false);
        settings.setAllowFileAccess(false);
        settings.setCacheMode(WebSettings.LOAD_DEFAULT);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setUserAgentString(settings.getUserAgentString() + " BotcAndroidApp/" + BuildConfig.VERSION_NAME);

        webView.addJavascriptInterface(new NativeBridge(), "BotcAndroid");

        webView.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                Uri uri = request.getUrl();
                if (uri == null) return false;
                String host = uri.getHost();
                String serverHost = Uri.parse(getServerUrl()).getHost();
                if (host != null && serverHost != null && host.equalsIgnoreCase(serverHost)) {
                    return false;
                }
                // Open external links (e.g. GitHub Release downloads) in system browser
                try {
                    startActivity(new Intent(Intent.ACTION_VIEW, uri));
                    return true;
                } catch (Exception ignored) {
                    return false;
                }
            }

            @Override
            public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (request != null && request.isForMainFrame()) {
                    mainHandler.post(() -> showConnectionErrorDialog(getServerUrl()));
                }
            }
        });

        webView.setWebChromeClient(new WebChromeClient() {
            @Override
            public void onPermissionRequest(final PermissionRequest request) {
                mainHandler.post(() -> handleWebPermissionRequest(request));
            }

            @Override
            public boolean onShowFileChooser(WebView webView, ValueCallback<Uri[]> callback, FileChooserParams fileChooserParams) {
                if (filePathCallback != null) {
                    filePathCallback.onReceiveValue(null);
                }
                filePathCallback = callback;
                try {
                    Intent intent = fileChooserParams != null ? fileChooserParams.createIntent() : new Intent(Intent.ACTION_GET_CONTENT);
                    if (intent.getType() == null) {
                        intent.setType("image/*");
                    }
                    startActivityForResult(intent, REQ_FILE_CHOOSER);
                    return true;
                } catch (Exception e) {
                    filePathCallback = null;
                    return false;
                }
            }
        });

        loadInitialUrl(getIntent());
        checkAppUpdate(false);
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        loadInitialUrl(intent);
    }

    private void loadInitialUrl(Intent intent) {
        String target = getServerUrl();
        if (intent != null && Intent.ACTION_VIEW.equals(intent.getAction()) && intent.getData() != null) {
            Uri data = intent.getData();
            if ("botc".equalsIgnoreCase(data.getScheme())) {
                String room = data.getHost();
                String inv = data.getQueryParameter("inv");
                if (room != null && !room.isEmpty()) {
                    target = trimTrailingSlash(target) + "/#" + room
                            + (inv != null && !inv.isEmpty() ? "?inv=" + Uri.encode(inv) : "");
                }
            }
        }
        webView.loadUrl(target);
    }

    private String getServerUrl() {
        SharedPreferences sp = getSharedPreferences(PREFS_NAME, MODE_PRIVATE);
        String saved = sp.getString(KEY_SERVER_URL, "");
        if (saved == null || saved.trim().isEmpty()) {
            return BuildConfig.DEFAULT_SERVER_URL;
        }
        return saved.trim();
    }

    private void saveServerUrl(String url) {
        getSharedPreferences(PREFS_NAME, MODE_PRIVATE)
                .edit()
                .putString(KEY_SERVER_URL, url.trim())
                .apply();
    }

    private static String trimTrailingSlash(String s) {
        if (s == null) return "";
        while (s.endsWith("/")) {
            s = s.substring(0, s.length() - 1);
        }
        return s;
    }

    private void handleWebPermissionRequest(PermissionRequest request) {
        List<String> needed = new ArrayList<>();
        for (String res : request.getResources()) {
            if (PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(res)
                    && ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
                needed.add(Manifest.permission.RECORD_AUDIO);
            } else if (PermissionRequest.RESOURCE_VIDEO_CAPTURE.equals(res)
                    && ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
                needed.add(Manifest.permission.CAMERA);
            }
        }
        if (needed.isEmpty()) {
            request.grant(request.getResources());
            return;
        }
        if (pendingWebPermission != null) {
            try { pendingWebPermission.deny(); } catch (Exception ignored) {}
        }
        pendingWebPermission = request;
        ActivityCompat.requestPermissions(
                this,
                needed.toArray(new String[0]),
                REQ_WEB_MEDIA
        );
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, @NonNull String[] permissions, @NonNull int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode == REQ_WEB_MEDIA && pendingWebPermission != null) {
            PermissionRequest req = pendingWebPermission;
            pendingWebPermission = null;
            boolean allGranted = grantResults.length > 0;
            for (int r : grantResults) {
                if (r != PackageManager.PERMISSION_GRANTED) {
                    allGranted = false;
                    break;
                }
            }
            if (allGranted) {
                req.grant(req.getResources());
            } else {
                req.deny();
                Toast.makeText(this, "需要允许相机/麦克风权限才能扫码进房或语音连麦", Toast.LENGTH_LONG).show();
            }
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == REQ_FILE_CHOOSER && filePathCallback != null) {
            Uri[] results = WebChromeClient.FileChooserParams.parseResult(resultCode, data);
            filePathCallback.onReceiveValue(results);
            filePathCallback = null;
        }
    }

    private void showConnectionErrorDialog(String failedUrl) {
        if (isFinishing()) return;
        new AlertDialog.Builder(this)
                .setTitle("无法连接血染钟楼服务器")
                .setMessage("当前地址：" + failedUrl + "\n请检查网络或切换为局域网/公网服务器地址。")
                .setPositiveButton("重试", (d, w) -> webView.loadUrl(getServerUrl()))
                .setNeutralButton("切换服务器地址", (d, w) -> showServerUrlDialog())
                .setNegativeButton("取消", null)
                .show();
    }

    private void showServerUrlDialog() {
        if (isFinishing()) return;
        final EditText input = new EditText(this);
        input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        input.setText(getServerUrl());
        input.setHint("https://your-server.example.com");

        LinearLayout wrap = new LinearLayout(this);
        wrap.setOrientation(LinearLayout.VERTICAL);
        int pad = (int) (18 * getResources().getDisplayMetrics().density);
        wrap.setPadding(pad, pad / 2, pad, 0);
        wrap.addView(input);

        new AlertDialog.Builder(this)
                .setTitle("服务器地址设置 (v" + BuildConfig.VERSION_NAME + ")")
                .setMessage("游戏界面会自动同步此服务器最新版本，无需重装 App。")
                .setView(wrap)
                .setPositiveButton("保存并重新加载", (d, w) -> {
                    String val = input.getText().toString().trim();
                    if (!val.startsWith("http://") && !val.startsWith("https://")) {
                        val = "https://" + val;
                    }
                    saveServerUrl(val);
                    webView.loadUrl(val);
                })
                .setNeutralButton("恢复默认", (d, w) -> {
                    saveServerUrl(BuildConfig.DEFAULT_SERVER_URL);
                    webView.loadUrl(BuildConfig.DEFAULT_SERVER_URL);
                })
                .setNegativeButton("取消", null)
                .show();
    }

    private void checkAppUpdate(boolean showLatestToast) {
        ioPool.execute(() -> {
            // 1. Primary: check NAS self-hosted /download/version.json (fast, direct in China, zero GitHub dependency)
            if (tryCheckNasUpdate(showLatestToast)) {
                return;
            }
            // 2. Fallback: GitHub Releases API (only if GITHUB_REPO configured)
            if (BuildConfig.GITHUB_REPO == null || BuildConfig.GITHUB_REPO.isEmpty()) {
                return;
            }
            HttpURLConnection conn = null;
            try {
                URL url = new URL("https://api.github.com/repos/" + BuildConfig.GITHUB_REPO + "/releases/latest");
                conn = (HttpURLConnection) url.openConnection();
                conn.setConnectTimeout(6000);
                conn.setReadTimeout(6000);
                conn.setRequestProperty("Accept", "application/vnd.github+json");
                conn.setRequestProperty("User-Agent", "BotcAndroidApp/" + BuildConfig.VERSION_NAME);
                if (conn.getResponseCode() != 200) {
                    if (showLatestToast) {
                        mainHandler.post(() -> Toast.makeText(this, "当前已是最新版本 (v" + BuildConfig.VERSION_NAME + ")", Toast.LENGTH_SHORT).show());
                    }
                    return;
                }
                StringBuilder sb = new StringBuilder();
                try (BufferedReader br = new BufferedReader(new InputStreamReader(conn.getInputStream(), StandardCharsets.UTF_8))) {
                    String line;
                    while ((line = br.readLine()) != null) sb.append(line);
                }
                JSONObject rel = new JSONObject(sb.toString());
                String tag = rel.optString("tag_name", "");
                String remoteVer = normalizeVersion(tag);
                String localVer = normalizeVersion(BuildConfig.VERSION_NAME);

                String apkUrl = "";
                JSONArray assets = rel.optJSONArray("assets");
                if (assets != null) {
                    for (int i = 0; i < assets.length(); i++) {
                        JSONObject a = assets.optJSONObject(i);
                        if (a != null && a.optString("name", "").endsWith(".apk")) {
                            apkUrl = a.optString("browser_download_url", "");
                            break;
                        }
                    }
                }

                if (!apkUrl.isEmpty() && apkUrl.startsWith("https://") && isNewerVersion(remoteVer, localVer)) {
                    final String finalApkUrl = apkUrl;
                    final String finalVer = remoteVer;
                    final String notes = rel.optString("body", "").trim();
                    mainHandler.post(() -> showUpdateDialog(finalVer, notes, finalApkUrl, ""));
                } else if (showLatestToast) {
                    mainHandler.post(() -> Toast.makeText(this, "当前已是最新版本 (v" + BuildConfig.VERSION_NAME + ")", Toast.LENGTH_SHORT).show());
                }
            } catch (Exception ignored) {
                if (showLatestToast) {
                    mainHandler.post(() -> Toast.makeText(this, "检查更新失败，请稍后重试", Toast.LENGTH_SHORT).show());
                }
            } finally {
                if (conn != null) conn.disconnect();
            }
        });
    }

    private boolean tryCheckNasUpdate(boolean showLatestToast) {
        HttpURLConnection conn = null;
        try {
            String base = trimTrailingSlash(getServerUrl());
            if (!base.startsWith("https://")) {
                return false;
            }
            URL url = new URL(base + "/download/version.json");
            conn = (HttpURLConnection) url.openConnection();
            conn.setConnectTimeout(5000);
            conn.setReadTimeout(5000);
            conn.setRequestProperty("Cache-Control", "no-cache");
            if (conn.getResponseCode() != 200) {
                return false;
            }
            StringBuilder sb = new StringBuilder();
            try (BufferedReader br = new BufferedReader(new InputStreamReader(conn.getInputStream(), StandardCharsets.UTF_8))) {
                String line;
                while ((line = br.readLine()) != null) sb.append(line);
            }
            JSONObject info = new JSONObject(sb.toString());
            String remoteVer = normalizeVersion(info.optString("version", ""));
            int remoteCode = info.optInt("version_code", 0);
            String expectedSha256 = info.optString("sha256", "").trim().toLowerCase();
            String apkPath = info.optString("apk_url", "/download/botc-ai-storyteller.apk");
            String apkUrl = apkPath.startsWith("http://") || apkPath.startsWith("https://")
                    ? apkPath
                    : base + (apkPath.startsWith("/") ? apkPath : "/" + apkPath);
            // Enforce HTTPS + same-host as configured server for self-hosted auto-updates.
            Uri baseUri = Uri.parse(base);
            Uri apkUri = Uri.parse(apkUrl);
            if (!"https".equalsIgnoreCase(apkUri.getScheme())
                    || baseUri.getHost() == null
                    || !baseUri.getHost().equalsIgnoreCase(apkUri.getHost())) {
                return false;
            }
            String notes = info.optString("notes", "").trim();

            boolean newer = (remoteCode > BuildConfig.VERSION_CODE)
                    || isNewerVersion(remoteVer, normalizeVersion(BuildConfig.VERSION_NAME));
            if (newer) {
                final String finalVer = remoteVer;
                final String finalUrl = apkUrl;
                final String finalNotes = notes;
                final String finalSha = expectedSha256;
                mainHandler.post(() -> showUpdateDialog(finalVer, finalNotes, finalUrl, finalSha));
            } else if (showLatestToast) {
                mainHandler.post(() -> Toast.makeText(this, "当前已是最新版本 (v" + BuildConfig.VERSION_NAME + ")", Toast.LENGTH_SHORT).show());
            }
            return true;
        } catch (Exception ignored) {
            return false;
        } finally {
            if (conn != null) conn.disconnect();
        }
    }

    private void showUpdateDialog(String remoteVer, String notes, String apkUrl, String expectedSha256) {
        if (isFinishing()) return;
        String msg = "发现新版血染钟楼 Android App：v" + remoteVer + "（当前 v" + BuildConfig.VERSION_NAME + "）";
        if (notes != null && !notes.isEmpty()) {
            msg += "\n\n" + (notes.length() > 260 ? notes.substring(0, 260) + "..." : notes);
        }
        new AlertDialog.Builder(this)
                .setTitle("发现 App 新版本")
                .setMessage(msg)
                .setPositiveButton("立即下载更新", (d, w) -> downloadAndInstallApk(apkUrl, expectedSha256))
                .setNegativeButton("稍后再说", null)
                .show();
    }

    private void downloadAndInstallApk(String apkUrl, String expectedSha256) {
        if (apkUrl == null || !apkUrl.startsWith("https://")) {
            Toast.makeText(this, "更新地址必须使用 HTTPS", Toast.LENGTH_SHORT).show();
            return;
        }
        Toast.makeText(this, "正在后台下载新版安装包...", Toast.LENGTH_SHORT).show();
        ioPool.execute(() -> {
            HttpURLConnection conn = null;
            try {
                File dir = new File(getCacheDir(), "updates");
                if (!dir.exists()) dir.mkdirs();
                File apkFile = new File(dir, "botc-update.apk");

                URL url = new URL(apkUrl);
                conn = (HttpURLConnection) url.openConnection();
                conn.setInstanceFollowRedirects(false);
                conn.setConnectTimeout(15000);
                conn.setReadTimeout(30000);
                try (InputStream in = new BufferedInputStream(conn.getInputStream());
                     FileOutputStream out = new FileOutputStream(apkFile)) {
                    byte[] buf = new byte[8192];
                    int n;
                    while ((n = in.read(buf)) != -1) {
                        out.write(buf, 0, n);
                    }
                }
                if (expectedSha256 != null && !expectedSha256.isEmpty()) {
                    String actual = sha256Hex(apkFile);
                    if (!expectedSha256.equalsIgnoreCase(actual)) {
                        apkFile.delete();
                        mainHandler.post(() -> Toast.makeText(this, "安装包校验失败，已取消安装", Toast.LENGTH_LONG).show());
                        return;
                    }
                } else {
                    apkFile.delete();
                    mainHandler.post(() -> Toast.makeText(this, "缺少 SHA-256 校验值，已取消自动安装", Toast.LENGTH_LONG).show());
                    return;
                }
                mainHandler.post(() -> installApkFile(apkFile, apkUrl));
            } catch (Exception e) {
                mainHandler.post(() -> {
                    Toast.makeText(this, "应用内下载失败，请前往发布页手动下载", Toast.LENGTH_SHORT).show();
                });
            } finally {
                if (conn != null) conn.disconnect();
            }
        });
    }

    private String sha256Hex(File file) throws Exception {
        MessageDigest md = MessageDigest.getInstance("SHA-256");
        try (InputStream in = new BufferedInputStream(new FileInputStream(file))) {
            byte[] buf = new byte[8192];
            int n;
            while ((n = in.read(buf)) != -1) {
                md.update(buf, 0, n);
            }
        }
        StringBuilder sb = new StringBuilder();
        for (byte b : md.digest()) {
            sb.append(String.format("%02x", b));
        }
        return sb.toString();
    }

    private void installApkFile(File apkFile, String fallbackUrl) {
        try {
            Uri uri = FileProvider.getUriForFile(this, getPackageName() + ".fileprovider", apkFile);
            Intent intent = new Intent(Intent.ACTION_VIEW);
            intent.setDataAndType(uri, "application/vnd.android.package-archive");
            intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            startActivity(intent);
        } catch (Exception e) {
            try {
                startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(fallbackUrl)));
            } catch (Exception ignored) {}
        }
    }

    private static String normalizeVersion(String v) {
        if (v == null) return "0.0.0";
        String cleaned = v.trim().replaceFirst("^(android-)?[vV]", "");
        return cleaned.isEmpty() ? "0.0.0" : cleaned;
    }

    private static boolean isNewerVersion(String remote, String local) {
        String[] r = remote.split("\\.");
        String[] l = local.split("\\.");
        int len = Math.max(r.length, l.length);
        for (int i = 0; i < len; i++) {
            int rv = i < r.length ? parseIntSafe(r[i]) : 0;
            int lv = i < l.length ? parseIntSafe(l[i]) : 0;
            if (rv != lv) return rv > lv;
        }
        return false;
    }

    private static int parseIntSafe(String s) {
        try {
            return Integer.parseInt(s.replaceAll("[^0-9]", ""));
        } catch (Exception e) {
            return 0;
        }
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
            return;
        }
        long now = System.currentTimeMillis();
        if (now - lastBackPressMs < 2000) {
            super.onBackPressed();
        } else {
            lastBackPressMs = now;
            Toast.makeText(this, "再按一次退出血染钟楼", Toast.LENGTH_SHORT).show();
        }
    }

    @Override
    protected void onDestroy() {
        ioPool.shutdownNow();
        if (webView != null) {
            webView.destroy();
        }
        super.onDestroy();
    }

    private class NativeBridge {
        @JavascriptInterface
        public String getVersion() {
            return BuildConfig.VERSION_NAME;
        }

        @JavascriptInterface
        public void openServerSettings() {
            mainHandler.post(MainActivity.this::showServerUrlDialog);
        }

        @JavascriptInterface
        public void checkUpdate() {
            mainHandler.post(() -> checkAppUpdate(true));
        }
    }
}
