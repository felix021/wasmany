package org.example.tasks;

import android.app.Activity;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Editor extends Activity {
    private TextView heading;
    private String events = "";

    @Override protected void onPause() { super.onPause(); events += "P"; }
    @Override protected void onStop() { super.onStop(); events += "S"; }
    @Override protected void onRestart() { super.onRestart(); events += "R"; }
    @Override protected void onStart() {
        super.onStart();
        if (!events.isEmpty()) events += "T";
    }
    @Override protected void onResume() {
        super.onResume();
        if (!events.isEmpty()) {
            heading.setText("Resumed " + events);
            events = "";
        }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        long task = getIntent().getLongExtra(Main.TASK_ID, -1L);
        SharedPreferences prefs = getSharedPreferences(Main.PREFS, MODE_PRIVATE);

        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        heading = new TextView(this);
        heading.setText("Edit task " + task);
        content.addView(heading);

        EditText input = new EditText(this);
        input.setSingleLine(true);
        input.setHint("Task title");
        input.setText(Main.title(prefs, task));
        content.addView(input);

        Button save = new Button(this);
        save.setText("Save");
        save.setOnClickListener(view -> {
            prefs.edit().putString("task-" + task, input.getText().toString())
                    .putInt(Main.REVISION, prefs.getInt(Main.REVISION, 0) + 1).apply();
            finish();
        });
        content.addView(save);
        Button cancel = new Button(this);
        cancel.setText("Cancel");
        cancel.setOnClickListener(view -> finish());
        content.addView(cancel);
        setContentView(content);
    }
}
