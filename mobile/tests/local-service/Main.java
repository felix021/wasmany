package org.example.localservice;

import android.app.Activity;
import android.content.ComponentName;
import android.content.Intent;
import android.content.ServiceConnection;
import android.os.Bundle;
import android.os.IBinder;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Main extends Activity implements ServiceConnection {
    private TextView status;
    private TextView lifecycle;
    private boolean bound;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Ready to bind");
        root.addView(status);
        lifecycle = new TextView(this);
        lifecycle.setText("Created 0");
        root.addView(lifecycle);

        Button bind = new Button(this);
        bind.setText("Bind");
        bind.setOnClickListener(v -> {
            if (bound) return;
            status.setText("Binding");
            bound = bindService(new Intent(this, LocalService.class), this, BIND_AUTO_CREATE);
            if (!bound) status.setText("Bind failed");
        });
        root.addView(bind);

        Button unbind = new Button(this);
        unbind.setText("Unbind");
        unbind.setOnClickListener(v -> release());
        root.addView(unbind);
        setContentView(root);
    }

    @Override public void onServiceConnected(ComponentName name, IBinder incoming) {
        if (!(incoming instanceof LocalService.LocalBinder)
                || !LocalService.class.getName().equals(name.getClassName())) {
            status.setText("Unexpected service connection");
            return;
        }
        LocalService.LocalBinder binder = (LocalService.LocalBinder) incoming;
        binder.observeRelease(this);
        lifecycle.setText("Created " + binder.generation());
        status.setText("Bound " + binder.value());
    }

    @Override public void onServiceDisconnected(ComponentName name) {
        status.setText("Disconnected");
    }

    void showRelease(boolean unbound) {
        status.setText(unbound ? "Released" : "Destroyed without unbind");
    }

    private void release() {
        if (!bound) return;
        bound = false;
        status.setText("Releasing");
        unbindService(this);
    }

    @Override public void onDestroy() {
        release();
        super.onDestroy();
    }
}
