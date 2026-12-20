package org.example.material;

import android.content.res.ColorStateList;
import android.os.Bundle;
import android.app.Activity;
import com.google.android.material.button.MaterialButton;

public class Main extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(R.layout.main);
        MaterialButton button = findViewById(R.id.primary);
        button.setOnClickListener(view -> {
            button.setBackgroundTintList(ColorStateList.valueOf(0xff19834c));
            button.setText(button.isChecked() ? "Material checked" : "Material tapped");
        });
    }
}
