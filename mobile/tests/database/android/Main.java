package org.example.database;

import android.app.Activity;
import android.content.ContentValues;
import android.database.Cursor;
import android.database.sqlite.SQLiteDatabase;
import android.database.sqlite.SQLiteException;
import android.database.sqlite.SQLiteOpenHelper;
import android.os.Bundle;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public class Main extends Activity {
    private static final String DATABASE = "journal.db";
    private Store helper;
    private SQLiteDatabase db;
    private TextView status;

    private final class Store extends SQLiteOpenHelper {
        Store(String name, int version) {
            super(Main.this, name, null, version);
        }

        @Override public void onConfigure(SQLiteDatabase database) {
            database.setForeignKeyConstraintsEnabled(true);
        }

        @Override public void onCreate(SQLiteDatabase database) {
            database.execSQL("CREATE TABLE records (_id INTEGER PRIMARY KEY, body TEXT NOT NULL)");
            database.execSQL("CREATE TABLE events (kind TEXT NOT NULL)");
            database.execSQL("INSERT INTO events VALUES ('create')");
        }

        @Override public void onUpgrade(SQLiteDatabase database, int from, int to) {
            if (from == 1 && to == 2) {
                database.execSQL("ALTER TABLE records ADD COLUMN reviewed INTEGER NOT NULL DEFAULT 0");
                database.execSQL("INSERT INTO events VALUES ('upgrade')");
                return;
            }
            database.execSQL("INSERT INTO events VALUES ('failed')");
            throw new SQLiteException("Deliberate migration failure");
        }
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        status = new TextView(this);
        root.addView(status, -1, 106);
        button(root, "Commit", () -> insert(true));
        button(root, "Rollback", () -> insert(false));
        button(root, "Upgrade", () -> open(2));
        button(root, "Reopen", () -> open(db.getVersion()));
        button(root, "Fail upgrade", this::failUpgrade);
        button(root, "Memory", this::checkMemory);
        setContentView(root);
        int version;
        try (SQLiteDatabase probe = SQLiteDatabase.openOrCreateDatabase(getDatabasePath(DATABASE).getAbsolutePath(), null)) {
            version = probe.getVersion();
        }
        open(Math.max(1, version));
    }

    private void button(LinearLayout root, String title, Runnable action) {
        Button b = new Button(this);
        b.setText(title);
        b.setOnClickListener(v -> action.run());
        root.addView(b, -1, 104);
    }

    private void open(int version) {
        if (helper != null) {
            helper.close();
            if (db.isOpen()) throw new IllegalStateException("Closed database still open");
        }
        helper = new Store(DATABASE, version);
        db = helper.getWritableDatabase();
        if (db != helper.getReadableDatabase()) throw new IllegalStateException("Helper did not reuse open handle");
        show("");
    }

    private void insert(boolean commit) {
        db.beginTransaction();
        try {
            ContentValues values = new ContentValues();
            values.put("body", commit ? "saved" : "discarded");
            db.insertOrThrow("records", null, values);
            if (commit) db.setTransactionSuccessful();
        } finally {
            db.endTransaction();
        }
        show("");
    }

    private void failUpgrade() {
        int last = db.getVersion();
        helper.close();
        Store failing = new Store(DATABASE, 3);
        try {
            failing.getWritableDatabase();
            throw new IllegalStateException("Expected upgrade failure");
        } catch (SQLiteException expected) {
            failing.close();
        }
        helper = new Store(DATABASE, last);
        db = helper.getWritableDatabase();
        if (scalar(db, "SELECT count(*) FROM events WHERE kind='failed'") != 0) {
            throw new IllegalStateException("Failed migration wrote to the database");
        }
        show("Failure rolled back. ");
    }

    private void checkMemory() {
        Store first = new Store(null, 1);
        Store second = new Store(null, 1);
        try {
            first.getWritableDatabase().execSQL("INSERT INTO records(body) VALUES ('private')");
            if (scalar(second.getWritableDatabase(), "SELECT count(*) FROM records") != 0) {
                throw new IllegalStateException("Memory databases shared contents");
            }
        } finally {
            first.close();
            second.close();
        }
        show("Memory isolated. ");
    }

    private static int scalar(SQLiteDatabase database, String query) {
        try (Cursor cursor = database.rawQuery(query, null)) {
            if (!cursor.moveToFirst()) throw new IllegalStateException("Query returned no row");
            return cursor.getInt(0);
        }
    }

    private void show(String prefix) {
        status.setText(prefix + "V" + db.getVersion() + " rows " + scalar(db, "SELECT count(*) FROM records") +
            " creates " + scalar(db, "SELECT count(*) FROM events WHERE kind='create'") +
            " upgrades " + scalar(db, "SELECT count(*) FROM events WHERE kind='upgrade'"));
    }
}
