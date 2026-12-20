package org.example.list;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;
import androidx.recyclerview.widget.LinearLayoutManager;
import androidx.recyclerview.widget.RecyclerView;

public class Main extends Activity {
    int created, bound, recycled;
    TextView status;
    static class Holder extends RecyclerView.ViewHolder {
        Holder(Button button) { super(button); }
    }
    class Items extends RecyclerView.Adapter<Holder> {
        int start;
        public int getItemCount() { return 10000 - start; }
        public Holder onCreateViewHolder(ViewGroup parent, int type) {
            created++;
            Button b = new Button(Main.this);
            b.setLayoutParams(new RecyclerView.LayoutParams(-1, 100));
            return new Holder(b);
        }
        public void onViewRecycled(Holder holder) { recycled++; }
        public void onBindViewHolder(Holder holder, int position) {
            bound++;
            Button b = (Button)holder.itemView;
            b.setText("Row " + (position + start));
            b.setOnClickListener(v -> status.setText("Selected " + (holder.getBindingAdapterPosition()+start) +
                " created " + created + " bound " + bound + " recycled " + recycled));
        }
    }
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Ready");
        root.addView(status, -1, 80);
        RecyclerView list = new RecyclerView(this);
        list.setLayoutManager(new LinearLayoutManager(this));
        Items items = new Items();
        list.setAdapter(items);
        LinearLayout bar = new LinearLayout(this);
        for (String label : new String[]{"First","Middle","Last","Remove","Changes"}) {
            Button b = new Button(this);
            b.setText(label);
            b.setOnClickListener(v -> {
                if (label.equals("Changes")) {
                    startActivity(new Intent(this, Updates.class));
                } else if (label.equals("Remove")) {
                    items.start++;
                    items.notifyItemRemoved(0);
                } else list.scrollToPosition(label.equals("First")?0:label.equals("Middle")?5000:items.getItemCount()-1);
            });
            bar.addView(b, new LinearLayout.LayoutParams(0,100,1));
        }
        root.addView(bar,-1,100);
        root.addView(list,-1,1000);
        setContentView(root);
    }
}
