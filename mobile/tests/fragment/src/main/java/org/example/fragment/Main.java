package org.example.fragment;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;
import android.util.Log;
import android.view.LayoutInflater;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.fragment.app.Fragment;
import androidx.fragment.app.FragmentActivity;
import androidx.fragment.app.FragmentManager;

public class Main extends FragmentActivity {
    protected boolean useXml() { return false; }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        if (useXml()) {
            setContentView(R.layout.xml_host);
        } else {
            LinearLayout root = new LinearLayout(this);
            root.setOrientation(LinearLayout.VERTICAL);
            LinearLayout actions = new LinearLayout(this);
            actions.setOrientation(LinearLayout.VERTICAL);
            actions.setId(R.id.actions);
            root.addView(actions);
            FrameLayout host = new FrameLayout(this);
            host.setId(R.id.host);
            root.addView(host, new LinearLayout.LayoutParams(-1, dp(200)));
            setContentView(root);
            if (state == null) {
                getSupportFragmentManager().beginTransaction()
                        .add(R.id.host, new Parent(), "parent").commitNow();
            }
        }
        LinearLayout actions = findViewById(R.id.actions);
        if (!useXml()) {
            button(actions, "Open night mode", () -> startActivity(new Intent(this, NightMode.class)));
            button(actions, "Show XML host", () -> startActivity(new Intent(this, XmlHost.class)));
        }
        button(actions, "Open cover", () -> startActivity(new Intent(this, Cover.class)));
        button(actions, "Replace child", () -> {
            Fragment parent = getSupportFragmentManager().findFragmentByTag("parent");
            parent.getChildFragmentManager().beginTransaction()
                    .replace(R.id.nested, Child.create("Replacement"), "child").commitNow();
        });
        button(actions, "Recreate", this::recreate);
    }

    private int dp(int value) {
        return Math.round(value * getResources().getDisplayMetrics().density);
    }

    private void button(LinearLayout parent, String label, Runnable action) {
        Button button = new Button(this);
        button.setText(label);
        button.setOnClickListener(view -> action.run());
        parent.addView(button, new LinearLayout.LayoutParams(-1, dp(42)));
    }

    public static final class XmlHost extends Main {
        @Override protected boolean useXml() { return true; }
    }

    public static final class Cover extends Activity {
        @Override public void onCreate(Bundle state) {
            super.onCreate(state);
            Button back = new Button(this);
            back.setText("Return to fragments");
            back.setOnClickListener(view -> finish());
            setContentView(back);
        }
    }

    public static final class Parent extends Fragment {
        @Override public View onCreateView(LayoutInflater inflater, ViewGroup container, Bundle state) {
            FrameLayout host = new FrameLayout(requireContext());
            host.setId(R.id.nested);
            return host;
        }

        @Override public void onViewCreated(View view, Bundle state) {
            super.onViewCreated(view, state);
            FragmentManager children = getChildFragmentManager();
            if (children.findFragmentByTag("child") == null) {
                children.beginTransaction().add(R.id.nested, Child.create("Child"), "child").commitNow();
            }
        }
    }

    public static final class Child extends Fragment {
        private int resumes;
        private TextView text;

        static Child create(String title) {
            Child child = new Child();
            Bundle args = new Bundle();
            args.putString("title", title);
            child.setArguments(args);
            return child;
        }

        @Override public View onCreateView(LayoutInflater inflater, ViewGroup container, Bundle state) {
            if (state != null) resumes = state.getInt("resumes");
            text = new TextView(requireContext());
            text.setText(requireArguments().getString("title") + " ready");
            return text;
        }

        @Override public void onResume() {
            super.onResume();
            resumes++;
            text.setText(requireArguments().getString("title") + " resumed " + resumes);
            Log.i("FragmentFixture", text.getText().toString());
        }

        @Override public void onSaveInstanceState(Bundle state) {
            super.onSaveInstanceState(state);
            state.putInt("resumes", resumes);
        }

        @Override public void onDestroyView() {
            super.onDestroyView();
            text = null;
        }
    }
}
