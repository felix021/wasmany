package app.wasmany.mobile;

import android.app.Activity;
import android.content.ClipData;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Color;
import android.net.Uri;
import android.os.Bundle;
import android.provider.OpenableColumns;
import android.util.Log;
import android.view.Gravity;
import android.view.ViewGroup;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.TextView;

import java.io.BufferedReader;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/**
 * WasmAny Android host shell.
 * Starts the bundled native Go local server (libwasmany_server.so) bound to 127.0.0.1:<ephemeral>,
 * serves WasmAny Studio + unified iOS/Android Wasm runtime straight from base.apk (zero extraction),
 * and opens a full-screen hardware-accelerated WebView with native .ipa / .apk file picking.
 */
public class MainActivity extends Activity {
    private static final String TAG = "WasmAny";
    private static final int REQ_FILE_CHOOSER = 1001;

    private WebView webView;
    private TextView statusBanner;
    private Process serverProcess;
    private volatile String serverBaseUrl;
    private volatile boolean pageLoaded = false;
    private ValueCallback<Uri[]> filePathCallback;
    private File inboxDir;
    private final List<String[]> pendingOpenFiles = new ArrayList<>();

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        inboxDir = new File(getCacheDir(), "local-inbox");
        if (!inboxDir.exists()) {
            inboxDir.mkdirs();
        }

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#070b14"));

        webView = new WebView(this);
        webView.setBackgroundColor(Color.parseColor("#070b14"));
        WebSettings ws = webView.getSettings();
        ws.setJavaScriptEnabled(true);
        ws.setDomStorageEnabled(true);
        ws.setDatabaseEnabled(true);
        ws.setAllowFileAccess(true);
        ws.setAllowContentAccess(true);
        ws.setMediaPlaybackRequiresUserGesture(false);
        ws.setJavaScriptCanOpenWindowsAutomatically(true);
        ws.setUseWideViewPort(true);
        ws.setLoadWithOverviewMode(true);

        webView.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                Uri uri = request.getUrl();
                if (uri != null && serverBaseUrl != null && uri.toString().startsWith(serverBaseUrl)) {
                    return false;
                }
                return false;
            }

            @Override
            public void onPageFinished(WebView view, String url) {
                super.onPageFinished(view, url);
                if (serverBaseUrl != null && url != null && url.startsWith(serverBaseUrl)) {
                    pageLoaded = true;
                    if (statusBanner != null) {
                        statusBanner.setVisibility(TextView.GONE);
                    }
                    flushPendingOpenFiles();
                }
            }
        });

        webView.setWebChromeClient(new WebChromeClient() {
            @Override
            public boolean onShowFileChooser(WebView view, ValueCallback<Uri[]> cb, FileChooserParams params) {
                if (filePathCallback != null) {
                    filePathCallback.onReceiveValue(null);
                }
                filePathCallback = cb;
                Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT);
                intent.addCategory(Intent.CATEGORY_OPENABLE);
                intent.setType("*/*");
                intent.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
                try {
                    startActivityForResult(Intent.createChooser(intent, "Select .ipa or .apk"), REQ_FILE_CHOOSER);
                } catch (Exception e) {
                    filePathCallback = null;
                    return false;
                }
                return true;
            }
        });

        statusBanner = new TextView(this);
        statusBanner.setText("Starting WasmAny local engine…");
        statusBanner.setTextColor(Color.parseColor("#94a3b8"));
        statusBanner.setTextSize(14f);
        statusBanner.setGravity(Gravity.CENTER);

        root.addView(webView, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        root.addView(statusBanner, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
        setContentView(root);

        handleIncomingIntent(getIntent());
        startEmbeddedServer();
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        handleIncomingIntent(intent);
    }

    private void startEmbeddedServer() {
        new Thread(() -> {
            try {
                String binPath = getApplicationInfo().nativeLibraryDir + "/libwasmany_server.so";
                String apkPath = getApplicationInfo().sourceDir;
                ProcessBuilder pb = new ProcessBuilder(
                        binPath,
                        "-addr", "127.0.0.1:0",
                        "-apk", apkPath,
                        "-inbox-dir", inboxDir.getAbsolutePath(),
                        "-allow-private=true"
                );
                pb.redirectErrorStream(false);
                serverProcess = pb.start();

                // Drain stderr to logcat
                new Thread(() -> {
                    try (BufferedReader er = new BufferedReader(new InputStreamReader(serverProcess.getErrorStream()))) {
                        String line;
                        while ((line = er.readLine()) != null) {
                            Log.i(TAG, "[server] " + line);
                        }
                    } catch (Exception ignored) {}
                }, "wasmany-server-stderr").start();

                BufferedReader br = new BufferedReader(new InputStreamReader(serverProcess.getInputStream()));
                String line;
                String readyUrl = null;
                while ((line = br.readLine()) != null) {
                    Log.i(TAG, "[server-out] " + line);
                    if (line.startsWith("WASMANY_READY ")) {
                        readyUrl = line.substring("WASMANY_READY ".length()).trim();
                        break;
                    }
                }
                if (readyUrl == null) {
                    throw new IllegalStateException("Local WasmAny server exited before becoming ready");
                }
                serverBaseUrl = readyUrl;
                final String targetUrl = readyUrl + "/";
                runOnUiThread(() -> webView.loadUrl(targetUrl));
            } catch (Exception e) {
                Log.e(TAG, "Failed to start embedded server", e);
                runOnUiThread(() -> {
                    if (statusBanner != null) {
                        statusBanner.setText("Failed to start WasmAny engine: " + e.getMessage());
                        statusBanner.setTextColor(Color.parseColor("#f87171"));
                    }
                });
            }
        }, "wasmany-server-boot").start();
    }

    private void handleIncomingIntent(Intent intent) {
        if (intent == null) return;
        String action = intent.getAction();
        Uri uri = null;
        if (Intent.ACTION_VIEW.equals(action)) {
            uri = intent.getData();
        } else if (Intent.ACTION_SEND.equals(action)) {
            uri = intent.getParcelableExtra(Intent.EXTRA_STREAM);
        }
        if (uri == null) return;

        final Uri srcUri = uri;
        new Thread(() -> {
            try {
                String name = resolveDisplayName(srcUri);
                if (name == null || name.isEmpty()) {
                    name = "package.apk";
                }
                String ext = name.toLowerCase().endsWith(".ipa") ? ".ipa" : ".apk";
                String stored = UUID.randomUUID().toString().replace("-", "") + ext;
                File dst = new File(inboxDir, stored);
                try (InputStream in = getContentResolver().openInputStream(srcUri);
                     FileOutputStream out = new FileOutputStream(dst)) {
                    if (in == null) return;
                    byte[] buf = new byte[64 * 1024];
                    int n;
                    while ((n = in.read(buf)) > 0) {
                        out.write(buf, 0, n);
                    }
                }
                synchronized (pendingOpenFiles) {
                    pendingOpenFiles.add(new String[]{"/local-inbox/" + stored, name});
                }
                runOnUiThread(this::flushPendingOpenFiles);
            } catch (Exception e) {
                Log.e(TAG, "Failed to import incoming package URI", e);
            }
        }, "wasmany-import").start();
    }

    private void flushPendingOpenFiles() {
        if (!pageLoaded || webView == null) return;
        List<String[]> copy;
        synchronized (pendingOpenFiles) {
            if (pendingOpenFiles.isEmpty()) return;
            copy = new ArrayList<>(pendingOpenFiles);
            pendingOpenFiles.clear();
        }
        for (String[] item : copy) {
            String url = escapeJs(item[0]);
            String name = escapeJs(item[1]);
            webView.evaluateJavascript("window.__wasmanyOpenLocalURL && window.__wasmanyOpenLocalURL('" + url + "','" + name + "');", null);
        }
    }

    private String resolveDisplayName(Uri uri) {
        try (Cursor c = getContentResolver().query(uri, new String[]{OpenableColumns.DISPLAY_NAME}, null, null, null)) {
            if (c != null && c.moveToFirst()) {
                return c.getString(0);
            }
        } catch (Exception ignored) {}
        String seg = uri.getLastPathSegment();
        return seg != null ? seg : "app.apk";
    }

    private static String escapeJs(String s) {
        return s.replace("\\", "\\\\").replace("'", "\\'").replace("\n", "");
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode != REQ_FILE_CHOOSER) return;
        if (filePathCallback == null) return;
        Uri[] results = null;
        if (resultCode == RESULT_OK && data != null) {
            ClipData clip = data.getClipData();
            if (clip != null && clip.getItemCount() > 0) {
                results = new Uri[clip.getItemCount()];
                for (int i = 0; i < clip.getItemCount(); i++) {
                    results[i] = clip.getItemAt(i).getUri();
                }
            } else if (data.getData() != null) {
                results = new Uri[]{data.getData()};
            }
        }
        filePathCallback.onReceiveValue(results);
        filePathCallback = null;
    }

    @Override
    public void onBackPressed() {
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
            return;
        }
        super.onBackPressed();
    }

    @Override
    protected void onDestroy() {
        if (serverProcess != null) {
            serverProcess.destroy();
            serverProcess = null;
        }
        if (webView != null) {
            webView.destroy();
            webView = null;
        }
        super.onDestroy();
    }
}
