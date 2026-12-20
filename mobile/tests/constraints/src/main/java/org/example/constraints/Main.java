package org.example.constraints;

import android.app.Activity;
import android.os.Bundle;
import android.view.View;
import android.widget.TextView;
import androidx.constraintlayout.widget.ConstraintLayout;

public class Main extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(R.layout.main);
        TextView title = findViewById(R.id.title);
        TextView value = findViewById(R.id.value);
        ConstraintLayout group = findViewById(R.id.group);
        title.setOnClickListener(v -> {
            boolean rtl = group.getLayoutDirection() == View.LAYOUT_DIRECTION_RTL;
            group.setLayoutDirection(rtl ? View.LAYOUT_DIRECTION_LTR : View.LAYOUT_DIRECTION_RTL);
            title.setText(rtl ? "Heading" : "Mirrored");
        });
        value.setOnClickListener(v -> {
            ConstraintLayout.LayoutParams lp = (ConstraintLayout.LayoutParams) title.getLayoutParams();
            lp.horizontalBias = 0.75f;
            title.setLayoutParams(lp);
            value.setText("Moved");
        });
    }
}
