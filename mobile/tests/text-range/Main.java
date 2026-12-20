package org.example.textrange;

import android.app.Activity;
import android.os.Bundle;
import android.text.AndroidCharacter;
import android.text.TextUtils;
import android.util.DisplayMetrics;
import android.util.TypedValue;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Main extends Activity {
    private boolean checkRanges() {
        String text = "中🙂文🙂";
        StringBuilder copy = new StringBuilder(text);
        char[] labels = {'(', '<', '\u2264', ')'};
        return TextUtils.indexOf(text, '文', 1, 4) == 3
                && TextUtils.indexOf(copy, '文', 1, 3) == -1
                && TextUtils.indexOf(text, "🙂", 2) == 4
                && TextUtils.lastIndexOf(text, '\ude42', 2, 5) == 5
                && TextUtils.getOffsetBefore(text, 3) == 1
                && TextUtils.getOffsetAfter(text, 4) == 6
                && TextUtils.regionMatches(copy, 1, text, 4, 2)
                && TextUtils.getTrimmedLength("  中🙂 \n") == 3
                && AndroidCharacter.getMirror('[') == ']'
                && AndroidCharacter.mirror(labels, 1, 2)
                && labels[0] == '(' && labels[1] == '>' && labels[2] == '\u2265' && labels[3] == ')';
    }

    private boolean checkDimensions() {
        DisplayMetrics metrics = new DisplayMetrics();
        metrics.density = 2;
        metrics.scaledDensity = 3;
        metrics.xdpi = 144;
        return TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_PX, 5, metrics) == 5
                && TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, 5, metrics) == 10
                && TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, 5, metrics) == 15
                && TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_PT, 5, metrics) == 10
                && TypedValue.complexToFraction(0x40000030, 120, 200) == 60
                && TypedValue.complexToFraction(0x40000031, 120, 200) == 100
                && getResources().getFraction(R.fraction.parent_share, 120, 200) == 75
                && getResources().getFraction(R.fraction.share, 120, 200) == 30;
    }

    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        TextView result = new TextView(this);
        result.setText(checkRanges() ? "UTF-16 ranges passed" : "Range failure");
        root.addView(result);
        Button button = new Button(this);
        button.setText("Measure");
        button.setOnClickListener(v -> result.setText(checkDimensions() ? "Dimensions passed" : "Dimension failure"));
        root.addView(button);
        setContentView(root);
    }
}
