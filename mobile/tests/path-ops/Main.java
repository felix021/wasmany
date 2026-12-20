package org.example.pathops;

import android.app.Activity;
import android.graphics.Canvas;
import android.graphics.ImageFormat;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.os.Bundle;
import android.widget.LinearLayout;
import android.widget.TextView;

public final class Main extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        setContentView(new Board(this));
    }

    private static Path rectangle(float l, float t, float r, float b) {
        Path path = new Path();
        path.addRect(l, t, r, b, Path.Direction.CW);
        return path;
    }

    private static boolean contains(Path shape, float x, float y) {
        Path probe = rectangle(x - 1, y - 1, x + 1, y + 1);
        if (!probe.op(shape, Path.Op.INTERSECT)) {
            throw new IllegalStateException("Path probe failed");
        }
        return !probe.isEmpty();
    }

    static final class Board extends LinearLayout {
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Path union = new Path();
        private final Path lens = new Path();
        private final Path hole = rectangle(16, 194, 138, 300);
        private final Path evenOdd = rectangle(160, 195, 300, 300);
        private final String status;

        Board(Activity context) {
            super(context);
            setWillNotDraw(false);
            setOrientation(VERTICAL);
            Path a = rectangle(16, 78, 96, 148);
            Path b = rectangle(60, 100, 140, 170);
            Path round = new Path();
            round.addRoundRect(152, 78, 306, 176, 30, 30, Path.Direction.CW);
            Path circle = new Path();
            circle.addCircle(231, 125, 58, Path.Direction.CCW);
            Path cut = new Path();
            cut.addCircle(77, 246, 29, Path.Direction.CW);
            evenOdd.setFillType(Path.FillType.EVEN_ODD);
            evenOdd.addRect(188, 219, 272, 275, Path.Direction.CW);
            Path xor = new Path();
            Path reverse = new Path();
            Path empty = rectangle(0, 0, 20, 20);
            RectF bounds = new RectF();
            boolean ok = union.op(a, b, Path.Op.UNION)
                    && lens.op(round, circle, Path.Op.INTERSECT)
                    && hole.op(cut, Path.Op.DIFFERENCE)
                    && xor.op(a, b, Path.Op.XOR)
                    && reverse.op(a, b, Path.Op.REVERSE_DIFFERENCE)
                    && empty.op(rectangle(20, 0, 40, 20), Path.Op.INTERSECT)
                    && empty.isEmpty();
            union.computeBounds(bounds, true);
            ok = ok && Math.abs(bounds.left - 16) < 0.001f && Math.abs(bounds.bottom - 170) < 0.001f
                    && union.getFillType() == Path.FillType.EVEN_ODD
                    && contains(union, 115, 150) && !contains(union, 115, 85)
                    && contains(lens, 230, 130) && !contains(lens, 155, 82)
                    && contains(hole, 30, 250) && !contains(hole, 77, 246)
                    && contains(evenOdd, 170, 205) && !contains(evenOdd, 220, 250)
                    && contains(xor, 25, 110) && !contains(xor, 75, 110)
                    && contains(reverse, 115, 150) && !contains(reverse, 25, 110)
                    && ImageFormat.getBitsPerPixel(ImageFormat.NV21) == 12
                    && ImageFormat.getBitsPerPixel(ImageFormat.YUV_422_888) == 16
                    && ImageFormat.getBitsPerPixel(ImageFormat.RAW10) == 10
                    && ImageFormat.getBitsPerPixel(ImageFormat.YCBCR_P010) == 24
                    && ImageFormat.getBitsPerPixel(ImageFormat.JPEG) == -1;
            status = ok ? "Path ops passed" : "Path ops failed";
            TextView label = new TextView(context);
            label.setText(status);
            addView(label);
        }

        @Override protected void onDraw(Canvas canvas) {
            canvas.drawColor(0xffffffff);
            paint.setColor(0xff17345a);
            paint.setTextSize(18);
            canvas.drawText(status, 16, 44, paint);
            draw(canvas, union, 0xff2563eb);
            draw(canvas, lens, 0xff16a34a);
            draw(canvas, hole, 0xffdc2626);
            draw(canvas, evenOdd, 0xff9333ea);
        }

        private void draw(Canvas canvas, Path path, int color) {
            paint.setColor(color);
            canvas.drawPath(path, paint);
        }
    }
}
