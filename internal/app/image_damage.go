package app

import (
	"bytes"
	"image"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/charmbracelet/x/ansi/parser"
)

// Track the renderer's cursor and cell writes, so unrelated sidebar, toolbar,
// and cursor updates do not disturb images attached to terminal cells.
type imageDamageTracker struct {
	parser                           *ansi.Parser
	width, height, x, y, top, bottom int
	savedX, savedY, lastWidth        int
	wrap, savedWrap, autoWrap        bool
	alternate                        bool
	uploading                        int
	lastUpload                       int
	printable                        []byte
	placements                       []nativeImagePlacement
	damaged                          map[int]bool
	virtual                          map[int]bool
}

func (t *imageDamageTracker) scan(data []byte, width, height int, placements []nativeImagePlacement) {
	if t.parser == nil {
		t.parser = ansi.NewParser()
		t.parser.SetDataSize(256) // Only graphics headers are needed, not PNG data.
		t.parser.SetHandler(ansi.Handler{Print: t.print, Execute: t.execute, HandleCsi: t.csi, HandleEsc: t.esc, HandleApc: t.apc})
		t.autoWrap = true
		t.damaged = make(map[int]bool)
		t.virtual = make(map[int]bool)
	}
	t.placements = placements
	if width > 0 && height > 0 && (width != t.width || height != t.height) {
		t.width, t.height, t.top, t.bottom = width, height, 0, height-1
		t.x, t.y, t.wrap = min(t.x, width-1), min(t.y, height-1), false
		t.all()
	}
	for i := 0; i < len(data); i++ {
		// Complete graphics chunks can be large. Skip their base64 payloads
		// instead of feeding each byte through the terminal parser.
		if t.parser.State() == parser.GroundState && bytes.HasPrefix(data[i:], []byte("\x1b_G")) {
			if end := bytes.Index(data[i+3:], []byte("\x1b\\")); end >= 0 {
				t.apc(data[i+2 : i+3+end])
				i += end + 4
				continue
			}
		}
		t.parser.Advance(data[i])
	}
	t.flushText()
}

func (t *imageDamageTracker) ready() bool {
	return t.parser.State() == parser.GroundState && t.uploading == 0
}

func (t *imageDamageTracker) touch(left, top, right, bottom int) {
	if right <= left || bottom <= top {
		return
	}
	area := image.Rect(left, top, right, bottom)
	for _, p := range t.placements {
		if area.Overlaps(p.bounds()) {
			t.damaged[p.id] = true
		}
	}
}

func (t *imageDamageTracker) all() {
	for _, p := range t.placements {
		t.damaged[p.id] = true
	}
}

func (t *imageDamageTracker) print(r rune) {
	t.printable = utf8.AppendRune(t.printable, r)
	if r < utf8.RuneSelf {
		t.lastWidth = 1
	} else if width := ansi.StringWidth(string(r)); width > 0 {
		t.lastWidth = width
	}
}

func (t *imageDamageTracker) flushText() {
	if len(t.printable) == 0 {
		return
	}
	t.advance(ansi.StringWidth(string(t.printable)))
	t.printable = t.printable[:0]
}

func (t *imageDamageTracker) advance(width int) {
	for width > 0 {
		if t.wrap && t.autoWrap {
			t.x, t.wrap = 0, false
			t.lineFeed()
		}
		n := min(width, max(1, t.width-t.x))
		t.touch(t.x, t.y, t.x+n, t.y+1)
		t.x, width = t.x+n, width-n
		if t.width > 0 && t.x >= t.width {
			t.x, t.wrap = t.width-1, true
			if !t.autoWrap {
				return
			}
		}
	}
}

func (t *imageDamageTracker) lineFeed() {
	if t.height > 0 && t.y == t.bottom {
		t.touch(0, t.top, t.width, t.bottom+1)
	} else {
		t.y++
		if t.height > 0 {
			t.y = min(t.y, t.height-1)
		}
	}
}

func (t *imageDamageTracker) execute(b byte) {
	t.flushText()
	switch b {
	case '\r':
		t.x, t.wrap = 0, false
	case '\n', '\v', '\f':
		t.wrap = false
		t.lineFeed()
	case '\b':
		t.x, t.wrap = max(0, t.x-1), false
	case '\t':
		t.x, t.wrap = min((t.x/8+1)*8, max(0, t.width-1)), false
	}
}

func (t *imageDamageTracker) esc(cmd ansi.Cmd) {
	t.flushText()
	switch cmd {
	case '7':
		t.savedX, t.savedY, t.savedWrap = t.x, t.y, t.wrap
	case '8':
		t.x, t.y, t.wrap = t.savedX, t.savedY, t.savedWrap
	case 'D':
		t.lineFeed()
	case 'E':
		t.x, t.wrap = 0, false
		t.lineFeed()
	case 'M':
		if t.y == t.top {
			t.touch(0, t.top, t.width, t.bottom+1)
		} else {
			t.y = max(0, t.y-1)
		}
	case 'c':
		t.x, t.y, t.top, t.bottom, t.wrap = 0, 0, 0, t.height-1, false
		t.lastUpload = 0
		t.all()
	}
}

func (t *imageDamageTracker) csi(cmd ansi.Cmd, params ansi.Params) {
	t.flushText()
	param := func(i, def int) int { v, _, _ := params.Param(i, def); return v }
	n := max(1, param(0, 1))
	if cmd.Prefix() != 0 || cmd.Intermediate() != 0 {
		if cmd.Prefix() == '?' && (cmd.Final() == 'h' || cmd.Final() == 'l') {
			for _, p := range params {
				switch p.Param(0) {
				case 7:
					t.autoWrap = cmd.Final() == 'h'
				case 47, 1047, 1049:
					t.alternate = cmd.Final() == 'h'
					t.x, t.y, t.wrap = 0, 0, false
					t.lastUpload = 0
					t.all()
				}
			}
		}
		return
	}
	switch cmd.Final() {
	case 'H', 'f':
		t.x, t.y, t.wrap = max(0, param(1, 1)-1), max(0, param(0, 1)-1), false
	case 'G', '`':
		t.x, t.wrap = n-1, false
	case 'd':
		t.y, t.wrap = n-1, false
	case 'A':
		t.y, t.wrap = max(0, t.y-n), false
	case 'B', 'e':
		t.y, t.wrap = t.y+n, false
	case 'C', 'a':
		t.x, t.wrap = t.x+n, false
	case 'D':
		t.x, t.wrap = max(0, t.x-n), false
	case 'I':
		t.x, t.wrap = (t.x/8+n)*8, false
	case 'Z':
		t.x, t.wrap = max(0, (max(0, t.x-1)/8-n+1)*8), false
	case 'E', 'F':
		if cmd.Final() == 'F' {
			n = -n
		}
		t.x, t.y, t.wrap = 0, max(0, t.y+n), false
	case 'b':
		t.advance(n * t.lastWidth)
	case 'K':
		switch param(0, 0) {
		case 0:
			t.touch(t.x, t.y, t.width, t.y+1)
		case 1:
			t.touch(0, t.y, t.x+1, t.y+1)
		case 2:
			t.touch(0, t.y, t.width, t.y+1)
		}
	case 'J':
		switch param(0, 0) {
		case 0:
			t.touch(t.x, t.y, t.width, t.y+1)
			t.touch(0, t.y+1, t.width, t.height)
		case 1:
			t.touch(0, 0, t.width, t.y)
			t.touch(0, t.y, t.x+1, t.y+1)
		case 2:
			// Some terminals drop the pixel data along with the placements.
			t.lastUpload = 0
			t.all()
		}
	case 'X':
		t.touch(t.x, t.y, min(t.width, t.x+n), t.y+1)
	case 'P', '@':
		t.touch(t.x, t.y, t.width, t.y+1)
	case 'L', 'M':
		t.touch(0, t.y, t.width, t.bottom+1)
	case 'S', 'T':
		t.touch(0, t.top, t.width, t.bottom+1)
	case 'r':
		t.top, t.bottom = max(0, param(0, 1)-1), max(0, param(1, t.height)-1)
		t.x, t.y, t.wrap = 0, 0, false
	case 's':
		t.savedX, t.savedY, t.savedWrap = t.x, t.y, t.wrap
	case 'u':
		t.x, t.y, t.wrap = t.savedX, t.savedY, t.savedWrap
	case 'm', 'n', 'c', 'h', 'l', 'g': // Styles, queries, and modes do not paint cells.
	default:
		t.all()
	}
	if t.width > 0 {
		t.x = min(t.x, t.width-1)
	}
	if t.height > 0 {
		t.y = min(t.y, t.height-1)
	}
}

func (t *imageDamageTracker) apc(data []byte) {
	t.flushText()
	if len(data) == 0 || data[0] != 'G' {
		return
	}
	header := data[1:]
	if end := bytes.IndexByte(header, ';'); end >= 0 {
		header = header[:end]
	}
	var opts kitty.Options
	_ = opts.UnmarshalText(header)
	if opts.Action == kitty.Put && opts.VirtualPlacement && opts.PlacementID == 1 {
		// Reusing placement 1 replaces its classic placement with a virtual
		// one. A later cleanup must not remove that new virtual placement.
		t.virtual[opts.ID] = true
		return
	}
	if opts.Action != 0 && opts.Action != kitty.Transmit && opts.Action != kitty.TransmitAndPut {
		return
	}
	id := opts.ID
	if id == 0 {
		id = t.uploading
	}
	if strings.Contains(","+string(header)+",", ",m=1,") {
		t.uploading = id
	} else {
		if id != 0 {
			t.damaged[id] = true
			t.lastUpload = id
		}
		t.uploading = 0
	}
}
