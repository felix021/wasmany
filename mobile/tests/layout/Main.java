package org.example.layout;

import android.app.Activity;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.Scroller;
import android.widget.TextView;

public class Main extends Activity {
    static class Pages extends ViewGroup {
        final Scroller scroller;

        Pages(Activity activity) {
            super(activity);
            scroller = new Scroller(activity);
            for (int i = 0; i < 2; i++) {
                FrameLayout frame = new FrameLayout(activity);
                Button button = new Button(activity);
                button.setText(i == 0 ? "Next page" : "Previous page");
                button.setOnClickListener(v -> {
                    int x = getScrollX();
                    scroller.startScroll(x, 0, getWidth() - 2 * x, 0, 180);
                    postInvalidateOnAnimation();
                });
                frame.addView(button);
                addView(frame);
            }
        }

        @Override protected void onMeasure(int width, int height) {
            super.onMeasure(width, height);
            measureChildren(width, height);
        }

        @Override protected void onLayout(boolean changed, int l, int t, int r, int b) {
            for (int i = 0; i < 2; i++)
                getChildAt(i).layout(i * (r-l), 0, (i+1) * (r-l), b-t);
        }

        @Override public void computeScroll() {
            if (scroller.computeScrollOffset()) {
                scrollTo(scroller.getCurrX(), 0);
                postInvalidateOnAnimation();
            }
        }
    }

    @Override public void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setContentView(R.layout.main);
        TextView title = findViewById(R.id.title);
        ((ViewGroup) title.getParent()).addView(new Pages(this), -1, 140);
        findViewById(R.id.submit).setOnClickListener(v -> title.setText("已提交"));
    }
}
