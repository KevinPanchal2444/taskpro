package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"golang.org/x/image/webp"
)

// secret stands in every place of the pictures below where a camera or a program writes about people.
const secret = "Harbour Street 7"

// exif is camera data with a turning, a device and the secret as a place.
func exif(turn byte) []byte {
	entries := []byte{0, 2,
		0x01, 0x0F, 0, 2, 0, 0, 0, 17, 0, 0, 0, 38, // the maker
		0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, turn, 0, 0,
		0, 0, 0, 0}
	return slices.Concat([]byte{'M', 'M', 0, 42, 0, 0, 0, 8}, entries, []byte(secret+"\x00"))
}

func colours() image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for i := range 40 * 30 {
		m.Set(i%40, i/40, color.NRGBA{uint8(i % 40 * 6), uint8(i / 40 * 8), 90, 255})
	}
	return m
}

func made(t *testing.T, encode func(io.Writer) error) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := encode(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func partOfJPEG(marker byte, body ...[]byte) []byte {
	all := slices.Concat(body...)
	return slices.Concat([]byte{0xFF, marker}, binary.BigEndian.AppendUint16(nil, uint16(len(all)+2)), all)
}

func partOfPNG(name string, body []byte) []byte {
	part := slices.Concat(binary.BigEndian.AppendUint32(nil, uint32(len(body))), []byte(name), body)
	return binary.BigEndian.AppendUint32(part, crc32.ChecksumIEEE(part[4:]))
}

func partOfWebP(name string, body []byte) []byte {
	part := slices.Concat([]byte(name), binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body)
	return append(part, make([]byte, len(body)%2)...)
}

func riff(parts ...[]byte) []byte {
	all := slices.Concat(parts...)
	return slices.Concat([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(all)+4)), []byte("WEBP"), all)
}

// photo is a JPEG as a phone writes it, with everything that must go, and colours that must stay.
func photo(t *testing.T, turn byte) []byte {
	plain := made(t, func(w io.Writer) error { return jpeg.Encode(w, colours(), nil) })
	return slices.Concat(plain[:2],
		partOfJPEG(0xE0, []byte("JFIF\x00\x01\x02\x00\x00\x01\x00\x01\x02\x02"), []byte(secret)[:12]),
		partOfJPEG(0xE1, []byte("Exif\x00\x00"), exif(turn)),
		partOfJPEG(0xE1, []byte("http://ns.adobe.com/xap/1.0/\x00"+secret)),
		partOfJPEG(0xE2, []byte("ICC_PROFILE\x00\x01\x01the colours")),
		partOfJPEG(0xE2, []byte("MPF\x00"+secret)),
		partOfJPEG(0xED, []byte("Photoshop 3.0\x00"+secret)),
		partOfJPEG(0xFE, []byte(secret)),
		plain[2:], []byte("a film with sound: "+secret))
}

// memory is a Target without a disk.
type memory struct{ b []byte }

func (m *memory) Write(b []byte) (int, error) { m.b = append(m.b, b...); return len(b), nil }

func (m *memory) WriteAt(b []byte, at int64) (int, error) { return copy(m.b[at:], b), nil }

func (m *memory) ReadAt(b []byte, at int64) (int, error) { return bytes.NewReader(m.b).ReadAt(b, at) }

func receive(in []byte) (Content, []byte, error) {
	var out memory
	c, err := Receive(bytes.NewReader(in), &out, 1<<20)
	return c, out.b, err
}

func TestPicturesLoseWhereTheyWereTaken(t *testing.T) {
	plainPNG := made(t, func(w io.Writer) error { return png.Encode(w, colours()) })
	shape, err := os.ReadFile("testdata/shape.webp")
	if err != nil {
		t.Fatal(err)
	}
	picture := shape[bytes.Index(shape, []byte("VP8 ")):]
	size, err := webp.DecodeConfig(bytes.NewReader(shape))
	if err != nil {
		t.Fatal(err)
	}
	extended := []byte{webpHasExif | webpHasXMP | 0x20, 0, 0, 0, byte(size.Width - 1), byte((size.Width - 1) >> 8), 0, byte(size.Height - 1), byte((size.Height - 1) >> 8), 0}
	for _, test := range []struct {
		name, kind string
		in         []byte
		decode     func(io.Reader) (image.Image, error)
		stays      string
	}{
		{"jpeg", "image/jpeg", photo(t, 6), jpeg.Decode, "the colours"},
		{"png", "image/png", slices.Concat(plainPNG[:33], partOfPNG("tEXt", []byte("Location\x00"+secret)), partOfPNG("pHYs", []byte{0, 0, 1, 0, 0, 0, 1, 0, 1}), partOfPNG("eXIf", exif(6)),
			partOfPNG("iTXt", []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00"+secret)), plainPNG[33:], []byte(secret)), png.Decode, "pHYs"},
		{"webp", "image/webp", append(riff(partOfWebP("VP8X", extended), partOfWebP("ICCP", []byte("the colours")), picture, partOfWebP("EXIF", exif(6)), partOfWebP("XMP ", []byte(secret))), secret...), webp.Decode, "the colours"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, got, err := receive(test.in)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(got, []byte(secret[:12])) || !bytes.Contains(test.in, []byte(secret)) {
				t.Error("the place is still there")
			}
			if !bytes.Contains(got, []byte(test.stays)) {
				t.Errorf("%q is gone", test.stays)
			}
			if at := bytes.Index(got, []byte("MM\x00*")); at < 0 || turnOf(got[at:]) != 6 {
				t.Error("nobody knows any more how to turn it")
			}
			before, err := test.decode(bytes.NewReader(test.in))
			if err != nil {
				t.Fatal(err)
			}
			after, err := test.decode(bytes.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			if !same(before, after) {
				t.Error("it looks different")
			}
			b := after.Bounds()
			if want := (Content{test.kind, int64(len(got)), sha256.Sum256(got), b.Dx(), b.Dy(), 6}); c != want {
				t.Errorf("%+v, want %+v", c, want)
			}
			// What has been cleaned stays as it is, so nothing in it was cut by accident.
			if _, again, err := receive(got); err != nil || !bytes.Equal(again, got) {
				t.Errorf("a second time it changes: %v", err)
			}
		})
	}
}

func same(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				return false
			}
		}
	}
	return true
}

func TestSizeOfWebP(t *testing.T) {
	for _, side := range []int{1, 255, 256, 257, 512, 1024, 4096, 1 << 24} {
		var c copier
		n := side - 1
		if !c.sizeOfWebP("VP8X", []byte{0, 0, 0, 0, byte(n), byte(n >> 8), byte(n >> 16), byte(n), byte(n >> 8), byte(n >> 16)}) || c.Width != side || c.Height != side {
			t.Errorf("%d by %d, want %d", c.Width, c.Height, side)
		}
	}
}

func TestTypeComesFromTheContent(t *testing.T) {
	small := made(t, func(w io.Writer) error { return gif.Encode(w, colours(), nil) })
	upright := photo(t, 1)
	for name, test := range map[string]struct {
		in   []byte
		want string
		err  error
	}{
		"gif":                     {small, "image/gif", nil},
		"script in an SVG":        {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "text/plain", nil},
		"HTML named as a picture": {[]byte("<!DOCTYPE html><script>alert(1)</script>"), "text/html", nil},
		"nothing":                 {nil, "text/plain", nil},
		"exactly the limit":       {make([]byte, 1<<20), "application/octet-stream", nil},
		"one more":                {make([]byte, 1<<20+1), "", ErrTooLarge},
		"much after a picture":    {append(upright, make([]byte, 1<<20)...), "", ErrTooLarge},
		"cut off":                 {upright[:len(upright)-60], "image/jpeg", nil},
		"cut off too early":       {upright[:60], "", ErrBroken},
		"only the first letters":  {[]byte("\xFF\xD8\xFF"), "", ErrBroken},
		"a PNG without a size":    {append([]byte("\x89PNG\r\n\x1a\n"), partOfPNG("IEND", nil)...), "", ErrBroken},
		"a WebP without a size":   {riff(partOfWebP("VP8 ", make([]byte, 10))), "", ErrBroken},
		"HTML after a JPEG":       {[]byte("\xFF\xD8\xFF<html>"), "", ErrBroken},
	} {
		c, got, err := receive(test.in)
		if !errors.Is(err, test.err) || c.Type != test.want {
			t.Errorf("%s: %q %v, want %q %v", name, c.Type, err, test.want, test.err)
		}
		if err == nil && !strings.HasPrefix(test.want, "image/jpeg") && !bytes.Equal(got, test.in) {
			t.Errorf("%s: the content has changed", name)
		}
	}
}

// Whatever comes in, it ends with an error or a content that is no longer than what came, without a panic.
func FuzzReceive(f *testing.F) {
	t := &testing.T{}
	f.Add(photo(t, 6))
	f.Add(slices.Concat(made(t, func(w io.Writer) error { return png.Encode(w, colours()) })))
	if shape, err := os.ReadFile("testdata/shape.webp"); err == nil {
		f.Add(shape)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		c, got, err := receive(in)
		if err == nil && (c.Bytes != int64(len(got)) || c.SHA256 != sha256.Sum256(got) || len(got) > len(in)+1) {
			t.Errorf("%+v for %d bytes", c, len(got))
		}
	})
}

// A connection that breaks is no picture that is cut off: nothing of it may be kept.
func TestBrokenConnection(t *testing.T) {
	whole := photo(t, 1)
	for name, in := range map[string][]byte{"a picture": whole[:len(whole)-60], "a text": []byte("the first half")} {
		if _, err := Receive(io.MultiReader(bytes.NewReader(in), iotest.ErrReader(io.ErrUnexpectedEOF)), &memory{}, 1<<20); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
