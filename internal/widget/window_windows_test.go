//go:build windows

package widget

import (
	"testing"
	"time"

	"go.uber.org/zap"
)

func waitFrame(t *testing.T, w *Window) frame {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if done, ready := w.takeFrame(); ready {
			return done
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no frame rendered")
	return frame{}
}

func TestFramesAreDrawnAwayFromTheWindowThreadAndOnlyTheLatestRequestIsDrawn(t *testing.T) {
	w := New(zap.NewNop(), Spots{}, Handlers{})
	go w.render(testFonts(t))
	anchor := Point{X: 500, Y: 40}
	w.request(frameJob{view: View{Mode: ModeHidden}, scale: 1, room: wideRoom, anchor: anchor})
	w.request(frameJob{view: focusView(120, 30), scale: 1.5, room: wideRoom, anchor: anchor})
	done := waitFrame(t, w)
	if done.scene.Image == nil {
		done = waitFrame(t, w)
	}
	if done.scene.Image == nil || done.job.view.Mode != ModeCircle {
		t.Fatalf("the latest request was not drawn: mode %q, image %v", done.job.view.Mode, done.scene.Image != nil)
	}
	if done.shown.Mode != ModeCircle || len(done.shown.Elements) == 0 {
		t.Fatalf("the frame carries no description of what it shows: %+v", done.shown)
	}
	if _, ready := w.takeFrame(); ready {
		t.Fatal("a frame was handed out twice")
	}
}

func TestTheDescriptionFollowsTheWidgetWhileItIsDraggedWithoutRedrawing(t *testing.T) {
	w := New(zap.NewNop(), Spots{}, Handlers{})
	go w.render(testFonts(t))
	w.request(frameJob{view: focusView(120, 30), scale: 1, room: wideRoom, anchor: Point{X: 500, Y: 40}})
	done := waitFrame(t, w)
	p := &panel{owner: w, anchor: Point{X: 500, Y: 40}}
	p.publish(done)
	before := w.Snapshot()
	p.anchor = Point{X: 530, Y: 25}
	p.moved()
	after := w.Snapshot()
	if after.Window.X-before.Window.X != 30 || after.Window.Y-before.Window.Y != -15 {
		t.Fatalf("window moved by %d,%d, want 30,-15", after.Window.X-before.Window.X, after.Window.Y-before.Window.Y)
	}
	for i := range after.Elements {
		if after.Elements[i].X-before.Elements[i].X != 30 || after.Elements[i].Y-before.Elements[i].Y != -15 {
			t.Fatalf("element %s did not follow the drag", after.Elements[i].ID)
		}
	}
	if w.shown.Elements[0].X != before.Elements[0].X {
		t.Fatal("the stored description was changed in place")
	}
}
