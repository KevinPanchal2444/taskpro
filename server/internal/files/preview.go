package files

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"runtime/debug"
	"time"

	_ "golang.org/x/image/webp"
)

const (
	PreviewSide = 480 // pixels of the longer side; twice what the page shows, for sharp screens
	AvatarSide  = 256

	mostPixels = 50_000_000
	mostMemory = 200 << 20
	previewFor = 10 * time.Second
)

// ErrNoPreview says that a small picture will never come: this one is damaged, or it would take too much.
var ErrNoPreview = errors.New("no preview can be made of this picture")

var drawing = make(chan struct{}, 1)

// Preview makes a small picture, turned as it is to be shown. square: cut from the middle, for a person.
// Only one is made at a time, because each may need much memory.
func Preview(ctx context.Context, in io.Reader, turning, side int, square bool) ([]byte, error) {
	select {
	case drawing <- struct{}{}:
		defer func() { <-drawing }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, previewFor)
	defer cancel()
	watched := &untilDone{ctx: ctx, in: in}
	source := bufio.NewReaderSize(watched, 64<<10)
	var begin bytes.Buffer
	size, kind, err := image.DecodeConfig(io.TeeReader(source, &begin))
	if err != nil {
		return nil, watched.reason()
	}
	pixels := int64(size.Width) * int64(size.Height)
	if pixels <= 0 || pixels > mostPixels || pixels*memoryFor(kind, size.ColorModel, begin.Bytes()) > mostMemory {
		return nil, ErrNoPreview
	}
	defer debug.FreeOSMemory() // one large picture must not leave the server large
	large, _, err := image.Decode(io.MultiReader(&begin, source))
	if err != nil {
		return nil, watched.reason()
	}
	small, opaque, err := shrink(ctx, large, turning, side, square)
	if err != nil {
		return nil, watched.reason()
	}
	var out bytes.Buffer
	if opaque {
		err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&out, small)
	}
	return out.Bytes(), err
}

// untilDone stops a decoder that takes too long, and notes when the storage fails, after which another try helps.
type untilDone struct {
	ctx   context.Context
	in    io.Reader
	fault error
}

func (u *untilDone) Read(b []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := u.in.Read(b)
	if err != nil && !errors.Is(err, io.EOF) {
		u.fault = err
	}
	return n, err
}

// reason says why there is no preview. The errors of the decoders do not repeat what the source has said.
func (u *untilDone) reason() error {
	if u.fault != nil {
		return u.fault
	}
	if errors.Is(u.ctx.Err(), context.Canceled) { // the server stops
		return u.ctx.Err()
	}
	return ErrNoPreview
}

// memoryFor is how many bytes the decoder needs for a pixel, rounded up.
func memoryFor(kind string, model color.Model, begin []byte) int64 {
	switch kind {
	case "jpeg":
		return memoryForJPEG(begin)
	case "webp": // without loss it holds the pixels twice; otherwise colours at half the size, and perhaps how clear they are
		if model == color.YCbCrModel {
			return 3
		}
		return 8
	}
	bytes := int64(4)
	switch model {
	case color.GrayModel:
		bytes = 1
	case color.Gray16Model:
		bytes = 2
	case color.RGBA64Model, color.NRGBA64Model:
		bytes = 8
	}
	if _, ok := model.(color.Palette); ok {
		bytes = 1
	}
	if kind == "png" && len(begin) > 28 && begin[28] != 0 { // it comes in seven passes, which are kept beside the whole
		bytes *= 2
	}
	return bytes
}

// memoryForJPEG looks for the part with the size. A progressive picture is kept as numbers of four bytes until its end.
func memoryForJPEG(begin []byte) int64 {
	const most = 4 * 5
	for at := 2; at+4 <= len(begin) && begin[at] == 0xFF; {
		marker, length := begin[at+1], int(binary.BigEndian.Uint16(begin[at+2:]))
		if marker == 0x01 || marker >= 0xD0 && marker <= 0xD9 { // these have no length, and no camera writes them here
			return most
		}
		if marker < 0xC0 || marker > 0xC2 {
			at += 2 + length
			continue
		}
		if at+10 > len(begin) || at+10+3*int(begin[at+9]) > len(begin) {
			return most
		}
		var samples, widest, highest int64
		for i := range int(begin[at+9]) {
			h, v := int64(begin[at+11+3*i]>>4), int64(begin[at+11+3*i]&15)
			samples, widest, highest = samples+h*v, max(widest, h), max(highest, v)
		}
		if widest*highest == 0 {
			return most
		}
		if marker == 0xC2 {
			samples *= 5
		}
		return (samples + widest*highest - 1) / (widest * highest)
	}
	return most
}

// shrink averages all pixels that fall into one of the small picture. opaque: nothing shines through.
func shrink(ctx context.Context, large image.Image, turning, side int, square bool) (_ image.Image, opaque bool, _ error) {
	from := large.Bounds()
	if square {
		edge := min(from.Dx(), from.Dy())
		from = image.Rect(0, 0, edge, edge).Add(from.Min).Add(image.Pt((from.Dx()-edge)/2, (from.Dy()-edge)/2))
	}
	width, height := from.Dx(), from.Dy()
	if longer := max(width, height); longer > side {
		width, height = max(1, width*side/longer), max(1, height*side/longer)
	}
	at := func(x, y int) color.RGBA64 { return color.RGBA64Model.Convert(large.At(x, y)).(color.RGBA64) }
	if fast, ok := large.(image.RGBA64Image); ok {
		at = fast.RGBA64At
	}
	turned := image.Rect(0, 0, width, height)
	if turning >= 5 {
		turned = image.Rect(0, 0, height, width)
	}
	small := image.NewRGBA(turned)
	opaque = true
	for y := range height {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		top, bottom := from.Min.Y+y*from.Dy()/height, from.Min.Y+(y+1)*from.Dy()/height
		for x := range width {
			left, right := from.Min.X+x*from.Dx()/width, from.Min.X+(x+1)*from.Dx()/width
			var r, g, b, a, n uint64
			for py := top; py < bottom; py++ {
				for px := left; px < right; px++ {
					c := at(px, py)
					r, g, b, a, n = r+uint64(c.R), g+uint64(c.G), b+uint64(c.B), a+uint64(c.A), n+1
				}
			}
			opaque = opaque && a == n*0xFFFF
			to := turn(turning, x, y, width, height)
			small.SetRGBA64(to.X, to.Y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(b / n), uint16(a / n)}) // #nosec G115 -- an average of such numbers
		}
	}
	return small, opaque, nil
}

// turn says where a pixel goes, for the eight ways in which a camera can have been held.
func turn(turning, x, y, width, height int) image.Point {
	switch turning {
	case 2:
		return image.Pt(width-1-x, y)
	case 3:
		return image.Pt(width-1-x, height-1-y)
	case 4:
		return image.Pt(x, height-1-y)
	case 5:
		return image.Pt(y, x)
	case 6:
		return image.Pt(height-1-y, x)
	case 7:
		return image.Pt(height-1-y, width-1-x)
	case 8:
		return image.Pt(y, width-1-x)
	}
	return image.Pt(x, y)
}
