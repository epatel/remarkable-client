package main

import (
	"image"
	"os"
	"testing"
)

func TestDrawUndoClear(t *testing.T) {
	u, err := newUI()
	if err != nil {
		t.Fatal(err)
	}
	if !u.blank() {
		t.Fatal("new canvas is not blank")
	}
	u.beginStroke(point{300, 400, 3}, pen)
	u.extendStroke(point{900, 1000, 3})
	u.beginStroke(point{300, 1000, 3}, pen)
	u.extendStroke(point{900, 400, 3})
	if u.snapshot().GrayAt(600, 700-toolbarH).Y != 0 {
		t.Fatal("stroke missing from snapshot")
	}
	if out := os.Getenv("PREVIEW"); out != "" {
		u.setStatus("Nothing to send")
		b, _ := encodePNG(u.img)
		os.WriteFile(out, b, 0o644)
	}
	u.clear()
	if !u.blank() || u.page().unsent {
		t.Fatal("clear failed")
	}
	u.undo()
	if u.blank() || !u.page().unsent {
		t.Fatal("undo did not bring back cleared strokes")
	}
	u.undo()
	u.undo()
	u.undo()
	if !u.blank() {
		t.Fatal("undo left ink behind")
	}
}

func TestDrawingStaysOffToolbar(t *testing.T) {
	u, _ := newUI()
	before := string(u.img.Pix[:toolbarH*u.img.Stride])
	u.beginStroke(point{700, toolbarH + 5, 20}, pen)
	u.extendStroke(point{700, -50, 20})
	u.extendStroke(point{5000, 5000, 20})
	if string(u.img.Pix[:toolbarH*u.img.Stride]) != before {
		t.Fatal("stroke drew over the toolbar")
	}
}

func TestHit(t *testing.T) {
	for _, b := range buttons {
		c := b.rect.Min.Add(b.rect.Size().Div(2))
		if got := hit(float64(c.X), float64(c.Y)); got != b.name {
			t.Fatalf("hit %s = %q", b.name, got)
		}
	}
}

func TestPages(t *testing.T) {
	u, _ := newUI()
	u.next()
	if len(u.pages) != 1 {
		t.Fatal("blank last page should not add another")
	}
	u.beginStroke(point{300, 400, 3}, pen)

	bg := image.NewGray(image.Rect(0, 0, screenW, screenH-toolbarH))
	for i := range bg.Pix {
		bg.Pix[i] = 100
	}
	b, _ := encodePNG(bg)
	if err := u.addPictures([][]byte{b, b}, nil); err != nil {
		t.Fatal(err)
	}
	if u.cur != 1 || len(u.pages) != 3 || !u.blank() {
		t.Fatalf("cur %d of %d, blank %v", u.cur, len(u.pages), u.blank())
	}
	u.beginStroke(point{500, 500, 5}, pen)
	if u.img.GrayAt(500, 500).Y != 0 {
		t.Fatal("no ink on Claude's page")
	}
	u.beginStroke(point{500, 500, 22}, eraser)
	if u.img.GrayAt(500, 500).Y != 100 || !u.blank() {
		t.Fatal("eraser should bring back Claude's picture")
	}
	u.prev()
	if u.img.GrayAt(300, 400).Y != 0 || !u.page().unsent {
		t.Fatal("first page lost its ink")
	}
	if u.addPictures([][]byte{b, []byte("junk")}, nil) == nil || len(u.pages) != 3 {
		t.Fatal("bad picture should change nothing")
	}
	for i := 0; i < 2*maxPages; i++ {
		u.addPictures([][]byte{b}, nil)
	}
	if len(u.pages) != maxPages || !u.pages[0].unsent {
		t.Fatalf("%d pages, unsent kept: %v", len(u.pages), u.pages[0].unsent)
	}
}

func TestPictureReplacesUnusedPaper(t *testing.T) {
	u, _ := newUI()
	b, _ := encodePNG(image.NewGray(image.Rect(0, 0, screenW, screenH-toolbarH)))
	u.addPictures([][]byte{b}, nil)
	if len(u.pages) != 1 || u.cur != 0 || u.page().bg == nil {
		t.Fatalf("page %d of %d", u.cur+1, len(u.pages))
	}
	u.next()
	u.beginStroke(point{300, 400, 3}, pen)
	u.addPictures([][]byte{b}, nil)
	if len(u.pages) != 3 || u.cur != 2 || len(u.pages[1].ops) != 1 {
		t.Fatal("used paper must be kept")
	}
}

func TestTools(t *testing.T) {
	u, _ := newUI()
	for _, want := range []*tool{marker, gray, eraser, pen} {
		if u.nextTool(); u.tool != want {
			t.Fatalf("got %s, want %s", u.tool.name, want.name)
		}
	}
	u.beginStroke(point{600, 600, 3}, pen)
	before := u.snapshot()
	u.beginStroke(point{600, 600, 20}, gray)
	dark, total := 0, 0
	for y := 585; y < 615; y++ {
		for x := 585; x < 615; x++ {
			after := u.img.GrayAt(x, y).Y
			if before.GrayAt(x, y-toolbarH).Y == 0 && after != 0 {
				t.Fatal("gray covered the ink below it")
			}
			total++
			if after == 0 {
				dark++
			}
		}
	}
	if share := float64(dark) / float64(total); share < 0.4 || share > 0.6 {
		t.Fatalf("gray is %.0f%% dark", share*100)
	}
	u.undo()
	if string(u.snapshot().Pix) != string(before.Pix) {
		t.Fatal("undo of gray changed the ink")
	}
	if out := os.Getenv("PREVIEW2"); out != "" {
		for i, tl := range tools[:3] {
			y := 500 + 150*float64(i)
			u.beginStroke(point{200, y, tl.radius(0.1)}, tl)
			u.extendStroke(point{1200, y + 60, tl.radius(0.9)})
		}
		u.setTool(gray)
		u.setStatus("Queued for Claude")
		b, _ := encodePNG(u.img)
		os.WriteFile(out, b, 0o644)
	}
}
