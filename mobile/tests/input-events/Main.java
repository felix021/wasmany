package org.example.inputevents;

import android.app.Activity;
import android.os.Bundle;
import android.view.KeyEvent;
import android.view.View;
import android.view.ViewConfiguration;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Main extends Activity {
    private TextView keyStatus;
    private int clicks;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);

        TextView checks = new TextView(this);
        content.addView(checks);
        keyStatus = new TextView(this);
        keyStatus.setText("No key");
        keyStatus.setFocusableInTouchMode(true);
        keyStatus.setOnKeyListener((view, code, event) -> {
            if (code != KeyEvent.KEYCODE_A) return false;
            report("Key", event);
            return true;
        });
        content.addView(keyStatus);
        Button focus = new Button(this);
        focus.setText("Focus keys");
        focus.setOnClickListener(view -> keyStatus.setText(keyStatus.requestFocus() ? "Keys focused" : "Focus failed"));
        content.addView(focus);

        TextView clickStatus = new TextView(this);
        clickStatus.setText("Click 0");
        content.addView(clickStatus);
        Button click = new Button(this);
        click.setText("Click me");
        click.setOnClickListener(view -> clickStatus.setText("Click " + (++clicks)));
        content.addView(click);
        Button remove = new Button(this);
        remove.setText("Remove click");
        remove.setOnClickListener(view -> {
            click.setOnClickListener(null);
            clickStatus.setText(click.hasOnClickListeners() ? "Removal failed" : "Listener removed");
        });
        content.addView(remove);
        checks.setText(runChecks() && click.hasOnClickListeners() ? "Input checks passed" : "Input checks failed");
        setContentView(content);
    }

    private boolean runChecks() {
        int modifiers = KeyEvent.META_SHIFT_LEFT_ON | KeyEvent.META_CTRL_RIGHT_ON;
        KeyEvent event = new KeyEvent(10L, 12L, KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_A,
                2, modifiers, -1, 41, KeyEvent.FLAG_LONG_PRESS, 0x101);
        ViewConfiguration config = ViewConfiguration.get(this);
        float density = getResources().getDisplayMetrics().density;
        View view = new View(this);
        view.setOnLongClickListener(v -> true);
        boolean longClick = view.isLongClickable() && view.performLongClick();
        view.setOnLongClickListener(null);
        boolean invalid = false;
        try {
            event.hasModifiers(KeyEvent.META_SHIFT_ON | KeyEvent.META_SHIFT_LEFT_ON);
        } catch (IllegalArgumentException expected) {
            invalid = true;
        }
        return KeyEvent.keyCodeFromString("A") == KeyEvent.KEYCODE_A
                && KeyEvent.keyCodeFromString("KEYCODE_DPAD_CENTER") == KeyEvent.KEYCODE_DPAD_CENTER
                && KeyEvent.keyCodeFromString("29") == KeyEvent.KEYCODE_A
                && KeyEvent.keyCodeFromString("no-such-code") == KeyEvent.KEYCODE_UNKNOWN
                && KeyEvent.keyCodeToString(KeyEvent.KEYCODE_F12).equals("KEYCODE_F12")
                && KeyEvent.getDeadChar(0x00b4, 'e') == 0x00e9
                && KeyEvent.getDeadChar('^', ' ') == '^'
                && (KeyEvent.getModifierMetaStateMask() & KeyEvent.META_CTRL_ON) != 0
                && KeyEvent.normalizeMetaState(KeyEvent.META_SHIFT_LEFT_ON)
                    == (KeyEvent.META_SHIFT_LEFT_ON | KeyEvent.META_SHIFT_ON)
                && event.hasModifiers(KeyEvent.META_SHIFT_ON | KeyEvent.META_CTRL_RIGHT_ON)
                && event.getRepeatCount() == 2 && event.getScanCode() == 41
                && event.getDownTime() == 10L && event.getEventTime() == 12L
                && event.isLongPress() && event.getSource() == 0x101
                && longClick && view.isLongClickable() && !view.performLongClick() && invalid
                && ViewConfiguration.getEdgeSlop() == 12 && ViewConfiguration.getFadingEdgeLength() == 12
                && ViewConfiguration.getMaximumDrawingCacheSize() == 1536000
                && ViewConfiguration.getKeyRepeatTimeout() > 0 && ViewConfiguration.getKeyRepeatDelay() > 0
                && ViewConfiguration.getZoomControlsTimeout() == 3000L
                && config.getScaledEdgeSlop() >= Math.round(ViewConfiguration.getEdgeSlop() * density)
                && config.getScaledTouchSlop() > 0 && config.getScaledMaximumDrawingCacheSize() > 0;
    }

    private void report(String listener, KeyEvent e) {
        String modifier = e.isShiftPressed() ? "SHIFT" : e.isCtrlPressed() ? "CTRL" : "NONE";
        keyStatus.setText(listener + " " + KeyEvent.keyCodeToString(e.getKeyCode()) + " "
                + (e.getAction() == KeyEvent.ACTION_DOWN ? "DOWN" : "UP") + " " + modifier
                + " (" + e.getRepeatCount() + ")");
    }

    @Override public boolean onKeyDown(int code, KeyEvent event) {
        if (code != KeyEvent.KEYCODE_B) return super.onKeyDown(code, event);
        report("Activity", event);
        return true;
    }

    @Override public boolean onKeyUp(int code, KeyEvent event) {
        if (code != KeyEvent.KEYCODE_B) return super.onKeyUp(code, event);
        report("Activity", event);
        return true;
    }
}
