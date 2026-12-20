package org.example.localservice;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.IBinder;

public final class LocalService extends Service {
    private static int creations;
    private int generation;
    private boolean unbound;
    private Main client;

    public final class LocalBinder extends Binder {
        public int value() {
            return generation > 0 ? 42 : 0;
        }

        public int generation() {
            return generation;
        }

        public void observeRelease(Main activity) {
            client = activity;
        }
    }

    @Override public void onCreate() {
        super.onCreate();
        generation = ++creations;
    }

    @Override public IBinder onBind(Intent intent) {
        return new LocalBinder();
    }

    @Override public boolean onUnbind(Intent intent) {
        unbound = true;
        return false;
    }

    @Override public void onDestroy() {
        super.onDestroy();
        if (client != null) {
            client.showRelease(unbound);
            client = null;
        }
    }
}
