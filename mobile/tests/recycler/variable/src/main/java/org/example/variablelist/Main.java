package org.example.variablelist;

import android.app.Activity;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.recyclerview.widget.LinearLayoutManager;
import androidx.recyclerview.widget.RecyclerView;

import java.util.ArrayList;

public class Main extends Activity {
    private static final int ANCHOR = 500;
    private final ArrayList<Item> items = new ArrayList<>();
    private int created, bound, recycled, batches;
    private TextView status;
    private Item anchor;

    private static final class Item {
        final int id;
        int lines;
        Item(int id) {
            this.id = id;
            lines = id % 3 + 1;
        }
    }

    private static final class Holder extends RecyclerView.ViewHolder {
        final int type;
        final TextView title, detail;
        Holder(LinearLayout row, int type, TextView title, TextView detail) {
            super(row);
            this.type = type;
            this.title = title;
            this.detail = detail;
        }
    }

    private final class Rows extends RecyclerView.Adapter<Holder> {
        Rows() { setHasStableIds(true); }

        @Override public int getItemCount() { return items.size(); }
        @Override public long getItemId(int position) { return items.get(position).id; }
        @Override public int getItemViewType(int position) { return items.get(position).id & 1; }

        @Override public Holder onCreateViewHolder(ViewGroup parent, int type) {
            created++;
            LinearLayout row = new LinearLayout(Main.this);
            row.setOrientation(LinearLayout.VERTICAL);
            row.setPadding(4, 3, 4, 3);
            row.setLayoutParams(new RecyclerView.LayoutParams(-1, -2));
            TextView title = new TextView(Main.this);
            TextView detail = new TextView(Main.this);
            title.setTextSize(12);
            detail.setTextSize(12);
            row.addView(title, -1, -2);
            row.addView(detail, -1, -2);
            Holder holder = new Holder(row, type, title, detail);
            row.setOnClickListener(v -> {
                int position = holder.getBindingAdapterPosition();
                if (position != RecyclerView.NO_POSITION) {
                    status.setText("Selected " + items.get(position).id + " at " + position +
                        " created " + created + " bound " + bound + " recycled " + recycled);
                }
            });
            return holder;
        }

        @Override public void onBindViewHolder(Holder holder, int position) {
            bound++;
            Item item = items.get(position);
            if (holder.type != getItemViewType(position)) {
                throw new IllegalStateException("ViewHolder used for the wrong type");
            }
            holder.title.setText("Variable " + item.id);
            StringBuilder text = new StringBuilder("Line 1");
            for (int i = 2; i <= item.lines; i++) text.append("\nLine ").append(i);
            holder.detail.setText(text.toString());
        }

        @Override public void onViewRecycled(Holder holder) { recycled++; }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        for (int i = 0; i < 1000; i++) items.add(new Item(i));
        anchor = items.get(ANCHOR);

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Variable rows ready");
        root.addView(status, -1, 80);

        RecyclerView list = new RecyclerView(this);
        LinearLayoutManager manager = new LinearLayoutManager(this);
        list.setLayoutManager(manager);
        Rows rows = new Rows();
        list.setAdapter(rows);

        LinearLayout actions = new LinearLayout(this);
        action(actions, "Top", () -> manager.scrollToPositionWithOffset(0, 0));
        action(actions, "Middle", () -> manager.scrollToPositionWithOffset(items.indexOf(anchor), -20));
        action(actions, "End", () -> list.scrollToPosition(items.size() - 1));
        root.addView(actions, -1, 100);
        LinearLayout updates = new LinearLayout(this);
        action(updates, "Grow", () -> {
            anchor.lines += 2;
            rows.notifyItemChanged(items.indexOf(anchor), "height");
        });
        action(updates, "Batch", () -> {
            int freshId = 2000 + batches * 2;
            items.add(3, new Item(freshId));
            items.add(4, new Item(freshId + 1));
            rows.notifyItemRangeInserted(3, 2);
            int at = items.indexOf(anchor);
            items.remove(at + 1);
            items.remove(at + 1);
            rows.notifyItemRangeRemoved(at + 1, 2);
            items.add(at + 1, items.remove(at + 4));
            rows.notifyItemMoved(at + 4, at + 1);
            anchor.lines = batches % 2 == 0 ? 2 : 5;
            rows.notifyItemChanged(at, "height");
            status.setText("Batch " + ++batches);
        });
        root.addView(updates, -1, 100);
        root.addView(list, -1, 880);
        setContentView(root);
    }

    private void action(LinearLayout bar, String text, Runnable action) {
        Button button = new Button(this);
        button.setText(text);
        button.setOnClickListener(v -> action.run());
        bar.addView(button, new LinearLayout.LayoutParams(0, 100, 1));
    }
}
