package org.example.state;

import android.app.Activity;
import android.os.Bundle;
import android.os.Parcel;
import android.os.Parcelable;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.ArrayList;

public class Main extends Activity {
    private static int instances;
    private int count;
    private boolean rejectSave;
    private EditText draft;
    private TextView status;

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        checkBinaryParcel();
        instances++;
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        root.addView(status, -1, 90);
        draft = new EditText(this);
        draft.setId(0x01090001);
        draft.setHint("Draft text");
        root.addView(draft, -1, 100);
        button(root, "Increment", () -> {
            count++;
            updateStatus(false);
        });
        button(root, "Recreate", this::recreate);
        button(root, "Toggle save error", () -> {
            rejectSave = !rejectSave;
            updateStatus(false);
        });
        if (saved != null) {
            count = saved.getInt("count");
            Draft value = saved.getParcelable("draft");
            Bundle meta = value.meta;
            if (value.serial != Long.MIN_VALUE + 7L || !"round trip".equals(value.label) ||
                    meta.getLong("big", 0) != Long.MAX_VALUE || meta.getInt("big", -1) != -1 ||
                    meta.getIntArray("numbers")[1] != -17 || meta.getByteArray("bytes")[1] != -102 ||
                    !"second".equals(meta.getStringArrayList("labels").get(1))) {
                throw new IllegalStateException("Saved value changed type or contents");
            }
        }
        updateStatus(saved != null);
        setContentView(root);
    }

    private static void checkBinaryParcel() {
        Parcel out = Parcel.obtain();
        Parcel in = Parcel.obtain();
        try {
            out.writeInt(0);
            out.writeString("保存😀");
            out.writeByteArray(new byte[]{0, 1, -1, 3}, 1, 2);
            out.writeIntArray(new int[]{Integer.MIN_VALUE, 42});
            out.writeStringArray(new String[]{null, "", "end"});
            int size = out.dataPosition();
            out.setDataPosition(0);
            out.writeInt(size);
            byte[] bytes = out.marshall();
            in.unmarshall(bytes, 0, bytes.length);
            in.setDataPosition(0);
            if (size != bytes.length || in.readInt() != size || !"保存😀".equals(in.readString()) ||
                    in.createByteArray()[1] != -1 || in.createIntArray()[0] != Integer.MIN_VALUE ||
                    !"end".equals(in.createStringArray()[2]) || in.dataAvail() != 0) {
                throw new IllegalStateException("Parcel byte round trip failed");
            }
        } finally {
            out.recycle();
            in.recycle();
        }
    }

    private void button(LinearLayout root, String label, Runnable action) {
        Button button = new Button(this);
        button.setText(label);
        button.setOnClickListener(view -> action.run());
        root.addView(button, -1, 100);
    }

    private void updateStatus(boolean restored) {
        status.setText((restored ? "Restored " : "Count ") + count + " instance " + instances +
                (getLastNonConfigurationInstance() != null ? " retained" : " fresh") +
                (rejectSave ? " save error" : ""));
    }

    @Override public Object onRetainNonConfigurationInstance() { return "same process"; }

    @Override public void onSaveInstanceState(Bundle state) {
        super.onSaveInstanceState(state);
        if (rejectSave) throw new IllegalStateException("Requested save error");
        state.putInt("count", count);
        Bundle meta = new Bundle();
        meta.putLong("big", Long.MAX_VALUE);
        meta.putIntArray("numbers", new int[] {9, -17, 21});
        meta.putByteArray("bytes", new byte[] {80, -102});
        ArrayList<String> labels = new ArrayList<>();
        labels.add("first");
        labels.add("second");
        meta.putStringArrayList("labels", labels);
        state.putParcelable("draft", new Draft("round trip", Long.MIN_VALUE + 7L, meta));
    }

    public static final class Draft implements Parcelable {
        final String label;
        final long serial;
        final Bundle meta;

        Draft(String label, long serial, Bundle meta) {
            this.label = label;
            this.serial = serial;
            this.meta = meta;
        }

        @Override public int describeContents() { return 0; }

        @Override public void writeToParcel(Parcel out, int flags) {
            out.writeString(label);
            out.writeLong(serial);
            out.writeBundle(meta);
        }

        public static final Parcelable.Creator<Draft> CREATOR = new Parcelable.Creator<Draft>() {
            @Override public Draft createFromParcel(Parcel in) {
                return new Draft(in.readString(), in.readLong(), in.readBundle());
            }

            @Override public Draft[] newArray(int size) { return new Draft[size]; }
        };
    }
}
