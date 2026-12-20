package org.example.tasks;

import android.app.Activity;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Bundle;
import android.view.View;
import android.view.ViewGroup;
import android.widget.AbsListView;
import android.widget.BaseAdapter;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.TextView;

public final class Main extends Activity {
    static final String PREFS = "tasks";
    static final String REVISION = "revision";
    static final String TASK_ID = "taskId";

    private SharedPreferences prefs;
    private Rows rows;
    private int revision;

    @Override public void onCreate(Bundle savedState) {
        super.onCreate(savedState);
        prefs = getSharedPreferences(PREFS, MODE_PRIVATE);
        revision = prefs.getInt(REVISION, 0);
        rows = new Rows();

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        LinearLayout actions = new LinearLayout(this);
        ListView list = new ListView(this);
        TextView status = new TextView(this);

        actions.addView(button("Jump", () -> list.setSelection(rows.positionOf(500))));
        actions.addView(button("Insert", rows::insertAtHead));
        actions.addView(button("Delete", rows::deleteAtHead));
        root.addView(actions, new LinearLayout.LayoutParams(-1, dp(44)));
        root.addView(status, new LinearLayout.LayoutParams(-1, dp(28)));
        root.addView(list, new LinearLayout.LayoutParams(-1, dp(330)));

        list.setAdapter(rows);
        list.setOnItemClickListener((parent, view, position, id) ->
                startActivity(new Intent(this, Editor.class).putExtra(TASK_ID, id)));
        list.setOnScrollListener(new AbsListView.OnScrollListener() {
            @Override public void onScrollStateChanged(AbsListView view, int state) {}
            @Override public void onScroll(AbsListView view, int first, int visible, int total) {
                status.setText(visible == 0 ? "No tasks"
                        : "First task " + rows.getItemId(first) + " / " + first);
            }
        });
        setContentView(root);
    }

    @Override public void onResume() {
        super.onResume();
        int current = prefs.getInt(REVISION, 0);
        if (current != revision) {
            revision = current;
            rows.notifyDataSetChanged();
        }
    }

    static String title(SharedPreferences prefs, long id) {
        return prefs.getString("task-" + id, "Task " + id);
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private Button button(String title, Runnable action) {
        Button button = new Button(this);
        button.setText(title);
        button.setOnClickListener(view -> action.run());
        return button;
    }

    private final class Rows extends BaseAdapter {
        private int removed;
        private boolean inserted;

        @Override public int getCount() { return 1000 - removed + (inserted ? 1 : 0); }
        @Override public boolean hasStableIds() { return true; }
        @Override public long getItemId(int position) {
            return inserted && position == 0 ? 10000L : position + removed - (inserted ? 1 : 0);
        }
        @Override public String getItem(int position) { return title(prefs, getItemId(position)); }
        @Override public View getView(int position, View convertView, ViewGroup parent) {
            TextView label = (TextView) convertView;
            if (label == null) {
                label = new TextView(Main.this);
                label.setLayoutParams(new AbsListView.LayoutParams(-1, dp(44)));
            }
            label.setText(getItem(position));
            return label;
        }

        int positionOf(long id) {
            return Math.max(0, (int) id - removed + (inserted ? 1 : 0));
        }

        void insertAtHead() {
            if (!inserted) {
                inserted = true;
                notifyDataSetChanged();
            }
        }
        void deleteAtHead() {
            if (inserted) {
                inserted = false;
                notifyDataSetChanged();
            } else if (removed < 1000) {
                removed++;
                notifyDataSetChanged();
            }
        }
    }
}
