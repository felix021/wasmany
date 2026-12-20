package org.example.gridrecycler;

import android.app.Activity;
import android.graphics.Rect;
import android.os.Bundle;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.recyclerview.widget.GridLayoutManager;
import androidx.recyclerview.widget.RecyclerView;

public final class Main extends Activity {
    private static final int ITEMS = 4000;
    private int created, bound, recycled, spanReads, scrollbar;
    private TextView status;
    private GridLayoutManager manager;

    private static final class Holder extends RecyclerView.ViewHolder {
        final TextView label;
        final int type;

        Holder(TextView label, int type) {
            super(label);
            this.label = label;
            this.type = type;
        }
    }

    private final class Rows extends RecyclerView.Adapter<Holder> {
        Rows() { setHasStableIds(true); }
        @Override public int getItemCount() { return ITEMS; }
        @Override public long getItemId(int position) { return position + 1; }
        @Override public int getItemViewType(int position) { return position % 4; }

        @Override public Holder onCreateViewHolder(ViewGroup parent, int type) {
            created++;
            TextView label = new TextView(Main.this);
            label.setTextSize(12);
            GridLayoutManager.LayoutParams lp = new GridLayoutManager.LayoutParams(-1, -2);
            lp.setMargins(2, 3, 2, 3);
            label.setLayoutParams(lp);
            Holder holder = new Holder(label, type);
            label.setOnClickListener(view -> {
                int position = holder.getBindingAdapterPosition();
                if (position != RecyclerView.NO_POSITION) {
                    status.setText("Selected " + position + " id " + holder.getItemId());
                }
            });
            return holder;
        }

        @Override public void onBindViewHolder(Holder holder, int position) {
            if (holder.type != getItemViewType(position)) {
                throw new IllegalStateException("reused the wrong tile type");
            }
            bound++;
            StringBuilder text = new StringBuilder("Tile " + position);
            for (int i = 0; i < position % 7; i++) text.append("\nLine ").append(i + 2);
            holder.label.setText(text.toString());
        }

        @Override public void onViewRecycled(Holder holder) { recycled++; }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Grid ready");
        root.addView(status, -1, 44);

        RecyclerView list = new RecyclerView(this);
        list.setId(12345);
        manager = new GridLayoutManager(this, 4);
        GridLayoutManager.SpanSizeLookup span = new GridLayoutManager.SpanSizeLookup() {
            @Override public int getSpanSize(int position) {
                spanReads++;
                switch (position % 4) {
                    case 0: return 4;
                    case 2: return 2;
                    default: return 1;
                }
            }
        };
        span.setSpanIndexCacheEnabled(true);
        span.setSpanGroupIndexCacheEnabled(true);
        manager.setSpanSizeLookup(span);
        manager.setUsingSpansToEstimateScrollbarDimensions(true);
        list.setLayoutManager(manager);
        list.setAdapter(new Rows());
        list.addItemDecoration(new RecyclerView.ItemDecoration() {
            @Override public void getItemOffsets(Rect out, View view, RecyclerView parent, RecyclerView.State state) {
                out.set(1, 2, 1, 2);
            }
        });
        list.addOnScrollListener(new RecyclerView.OnScrollListener() {
            @Override public void onScrolled(RecyclerView recycler, int dx, int dy) {
                scrollbar = recycler.computeVerticalScrollOffset() + recycler.computeVerticalScrollRange();
            }
        });

        LinearLayout actions = new LinearLayout(this);
        addAction(actions, "Start", () -> manager.scrollToPositionWithOffset(0, 0));
        addAction(actions, "Middle", () -> manager.scrollToPositionWithOffset(2400, -13));
        addAction(actions, "End", () -> list.scrollToPosition(ITEMS - 1));
        root.addView(actions, -1, 66);
        root.addView(list, -1, 660);
        setContentView(root);
    }

    private void addAction(LinearLayout row, String title, Runnable action) {
        Button button = new Button(this);
        button.setText(title);
        button.setOnClickListener(view -> action.run());
        row.addView(button, new LinearLayout.LayoutParams(0, -1, 1));
    }
}
