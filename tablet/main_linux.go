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
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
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
	in, limits := openInputs()
	in.messages = readMessages(os.Stdin)
	in.signals = catchSignals()
	out, written := writeMessages(os.Stdout)

	a := &app{ui: u, out: out, ranges: limits}
	a.show = func(r image.Rectangle, wave uint32, full bool) {
		if err := scr.show(u.img, r, wave, full); err != nil {
			log.Print("refresh: ", err)
		}
	}
	u.setStatus("Ready")
	a.showAll()
	out <- message{Type: "ready"}

	a.run(in)

	a.sendUnsent()
	close(out)
	select {
	case <-written:
	case <-time.After(5 * time.Second):
		fmt.Fprintln(os.Stderr, "gave up delivering the last drawing")
	}
}

// openInputs starts reading the pen, buttons and touch screen.
func openInputs() (inputs, ranges) {
	pen := must(openInput("/dev/input/event0"))
	keys := must(openInput("/dev/input/event1"))
	touch := must(openInput("/dev/input/event2"))
	r := ranges{
		penX:     must(absMax(pen, absX)),
		penY:     must(absMax(pen, absY)),
		pressure: must(absMax(pen, absPressure)),
		touchX:   must(absMax(touch, mtX)),
		touchY:   must(absMax(touch, mtY)),
	}
	log.Printf("ranges: pen %v x %v p %v, touch %v x %v", r.penX, r.penY, r.pressure, r.touchX, r.touchY)
	if err := grab(keys); err != nil {
		log.Fatal("grab keys: ", err)
	}

	penCh, keyCh, touchCh := make(chan inputEvent, 1024), make(chan inputEvent, 64), make(chan inputEvent, 1024)
	go readEvents(pen, penCh)
	go readEvents(keys, keyCh)
	go readEvents(touch, touchCh)
	return inputs{pen: penCh, keys: keyCh, touch: touchCh}, r
}

// readMessages returns the messages from the Mac. It closes the channel at the end of r.
func readMessages(r io.Reader) <-chan message {
	ch := make(chan message)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(r)
		sc.Buffer(nil, 32<<20)
		for sc.Scan() {
			var m message
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				log.Print("bad message: ", err)
				continue
			}
			ch <- m
		}
	}()
	return ch
}

// writeMessages sends what is put on out to w. After out is closed and everything
// is written, or when writing fails, it closes done.
func writeMessages(w io.Writer) (out chan<- message, done <-chan struct{}) {
	ch := make(chan message, maxPages+8)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		enc := json.NewEncoder(w)
		for m := range ch {
			if err := enc.Encode(m); err != nil {
				log.Print("write: ", err)
				return
			}
		}
	}()
	return ch, finished
}

func catchSignals() <-chan os.Signal {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	signal.Ignore(syscall.SIGPIPE)
	return ch
}
