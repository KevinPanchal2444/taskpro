// Package files takes in what people upload: it finds out what a file is, cuts out what a camera has written about the
// person who took a picture, and makes small previews.
package files

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"mime"
	"net/http"
	"slices"
)

var (
	ErrTooLarge = errors.New("the file is too large")
	ErrBroken   = errors.New("the file begins like a picture and then is none")
)

// Content is what the server has found out about a file.
type Content struct {
	Type          string // from the content, never from the name
	Bytes         int64
	SHA256        [sha256.Size]byte
	Width, Height int // 0, 0 if it is no picture that is shown; before the turning
	Turning       int // of camera data: 1 upright, 3 upside down, 6 and 8 on its side, the others in a mirror
}

// Shown are the types that a page may show. All others are only downloaded.
var Shown = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// Target is where Receive writes, from the beginning. A temporary file is one.
type Target interface {
	io.Writer
	io.ReaderAt
	io.WriterAt
}

// Receive copies at most this many bytes to out and reads them only once. In JPEG, PNG and WebP it leaves out what is
// not the picture: place, device, times, texts, small pictures inside, and whatever follows after the end. The turning
// and the colours stay. The picture itself is copied and not calculated again.
func Receive(in io.Reader, out Target, most int64) (Content, error) {
	hash := sha256.New()
	source := &limited{in: in, left: most}
	c := &copier{Content: Content{Turning: 1}, in: bufio.NewReaderSize(source, 64<<10), out: io.MultiWriter(out, hash)}
	begin, _ := c.in.Peek(512) // as much as DetectContentType looks at
	var err error
	kind, _, _ := mime.ParseMediaType(http.DetectContentType(begin))
	c.Type = kind
	switch kind {
	case "image/jpeg":
		err = c.jpeg()
	case "image/png":
		err = c.png()
	case "image/webp":
		err = c.webp()
	case "image/gif":
		if len(begin) < 10 {
			return Content{}, ErrBroken
		}
		c.Width, c.Height = int(binary.LittleEndian.Uint16(begin[6:])), int(binary.LittleEndian.Uint16(begin[8:]))
		fallthrough
	default:
		_, err = io.Copy(c, c.in)
	}
	if source.fault != nil { // before all others: a broken connection must not pass for a picture that is cut off
		return Content{}, source.fault
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		if err = ErrBroken; c.began { // cut off, but browsers show what there is
			err = nil
		}
	}
	if err != nil {
		return Content{}, err
	}
	// What comes after the picture is not kept, but it counts, and the client waits until somebody has read it.
	if _, err := io.Copy(io.Discard, c.in); err != nil {
		return Content{}, err
	}
	if slices.Contains(Shown, kind) && (c.Width <= 0 || c.Height <= 0) {
		return Content{}, ErrBroken
	}
	if kind == "image/webp" { // its size stands at the beginning, so it is known only now
		if err := c.endWebP(out); err != nil {
			return Content{}, err
		}
		hash.Reset()
		if _, err := io.Copy(hash, io.NewSectionReader(out, 0, c.Bytes)); err != nil {
			return Content{}, err
		}
	}
	hash.Sum(c.SHA256[:0])
	return c.Content, nil
}

// limited ends with ErrTooLarge, and notes why the source failed.
type limited struct {
	in    io.Reader
	left  int64
	fault error
}

func (l *limited) Read(b []byte) (int, error) {
	n, err := l.in.Read(b)
	if l.left -= int64(n); l.left < 0 {
		n, err = 0, ErrTooLarge
	}
	if err != nil && !errors.Is(err, io.EOF) {
		l.fault = err
	}
	return n, err
}

type copier struct {
	Content
	in       *bufio.Reader
	out      io.Writer
	began    bool // the picture itself, after what stands before it
	turned   bool // the turning is written already
	inMarker bool // the FF of the next marker is read already
	flags    byte // of WebP: which parts it says it has
}

func (c *copier) Write(b []byte) (int, error) {
	n, err := c.out.Write(b)
	c.Bytes += int64(n)
	return n, err
}

func (c *copier) read(n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := io.ReadFull(c.in, b)
	return b, err
}

// pass copies n bytes, or reads over them.
func (c *copier) pass(n int64, keep bool) error {
	to := io.Discard
	if keep {
		to = c
	}
	_, err := io.CopyN(to, c.in, n)
	return err
}

const (
	startOfScan = 0xDA
	endOfImage  = 0xD9
)

func (c *copier) jpeg() error {
	if err := c.pass(2, true); err != nil {
		return err
	}
	for {
		marker, err := c.marker()
		if err != nil {
			return err
		}
		if marker == endOfImage {
			_, err := c.Write([]byte{0xFF, marker})
			return err
		}
		if marker == 0x01 || marker >= 0xD0 && marker <= 0xD7 { // these have no length
			if _, err := c.Write([]byte{0xFF, marker}); err != nil {
				return err
			}
			continue
		}
		size, err := c.read(2)
		if err != nil {
			return err
		}
		length := int(binary.BigEndian.Uint16(size)) - 2
		if length < 0 {
			return ErrBroken
		}
		body, err := c.read(length)
		if err != nil {
			return err
		}
		if marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC {
			if length < 5 {
				return ErrBroken
			}
			c.Height, c.Width = int(binary.BigEndian.Uint16(body[1:])), int(binary.BigEndian.Uint16(body[3:]))
		}
		if body = c.keptOfJPEG(marker, body); body != nil {
			if _, err := c.Write(append([]byte{0xFF, marker, byte((len(body) + 2) >> 8), byte(len(body) + 2)}, body...)); err != nil { // #nosec G115 -- the length of a part has two bytes
				return err
			}
		}
		if marker == startOfScan {
			c.began = true
			if err := c.scan(); err != nil {
				return err
			}
		}
	}
}

// marker reads the next one. Any number of FF may stand before it.
func (c *copier) marker() (byte, error) {
	begun := c.inMarker
	c.inMarker = false
	for {
		b, err := c.in.ReadByte()
		switch {
		case err != nil:
			return 0, err
		case b == 0xFF:
			begun = true
		case !begun || b == 0:
			return 0, ErrBroken
		default:
			return b, nil
		}
	}
}

// keptOfJPEG gives back what stays of a part, or nil. Parts for programs (APP0 to APP15) and comments go, except for the
// few without which the picture looks different.
func (c *copier) keptOfJPEG(marker byte, body []byte) []byte {
	switch {
	case marker == 0xE0 && len(body) >= 14 && bytes.HasPrefix(body, []byte("JFIF\x00")):
		return append(body[:12:12], 0, 0) // without the small picture
	case marker == 0xE1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")):
		if turning := c.turning(body[6:]); turning != nil {
			return append([]byte("Exif\x00\x00"), turning...)
		}
		return nil
	case marker == 0xE2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")):
		return body
	case marker == 0xEE && len(body) >= 12 && bytes.HasPrefix(body, []byte("Adobe")): // how the colours are stored
		return body[:12]
	case marker >= 0xE0 && marker <= 0xEF, marker == 0xFE:
		return nil
	}
	return body
}

// scan copies the picture data up to the next marker.
func (c *copier) scan() error {
	for {
		part, err := c.in.ReadSlice(0xFF)
		if errors.Is(err, bufio.ErrBufferFull) {
			if _, err := c.Write(part); err != nil {
				return err
			}
			continue
		}
		if errors.Is(err, io.EOF) {
			_, fault := c.Write(part)
			return errors.Join(err, fault)
		}
		if err != nil {
			return err
		}
		if _, err := c.Write(part[:len(part)-1]); err != nil {
			return err
		}
		next, err := c.in.Peek(1)
		if err != nil {
			return err
		}
		if next[0] != 0 && (next[0] < 0xD0 || next[0] > 0xD7) {
			c.inMarker = true
			return nil
		}
		if _, err := c.Write([]byte{0xFF, next[0]}); err != nil {
			return err
		}
		if _, err := c.in.Discard(1); err != nil {
			return err
		}
	}
}

// partsOfPNG are the parts that say how the picture looks. All others are texts, times and notes of programs.
var partsOfPNG = []string{"IHDR", "PLTE", "IDAT", "IEND", "tRNS", "cHRM", "gAMA", "iCCP", "sBIT", "sRGB", "cICP", "mDCV", "cLLI", "bKGD", "pHYs", "acTL", "fcTL", "fdAT"}

func (c *copier) png() error {
	if err := c.pass(8, true); err != nil {
		return err
	}
	for {
		head, err := c.read(8)
		if err != nil {
			return err
		}
		length, name := int64(binary.BigEndian.Uint32(head)), string(head[4:])
		if c.Width == 0 {
			begin, err := c.in.Peek(8)
			if err != nil || name != "IHDR" || length != 13 {
				return ErrBroken
			}
			width, height := binary.BigEndian.Uint32(begin), binary.BigEndian.Uint32(begin[4:])
			if width == 0 || width >= 1<<31 || height == 0 || height >= 1<<31 {
				return ErrBroken
			}
			c.Width, c.Height = int(width), int(height)
		}
		if name == "eXIf" && length <= 1<<20 {
			body, err := c.read(int(length) + 4)
			if err != nil {
				return err
			}
			if turning := c.turning(body[:length]); turning != nil {
				part := append(binary.BigEndian.AppendUint32(nil, uint32(len(turning))), name...) // #nosec G115 -- 26 bytes
				part = append(part, turning...)
				if _, err := c.Write(binary.BigEndian.AppendUint32(part, crc32.ChecksumIEEE(part[4:]))); err != nil {
					return err
				}
			}
			continue
		}
		c.began = c.began || name == "IDAT"
		keep := slices.Contains(partsOfPNG, name)
		if keep {
			if _, err := c.Write(head); err != nil {
				return err
			}
		}
		if err := c.pass(length+4, keep); err != nil {
			return err
		}
		if name == "IEND" {
			return nil
		}
	}
}

const (
	webpHasExif = 0x08
	webpHasXMP  = 0x04
)

func (c *copier) webp() error {
	head, err := c.read(12)
	if err != nil {
		return err
	}
	left := int64(binary.LittleEndian.Uint32(head[4:])) - 4
	if _, err := c.Write(head); err != nil {
		return err
	}
	for left >= 8 {
		head, err := c.read(8)
		if err != nil {
			return err
		}
		name, length := string(head[:4]), int64(binary.LittleEndian.Uint32(head[4:]))
		padded := length + length%2
		if left -= 8 + padded; left < 0 && padded > length && left == -1 { // some programs forget the last byte
			padded, left = length, 0
		}
		if c.Width == 0 {
			begin, err := c.in.Peek(10)
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			if !c.sizeOfWebP(name, begin) {
				return ErrBroken
			}
		}
		switch name {
		case "EXIF":
			if length > 1<<20 {
				return ErrBroken
			}
			body, err := c.read(int(padded))
			if err != nil {
				return err
			}
			if turning := c.turning(bytes.TrimPrefix(body, []byte("Exif\x00\x00"))); turning != nil {
				part := binary.LittleEndian.AppendUint32([]byte(name), uint32(len(turning))) // #nosec G115 -- 26 bytes
				if _, err := c.Write(append(part, turning...)); err != nil {
					return err
				}
			}
		case "VP8X", "VP8 ", "VP8L", "ALPH", "ANIM", "ANMF", "ICCP":
			c.began = c.began || name[0] == 'V' && name != "VP8X" || name == "ANMF"
			if _, err := c.Write(head); err != nil {
				return err
			}
			if err := c.pass(padded, true); err != nil {
				return err
			}
			if padded < length+length%2 {
				if _, err := c.Write([]byte{0}); err != nil {
					return err
				}
			}
		default:
			if err := c.pass(padded, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *copier) sizeOfWebP(name string, begin []byte) bool {
	if len(begin) < 10 {
		return false
	}
	switch name {
	case "VP8X":
		c.flags = begin[0]
		c.Width = 1 + (int(begin[4]) | int(begin[5])<<8 | int(begin[6])<<16)
		c.Height = 1 + (int(begin[7]) | int(begin[8])<<8 | int(begin[9])<<16)
	case "VP8 ":
		c.Width, c.Height = int(binary.LittleEndian.Uint16(begin[6:])&0x3FFF), int(binary.LittleEndian.Uint16(begin[8:])&0x3FFF)
	case "VP8L":
		bits := binary.LittleEndian.Uint32(begin[1:])
		c.Width, c.Height = 1+int(bits&0x3FFF), 1+int(bits>>14&0x3FFF)
	}
	return c.Width > 0
}

// endWebP corrects what stands at the beginning: the size, and which parts there are.
func (c *copier) endWebP(out io.WriterAt) error {
	if _, err := out.WriteAt(binary.LittleEndian.AppendUint32(nil, uint32(c.Bytes-8)), 4); err != nil { // #nosec G115 -- limited by the size of an upload
		return err
	}
	if c.flags == 0 {
		return nil
	}
	flags := c.flags &^ (webpHasExif | webpHasXMP)
	if c.turned {
		flags |= webpHasExif
	}
	_, err := out.WriteAt([]byte{flags}, 20)
	return err
}

// turning makes new camera data that says only how to turn the picture, or nil if it stands upright. The first one counts.
func (c *copier) turning(exif []byte) []byte {
	turn := turnOf(exif)
	if c.turned || turn < 2 || turn > 8 {
		return nil
	}
	c.turned, c.Turning = true, turn
	return []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 1, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(turn), 0, 0, 0, 0, 0, 0}
}

// turnOf finds the turning, 1 to 8, in camera data. 0: it says nothing.
func turnOf(exif []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if len(exif) < 8 {
		return 0
	}
	if exif[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(exif[4:]))
	if at+2 > int64(len(exif)) {
		return 0
	}
	entries := exif[at+2:]
	for range order.Uint16(exif[at:]) {
		if len(entries) < 12 {
			return 0
		}
		if order.Uint16(entries) == 0x0112 {
			return int(order.Uint16(entries[8:]))
		}
		entries = entries[12:]
	}
	return 0
}
