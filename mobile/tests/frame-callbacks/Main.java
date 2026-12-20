package org.example.frames;

import android.app.Activity;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Choreographer;
import android.view.FrameMetrics;
import android.view.Window;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Main extends Activity implements Choreographer.FrameCallback,
        Choreographer.VsyncCallback, Window.OnFrameMetricsAvailableListener {
    private Choreographer choreographer;
    private TextView result;
    private int count;
    private long first;
    private long timeline;
    private boolean removed;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        choreographer = Choreographer.getInstance();
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        result = new TextView(this);
        result.setText("Ready for frames");
        root.addView(result);
        Button run = new Button(this);
        run.setText("Schedule");
        run.setOnClickListener(v -> {
            count = 0;
            first = 0;
            timeline = 0;
            removed = false;
            result.setText("Waiting for frames");
            getWindow().addOnFrameMetricsAvailableListener(this, new Handler(Looper.getMainLooper()));
            Choreographer.FrameCallback cancel = t -> result.setText("Canceled frame ran");
            choreographer.postFrameCallback(cancel);
            choreographer.postFrameCallbackDelayed(cancel, 350);
            choreographer.removeFrameCallback(cancel);
            choreographer.postVsyncCallback(this);
            choreographer.postFrameCallback(this);
        });
        root.addView(run);
        setContentView(root);
    }

    @Override public void onVsync(Choreographer.FrameData data) {
        Choreographer.FrameTimeline preferred = data.getPreferredFrameTimeline();
        if (data.getFrameTimelines().length > 0 && preferred.getVsyncId() > 0
                && preferred.getDeadlineNanos() > data.getFrameTimeNanos()
                && preferred.getExpectedPresentationTimeNanos() >= preferred.getDeadlineNanos()) {
            timeline = data.getFrameTimeNanos();
        }
    }

    @Override public void doFrame(long time) {
        count++;
        if (count == 1) {
            first = time;
            result.setText("First frame");
            choreographer.postFrameCallbackDelayed(this, 180);
        } else if (count == 2 && first == timeline && time - first >= 175000000L && removed) {
            result.setText("Frames passed");
        } else {
            result.setText("Frame timing failed");
        }
    }

    @Override public void onFrameMetricsAvailable(Window window, FrameMetrics original, int missed) {
        if (removed) {
            result.setText("Listener still attached");
            return;
        }
        if (count == 0) return;
        FrameMetrics copy = new FrameMetrics(original);
        if (window == getWindow() && missed == 0
                && copy.getMetric(FrameMetrics.VSYNC_TIMESTAMP) == first
                && copy.getMetric(FrameMetrics.TOTAL_DURATION) >= copy.getMetric(FrameMetrics.ANIMATION_DURATION)
                && copy.getMetric(FrameMetrics.DEADLINE) > 0) {
            removed = true;
            window.removeOnFrameMetricsAvailableListener(this);
        }
    }
}
