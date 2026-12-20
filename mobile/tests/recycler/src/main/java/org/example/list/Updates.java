package org.example.list;

import android.app.Activity;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.recyclerview.widget.LinearLayoutManager;
import androidx.recyclerview.widget.RecyclerView;

import java.util.ArrayList;

public class Updates extends Activity {
    private final ArrayList<Integer> ids = new ArrayList<>();
    private int created, bound, recycled;
    private TextView status;

    private static final class Holder extends RecyclerView.ViewHolder {
        Holder(Button button) { super(button); }
    }

    private final class Items extends RecyclerView.Adapter<Holder> {
        Items() { setHasStableIds(true); }

        @Override public int getItemCount() { return ids.size(); }
        @Override public long getItemId(int position) { return ids.get(position); }
        @Override public int getItemViewType(int position) { return ids.get(position) & 1; }

        @Override public Holder onCreateViewHolder(ViewGroup parent, int type) {
            created++;
            Button button = new Button(Updates.this);
            button.setLayoutParams(new RecyclerView.LayoutParams(-1, 100));
            Holder holder = new Holder(button);
            button.setOnClickListener(view -> {
                int position = holder.getBindingAdapterPosition();
                status.setText((position == RecyclerView.NO_POSITION ? "Unbound" :
                        "Selected " + ids.get(position) + " at " + position) +
                        " created " + created + " bound " + bound + " recycled " + recycled);
            });
            return holder;
        }

        @Override public void onBindViewHolder(Holder holder, int position) {
            bound++;
            ((Button) holder.itemView).setText("Item " + ids.get(position));
        }

        @Override public void onViewRecycled(Holder holder) { recycled++; }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        for (int i = 0; i < 10_000; i++) ids.add(i);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Updates ready");
        root.addView(status, -1, 80);

        RecyclerView list = new RecyclerView(this);
        LinearLayoutManager manager = new LinearLayoutManager(this);
        list.setLayoutManager(manager);
        Items items = new Items();
        list.setAdapter(items);

        LinearLayout actions = new LinearLayout(this);
        addAction(actions, "Start", () -> manager.scrollToPositionWithOffset(0, 0));
        addAction(actions, "Anchor", () -> manager.scrollToPositionWithOffset(ids.indexOf(5000), -25));
        addAction(actions, "Insert", () -> {
            if (ids.contains(10_000)) return;
            ids.add(7, 10_000);
            ids.add(8, 10_001);
            ids.add(9, 10_002);
            items.notifyItemRangeInserted(7, 3);
        });
        addAction(actions, "Delete", () -> {
            int start = ids.indexOf(5002);
            if (start < 0) return;
            ids.remove(start);
            ids.remove(start);
            items.notifyItemRangeRemoved(start, 2);
        });
        addAction(actions, "Move", () -> {
            move(items, 5005, 5001);
            move(items, 5007, 5004);
        });
        root.addView(actions, -1, 100);
        root.addView(list, -1, 1000);
        setContentView(root);
    }

    private void move(Items items, int id, int before) {
        int from = ids.indexOf(id);
        int to = ids.indexOf(before);
        if (from < to) to--;
        if (from == to) return;
        ids.add(to, ids.remove(from));
        items.notifyItemMoved(from, to);
    }

    private void addAction(LinearLayout row, String label, Runnable action) {
        Button button = new Button(this);
        button.setText(label);
        button.setOnClickListener(v -> action.run());
        row.addView(button, new LinearLayout.LayoutParams(0, 100, 1));
    }
}
