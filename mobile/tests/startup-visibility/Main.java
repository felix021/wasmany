package org.example.startup;
import android.app.Activity;
import android.os.Bundle;
import android.webkit.WebView;
public final class Main extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(new WebView(this));
    }
}
