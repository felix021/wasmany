package org.example.lazyjni;

import android.app.Activity;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import dalvik.system.BaseDexClassLoader;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;

public final class Main extends Activity {
    private static native int nativeMissing();
    private static native int nativeCompute(ByteBuffer buffer);

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        ByteBuffer data = ByteBuffer.allocateDirect(4).order(ByteOrder.nativeOrder());
        data.putInt(0, 41);

        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        TextView status = new TextView(this);
        status.setText("Java ready");
        content.addView(status);

        Button missing = new Button(this);
        missing.setText("Call missing JNI");
        missing.setOnClickListener(view -> {
            try {
                status.setText("Missing JNI " + nativeMissing());
            } catch (UnsatisfiedLinkError error) {
                status.setText("Missing JNI unavailable");
            }
        });
        content.addView(missing);
        Button load = new Button(this);
        load.setText("Load native");
        load.setOnClickListener(view -> {
            // Every run reuses the same direct buffer created during Java boot.
            data.putInt(0, 41);
            BaseDexClassLoader loader = (BaseDexClassLoader) Main.class.getClassLoader();
            String library = loader.findLibrary("lazyjni");
            String expected = getApplicationInfo().nativeLibraryDir + "/" + System.mapLibraryName("lazyjni");
            if (!expected.equals(library) || loader.findLibrary("missing") != null) {
                status.setText("Library path mismatch");
                return;
            }
            System.loadLibrary("lazyjni");
            int result = nativeCompute(data);
            status.setText("Native result " + result + " / buffer " + data.getInt(0));
        });
        content.addView(load);
        setContentView(content);
    }
}
