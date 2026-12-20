package org.example.layout;

import android.app.Activity;
import android.os.Bundle;
import android.webkit.WebView;
import android.widget.Button;
import android.widget.LinearLayout;
import java.io.FileOutputStream;
import java.io.IOException;

public class Main extends Activity {
    private WebView web;
    private String url;

    private void show(String value) {
        try (FileOutputStream out = openFileOutput("page one.html", MODE_PRIVATE)) {
            out.write(("<html><body>" + value + "</body></html>").getBytes("UTF-8"));
        } catch (IOException e) {
            throw new IllegalStateException(e);
        }
        web.loadUrl(url);
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        web = new WebView(this);
        url = "file://" + getFilesDir().getAbsolutePath() + "/page%20one.html?v=1#intro";
        Button next = new Button(this);
        next.setText("Replace page");
        next.setOnClickListener(view -> show("Bravo"));
        root.addView(next, -1, 110);
        Button missing = new Button(this);
        missing.setText("Missing page");
        missing.setOnClickListener(view -> web.loadUrl("file:///android_asset/absent.html"));
        root.addView(missing, -1, 110);
        Button assets = new Button(this);
        assets.setText("Open assets");
        assets.setOnClickListener(view -> web.loadUrl("file:///android_asset/page/main.html"));
        root.addView(assets, -1, 110);
        Button full = new Button(this);
        full.setText("Full page");
        full.setOnClickListener(view -> {
            WebView other = new WebView(this);
            setContentView(other);
            other.loadUrl("file:///android_asset/page/main.html");
        });
        root.addView(full, -1, 110);
        LinearLayout history = new LinearLayout(this);
        Button previous = new Button(this);
        previous.setText("Previous");
        previous.setOnClickListener(view -> { if (web.canGoBack()) web.goBack(); });
        history.addView(previous, 300, 110);
        Button forward = new Button(this);
        forward.setText("Next");
        forward.setOnClickListener(view -> { if (web.canGoForward()) web.goForward(); });
        history.addView(forward, 300, 110);
        Button reload = new Button(this);
        reload.setText("Reload");
        reload.setOnClickListener(view -> web.reload());
        history.addView(reload, 300, 110);
        root.addView(history, -1, 110);
        root.addView(web, -1, 480);
        setContentView(root);
        show("Alpha");
    }
}
