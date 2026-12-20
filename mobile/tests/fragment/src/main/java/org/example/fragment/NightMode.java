package org.example.fragment;

import android.content.Context;
import android.content.res.Configuration;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatActivity;
import androidx.appcompat.app.AppCompatDelegate;

public class NightMode extends AppCompatActivity {
    private static int creates;

    @Override protected void attachBaseContext(Context context) {
        if (creates == 0) {
            getDelegate().setLocalNightMode(AppCompatDelegate.MODE_NIGHT_NO);
        }
        super.attachBaseContext(context);
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        creates++;
        Button toggle = new Button(this);
        int mode = getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK;
        toggle.setText("Night mode " + mode + ", created " + creates);
        toggle.setOnClickListener(view -> getDelegate().setLocalNightMode(AppCompatDelegate.MODE_NIGHT_YES));
        toggle.setTextColor(getColor(R.color.on_accent));
        toggle.setBackgroundColor(getResources().getColor(R.color.accent, getTheme()));
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        TextView palette = new TextView(this);
        palette.setText(getString(R.string.scheme));
        content.addView(palette);
        content.addView(toggle);
        setContentView(content);
    }
}
