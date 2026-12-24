package editor

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func (v *Vim) TakeFoldAction() string {
	action := v.foldAction
	v.foldAction = ""
	return action
}

func (v *Vim) handleCommand(d *View, key string) bool {
	switch key {
	case "`":
		v.clearPending()
		v.clamp(d)
		v.moveWord(d, "b", 1)
		if v.VisualMode {
			v.SyncVisual(d)
		}
		v.toggleCase(d)
		return true
	case "tab", "shift+tab":
		v.indent(d, key == "tab", v.VisualMode)
		return true
	case ">", "<":
		if v.VisualMode {
			v.indent(d, key == ">", false)
			return true
		}
	}
	return false
}
func (v *Vim) toggleCase(d *View) {
	start := d.Cursor
	end := d.next(start)
	if v.VisualMode {
		start, end = d.Selection()
	}
	if start == end {
		return
	}
	text := d.Text[d.ByteOffset(start):d.ByteOffset(end)]
	changed := strings.Map(func(r rune) rune {
		if unicode.IsUpper(r) {
			return unicode.ToLower(r)
		}
		return unicode.ToUpper(r)
	}, text)
	d.SelectRange(start, end)
	d.Insert(changed)
	v.VisualMode, v.VisualLine = false, false
	v.clamp(d)
}

func joinLines(d *View, first, last int) {
	lines := d.Lines()
	endRow := len(lines) - 1
	// The empty row after a final newline isn't a line to join.
	if endRow > 0 && lines[endRow] == "" {
		endRow--
	}
	last = min(last, endRow)
	if last <= first {
		return
	}

	edits := make([]TextEdit, 0, last-first)
	tail := lines[first]
	cursor := d.lineOffsets[first] + d.LineRuneCount(first)
	for row := first + 1; row <= last; row++ {
		body := strings.TrimLeft(lines[row], " \t")
		space := ""
		if tail != "" && body != "" && body[0] != ')' && tail[len(tail)-1] != ' ' && tail[len(tail)-1] != '\t' {
			space = " "
		}
		start := d.byteOffsets[row]
		indent := len(lines[row]) - len(body)
		edits = append(edits, TextEdit{Start: start - 1, End: start + indent, Text: space})
		if body != "" {
			tail = body
		}
		if row < last {
			cursor += len(space) + d.LineRuneCount(row) - indent
		}
	}
	d.ReplaceAll(edits)
	d.Cursor = cursor
}

func (v *Vim) indent(d *View, right, keepVisual bool) {
	cursorRow, cursorCol := d.Position()
	anchorRow, anchorCol := cursorRow, cursorCol
	first, last := cursorRow, cursorRow
	if v.VisualMode {
		anchorRow, anchorCol = d.positionAt(d.Anchor)
		start, end := d.Selection()
		first, _ = d.positionAt(start)
		last, _ = d.positionAt(end)
		if last > first && end == d.LineOffset(last) {
			last--
		}
	}
	lines := d.Lines()
	unit := d.indentUnit()
	edits := make([]TextEdit, 0, last-first+1)
	var cursorDelta, anchorDelta int
	for row := first; row <= last; row++ {
		start := d.byteOffsets[row]
		edit := TextEdit{Start: start, End: start, Text: unit}
		if !right {
			edit.End += outdentWidth(lines[row], unit)
			edit.Text = ""
		}
		edits = append(edits, edit)
		delta := len(edit.Text) - (edit.End - edit.Start)
		if row == cursorRow {
			cursorDelta = delta
		}
		if row == anchorRow {
			anchorDelta = delta
		}
	}
	d.ClearSelection()
	d.ReplaceAll(edits)
	d.SetPosition(cursorRow, cursorCol+cursorDelta)
	if keepVisual {
		d.Anchor = d.offsetAt(anchorRow, anchorCol+anchorDelta)
		v.SyncVisual(d)
	} else {
		v.VisualMode, v.VisualLine = false, false
		v.clamp(d)
	}
	v.clearPending()
}

func (v *Vim) put(d *View, value VimRegisterValue, after bool) {
	text := value.Text
	start, replaced := 0, 0
	visualLine := v.VisualMode && v.VisualLine
	if v.VisualMode {
		var end int
		start, end = d.Selection()
		first, last := d.ByteOffset(start), d.ByteOffset(end)
		replaced = last - first
		if visualLine {
			terminated := last > first && d.Text[last-1] == '\n'
			switch {
			case terminated && !value.Linewise:
				text += "\n"
			case !terminated && value.Linewise:
				text = strings.TrimSuffix(text, "\n")
			}
		}
	}
	if len(d.Text)-replaced+len(text) > MaxFileSize {
		return
	}
	d.BeginEditGroup()
	linewise := !v.VisualMode && value.Linewise
	prefix := false
	if !v.VisualMode {
		d.ClearSelection()
		row, _ := d.Position()
		if linewise {
			if after {
				if row+1 < len(d.Lines()) {
					d.SetPosition(row+1, 0)
				} else {
					d.Move("end", false)
					text = "\n" + strings.TrimSuffix(text, "\n")
					prefix = true
				}
			} else {
				d.Move("home", false)
			}
		} else if after && d.LineRuneCount(row) > 0 {
			d.Cursor = d.next(d.Cursor)
		}
		start, _ = d.Selection()
	}
	d.Insert(text)
	d.EndEditGroup()
	v.VisualMode, v.VisualLine = false, false
	d.Cursor = d.previous(start + utf8.RuneCountInString(text))
	if linewise || visualLine {
		d.Cursor = start
		if prefix {
			d.Cursor++
		}
	}
	v.clamp(d)
	v.clearPending()
}

// JumpTo shares the normal and Visual cursor rules with external navigation.
func (v *Vim) JumpTo(d *View, offset int) {
	v.CancelPending()
	d.Cursor = d.snap(offset, false)
	if v.VisualMode {
		v.SyncVisual(d)
	} else {
		d.ClearSelection()
		v.clamp(d)
	}
}

// AcceptsLeader reports whether a workbench sequence can start here.
func (v *Vim) AcceptsLeader() bool {
	return !v.InsertMode && v.surround == nil && v.pending != "r" && v.pending != `"`
}

// Read-only documents share motions, text objects, selection and yank commands.
// Reject mutations before interpreting them so they cannot enter Insert or
// change register/undo state. Document guards also protect direct callers.
func (v *Vim) readOnlyKey(key string) bool {
	if v.pending == "z" {
		return true
	}
	if v.pending == "y" || v.pending == "yi" || v.pending == "ya" {
		return key != "s"
	}
	if v.VisualMode && (v.pending == "i" || v.pending == "a") {
		return true
	}
	switch key {
	case "i", "a", "o":
		return v.VisualMode
	case "I", "A", "O", "x", "D", "C", "d", "c", "p", "P", "u", "U", "J", ".", "tab", "shift+tab", ">", "<", "`", "r", "s", "S":
		return false
	}
	return true
}
