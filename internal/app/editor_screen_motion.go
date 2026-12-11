package app

// Remember the preferred screen column while traversing short display rows.
type editorVerticalGoal struct {
	layout       *editorWrapLayout
	diffLayout   *diffScreenLayout
	cursor, cell int
}

func (m *Model) wrappedScreenMotion() func(int) (int, int) {
	if m.editing() {
		if t := &m.tabs[m.activeTab]; t.wrap != nil {
			return t.wrappedMotion
		}
	} else if m.diffWrapping() && len(m.reviewRows) > 0 {
		return m.wrappedReviewMotion
	}
	return nil
}

func (t *tab) screenMotionOrigin(line, column int) (row, cell int) {
	row, cell = t.editorCaret(line, column)
	if goal := t.verticalGoal; goal.layout == t.wrap && goal.cursor == t.doc.Cursor {
		cell = goal.cell
	}
	t.verticalGoal = editorVerticalGoal{layout: t.wrap, cell: cell}
	return row, cell
}

func (t *tab) wrappedMotion(delta int) (line, column int) {
	line, column = t.doc.Position()
	row, cell := t.screenMotionOrigin(line, column)
	target := min(max(0, row+delta), t.editorLastTextRow())
	if target == row {
		return line, column
	}
	return t.screenTextPosition(target, cell, delta)
}

// Carets can land in text only. Skip image rows in the direction of travel.
func (t *tab) screenTextPosition(row, cell, delta int) (line, column int) {
	last := t.editorLastTextRow()
	line, image, segment := t.editorDisplayAt(min(max(0, row), last))
	for image != nil {
		next := image.first + image.region.Rows
		if delta < 0 || next > last {
			segment = t.editorTextRows(line) - 1
			break
		}
		line, image, segment = t.editorDisplayAt(next)
	}
	return line, t.editorColumnAt(line, segment, cell)
}
