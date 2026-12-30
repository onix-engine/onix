package __JAVA_PACKAGE__;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.os.SystemClock;
import android.view.View;
import android.widget.FrameLayout;

// Independent of SurfaceView and the Go resource package. The UI thread owns
// this view through surface recreation until a game frame has been presented.
final class LaunchView extends View {
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG);
    private final RectF bounds = new RectF();
    private final long showAt = SystemClock.uptimeMillis() + __LAUNCH_DELAY__;
    private final Bitmap logo;
    private Bitmap background;
    private Runnable afterDraw;

    // Delay the native library and GPU setup until the cover has drawn.
    static void attach(FrameLayout root, OnixSurfaceView surface, Runnable start) {
        LaunchView cover = new LaunchView(root.getContext(), start);
        root.addView(cover);
        surface.onFirstGameFrame = () -> root.removeView(cover);
    }

    private LaunchView(Context context, Runnable start) {
        super(context);
        setClickable(true);
        setBackgroundColor(__LAUNCH_BG__);
        logo = decode(__LAUNCH_LOGO__);
        afterDraw = start;
        if (__LAUNCH_IMAGE__ != 0) {
            new Thread(() -> {
                Bitmap image = decode(__LAUNCH_IMAGE__);
                if (image == null) return;
                post(() -> {
                    background = image;
                    invalidate();
                });
            }, "Onix launch image").start();
        }
    }

    private Bitmap decode(int resource) {
        return resource == 0 ? null : BitmapFactory.decodeResource(getResources(), resource);
    }

    private void image(Canvas canvas, Bitmap bitmap, float width, float height, String fit) {
        if (bitmap == null) return;
        if (!"stretch".equals(fit)) {
            float x = width / bitmap.getWidth(), y = height / bitmap.getHeight();
            float scale = "cover".equals(fit) ? Math.max(x, y) : Math.min(x, y);
            width = bitmap.getWidth() * scale;
            height = bitmap.getHeight() * scale;
        }
        bounds.set(-width/2, -height/2, width/2, height/2);
        paint.setAlpha(255);
        canvas.drawBitmap(bitmap, null, bounds, paint);
    }

    @Override protected void onDraw(Canvas canvas) {
        float w = getWidth(), h = getHeight(), size = Math.min(w, h);
        float side = size * __LAUNCH_SCALE__f;
        canvas.translate(w/2, h/2);
        image(canvas, background, w, h, "__LAUNCH_FIT__");
        image(canvas, logo, side, side, "contain");
        if (afterDraw != null) {
            post(afterDraw);
            afterDraw = null;
        }
        if ("none".equals("__LAUNCH_STYLE__")) return;
        long elapsed = SystemClock.uptimeMillis() - showAt;
        if (elapsed < 0) {
            postInvalidateDelayed(-elapsed);
            return;
        }
        if (logo != null) canvas.translate(0, Math.min(.42f*h, side/2 + size*.075f));
        float thickness = Math.max(2, size*.006f);
        if ("bar".equals("__LAUNCH_STYLE__")) {
            float length = size*.32f;
            paint.setColor(__LAUNCH_TRACK__);
            canvas.drawRect(-length/2, 0, length/2, thickness, paint);
            float x = length * (.375f*(float)Math.sin(elapsed*Math.PI/500) - .125f);
            paint.setColor(__LAUNCH_INK__);
            canvas.drawRect(x, 0, x+length/4, thickness, paint);
        } else {
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(thickness);
            float radius = size*.024f;
            bounds.set(-radius, -radius, radius, radius);
            paint.setColor(__LAUNCH_TRACK__);
            canvas.drawOval(bounds, paint);
            paint.setColor(__LAUNCH_INK__);
            canvas.drawArc(bounds, (elapsed%1000)*.36f, 90, false, paint);
        }
        postInvalidateDelayed(33);
    }
}
