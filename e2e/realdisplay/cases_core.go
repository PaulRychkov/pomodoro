//go:build windows

package main

func init() {
	register("startup.main-window", "Startup: 980x700 css main window centred at 125%, core and page ready, state idle", func(t *T) {
		app := t.Launch(AppOpts{})
		w := app.MustWindow()
		b := t.b
		wantW, wantH := b.px(980), b.px(700)
		t.Check(w.W == wantW && w.H == wantH, "main window %dx%d, want %dx%d", w.W, w.H, wantW, wantH)
		t.Check(!w.Topmost, "main window is topmost")
		t.Check(app.DPR() == b.Scale, "page devicePixelRatio %.2f, want %.2f", app.DPR(), b.Scale)
		st := app.State()
		t.Check(st.Phase == "idle", "phase %s, want idle", st.Phase)
		t.Check(app.Mode() == "main", "mode %s", app.Mode())
		t.Check(app.Text("phase-title") == "Готов к фокусу", "phase title %q", app.Text("phase-title"))
		x, y, ok := app.ScreenPoint(tid("btn-focus"))
		t.Check(ok && w.Rect().Contains(x, y), "focus button at %d,%d outside the window %v", x, y, w.Rect())
		t.Logf("window %v, focus button at %d,%d", w.Rect(), x, y)
	})
}
