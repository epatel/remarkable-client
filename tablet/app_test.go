package main

import (
	"image"
	"testing"
	"time"
)

// newTestApp has a screen that shows nothing and ranges equal to the screen size.
func newTestApp(t *testing.T) (*app, chan message) {
	t.Helper()
	u, err := newUI()
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan message, 8)
	return &app{
		ui: u, out: out, lastUse: time.Now(),
		show:   func(image.Rectangle, uint32, bool) {},
		ranges: ranges{penX: screenH, penY: screenW, pressure: 1, touchX: screenW, touchY: screenH},
	}, out
}

func (a *app) penAt(x, y int32) {
	a.onPen(inputEvent{evAbs, absX, screenH - y})
	a.onPen(inputEvent{evAbs, absY, x})
	a.onPen(inputEvent{evKey, btnTouch, 1})
	a.onPen(inputEvent{typ: evSyn})
}

func (a *app) penLift() {
	a.onPen(inputEvent{evKey, btnTouch, 0})
	a.onPen(inputEvent{typ: evSyn})
}

func (a *app) fingerTap(x, y int32) {
	a.onTouch(inputEvent{evAbs, mtTracking, 1})
	a.onTouch(inputEvent{evAbs, mtX, screenW - x})
	a.onTouch(inputEvent{evAbs, mtY, screenH - y})
	a.onTouch(inputEvent{evAbs, mtTracking, -1})
}

func picture(t *testing.T) message {
	t.Helper()
	png, err := encodePNG(image.NewGray(image.Rect(0, 0, 10, 10)))
	if err != nil {
		t.Fatal(err)
	}
	return message{Type: "show", Pages: [][]byte{png}}
}

func TestPenDrawsAndSends(t *testing.T) {
	a, out := newTestApp(t)
	a.penAt(300, 500)
	a.penAt(400, 500)
	if a.ui.img.GrayAt(350, 500).Y != 0 || a.dirty.Empty() {
		t.Fatal("no line between the two pen positions")
	}
	a.penLift()
	a.penAt(1200, 60) // Send
	a.penAt(500, 700) // same contact, so not a stroke
	a.penLift()
	if n := len(a.ui.page().ops); n != 1 {
		t.Fatalf("%d strokes, want 1", n)
	}
	m := <-out
	if m.Type != "drawing" || m.Page != 1 {
		t.Fatalf("sent %q page %d", m.Type, m.Page)
	}
	if m.OnReply || len(m.PNG) == 0 {
		t.Fatalf("on_reply %v, %d bytes of picture", m.OnReply, len(m.PNG))
	}
	a.sendUnsent()
	if len(out) != 0 {
		t.Fatal("a sent drawing was delivered again")
	}
}

func TestRubberErases(t *testing.T) {
	a, _ := newTestApp(t)
	a.penAt(300, 500)
	a.penLift()
	a.onPen(inputEvent{evKey, btnToolRubber, 1})
	a.penAt(300, 500)
	if !a.ui.blank() {
		t.Fatal("ink left after the rubber")
	}
}

func TestFingerIgnoredNearPen(t *testing.T) {
	a, _ := newTestApp(t)
	exit := func() bool { a.fingerTap(60, 60); return a.quit }

	a.onPen(inputEvent{evKey, btnToolPen, 1})
	a.pen.seen = time.Now().Add(-time.Hour)
	if exit() {
		t.Fatal("finger pressed a button while the pen was near")
	}
	a.onPen(inputEvent{evKey, btnToolPen, 0})
	if exit() {
		t.Fatal("finger pressed a button just after the pen left")
	}
	a.pen.seen = time.Now().Add(-2 * palmGuard)
	if !exit() {
		t.Fatal("finger did not press Exit")
	}
}

func TestPagesWaitForPenLift(t *testing.T) {
	a, _ := newTestApp(t)
	a.penAt(300, 500)
	a.onMessage(picture(t))
	a.onKey(inputEvent{evKey, keyHome, 1})
	if len(a.ui.pages) != 1 || a.quit {
		t.Fatal("page or button took effect during a stroke")
	}
	a.penLift()
	if len(a.ui.pages) != 2 || a.ui.cur != 1 {
		t.Fatalf("%d pages, on %d, after the pen lift", len(a.ui.pages), a.ui.cur)
	}
	if len(a.waiting) != 0 {
		t.Fatal("page still waiting after the pen lift")
	}
}

func TestRunEndsWithConnection(t *testing.T) {
	a, out := newTestApp(t)
	a.penAt(300, 500)
	messages := make(chan message)
	close(messages)
	a.run(inputs{messages: messages})
	a.sendUnsent()
	if m := <-out; m.Type != "unsent" {
		t.Fatalf("sent %q, want the unsent drawing", m.Type)
	}
}

func TestIdleCloses(t *testing.T) {
	a, _ := newTestApp(t)
	a.onTick()
	if a.quit {
		t.Fatal("closed while in use")
	}
	a.lastUse = time.Now().Add(-2 * idleLimit)
	a.onTick()
	if !a.quit {
		t.Fatal("still open after being idle")
	}
}
