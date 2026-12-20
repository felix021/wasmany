package org.example.layout;

import android.app.Activity;
import android.os.Bundle;
import android.webkit.WebView;
import android.widget.LinearLayout;

public class Main extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        WebView first = new WebView(this);
        WebView second = new WebView(this);
        WebView third = new WebView(this);
        // No native buttons or labels to force the inline rendering path.
        root.addView(first, -1, 200);
        root.addView(second, -1, 200);
        root.addView(third, -1, 200);
        setContentView(root);
        first.loadData("%3Cp%3EA+B%20%D6%D0%CE%C4%3C/p%3E", "text/html;charset=GB2312", "UTF-8");
        second.loadData("PHByZT7kuK3mloc8L3ByZT4=", "text/html", "base64");
        third.loadUrl("data:text/plain;charset=GBK,%3Cb%3E%FD%93%3C/b%3E");
    }
}
