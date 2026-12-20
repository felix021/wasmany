package org.example.nested;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.view.View;
import android.view.ViewGroup;
import android.widget.AbsListView;
import android.widget.BaseAdapter;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.core.widget.NestedScrollView;

public final class Main extends Activity {
    private View nativeScreen;
    private View androidxScreen;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        show(false);
    }

    private void show(boolean androidx) {
        if (androidx) {
            if (androidxScreen == null) androidxScreen = screen(true);
            setContentView(androidxScreen);
        } else {
            if (nativeScreen == null) nativeScreen = screen(false);
            setContentView(nativeScreen);
        }
    }

    private View screen(boolean androidx) {
        LinearLayout root = column();
        LinearLayout buttons = new LinearLayout(this);
        ListView list = new ListView(this);
        Rows rows = new Rows();
        list.setAdapter(rows);
        list.setOnItemClickListener((parent, view, position, id) ->
                startActivity(new Intent(this, Detail.class).putExtra("item", position)));

        buttons.addView(button(androidx ? "Use native" : "Use AndroidX", () -> show(!androidx)));
        buttons.addView(button("List end", () -> list.setSelection(rows.getCount() - 1)));
        root.addView(buttons, new LinearLayout.LayoutParams(-1, dp(44)));

        ViewGroup outer = androidx ? new NestedScrollView(this) : new ScrollView(this);
        LinearLayout content = column();
        content.addView(label("Outer start"), new LinearLayout.LayoutParams(-1, dp(48)));
        content.addView(list, new LinearLayout.LayoutParams(-1, dp(176)));
        for (int i = 0; i < 120; i++) {
            TextView row = label("Outer item " + i);
            content.addView(row, new LinearLayout.LayoutParams(-1, dp(48)));
        }
        content.addView(label("Outer end"), new LinearLayout.LayoutParams(-1, dp(48)));
        outer.addView(content, new FrameLayout.LayoutParams(-1, -2));
        root.addView(outer, new LinearLayout.LayoutParams(-1, dp(310)));
        return root;
    }

    private LinearLayout column() {
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        return layout;
    }

    private TextView label(String title) {
        TextView label = new TextView(this);
        label.setText(title);
        return label;
    }

    private Button button(String title, Runnable action) {
        Button button = new Button(this);
        button.setText(title);
        button.setOnClickListener(view -> action.run());
        return button;
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private final class Rows extends BaseAdapter {
        @Override public int getCount() { return 40; }
        @Override public String getItem(int position) { return "Item " + position; }
        @Override public long getItemId(int position) { return position; }
        @Override public View getView(int position, View convert, ViewGroup parent) {
            TextView row = (TextView) convert;
            if (row == null) {
                row = label("");
                row.setLayoutParams(new AbsListView.LayoutParams(-1, dp(44)));
            }
            row.setText(getItem(position));
            return row;
        }
    }
}
