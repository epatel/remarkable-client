package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"syscall"
	"unsafe"
)

const (
	fbStride = 2816

	// From the i.MX EPDC driver's mxcfb.h.
	mxcfbSendUpdate = 0x4048462E
	waveDU          = 1 // fast, black and white only
	waveGC16        = 2 // slower, grayscale
	tempDraw        = 0x18
	tempAmbient     = 0x1000

	eviocgrab = 0x40044590
)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

type rect32 struct{ top, left, width, height uint32 }

type updateData struct {
	region                       rect32
	waveform, mode, marker       uint32
	temp                         int32
	flags                        uint32
	dither, quant                int32
	altPhys, altWidth, altHeight uint32
	altRegion                    rect32
}

type screen struct {
	f      *os.File
	mem    []byte
	marker uint32
}

func openScreen() (*screen, error) {
	f, err := os.OpenFile("/dev/fb0", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	mem, err := syscall.Mmap(int(f.Fd()), 0, fbStride*screenH, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("mmap: %w", err)
	}
	return &screen{f: f, mem: mem}, nil
}

// show copies part of img to the framebuffer and asks the panel to refresh it.
func (s *screen) show(img *image.Gray, r image.Rectangle, wave uint32, full bool) error {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return nil
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			v := uint16(img.Pix[y*img.Stride+x])
			binary.LittleEndian.PutUint16(s.mem[y*fbStride+x*2:], v>>3<<11|v>>2<<5|v>>3)
		}
	}
	s.marker++
	u := updateData{
		region:   rect32{uint32(r.Min.Y), uint32(r.Min.X), uint32(r.Dx()), uint32(r.Dy())},
		waveform: wave, marker: s.marker, temp: tempAmbient,
	}
	if wave == waveDU {
		u.temp = tempDraw
	}
	if full {
		u.mode = 1
	}
	return ioctl(s.f.Fd(), mxcfbSendUpdate, unsafe.Pointer(&u))
}

type inputEvent struct {
	typ, code uint16
	value     int32
}

func openInput(path string) (*os.File, error) { return os.Open(path) }

// grab stops the rest of the system from also acting on this device.
func grab(f *os.File) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgrab, 1); e != 0 {
		return e
	}
	return nil
}

func absMax(f *os.File, axis uintptr) (float64, error) {
	var info [6]int32 // value, min, max, fuzz, flat, resolution
	err := ioctl(f.Fd(), 0x80184540+axis, unsafe.Pointer(&info))
	if err == nil && info[2] <= 0 {
		err = fmt.Errorf("axis %d has no range", axis)
	}
	return float64(info[2]), err
}

func readEvents(f *os.File, out chan<- inputEvent) {
	buf := make([]byte, 16*64)
	for {
		n, err := f.Read(buf)
		if err != nil {
			fmt.Fprintln(os.Stderr, "input:", err)
			return
		}
		for i := 0; i+16 <= n; i += 16 {
			out <- inputEvent{
				binary.LittleEndian.Uint16(buf[i+8:]),
				binary.LittleEndian.Uint16(buf[i+10:]),
				int32(binary.LittleEndian.Uint32(buf[i+12:])),
			}
		}
	}
}
