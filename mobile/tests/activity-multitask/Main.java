package org.example.multitask;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

public class Main extends Activity {
    static final int DRAFT = 0x71000001;
    LinearLayout layout;
    TextView result;

    static LinearLayout screen(Activity activity, String title, Bundle state) {
        LinearLayout layout = new LinearLayout(activity);
        layout.setOrientation(LinearLayout.VERTICAL);
        activity.setContentView(layout);
        label(layout, title);
        label(layout, "Task " + activity.getTaskId() + (activity.isTaskRoot() ? " root" : " child"));
        label(layout, state == null ? "Fresh" : "Restored");
        EditText draft = new EditText(activity);
        draft.setId(DRAFT);
        draft.setHint(title + " draft");
        layout.addView(draft);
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

    static Intent activity(Activity owner, Class<?> cls, int flags, String name) {
        return new Intent(owner, cls).addFlags(flags).putExtra("name", name);
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        layout = screen(this, "Home", state);
        result = label(layout, state == null ? "No result" : state.getString("result"));
        button(layout, "Open lab task", () -> startActivity(activity(this, Lab.class, Intent.FLAG_ACTIVITY_NEW_TASK, "lab")));
        button(layout, "Open lab in place", () -> startActivity(activity(this, Lab.class, 0, "lab")));
        button(layout, "Open single task", () -> startActivity(activity(this, Single.class, 0, "first")));
        button(layout, "Open lab for result", () -> startActivityForResult(
            activity(this, Lab.class, Intent.FLAG_ACTIVITY_NEW_TASK, "lab"), 41));
        button(layout, "Open unaffiliated", () -> startActivity(activity(this, Unaffiliated.class, Intent.FLAG_ACTIVITY_NEW_TASK, "none")));
        button(layout, "Open second lab task", () -> startActivity(
            activity(this, Lab.class, Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_MULTIPLE_TASK, "lab")));
    }

    @Override protected void onActivityResult(int request, int code, Intent data) {
        super.onActivityResult(request, code, data);
        result.setText("Home result " + request + "/" + code + " " + (data == null ? "none" : data.getStringExtra("name")));
    }

    @Override protected void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        state.putString("result", result.getText().toString());
    }

    public static class Lab extends Activity {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            LinearLayout layout = screen(this, "Lab", state);
            button(layout, "Open details", () -> startActivity(activity(this, Detail.class, 0, "lab")));
            button(layout, "Home task", () -> startActivity(activity(this, Main.class, Intent.FLAG_ACTIVITY_NEW_TASK, "home")));
            button(layout, "Move task back", () -> moveTaskToBack(true));
            button(layout, "Finish with result", () -> {
                setResult(RESULT_OK, new Intent().putExtra("name", "lab-ok"));
                finish();
            });
        }
    }

    public static class Detail extends Activity {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            LinearLayout layout = screen(this, "Detail", state);
            button(layout, "Home task", () -> startActivity(activity(this, Main.class, Intent.FLAG_ACTIVITY_NEW_TASK, "home")));
            button(layout, "Open local task", () -> startActivity(activity(this, Local.class, Intent.FLAG_ACTIVITY_NEW_TASK, "local")));
            button(layout, "Bring single task", () -> startActivity(activity(this, Single.class, 0, "again")));
            button(layout, "Move task back", () -> moveTaskToBack(true));
        }
    }

    public static class Single extends Activity {
        TextView delivery;

        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            LinearLayout layout = screen(this, "Single", state);
            delivery = label(layout, state == null ? "No new intent" : state.getString("delivery"));
            button(layout, "Open details", () -> startActivity(activity(this, Detail.class, 0, "single")));
            button(layout, "Home task", () -> startActivity(activity(this, Main.class, Intent.FLAG_ACTIVITY_NEW_TASK, "home")));
        }

        @Override protected void onNewIntent(Intent intent) {
            super.onNewIntent(intent);
            delivery.setText("Single intent " + getIntent().getStringExtra("name") + " to " + intent.getStringExtra("name"));
            setIntent(intent);
        }

        @Override protected void onSaveInstanceState(Bundle state) {
            super.onSaveInstanceState(state);
            state.putString("delivery", delivery.getText().toString());
        }
    }

    public static class Local extends Activity {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            screen(this, "Local", state);
        }
    }

    public static class Unaffiliated extends Activity {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            screen(this, "Unaffiliated", state);
        }
    }
}
