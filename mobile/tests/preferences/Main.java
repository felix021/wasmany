package org.example.layout;

import android.app.Activity;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.widget.TextView;

public class Main extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        SharedPreferences prefs = getSharedPreferences("__proto__", MODE_PRIVATE);
        int count = prefs.getInt("launch", 0);
        SharedPreferences.Editor editor = prefs.edit().putInt("launch", count + 1);
        boolean ok = prefs.getInt("launch", 0) == count && editor.commit();
        prefs.edit().putInt("launch", 999);
        TextView label = new TextView(this);
        label.setText(ok ? "Launch " + prefs.getInt("launch", 0) : "Invalid edit");
        setContentView(label);
    }
}
