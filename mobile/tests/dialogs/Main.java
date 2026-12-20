package org.example.layout;

import android.app.Activity;
import android.app.AlertDialog;
import android.os.Bundle;
import android.text.InputType;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.util.concurrent.CountDownLatch;

public class Main extends Activity {
    TextView status;

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        status.setText("Ready");
        root.addView(status);
        Button open = new Button(this);
        open.setText("Edit profile");
        open.setOnClickListener(v -> edit(1));
        root.addView(open);
        Button wait = new Button(this);
        wait.setText("Wait for decisions");
        wait.setOnClickListener(v -> {
            CountDownLatch latch = new CountDownLatch(2);
            decide(latch);
            try {
                latch.await();
                status.setText(latch.getCount() == 0 ? "Both confirmed" : "Early return");
            } catch (InterruptedException e) {
                status.setText("Interrupted");
            }
        });
        root.addView(wait);
        setContentView(root);
    }

    private void decide(CountDownLatch latch) {
        new AlertDialog.Builder(this).setTitle("Confirm change")
            .setPositiveButton("Confirm", (dialog, which) -> {
                latch.countDown();
                if (latch.getCount() > 0) decide(latch);
            }).show();
    }

    private void edit(int step) {
        LinearLayout form = new LinearLayout(this);
        form.setOrientation(LinearLayout.VERTICAL);
        EditText name = new EditText(this);
        name.setHint("Name");
        name.setText("Initial");
        form.addView(name);
        EditText pin = new EditText(this);
        pin.setHint("Code");
        pin.setInputType(InputType.TYPE_CLASS_NUMBER | InputType.TYPE_NUMBER_VARIATION_PASSWORD);
        form.addView(pin);
        new AlertDialog.Builder(this).setTitle("Profile").setView(form)
            .setPositiveButton("Save", (dialog, which) -> {
                boolean ok = name.getText().toString().equals(step == 1 ? "草稿" : "")
                    && pin.getText().toString().equals(step == 1 ? "1234" : "");
                if (!ok) status.setText("Wrong input");
                else if (step == 1) edit(2);
                else status.setText("Saved twice");
            }).setNegativeButton("Cancel", (dialog, which) -> status.setText("Cancelled")).show();
    }
}
