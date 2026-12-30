package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// askApp shows a page with the options A and B, one above the other.
func askApp(t *testing.T) (*app, chan message) {
	t.Helper()
	a, out := newTestApp(t)
	m := picture(t)
	m.Boxes = [][]*checkbox{{
		{Box: [4]int{70, 400, 118, 448}, Row: [4]int{0, 390, 1404, 460}, Label: "A"},
		{Box: [4]int{70, 500, 118, 548}, Row: [4]int{0, 490, 1404, 560}, Label: "B"},
	}}
	a.onMessage(m)
	return a, out
}

func (a *app) penTap(x, y int32) {
	a.penAt(x, y)
	a.penLift()
}

func wantTicked(t *testing.T, a *app, when string, want ...string) {
	t.Helper()
	if got := a.ui.page().ticked(); !slices.Equal(got, want) {
		t.Fatalf("%s: ticked %q, want %q", when, got, want)
	}
}

const boxA, boxB = 424 + toolbarH, 524 + toolbarH // middle of each row

func TestTickWithPen(t *testing.T) {
	a, out := askApp(t)
	a.penTap(94, boxA)
	a.penTap(94, boxB)
	wantTicked(t, a, "both pressed", "A", "B")
	a.penTap(94, boxA)
	wantTicked(t, a, "A pressed again", "B")
	a.penTap(600, boxA)
	wantTicked(t, a, "wrote next to A", "B")

	a.press("Send")
	if m := <-out; !slices.Equal(m.Ticked, []string{"B"}) {
		t.Fatalf("sent %q", m.Ticked)
	}
}

func TestTickWithFinger(t *testing.T) {
	a, _ := askApp(t)
	a.fingerTap(900, boxA)
	wantTicked(t, a, "tapped the label", "A")
	a.onTouch(inputEvent{evAbs, mtTracking, 1})
	a.finger.since = time.Now().Add(-2 * tapLimit)
	a.onTouch(inputEvent{evAbs, mtTracking, -1})
	wantTicked(t, a, "long touch", "A")
}

func TestUndoAndClearTicks(t *testing.T) {
	a, _ := askApp(t)
	a.penTap(94, boxA)
	a.press("Clear")
	wantTicked(t, a, "clear")
	a.press("Undo")
	wantTicked(t, a, "undo of clear", "A")
	a.press("Undo")
	wantTicked(t, a, "undo of tick")
	if !a.ui.blank() || a.ui.page().unsent {
		t.Fatal("tick left on the page")
	}
}

func TestEraserAndTicks(t *testing.T) {
	a, _ := askApp(t)
	a.penTap(94, boxA)
	before := a.ui.snapshot()
	a.ui.setTool(eraser)
	a.penAt(200, boxA)
	a.penAt(20, boxA) // across the box
	a.penLift()
	if !slices.Equal(a.ui.snapshot().Pix, before.Pix) {
		t.Fatal("eraser wiped out a tick that still counts")
	}
	a.penTap(94, boxB)
	wantTicked(t, a, "eraser on an empty box", "A")
	a.penTap(94, boxA)
	wantTicked(t, a, "eraser on a ticked box")
}

func TestTickedInJSON(t *testing.T) {
	a, _ := askApp(t)
	b, _ := json.Marshal(message{Ticked: a.ui.page().ticked()})
	if !strings.Contains(string(b), `"ticked":[]`) {
		t.Fatalf("no box ticked must differ from no boxes: %s", b)
	}
	b, _ = json.Marshal(message{Ticked: (&page{}).ticked()})
	if strings.Contains(string(b), "ticked") {
		t.Fatalf("page without boxes: %s", b)
	}
}
