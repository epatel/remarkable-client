package main

import "image"

// boxMargin is how far outside a box the pen may land and still tick it.
const boxMargin = 10

// checkbox is an option on a page from Claude. The picture already shows the empty
// box and its label. Areas are x0, y0, x1, y1 on the picture.
type checkbox struct {
	Box   [4]int `json:"box"`
	Row   [4]int `json:"row"` // box and label: where a finger may tap
	Label string `json:"label"`
}

func onScreen(area [4]int) image.Rectangle {
	return image.Rect(area[0], area[1], area[2], area[3]).Add(image.Pt(0, toolbarH))
}

// boxAtPen finds the checkbox the pen lands on. Next to it the pen writes as usual.
func (p *page) boxAtPen(at image.Point) *checkbox {
	for _, c := range p.boxes {
		if at.In(onScreen(c.Box).Inset(-boxMargin)) {
			return c
		}
	}
	return nil
}

func (p *page) boxAtFinger(at image.Point) *checkbox {
	for _, c := range p.boxes {
		if at.In(onScreen(c.Row)) {
			return c
		}
	}
	return nil
}

// isTicked derives the state from the ops, so that undo and clear work on ticks too.
func (p *page) isTicked(c *checkbox) bool {
	on := false
	for _, o := range p.visible() {
		if o.toggle == c {
			on = !on
		}
	}
	return on
}

// ticked returns the labels of the ticked boxes, or nil if the page has no boxes.
func (p *page) ticked() []string {
	if len(p.boxes) == 0 {
		return nil
	}
	labels := []string{}
	for _, c := range p.boxes {
		if p.isTicked(c) {
			labels = append(labels, c.Label)
		}
	}
	return labels
}

// toggle ticks or unticks a box and returns the area that changed.
func (u *ui) toggle(c *checkbox) image.Rectangle {
	pg := u.page()
	pg.ops = append(pg.ops, op{toggle: c})
	u.redraw()
	pg.unsent = !u.blank()
	return onScreen(c.Box)
}

// drawTicks puts the ticks on top of all ink. The eraser can't remove them, so what
// the user sees is always what Claude is told.
func (u *ui) drawTicks() {
	pg := u.page()
	for _, c := range pg.boxes {
		if pg.isTicked(c) {
			u.drawTick(onScreen(c.Box))
		}
	}
}

func (u *ui) drawTick(r image.Rectangle) {
	at := func(x, y float64) point {
		return point{float64(r.Min.X) + x*float64(r.Dx()), float64(r.Min.Y) + y*float64(r.Dy()), 3.5}
	}
	low := at(0.42, 0.76)
	u.stamp(at(0.22, 0.52), low, pen, r)
	u.stamp(low, at(0.80, 0.24), pen, r)
}
