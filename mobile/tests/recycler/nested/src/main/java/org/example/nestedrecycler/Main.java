package org.example.nestedrecycler;

import android.app.Activity;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.recyclerview.widget.LinearLayoutManager;
import androidx.recyclerview.widget.RecyclerView;

public final class Main extends Activity {
    private static final int ITEMS = 1000;
    private int created, bound, recycled;
    private TextView status;
    private LinearLayoutManager verticalManager;

    private final class Rows extends RecyclerView.Adapter<Holder> {
        private final boolean horizontal;

        Rows(boolean horizontal) {
            this.horizontal = horizontal;
            setHasStableIds(true);
        }

        @Override public int getItemCount() { return ITEMS; }
        @Override public long getItemId(int position) { return position; }
        @Override public int getItemViewType(int position) { return position % 3; }

        @Override public Holder onCreateViewHolder(ViewGroup parent, int type) {
            created++;
            TextView label = new TextView(Main.this);
            label.setLayoutParams(new RecyclerView.LayoutParams(horizontal ? 73 : -1, horizontal ? -1 : 55));
            return new Holder(label, type);
        }

        @Override public void onBindViewHolder(Holder holder, int position) {
            if (holder.type != getItemViewType(position)) {
                throw new IllegalStateException("incorrect recycled view type");
            }
            bound++;
            holder.label.setText((horizontal ? "Card " : "Entry ") + position);
            holder.label.setOnClickListener(view -> {
                int boundPosition = holder.getBindingAdapterPosition();
                if (boundPosition != RecyclerView.NO_POSITION) status.setText("Selected " + boundPosition);
            });
        }

        @Override public void onViewRecycled(Holder holder) { recycled++; }
    }

    private static final class Holder extends RecyclerView.ViewHolder {
        final TextView label;
        final int type;

        Holder(TextView label, int type) {
            super(label);
            this.label = label;
            this.type = type;
        }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = column();
        status = label("Nested lists ready");
        root.addView(status, -1, 35);
        Button end = new Button(this);
        end.setText("Last entry");
        end.setOnClickListener(v -> verticalManager.scrollToPosition(ITEMS - 1));
        root.addView(end, -1, 48);

        ScrollView page = new ScrollView(this);
        LinearLayout content = column();
        content.addView(label("Page header"), -1, 55);
        content.addView(list(true), -1, 120);
        content.addView(list(false), -1, 220);
        for (int i = 0; i < 20; i++) content.addView(label("Page line " + i), -1, 70);
        page.addView(content, new ScrollView.LayoutParams(-1, -2));
        root.addView(page, -1, 550);
        setContentView(root);
    }

    private RecyclerView list(boolean horizontal) {
        RecyclerView list = new RecyclerView(this);
        LinearLayoutManager manager = new LinearLayoutManager(this,
            horizontal ? RecyclerView.HORIZONTAL : RecyclerView.VERTICAL, false);
        if (!horizontal) verticalManager = manager;
        list.setLayoutManager(manager);
        list.setAdapter(new Rows(horizontal));
        return list;
    }

    private LinearLayout column() {
        LinearLayout result = new LinearLayout(this);
        result.setOrientation(LinearLayout.VERTICAL);
        return result;
    }

    private TextView label(String text) {
        TextView value = new TextView(this);
        value.setText(text);
        return value;
    }
}
