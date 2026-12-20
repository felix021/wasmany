package org.example.layout;

import android.app.Activity;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;

public class Main extends Activity {
    private File note, empty, folder;
    private TextView status;

    private boolean valid() throws IOException {
        try (FileInputStream in = openFileInput("note")) {
            return in.read() == 0 && in.read() == 255 && in.read() == 43 && in.read() == -1 &&
                    empty.exists() && empty.length() == 0 && folder.isDirectory();
        }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        root.addView(status, -1, 100);
        note = new File(getFilesDir(), "note");
        empty = new File(getFilesDir(), "empty");
        folder = new File(getFilesDir(), "folder");
        try {
            if (!new File("/sdcard/Download/start.bin").exists()) status.setText("Missing shared file");
            else if (!note.exists() && !empty.exists() && !folder.exists()) status.setText("Fresh store");
            else status.setText(valid() ? "Restored notes and data" : "Incomplete store");
        } catch (IOException e) {
            status.setText("Read failed");
        }
        Button save = new Button(this);
        save.setText("Save files");
        save.setOnClickListener(view -> {
            try {
                try (FileOutputStream out = openFileOutput("draft", MODE_PRIVATE)) {
                    out.write(new byte[] {0, -1, 43});
                }
                openFileOutput("empty", MODE_PRIVATE).close();
                boolean ok = new File(getFilesDir(), "draft").renameTo(note) && folder.mkdir() && valid();
                status.setText(ok ? "Saved notes and data" : "Invalid files");
            } catch (IOException e) {
                status.setText("Save failed");
            }
        });
        root.addView(save, -1, 100);
        Button delete = new Button(this);
        delete.setText("Delete files");
        delete.setOnClickListener(view -> status.setText(note.delete() && folder.delete() && empty.delete()
                ? "Deleted files" : "Delete failed"));
        root.addView(delete, -1, 100);
        setContentView(root);
    }
}
