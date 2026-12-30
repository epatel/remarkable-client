// Prototype drawing app for the reMarkable 1.
//
// Talks newline-delimited JSON over stdin/stdout, which the Mac connects
// through SSH. It exits when that connection closes.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type message struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	PNG  []byte `json:"png,omitempty"`

	Pages   [][]byte `json:"pages,omitempty"`    // show: pictures from Claude
	Page    int      `json:"page,omitempty"`     // drawing: page number
	OnReply bool     `json:"on_reply,omitempty"` // drawing: made on top of Claude's picture
}

const (
	evSyn, evKey, evAbs = 0, 1, 3

	btnToolPen, btnToolRubber, btnTouch  = 320, 321, 330
	keyHome, keyLeft, keyRight, keyPower = 102, 105, 106, 116
	absX, absY, absPressure              = 0, 1, 24
	mtX, mtY, mtTracking                 = 53, 54, 57

	flushEvery = 10 * time.Millisecond
	palmGuard  = 700 * time.Millisecond
	idleLimit  = 30 * time.Minute
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	log.SetFlags(0)
	u := must(newUI())
	scr := must(openScreen())
	penDev := must(openInput("/dev/input/event0"))
	keys := must(openInput("/dev/input/event1"))
	touch := must(openInput("/dev/input/event2"))
	penXMax, penYMax := must(absMax(penDev, absX)), must(absMax(penDev, absY))
	pressMax := must(absMax(penDev, absPressure))
	touchXMax, touchYMax := must(absMax(touch, mtX)), must(absMax(touch, mtY))
	log.Printf("ranges: pen %v x %v p %v, touch %v x %v", penXMax, penYMax, pressMax, touchXMax, touchYMax)
	if err := grab(keys); err != nil {
		log.Fatal("grab keys: ", err)
	}

	penCh, keyCh, touchCh := make(chan inputEvent, 1024), make(chan inputEvent, 64), make(chan inputEvent, 1024)
	go readEvents(penDev, penCh)
	go readEvents(keys, keyCh)
	go readEvents(touch, touchCh)

	inCh := make(chan message)
	go func() {
		defer close(inCh)
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(nil, 32<<20)
		for sc.Scan() {
			var m message
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				log.Print("bad message: ", err)
				continue
			}
			inCh <- m
		}
	}()

	outCh := make(chan message, maxPages+8)
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		enc := json.NewEncoder(os.Stdout)
		for m := range outCh {
			if err := enc.Encode(m); err != nil {
				log.Print("write: ", err)
				return
			}
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	signal.Ignore(syscall.SIGPIPE)

	show := func(r image.Rectangle, wave uint32, full bool) {
		if err := scr.show(u.img, r, wave, full); err != nil {
			log.Print("refresh: ", err)
		}
	}
	u.setStatus("Ready")
	show(u.img.Rect, waveGC16, true)
	outCh <- message{Type: "ready"}

	send := func(kind string) {
		png, err := encodePNG(u.snapshot())
		if err != nil {
			log.Print("png: ", err)
			return
		}
		select {
		case outCh <- message{Type: kind, PNG: png, Page: u.cur + 1, OnReply: u.page().bg != nil}:
			u.page().unsent = false
		default:
			log.Print("connection is not accepting drawings")
		}
	}

	quit := false
	press := func(name string) {
		switch name {
		case "Exit":
			quit = true
		case "Undo":
			u.undo()
			show(canvasRect(), waveGC16, false)
		case "Clear":
			u.clear()
			show(canvasRect(), waveGC16, true)
		case "<":
			u.prev()
			show(u.img.Rect, waveGC16, true)
		case ">":
			u.next()
			show(u.img.Rect, waveGC16, true)
		case "Tool":
			show(u.nextTool(), waveGC16, false)
		case "Send":
			if u.blank() {
				show(u.setStatus("Nothing to send"), waveGC16, false)
				return
			}
			show(u.setStatus("Sending..."), waveGC16, false)
			send("drawing")
		}
	}

	var (
		rawX, rawY, rawP       float64
		contact, rubber, drawn bool // drawn: a stroke is in progress
		ignore                 bool // this contact began on the toolbar
		penNear                bool
		penSeen                time.Time
		dirty                  image.Rectangle
		tx, ty                 float64
		finger                 bool
		waiting                []message // pages that arrived mid-stroke
		lastUse                = time.Now()
	)
	showPages := func(m message) {
		if err := u.addPictures(m.Pages); err != nil {
			log.Print("bad picture: ", err)
			return
		}
		u.setStatus(m.Text)
		dirty = image.Rectangle{}
		show(u.img.Rect, waveGC16, true)
	}
	flush := time.NewTicker(flushEvery)
	defer flush.Stop()

	for !quit {
		select {
		case e := <-penCh:
			penSeen = time.Now()
			lastUse = penSeen
			switch {
			case e.typ == evAbs && e.code == absX:
				rawX = float64(e.value)
			case e.typ == evAbs && e.code == absY:
				rawY = float64(e.value)
			case e.typ == evAbs && e.code == absPressure:
				rawP = float64(e.value)
			case e.typ == evKey && e.code == btnToolPen:
				penNear = e.value != 0
			case e.typ == evKey && e.code == btnToolRubber:
				rubber = e.value != 0
				penNear = rubber
			case e.typ == evKey && e.code == btnTouch:
				contact = e.value != 0
			case e.typ == evSyn:
				if !contact {
					drawn, ignore = false, false
					for _, m := range waiting {
						showPages(m)
					}
					waiting = nil
					break
				}
				// The digitizer is mounted sideways relative to the screen.
				p := point{rawY / penYMax * screenW, screenH - rawX/penXMax*screenH, 0}
				t := u.tool
				if rubber {
					t = eraser
				}
				p.r = t.radius(rawP / pressMax)
				switch {
				case ignore:
				case drawn:
					dirty = dirty.Union(u.extendStroke(p))
				case p.y < toolbarH:
					ignore = true
					press(hit(p.x, p.y))
				default:
					drawn = true
					dirty = dirty.Union(u.beginStroke(p, t))
				}
			}
		case e := <-touchCh:
			lastUse = time.Now()
			// Fingers only press buttons, never draw, so a resting palm is harmless.
			switch {
			case e.typ == evAbs && e.code == mtX:
				tx = screenW - float64(e.value)/touchXMax*screenW
			case e.typ == evAbs && e.code == mtY:
				ty = screenH - float64(e.value)/touchYMax*screenH
			case e.typ == evAbs && e.code == mtTracking:
				if e.value >= 0 {
					finger = true
				} else if finger {
					finger = false
					if !penNear && time.Since(penSeen) > palmGuard {
						press(hit(tx, ty))
					}
				}
			}
		case e := <-keyCh:
			lastUse = time.Now()
			if e.typ != evKey || e.value != 1 || contact {
				break
			}
			switch e.code {
			case keyHome, keyPower:
				quit = true
			case keyLeft:
				press("<")
			case keyRight:
				press(">")
			}
		case m, ok := <-inCh:
			if !ok {
				quit = true
				break
			}
			lastUse = time.Now()
			switch {
			case m.Type == "status":
				show(u.setStatus(m.Text), waveGC16, false)
			case m.Type == "show" && contact:
				waiting = append(waiting, m)
			case m.Type == "show":
				showPages(m)
			}
		case <-flush.C:
			if !dirty.Empty() {
				show(dirty, waveDU, false)
				dirty = image.Rectangle{}
			}
			if time.Since(lastUse) > idleLimit {
				log.Print("closing after being idle")
				quit = true
			}
		case s := <-sigCh:
			log.Print("signal: ", s)
			quit = true
		}
	}

	// Don't lose drawings that were never sent.
	for i, p := range u.pages {
		if p.unsent {
			if u.goTo(i); !u.blank() {
				send("unsent")
			}
		}
	}
	close(outCh)
	select {
	case <-outDone:
	case <-time.After(5 * time.Second):
		fmt.Fprintln(os.Stderr, "gave up delivering the last drawing")
	}
}
