package main

import (
	"image"
	"log"
	"os"
	"time"
)

type message struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	PNG  []byte `json:"png,omitempty"`

	Pages   [][]byte      `json:"pages,omitempty"`    // show: pictures from Claude
	Boxes   [][]*checkbox `json:"boxes,omitempty"`    // show: checkboxes on each picture
	Page    int           `json:"page,omitempty"`     // drawing: page number
	OnReply bool          `json:"on_reply,omitempty"` // drawing: made on top of Claude's picture
	Ticked  []string      `json:"ticked,omitzero"`    // drawing: labels; absent if the page has no boxes
}

type inputEvent struct {
	typ, code uint16
	value     int32
}

const (
	evSyn, evKey, evAbs = 0, 1, 3

	btnToolPen, btnToolRubber, btnTouch  = 320, 321, 330
	keyHome, keyLeft, keyRight, keyPower = 102, 105, 106, 116
	absX, absY, absPressure              = 0, 1, 24
	mtX, mtY, mtTracking                 = 53, 54, 57

	// Screen refresh modes, from the i.MX EPDC driver's mxcfb.h.
	waveDU   = 1 // fast, black and white only
	waveGC16 = 2 // slower, grayscale

	flushEvery = 10 * time.Millisecond
	palmGuard  = 700 * time.Millisecond
	tapLimit   = 400 * time.Millisecond // a longer touch on a page may be a resting palm
	idleLimit  = 30 * time.Minute
)

// ranges are the highest values the input devices report.
type ranges struct{ penX, penY, pressure, touchX, touchY float64 }

// inputs is everything the app reacts to.
type inputs struct {
	pen, keys, touch <-chan inputEvent
	messages         <-chan message // closed when the connection is gone
	signals          <-chan os.Signal
}

type penState struct {
	x, y, pressure float64 // as the device reports them
	contact        bool
	rubber         bool
	near           bool
	seen           time.Time
	drawing        bool // a stroke is in progress
	ignore         bool // this contact began on the toolbar
}

type fingerState struct {
	x, y  float64 // on the screen
	down  bool
	since time.Time
}

// app turns input into changes of the ui. Only one goroutine may use it.
type app struct {
	ui     *ui
	show   func(r image.Rectangle, wave uint32, full bool) // refreshes part of the screen
	out    chan<- message
	ranges ranges

	pen     penState
	finger  fingerState
	dirty   image.Rectangle // ink not on the screen yet
	waiting []message       // pages that arrived mid-stroke
	lastUse time.Time
	quit    bool
}

// run handles input until something closes the app.
func (a *app) run(in inputs) {
	a.lastUse = time.Now()
	flush := time.NewTicker(flushEvery)
	defer flush.Stop()
	for !a.quit {
		select {
		case e := <-in.pen:
			a.onPen(e)
		case e := <-in.touch:
			a.onTouch(e)
		case e := <-in.keys:
			a.onKey(e)
		case m, ok := <-in.messages:
			if !ok {
				a.quit = true
				break
			}
			a.onMessage(m)
		case <-flush.C:
			a.onTick()
		case s := <-in.signals:
			log.Print("signal: ", s)
			a.quit = true
		}
	}
}

func (a *app) onPen(e inputEvent) {
	a.pen.seen = time.Now()
	a.lastUse = a.pen.seen
	switch e.typ {
	case evAbs:
		a.pen.move(e)
	case evKey:
		a.pen.button(e)
	case evSyn:
		if a.pen.contact {
			a.penDown()
		} else {
			a.penUp()
		}
	}
}

func (p *penState) move(e inputEvent) {
	switch e.code {
	case absX:
		p.x = float64(e.value)
	case absY:
		p.y = float64(e.value)
	case absPressure:
		p.pressure = float64(e.value)
	}
}

func (p *penState) button(e inputEvent) {
	on := e.value != 0
	switch e.code {
	case btnToolPen:
		p.near = on
	case btnToolRubber:
		p.rubber, p.near = on, on
	case btnTouch:
		p.contact = on
	}
}

// penDown handles one position of a pen that touches the screen.
func (a *app) penDown() {
	t := a.ui.tool
	if a.pen.rubber {
		t = eraser
	}
	p := a.penPoint(t)
	switch {
	case a.pen.ignore:
	case a.pen.drawing:
		a.dirty = a.dirty.Union(a.ui.extendStroke(p))
	default:
		a.penLands(p, t)
	}
}

// penLands decides what this contact is for: a button, a checkbox or a stroke.
func (a *app) penLands(p point, t *tool) {
	if p.y < toolbarH {
		a.pen.ignore = true
		a.press(hit(p.x, p.y))
		return
	}
	if c := a.ui.page().boxAtPen(image.Pt(int(p.x), int(p.y))); c != nil && a.canToggle(c, t) {
		a.pen.ignore = true
		a.toggle(c)
		return
	}
	a.pen.drawing = true
	a.dirty = a.dirty.Union(a.ui.beginStroke(p, t))
}

// canToggle keeps the eraser from ticking an empty box.
func (a *app) canToggle(c *checkbox, t *tool) bool {
	return !t.erase || a.ui.page().isTicked(c)
}

func (a *app) toggle(c *checkbox) { a.show(a.ui.toggle(c), waveGC16, false) }

// penPoint is where the pen is on the screen. The digitizer is mounted sideways.
func (a *app) penPoint(t *tool) point {
	return point{
		x: a.pen.y / a.ranges.penY * screenW,
		y: screenH - a.pen.x/a.ranges.penX*screenH,
		r: t.radius(a.pen.pressure / a.ranges.pressure),
	}
}

func (a *app) penUp() {
	a.pen.drawing, a.pen.ignore = false, false
	for _, m := range a.waiting {
		a.showPages(m)
	}
	a.waiting = nil
}

// onTouch lets fingers press buttons and checkboxes, never draw, so a resting palm is harmless.
func (a *app) onTouch(e inputEvent) {
	a.lastUse = time.Now()
	if e.typ != evAbs {
		return
	}
	switch e.code {
	case mtX:
		a.finger.x = screenW - float64(e.value)/a.ranges.touchX*screenW
	case mtY:
		a.finger.y = screenH - float64(e.value)/a.ranges.touchY*screenH
	case mtTracking:
		a.trackFinger(e.value >= 0)
	}
}

func (a *app) trackFinger(down bool) {
	if down == a.finger.down {
		return
	}
	a.finger.down = down
	if down {
		a.finger.since = time.Now()
	} else if !a.palmLikely() {
		a.fingerTapped()
	}
}

func (a *app) fingerTapped() {
	x, y := a.finger.x, a.finger.y
	if y < toolbarH {
		a.press(hit(x, y))
		return
	}
	c := a.ui.page().boxAtFinger(image.Pt(int(x), int(y)))
	if c != nil && time.Since(a.finger.since) < tapLimit {
		a.toggle(c)
	}
}

func (a *app) palmLikely() bool {
	return a.pen.near || time.Since(a.pen.seen) <= palmGuard
}

func (a *app) onKey(e inputEvent) {
	a.lastUse = time.Now()
	pressed := e.typ == evKey && e.value == 1
	if !pressed || a.pen.contact {
		return
	}
	switch e.code {
	case keyHome, keyPower:
		a.quit = true
	case keyLeft:
		a.press("<")
	case keyRight:
		a.press(">")
	}
}

func (a *app) onMessage(m message) {
	a.lastUse = time.Now()
	switch m.Type {
	case "status":
		a.setStatus(m.Text)
	case "show":
		if a.pen.contact {
			a.waiting = append(a.waiting, m)
		} else {
			a.showPages(m)
		}
	}
}

func (a *app) onTick() {
	if !a.dirty.Empty() {
		a.show(a.dirty, waveDU, false)
		a.dirty = image.Rectangle{}
	}
	if time.Since(a.lastUse) > idleLimit {
		log.Print("closing after being idle")
		a.quit = true
	}
}

// press does what the toolbar button with this name does.
func (a *app) press(name string) {
	switch name {
	case "Exit":
		a.quit = true
	case "Undo":
		a.ui.undo()
		a.show(canvasRect(), waveGC16, false)
	case "Clear":
		a.ui.clear()
		a.show(canvasRect(), waveGC16, true)
	case "<":
		a.ui.prev()
		a.showAll()
	case ">":
		a.ui.next()
		a.showAll()
	case "Tool":
		a.show(a.ui.nextTool(), waveGC16, false)
	case "Send":
		if a.ui.blank() {
			a.setStatus("Nothing to send")
			return
		}
		a.setStatus("Sending...")
		a.send("drawing")
	}
}

func (a *app) showAll() { a.show(a.ui.img.Rect, waveGC16, true) }

func (a *app) setStatus(s string) { a.show(a.ui.setStatus(s), waveGC16, false) }

func (a *app) showPages(m message) {
	if err := a.ui.addPictures(m.Pages, m.Boxes); err != nil {
		log.Print("bad picture: ", err)
		return
	}
	a.ui.setStatus(m.Text)
	a.dirty = image.Rectangle{}
	a.showAll()
}

// send queues the current page for the Mac, as a message of this type.
func (a *app) send(kind string) {
	png, err := encodePNG(a.ui.snapshot())
	if err != nil {
		log.Print("png: ", err)
		return
	}
	pg := a.ui.page()
	select {
	case a.out <- message{Type: kind, PNG: png, Page: a.ui.cur + 1, OnReply: pg.bg != nil, Ticked: pg.ticked()}:
		pg.unsent = false
	default:
		log.Print("connection is not accepting drawings")
	}
}

// sendUnsent delivers drawings that were never sent, so that closing loses nothing.
func (a *app) sendUnsent() {
	for i, p := range a.ui.pages {
		if !p.unsent {
			continue
		}
		if a.ui.goTo(i); !a.ui.blank() {
			a.send("unsent")
		}
	}
}
