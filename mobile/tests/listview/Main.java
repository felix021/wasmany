package org.example.listview;

import android.app.Activity;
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
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        TextView status = new TextView(this);
        status.setText("Ready");
        root.addView(status, new LinearLayout.LayoutParams(-1, dp(36)));

        ListView list = new ListView(this);
        list.setDividerHeight(dp(1));
        Rows rows = new Rows();
        list.setAdapter(rows);
        list.setOnItemClickListener((parent, view, position, id) ->
                status.setText("Clicked " + position + " / " + id));

        LinearLayout actions = new LinearLayout(this);
        actions.addView(button("Check reuse", () -> status.setText("Reused " + rows.reused)));
        actions.addView(button("Update rows", () -> {
            rows.updated = true;
            rows.notifyDataSetChanged();
        }));
        actions.addView(button("Jump", () -> list.setSelection(6000)));
        root.addView(actions, new LinearLayout.LayoutParams(-1, dp(48)));
        root.addView(list, new LinearLayout.LayoutParams(-1, dp(340)));
        setContentView(root);
    }

    private Button button(String label, Runnable action) {
        Button button = new Button(this);
        button.setText(label);
        button.setOnClickListener(view -> action.run());
        return button;
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private final class Rows extends BaseAdapter {
        int reused;
        boolean updated;

        @Override public int getCount() { return 10000; }
        @Override public String getItem(int position) { return (updated ? "Updated " : "Row ") + position; }
        @Override public long getItemId(int position) { return 10000L + position; }
        @Override public boolean hasStableIds() { return true; }
        @Override public int getViewTypeCount() { return 2; }
        @Override public int getItemViewType(int position) { return position & 1; }
        @Override public boolean areAllItemsEnabled() { return false; }
        @Override public boolean isEnabled(int position) { return position % 10 != 9; }

        @Override public View getView(int position, View convertView, ViewGroup parent) {
            View row = convertView;
            TextView label;
            if (getItemViewType(position) == 0) {
                if (row == null) {
                    row = new TextView(Main.this);
                    row.setLayoutParams(new AbsListView.LayoutParams(-1, dp(40)));
                } else {
                    reused++;
                }
                label = (TextView) row;
            } else {
                if (row == null) {
                    row = getLayoutInflater().inflate(R.layout.detail, parent, false);
                } else {
                    reused++;
                }
                label = row.findViewById(R.id.label);
            }
            label.setText(getItem(position));
            return row;
        }
    }
}
