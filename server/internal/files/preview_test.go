package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"slices"
	"testing"
	"testing/iotest"
)

// corner is a picture of 40 × 20 that is grey, with a red corner at the top left.
func corner(clear bool) image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for i := range 40 * 20 {
		c := color.NRGBA{128, 128, 128, 255}
		if i%40 < 10 && i/40 < 10 {
			c = color.NRGBA{255, 0, 0, 255}
		} else if clear {
			c.A = 0
		}
		m.Set(i%40, i/40, c)
	}
	return m
}

func red(m image.Image, x, y int) bool {
	r, g, _, _ := m.At(x, y).RGBA()
	return r > 0xC000 && g < 0x4000
}

func TestPreviewStandsUpright(t *testing.T) {
	in := made(t, func(w io.Writer) error { return png.Encode(w, corner(false)) })
	// Where the red corner is, by the turning: left or right, top or bottom, and whether it is higher than wide.
	for turning, want := range map[int][3]bool{1: {true, true, false}, 2: {false, true, false}, 3: {false, false, false}, 4: {true, false, false},
		5: {true, true, true}, 6: {false, true, true}, 7: {false, false, true}, 8: {true, false, true}} {
		out, err := Preview(t.Context(), bytes.NewReader(in), turning, 20, false)
		if err != nil {
			t.Fatal(err)
		}
		m, kind, err := image.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		b := m.Bounds()
		x, y := 1, 1
		if !want[0] {
			x = b.Dx() - 2
		}
		if !want[1] {
			y = b.Dy() - 2
		}
		if kind != "jpeg" || max(b.Dx(), b.Dy()) != 20 || min(b.Dx(), b.Dy()) != 10 || (b.Dy() > b.Dx()) != want[2] || !red(m, x, y) || red(m, b.Dx()/2, b.Dy()/2) {
			t.Errorf("turning %d: %s %v, red at %d,%d: %v", turning, kind, b, x, y, red(m, x, y))
		}
	}
	// Square from the middle, never larger than it was, and what is clear stays clear.
	out, err := Preview(t.Context(), bytes.NewReader(made(t, func(w io.Writer) error { return png.Encode(w, corner(true)) })), 1, 256, true)
	if err != nil {
		t.Fatal(err)
	}
	m, kind, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := m.At(15, 15).RGBA(); kind != "png" || m.Bounds().Dx() != 20 || m.Bounds().Dy() != 20 || a != 0 {
		t.Errorf("%s %v, clear: %v", kind, m.Bounds(), a == 0)
	}
}

func TestPreviewsThatAreRefused(t *testing.T) {
	huge := func(width, height uint32, depth, kind, passes byte) []byte {
		size := append(binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, width), height), depth, kind, 0, 0, passes)
		return append([]byte("\x89PNG\r\n\x1a\n"), partOfPNG("IHDR", size)...)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	lost := errors.New("the disk is gone")
	for name, test := range map[string]struct {
		ctx  context.Context
		in   io.Reader
		want error
	}{
		"100,000 × 100,000":              {t.Context(), bytes.NewReader(huge(100_000, 100_000, 8, 2, 0)), ErrNoPreview},
		"few pixels that need much room": {t.Context(), bytes.NewReader(huge(6000, 6000, 16, 6, 0)), ErrNoPreview},
		"damaged":                        {t.Context(), bytes.NewReader(huge(10, 10, 8, 2, 0)), ErrNoPreview},
		"the server stops":               {stopped, bytes.NewReader(huge(10, 10, 8, 2, 0)), context.Canceled},
		"the storage fails":              {t.Context(), iotest.ErrReader(lost), lost},
	} {
		if _, err := Preview(test.ctx, test.in, 1, 20, false); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
}

func TestMemoryForJPEG(t *testing.T) {
	coloured := made(t, func(w io.Writer) error { return jpeg.Encode(w, colours(), nil) }) // colours at half the size: 1.5 bytes
	at := bytes.Index(coloured, []byte{0xFF, 0xC0})
	progressive := bytes.Clone(coloured)
	progressive[at+1] = 0xC2
	// A sign without a length, after which a wrong reader jumps to a size that is none.
	trick := make([]byte, 65533)
	copy(trick[65502:], partOfJPEG(0xC0, []byte{8, 0, 1, 0, 1, 1, 1, 0x11, 0}))
	jump := slices.Concat(progressive[:2], []byte{0xFF, 0xD0}, partOfJPEG(0xE2, trick), progressive[2:])
	for _, test := range []struct {
		in   []byte
		want int64
	}{{coloured, 2}, {progressive, 8}, {coloured[:at+5], 20}, {jump, 20}} {
		if got := memoryForJPEG(test.in); got != test.want {
			t.Errorf("%d bytes for a pixel, want %d", got, test.want)
		}
	}
}
