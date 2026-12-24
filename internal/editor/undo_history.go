package editor

import (
	"crypto/sha256"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/foursmith/vl/internal/config"
)

// Undo can move the previously saved text onto the redo stack.
const maxUndoHistoryBytes = maxUndoBytes + MaxFileSize

const (
	undoFileMagic       = "VLUNDO\x00\x03"
	undoFileHeaderSize  = len(undoFileMagic) + sha256.Size
	undoStackCountsSize = 2
	undoStepSize        = 6*4 + 1
	undoSpanSize        = 3 * 3 * 4 // three positions, each with byte, rune and line offsets
	maxUndoSpans        = maxUndoBytes / undoSpanSize
	maxUndoPayloadBytes = maxUndoHistoryBytes + undoSpanSize*maxUndoSpans + undoStepSize*maxUndoSteps + undoStackCountsSize + crc32.Size
)

type undoStep struct {
	Start, Remove, InsertBytes uint32
	Cursor, Anchor             int32
	SelectionKind              uint8
	SpanCount                  uint32
}

// Each stack starts at the saved document, with the nearest change first.
// A single patch reconstructs the text even when grouped edits overlap.
// Ordered spans map other views through the intermediate edits. A single
// span is already described by the patch.
func appendUndoStack(data []byte, base string, states []editState) []byte {
	for i := len(states) - 1; i >= 0; i-- {
		state := states[i]
		var start, end, nextEnd int
		if len(state.change.spans) == 1 {
			s := state.change.span(0)
			start, end, nextEnd = s.start.bytes, s.end.bytes, s.nextEnd.bytes
		} else {
			start, end, nextEnd = ChangedByteRange(base, state.text)
		}
		step := undoStep{
			Start: uint32(start), Remove: uint32(end - start), InsertBytes: uint32(nextEnd - start),
			Cursor: int32(state.cursor), Anchor: int32(state.anchor), SelectionKind: state.selectionKind,
			SpanCount: uint32(len(state.change.spans)),
		}
		data, _ = binary.Append(data, binary.LittleEndian, step)
		data = append(data, state.text[start:nextEnd]...)
		if step.SpanCount > 1 {
			for j := range state.change.spans {
				s := state.change.span(j)
				for _, p := range [...]textPosition{s.start, s.end, s.nextEnd} {
					data = binary.LittleEndian.AppendUint32(data, uint32(p.bytes))
					data = binary.LittleEndian.AppendUint32(data, uint32(p.runes))
					data = binary.LittleEndian.AppendUint32(data, uint32(p.lines))
				}
			}
		}
		base = state.text
	}
	return data
}

// ChangedByteRange returns a shared prefix and the end of each changed range,
// on UTF-8 rune boundaries.
func ChangedByteRange(before, after string) (start, end, nextEnd int) {
	limit := min(len(before), len(after))
	for start < limit && before[start] == after[start] {
		start++
	}
	// Avoid splitting a rune with an identical leading byte.
	for start > 0 && start < len(before) && !utf8.RuneStart(before[start]) {
		start--
	}
	suffix := CommonSuffixBytes(before[start:], after[start:])
	return start, len(before) - suffix, len(after) - suffix
}

// CommonSuffixBytes counts shared trailing bytes without splitting a rune.
func CommonSuffixBytes(before, after string) int {
	suffix, limit := 0, min(len(before), len(after))
	for suffix < limit && before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}
	// Equal trailing bytes may also be part of different runes.
	for suffix > 0 && !utf8.RuneStart(before[len(before)-suffix]) {
		suffix--
	}
	return suffix
}

type undoBudget struct {
	bytes, spans int
}

// Check the sizes of the unchanged prefix, removed text, inserted text and
// unchanged suffix at each step without rebuilding intermediate documents.
func (p textPosition) validFrom(start textPosition) bool {
	b, r, l := p.bytes-start.bytes, p.runes-start.runes, p.lines-start.lines
	return l >= 0 && l <= r && r <= b && b <= utf8.UTFMax*(r-l)+l
}

func readUndoSpans(data *[]byte, count int, before, after string, budget *undoBudget) ([]editSpan, bool) {
	if count < 2 || count > budget.spans || count > len(*data)/undoSpanSize {
		return nil, false
	}
	budget.spans -= count
	size := textPosition{}.after(before)
	spans := make([]editSpan, count)
	for i := range spans {
		s := &spans[i]
		for _, p := range [...]*textPosition{&s.start, &s.end, &s.nextEnd} {
			p.bytes = int(binary.LittleEndian.Uint32(*data))
			p.runes = int(binary.LittleEndian.Uint32((*data)[4:]))
			p.lines = int(binary.LittleEndian.Uint32((*data)[8:]))
			*data = (*data)[12:]
		}
		if !s.start.validFrom(textPosition{}) || !s.end.validFrom(s.start) ||
			!s.nextEnd.validFrom(s.start) || !size.validFrom(s.end) {
			return nil, false
		}
		size.bytes += s.nextEnd.bytes - s.end.bytes
		size.runes += s.nextEnd.runes - s.end.runes
		size.lines += s.nextEnd.lines - s.end.lines
	}
	return spans, size == (textPosition{}).after(after)
}

func readUndoStack(data *[]byte, base string, count int, budget *undoBudget) ([]editState, bool) {
	if count == 0 {
		return nil, true
	}
	states := make([]editState, count)
	for i := range states {
		var step undoStep
		n, err := binary.Decode(*data, binary.LittleEndian, &step)
		if err != nil || step.Start > uint32(len(base)) ||
			step.Remove > uint32(len(base))-step.Start ||
			step.InsertBytes > uint32(len(*data)-n) ||
			step.Cursor < 0 || step.Anchor < -1 || step.SelectionKind > 2 {
			return nil, false
		}
		start, end := int(step.Start), int(step.Start+step.Remove)
		if (start < len(base) && !utf8.RuneStart(base[start])) ||
			(end < len(base) && !utf8.RuneStart(base[end])) {
			return nil, false
		}
		insertEnd := n + int(step.InsertBytes)
		insert := (*data)[n:insertEnd]
		size := len(base) - int(step.Remove) + len(insert)
		if size > budget.bytes || !utf8.Valid(insert) {
			return nil, false
		}
		budget.bytes -= size
		next := base[:start] + string(insert) + base[end:]
		*data = (*data)[insertEnd:]
		var spans []editSpan
		if step.SpanCount == 1 {
			pos := textPosition{}.after(base[:start])
			spans = []editSpan{{pos, pos.after(base[start:end]), pos.after(string(insert))}}
		} else {
			var ok bool
			spans, ok = readUndoSpans(data, int(step.SpanCount), base, next, budget)
			if !ok {
				return nil, false
			}
		}
		base = next
		states[count-1-i] = editState{
			text: base, cursor: int(step.Cursor), anchor: int(step.Anchor), selectionKind: step.SelectionKind,
			change: TextChange{spans: spans},
		}
	}
	return states, true
}

func undoFileHeader(disk []byte) [undoFileHeaderSize]byte {
	var header [undoFileHeaderSize]byte
	copy(header[:], undoFileMagic)
	hash := sha256.Sum256(disk)
	copy(header[len(undoFileMagic):], hash[:])
	return header
}

func readUndoHistory(filename string, saved []byte, base string) ([]editState, []editState) {
	path, err := config.UndoHistoryPath(filename)
	if err != nil {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer file.Close()
	var header [undoFileHeaderSize]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || header != undoFileHeader(saved) {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(file, maxUndoPayloadBytes+1))
	if err != nil || len(data) < undoStackCountsSize+crc32.Size || len(data) > maxUndoPayloadBytes {
		return nil, nil
	}
	payload, checksum := data[:len(data)-crc32.Size], data[len(data)-crc32.Size:]
	undoCount, redoCount := int(payload[0]), int(payload[1])
	if undoCount+redoCount > maxUndoSteps || crc32.ChecksumIEEE(payload) != binary.LittleEndian.Uint32(checksum) {
		return nil, nil
	}
	payload = payload[undoStackCountsSize:]
	budget := undoBudget{bytes: maxUndoHistoryBytes, spans: maxUndoSpans}
	undo, ok := readUndoStack(&payload, base, undoCount, &budget)
	if !ok {
		return nil, nil
	}
	redo, ok := readUndoStack(&payload, base, redoCount, &budget)
	if !ok || len(payload) != 0 {
		return nil, nil
	}
	return undo, redo
}

func (d *Document) saveUndoHistory() {
	undo, redo := d.undo, d.redo
	count := len(undo) + len(redo)
	if count == 0 || count > maxUndoSteps || !utf8.ValidString(d.savedText) {
		return
	}
	path, err := config.UndoHistoryPath(d.Path)
	if err != nil {
		return
	}
	// Apply the same limits as the reader.
	size, spans := 0, 0
	for _, stack := range [][]editState{undo, redo} {
		for _, state := range stack {
			size += len(state.text)
			if len(state.change.spans) > 1 {
				spans += len(state.change.spans)
			}
			if size > maxUndoHistoryBytes || spans > maxUndoSpans || !utf8.ValidString(state.text) {
				return
			}
		}
	}
	header := undoFileHeader(d.saved)
	data := append(header[:], byte(len(undo)), byte(len(redo)))
	data = appendUndoStack(data, d.savedText, undo)
	data = appendUndoStack(data, d.savedText, redo)
	data = binary.LittleEndian.AppendUint32(data, crc32.ChecksumIEEE(data[len(header):]))
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	file, err := os.CreateTemp(dir, ".undo-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	// History is optional. If writing fails, keep the previous complete record.
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr == nil && closeErr == nil {
		_ = os.Rename(file.Name(), path)
	}
}
