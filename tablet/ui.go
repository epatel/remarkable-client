package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	screenW  = 1404
	screenH  = 1872
	toolbarH = 130
)

type button struct {
	name string
	rect image.Rectangle
	dark bool
}

var buttons = []button{
	{"Exit", image.Rect(20, 20, 130, 110), false},
	{"Undo", image.Rect(142, 20, 262, 110), false},
	{"Clear", image.Rect(274, 20, 394, 110), false},
	{"<", image.Rect(420, 20, 490, 110), false},
	{">", image.Rect(590, 20, 660, 110), false},
	{"Send", image.Rect(1184, 20, 1384, 110), true},
}

var (
	pageRect   = image.Rect(492, 20, 588, 110)
	toolRect   = image.Rect(686, 20, 876, 110) // press to change pen
	statusRect = image.Rect(884, 20, 1176, 110)
)

// tool is a way to draw. Ink is only ever black or white, never real gray,
// because the fast screen update that keeps up with the pen can't show gray.
type tool struct {
	name       string
	minR, maxR float64 // radius from lightest to hardest pressure
	dither     bool    // every other pixel: looks gray and lets ink below show
	erase      bool
}

var (
	pen    = &tool{name: "Pen", minR: 1.2, maxR: 3.5}
	marker = &tool{name: "Marker", minR: 5, maxR: 9}
	gray   = &tool{name: "Gray", minR: 4, maxR: 7, dither: true}
	eraser = &tool{name: "Eraser", minR: 22, maxR: 22, erase: true}
	tools  = []*tool{pen, marker, gray, eraser}
)

func (t *tool) radius(pressure float64) float64 { return t.minR + (t.maxR-t.minR)*pressure }

const maxPages = 40

type point struct{ x, y, r float64 }

// op is one undoable action: a stroke, a press on a checkbox, or a clear of
// everything before it.
type op struct {
	clear  bool
	toggle *checkbox
	tool   *tool
	points []point
}

// page is a sheet to draw on. bg is a picture from Claude, or nil for blank paper.
type page struct {
	bg     *image.Gray
	boxes  []*checkbox // on bg
	ops    []op
	unsent bool
}

type ui struct {
	img   *image.Gray
	pages []*page
	cur   int
	tool  *tool
	face  font.Face
	small font.Face
}

func (u *ui) page() *page { return u.pages[u.cur] }

func newUI() (*ui, error) {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 38, DPI: 72})
	if err != nil {
		return nil, err
	}
	small, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 30, DPI: 72})
	if err != nil {
		return nil, err
	}
	u := &ui{small: small, img: image.NewGray(image.Rect(0, 0, screenW, screenH)), face: face, pages: []*page{{}}}
	u.fill(u.img.Rect, 255)
	for _, b := range buttons {
		u.fill(b.rect, 0)
		fg := uint8(255)
		if !b.dark {
			u.fill(b.rect.Inset(3), 255)
			fg = 0
		}
		u.text(b.rect, b.name, fg)
	}
	u.fill(image.Rect(0, toolbarH-3, screenW, toolbarH), 0)
	u.setTool(pen)
	u.goTo(0)
	return u, nil
}

// setTool selects a pen and shows it on its button, with a sample line.
func (u *ui) setTool(t *tool) image.Rectangle {
	u.tool = t
	u.fill(toolRect, 0)
	u.fill(toolRect.Inset(3), 255)
	label := toolRect
	label.Max.Y -= 26
	u.text(label, t.name, 0)
	if !t.erase {
		y, r := float64(toolRect.Max.Y-20), t.radius(0.6)
		u.stamp(point{float64(toolRect.Min.X + 30), y, r}, point{float64(toolRect.Max.X - 30), y, r}, t, toolRect.Inset(3))
	}
	return toolRect
}

func (u *ui) nextTool() image.Rectangle {
	for i, t := range tools {
		if t == u.tool {
			return u.setTool(tools[(i+1)%len(tools)])
		}
	}
	return u.setTool(pen)
}

// goTo switches page and redraws the canvas and page number.
func (u *ui) goTo(i int) {
	u.cur = i
	u.redraw()
	u.fill(pageRect, 255)
	u.text(pageRect, fmt.Sprintf("%d/%d", i+1, len(u.pages)), 0)
}

// next moves forward, adding blank paper after the last page.
func (u *ui) next() {
	if u.cur == len(u.pages)-1 {
		if u.page().bg == nil && u.blank() {
			return
		}
		u.add(&page{})
	}
	u.goTo(u.cur + 1)
}

func (u *ui) prev() {
	if u.cur > 0 {
		u.goTo(u.cur - 1)
	}
}

// add appends a page without switching to it.
func (u *ui) add(p *page) {
	if len(u.pages) >= maxPages {
		u.dropOldest()
	}
	u.pages = append(u.pages, p)
}

// dropOldest removes the oldest page that holds nothing unsent and isn't on screen.
func (u *ui) dropOldest() {
	for i, p := range u.pages {
		if p.unsent || i == u.cur {
			continue
		}
		u.pages = append(u.pages[:i], u.pages[i+1:]...)
		if i < u.cur {
			u.cur--
		}
		return
	}
}

// addPictures appends Claude's pages and shows the first of them. boxes holds the
// checkboxes of each page.
func (u *ui) addPictures(pngs [][]byte, boxes [][]*checkbox) error {
	var added []*page
	for i, b := range pngs {
		src, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return err
		}
		bg := image.NewGray(image.Rect(0, 0, screenW, screenH-toolbarH))
		draw.Draw(bg, bg.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(bg, bg.Rect, src, src.Bounds().Min, draw.Over)
		p := &page{bg: bg}
		if i < len(boxes) {
			p.boxes = boxes[i]
		}
		added = append(added, p)
	}
	if len(added) == 0 {
		return nil
	}
	// Take the place of blank paper nobody has used, such as the first page.
	if last := len(u.pages) - 1; u.pages[last].bg == nil && len(u.pages[last].ops) == 0 {
		u.pages = u.pages[:last]
	}
	for _, p := range added {
		u.add(p)
	}
	u.goTo(max(0, len(u.pages)-len(added)))
	return nil
}

func (u *ui) fill(r image.Rectangle, v uint8) {
	r = r.Intersect(u.img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := u.img.Pix[y*u.img.Stride+r.Min.X : y*u.img.Stride+r.Max.X]
		for i := range row {
			row[i] = v
		}
	}
}

func (u *ui) text(r image.Rectangle, s string, v uint8) { u.textIn(u.face, r, s, v) }

func (u *ui) textIn(face font.Face, r image.Rectangle, s string, v uint8) {
	d := font.Drawer{Dst: u.img.SubImage(r).(*image.Gray), Src: image.NewUniform(color.Gray{Y: v}), Face: face}
	d.Dot = fixed.P(r.Min.X+(r.Dx()-d.MeasureString(s).Round())/2, r.Min.Y+r.Dy()/2+13)
	d.DrawString(s)
}

func (u *ui) setStatus(s string) image.Rectangle {
	u.fill(statusRect, 255)
	u.textIn(u.small, statusRect, s, 0)
	return statusRect
}

func canvasRect() image.Rectangle { return image.Rect(0, toolbarH, screenW, screenH) }

func hit(x, y float64) string {
	if image.Pt(int(x), int(y)).In(toolRect) {
		return "Tool"
	}
	for _, b := range buttons {
		if image.Pt(int(x), int(y)).In(b.rect) {
			return b.name
		}
	}
	return ""
}

func (u *ui) beginStroke(p point, t *tool) image.Rectangle {
	pg := u.page()
	pg.ops = append(pg.ops, op{tool: t, points: []point{p}})
	pg.unsent = true
	return u.ink(p, p, t)
}

func (u *ui) extendStroke(p point) image.Rectangle {
	pg := u.page()
	o := &pg.ops[len(pg.ops)-1]
	last := o.points[len(o.points)-1]
	o.points = append(o.points, p)
	return u.ink(last, p, o.tool)
}

// ink draws part of a stroke that is being made now.
func (u *ui) ink(a, b point, t *tool) image.Rectangle {
	r := u.segment(a, b, t)
	if t.erase {
		u.drawTicks()
	}
	return r
}

func (u *ui) segment(a, b point, t *tool) image.Rectangle {
	return u.stamp(a, b, t, canvasRect())
}

// stamp puts discs along a line, inside clip, and returns the area it touched.
func (u *ui) stamp(a, b point, tl *tool, clip image.Rectangle) image.Rectangle {
	n := int(math.Ceil(math.Hypot(b.x-a.x, b.y-a.y)))
	if n < 1 {
		n = 1
	}
	var dirty image.Rectangle
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		center := point{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t, a.r + (b.r-a.r)*t}
		dirty = dirty.Union(u.disc(center, tl, clip))
	}
	return dirty
}

func (u *ui) disc(c point, t *tool, clip image.Rectangle) image.Rectangle {
	box := image.Rect(int(c.x-c.r), int(c.y-c.r), int(c.x+c.r)+2, int(c.y+c.r)+2).Intersect(clip)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			dx, dy := float64(x)-c.x, float64(y)-c.y
			if dx*dx+dy*dy <= c.r*c.r && t.marks(x, y) {
				u.img.Pix[y*u.img.Stride+x] = u.inkAt(x, y, t)
			}
		}
	}
	return box
}

// marks reports whether the tool changes this pixel when it passes over it.
func (t *tool) marks(x, y int) bool { return !t.dither || (x+y)%2 == 0 }

// inkAt is what the tool leaves on a pixel: black, or for the eraser what was there before.
func (u *ui) inkAt(x, y int, t *tool) uint8 {
	if !t.erase {
		return 0
	}
	if bg := u.page().bg; bg != nil {
		return bg.Pix[(y-toolbarH)*bg.Stride+x]
	}
	return 255
}

func (u *ui) clear() {
	if !u.blank() {
		pg := u.page()
		pg.ops = append(pg.ops, op{clear: true})
		pg.unsent = false
		u.redraw()
	}
}

func (u *ui) undo() {
	if pg := u.page(); len(pg.ops) > 0 {
		pg.ops = pg.ops[:len(pg.ops)-1]
		u.redraw()
		pg.unsent = !u.blank()
	}
}

func (u *ui) redraw() {
	pg := u.page()
	if pg.bg != nil {
		copy(u.img.Pix[toolbarH*u.img.Stride:], pg.bg.Pix)
	} else {
		u.fill(canvasRect(), 255)
	}
	for _, o := range pg.visible() {
		if o.toggle == nil {
			u.drawStroke(o)
		}
	}
	u.drawTicks()
}

// visible returns the ops since the last clear.
func (p *page) visible() []op {
	for i := len(p.ops) - 1; i >= 0; i-- {
		if p.ops[i].clear {
			return p.ops[i+1:]
		}
	}
	return p.ops
}

func (u *ui) drawStroke(o op) {
	prev := o.points[0]
	for _, p := range o.points {
		u.segment(prev, p, o.tool)
		prev = p
	}
}

// blank reports whether the page has no visible ink on it.
func (u *ui) blank() bool {
	canvas := u.img.Pix[toolbarH*u.img.Stride:]
	if bg := u.page().bg; bg != nil {
		return bytes.Equal(canvas, bg.Pix)
	}
	for _, v := range canvas {
		if v != 255 {
			return false
		}
	}
	return true
}

// snapshot copies the canvas so it can be encoded while drawing continues.
func (u *ui) snapshot() *image.Gray {
	s := image.NewGray(image.Rect(0, 0, screenW, screenH-toolbarH))
	copy(s.Pix, u.img.Pix[toolbarH*u.img.Stride:])
	return s
}

func encodePNG(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img)
	return b.Bytes(), err
}
