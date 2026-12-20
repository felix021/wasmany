package org.example.launch;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

public class Main extends Activity {
    static final int DRAFT_ID = 0x71000001;
    static int next;
    TextView result;

    static LinearLayout screen(Activity activity) {
        LinearLayout layout = new LinearLayout(activity);
        layout.setOrientation(LinearLayout.VERTICAL);
        activity.setContentView(layout);
        return layout;
    }

    static TextView label(LinearLayout layout, String text) {
        TextView view = new TextView(layout.getContext());
        view.setText(text);
        layout.addView(view);
        return view;
    }

    static void button(LinearLayout layout, String text, Runnable action) {
        Button view = new Button(layout.getContext());
        view.setText(text);
        view.setOnClickListener(v -> action.run());
        layout.addView(view);
    }

    static Intent intent(Activity owner, Class<?> type, String name, int flags, boolean adopt) {
        return new Intent(owner, type).setFlags(flags).putExtra("name", name).putExtra("adopt", adopt);
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout layout = screen(this);
        label(layout, "Home");
        result = label(layout, state == null ? "No result" : state.getString("result"));
        button(layout, "Open plain", () -> startActivityForResult(intent(this, Plain.class, "original", 0, false), 41));
        button(layout, "Open single", () -> startActivity(intent(this, Single.class, "original", 0, false)));
    }

    @Override protected void onActivityResult(int request, int code, Intent data) {
        super.onActivityResult(request, code, data);
        result.setText("Home result " + request + "/" + code + " " + (data == null ? "none" : data.getStringExtra("name")));
    }

    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putString("result", result.getText().toString());
    }

    public abstract static class Screen extends Activity {
        int id;
        String events;
        String delivery;
        String kind;
        LinearLayout layout;
        TextView status;
        TextView messages;
        TextView lifecycle;
        TextView result;

        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            boolean restored = state != null;
            id = restored ? state.getInt("id") : ++next;
            next = Math.max(id, next);
            delivery = restored ? state.getString("delivery") : "No new intent";
            events = restored ? "RestoreCreate" : "Create";
            kind = getClass() == Plain.class ? "Plain" : getClass() == Single.class ? "Single" : "Cover";
            layout = screen(this);
            label(layout, kind + " " + id);
            status = label(layout, "");
            messages = label(layout, delivery);
            lifecycle = label(layout, events);
            result = label(layout, restored ? state.getString("result") : "No result");
            updateIntent();
        }

        void updateIntent() {
            Intent current = getIntent();
            status.setText("Current " + (current == null ? "null" : current.getStringExtra("name")));
        }

        void event(String value) {
            events += " " + value;
            lifecycle.setText(events);
        }

        @Override protected void onNewIntent(Intent intent) {
            super.onNewIntent(intent);
            event("New");
            delivery = "New " + getIntent().getStringExtra("name") + " to " + intent.getStringExtra("name");
            messages.setText(delivery);
            if (intent.getBooleanExtra("adopt", false)) setIntent(intent);
            updateIntent();
            if ("chain".equals(intent.getStringExtra("name"))) {
                startActivity(intent(this, getClass(), "chained", Intent.FLAG_ACTIVITY_SINGLE_TOP, false));
            }
        }

        @Override protected void onStart() { super.onStart(); event("Start"); }
        @Override protected void onRestart() { super.onRestart(); event("Restart"); }
        @Override protected void onResume() { super.onResume(); event("Resume"); }
        @Override protected void onPause() { super.onPause(); event("Pause"); }
        @Override protected void onStop() { super.onStop(); event("Stop"); }

        @Override protected void onRestoreInstanceState(Bundle state) {
            super.onRestoreInstanceState(state);
            event("Restore");
        }

        @Override protected void onSaveInstanceState(Bundle state) {
            super.onSaveInstanceState(state);
            state.putInt("id", id);
            state.putString("delivery", delivery);
            state.putString("result", result.getText().toString());
        }

        @Override protected void onActivityResult(int request, int code, Intent data) {
            super.onActivityResult(request, code, data);
            result.setText("Result " + request + "/" + code + " " + (data == null ? "none" : data.getStringExtra("name")));
        }

        void finishWithResult() {
            setResult(RESULT_OK, new Intent().putExtra("name", kind.toLowerCase()));
            finish();
        }
    }

    public abstract static class Page extends Screen {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            EditText draft = new EditText(this);
            draft.setId(DRAFT_ID);
            draft.setHint("Draft");
            layout.addView(draft);
            button(layout, "Same with flag", () -> startActivity(intent(this, getClass(), "incoming", Intent.FLAG_ACTIVITY_SINGLE_TOP, false)));
            button(layout, "Same and adopt", () -> startActivity(intent(this, getClass(), "adopted", Intent.FLAG_ACTIVITY_SINGLE_TOP, true)));
            button(layout, "Same without flag", () -> startActivity(intent(this, getClass(), "same", 0, false)));
            button(layout, "Cover for result", () -> startActivityForResult(intent(this, Cover.class, kind, 0, false), 77));
            button(layout, "Bring cover", () -> startActivity(intent(this, Cover.class, kind, Intent.FLAG_ACTIVITY_REORDER_TO_FRONT, false)));
            button(layout, "Finish with result", this::finishWithResult);
        }
    }

    public static class Plain extends Page {}
    public static class Single extends Page {}

    public static class Cover extends Screen {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            Class<?> target = "Plain".equals(getIntent().getStringExtra("name")) ? Plain.class : Single.class;
            button(layout, "Clear top new", () -> startActivity(intent(this, target, "clear-new", Intent.FLAG_ACTIVITY_CLEAR_TOP, false)));
            button(layout, "Clear top reuse", () -> startActivity(intent(this, target, "clear-reuse",
                    Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP, true)));
            button(layout, "Reorder page", () -> startActivity(intent(this, target, "reordered", Intent.FLAG_ACTIVITY_REORDER_TO_FRONT, true)));
            button(layout, "Finish with result", this::finishWithResult);
        }
    }
}
