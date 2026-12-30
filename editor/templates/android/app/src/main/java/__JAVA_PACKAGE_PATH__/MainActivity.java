package __JAVA_PACKAGE__;

import android.app.Activity;
import android.os.Bundle;
import android.view.ViewGroup;
import android.widget.FrameLayout;

public final class MainActivity extends Activity {
    private OnixSurfaceView surfaceView;
    private boolean attached;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        // Go reads the process environment when the native library starts.
        try {
            android.system.Os.setenv("XDG_CACHE_HOME", getCacheDir().getAbsolutePath(), true);
        } catch (android.system.ErrnoException e) {
            throw new IllegalStateException("Cannot configure package cache", e);
        }
        surfaceView = new OnixSurfaceView(this);
        FrameLayout rootView = new FrameLayout(this);
        __ANDROID_ATTACH_GAME__
        setContentView(rootView);
    }

    private void attachGame(FrameLayout rootView) {
        if (isFinishing() || isDestroyed()) return;
        NativeBridge.initPlatformServices(rootView);
        attached = true;
        rootView.addView(surfaceView, 0, new FrameLayout.LayoutParams(
            ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT));
    }

    @Override
    protected void onResume() {
        super.onResume();
        surfaceView.onResume();
    }

    @Override
    protected void onPause() {
        surfaceView.onPause();
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        if (attached) NativeBridge.shutdownPlatformServices();
        super.onDestroy();
    }

}
