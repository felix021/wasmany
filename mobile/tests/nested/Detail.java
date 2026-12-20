package org.example.nested;

import android.app.Activity;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Detail extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        int item = getIntent().getIntExtra("item", -1);
        LinearLayout content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        TextView title = new TextView(this);
        title.setText("Detail for Item " + item);
        content.addView(title);
        Button back = new Button(this);
        back.setText("Back to list");
        back.setOnClickListener(view -> finish());
        content.addView(back);
        setContentView(content);
    }
}
