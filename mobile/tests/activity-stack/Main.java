package org.example.stack;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

public class Main extends Activity {
    static final int ROOT_DRAFT = 0x71000001;
    static final int EDITOR_DRAFT = 0x71000002;
    static final int REVIEW_DRAFT = 0x71000003;
    static int rootCreates;
    static int editorCreates;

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

    static EditText draft(LinearLayout layout, int id, String hint) {
        EditText view = new EditText(layout.getContext());
        view.setId(id);
        view.setHint(hint);
        layout.addView(view);
        return view;
    }

    static void button(LinearLayout layout, String text, Runnable action) {
        Button view = new Button(layout.getContext());
        view.setText(text);
        view.setOnClickListener(v -> action.run());
        layout.addView(view);
    }

    EditText input;
    TextView result;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        ++rootCreates;
        LinearLayout layout = screen(this);
        label(layout, state == null ? "Root fresh" : "Root restored");
        input = draft(layout, ROOT_DRAFT, "Root draft");
        result = label(layout, state == null ? "No editor result" : state.getString("result"));
        button(layout, "Open editor", () -> startActivityForResult(editingIntent(), 41));
        button(layout, "Open editor as root", () -> {
            startActivity(editingIntent());
            finish();
        });
    }

    Intent editingIntent() {
        Bundle options = new Bundle();
        options.putString("name", "task");
        return new Intent(this, Editor.class).setAction("org.example.stack.EDIT")
                .setDataAndType(Uri.parse("example:task/501"), "text/plain")
                .setFlags(Intent.FLAG_ACTIVITY_NO_ANIMATION)
                .addCategory("org.example.stack.CATEGORY")
                .putExtra("task", 501).putExtra("options", options);
    }

    @Override protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        result.setText(requestCode + "/" + resultCode + " "
                + (data == null ? "(none)" : data.getStringExtra("editor")) + " with " + input.getText());
    }

    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putString("result", result.getText().toString());
    }

    public static class Editor extends Activity {
        EditText input;
        TextView results;
        String events;

        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            ++editorCreates;
            LinearLayout layout = screen(this);
            Intent intent = getIntent();
            Bundle options = intent.getExtras().getBundle("options");
            boolean valid = "org.example.stack.EDIT".equals(intent.getAction())
                    && "example:task/501".equals(intent.getDataString())
                    && "text/plain".equals(intent.getType())
                    && intent.getFlags() == Intent.FLAG_ACTIVITY_NO_ANIMATION
                    && intent.getCategories().contains("org.example.stack.CATEGORY")
                    && options != null && "task".equals(options.getString("name"));
            label(layout, valid ? "Editor " + intent.getIntExtra("task", -1) : "Editor intent invalid");
            label(layout, state == null ? "Editor fresh" : "Editor restored");
            input = draft(layout, EDITOR_DRAFT, "Editor draft");
            events = state == null ? "" : state.getString("events");
            results = label(layout, events);
            button(layout, "Open review", () -> startActivityForResult(new Intent(this, Review.class)
                    .putExtra("mode", "direct"), 42));
            button(layout, "Queue result and cover", () -> launchRelay("queued", true, 43));
            button(layout, "Queue two results", () -> {
                launchRelay("first", true, 43);
                launchRelay("second", false, 45);
            });
            button(layout, "Send editor result", () -> {
                setResult(RESULT_OK, new Intent().putExtra("editor", input.getText().toString()));
                finish();
            });
        }

        void launchRelay(String result, boolean cover, int requestCode) {
            startActivityForResult(new Intent(this, Relay.class).putExtra("review", result)
                    .putExtra("cover", cover), requestCode);
        }

        @Override protected void onActivityResult(int requestCode, int resultCode, Intent data) {
            super.onActivityResult(requestCode, resultCode, data);
            if (!events.isEmpty()) events += " then ";
            events += requestCode + "/" + resultCode + " " + (data == null ? "(none)" : data.getStringExtra("review"))
                    + " with " + input.getText();
            results.setText(events);
        }

        @Override protected void onSaveInstanceState(Bundle state) {
            super.onSaveInstanceState(state);
            if ("reject snapshot".contentEquals(input.getText())) {
                throw new IllegalStateException("Editor declined snapshot");
            }
            state.putString("events", events);
        }
    }

    public static class Review extends Activity {
        EditText input;
        TextView result;

        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            LinearLayout layout = screen(this);
            label(layout, "Review " + getIntent().getStringExtra("mode"));
            label(layout, state == null ? "Review fresh" : "Review restored " + rootCreates + "/" + editorCreates);
            input = draft(layout, REVIEW_DRAFT, "Review draft");
            result = label(layout, state == null ? "No prepared result" : state.getString("result"));
            button(layout, "Prepare result", () -> {
                setResult(RESULT_OK, new Intent("org.example.stack.RESULT")
                        .putExtra("review", input.getText().toString()));
                result.setText("Prepared");
            });
            button(layout, "Open nested review", () -> startActivityForResult(new Intent(this, Review.class)
                    .putExtra("mode", "nested"), 44));
        }

        @Override protected void onActivityResult(int requestCode, int resultCode, Intent data) {
            super.onActivityResult(requestCode, resultCode, data);
            result.setText(requestCode + "/" + resultCode + " "
                    + (data == null ? "(none)" : data.getStringExtra("review")) + " with " + input.getText());
        }

        @Override protected void onSaveInstanceState(Bundle state) {
            super.onSaveInstanceState(state);
            state.putString("result", result.getText().toString());
        }
    }

    public static class Relay extends Activity {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            setResult(RESULT_OK, new Intent().putExtra("review", getIntent().getStringExtra("review")));
            if (getIntent().getBooleanExtra("cover", false)) {
                startActivity(new Intent(this, Review.class).putExtra("mode", "covered"));
            }
            finish();
        }
    }
}
