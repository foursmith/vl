package editor

import "testing"

func sharedViews(text string) (*View, *View) {
	a := NewView(text)
	b := a.Clone()
	a.OnChange = func(source *View, change TextChange) {
		if source == a {
			b.TrackEdit(change)
		} else {
			a.TrackEdit(change)
		}
	}
	return a, b
}

func TestViewCloneSharesDocumentOnly(t *testing.T) {
	a := NewView("ab中\nc")
	a.SelectVisual(1, 2, false)
	b := a.Clone()
	c := a.Document.NewView()
	if b.Document != a.Document || c.Document != a.Document || b.SelectedText() != "b中" || c.Cursor != 0 || c.Anchor != -1 {
		t.Fatal("clone did not copy the selection or a fresh view inherited one")
	}
	b.SetPosition(1, 1)
	b.Insert("!")
	if a.SelectedText() != "b中" || a.Text != "ab中\nc!" || c.Text != a.Text {
		t.Fatal("moving or editing the clone changed the original selection")
	}
	c.Undo()
	if a.Text != "ab中\nc" || b.Text != a.Text || c.Cursor != 5 {
		t.Fatal("undo from another view did not restore the document and edit location")
	}
}

func TestViewTracksRepeatedTextAndGroupedUndo(t *testing.T) {
	a := NewView("abc\nabc\nabc\n")
	b := a.Clone()
	b.SelectRange(11, 9)
	top := 2
	var events int
	a.OnChange = func(source *View, c TextChange) {
		events++
		if source != a {
			t.Fatal("change reported the wrong origin")
		}
		b.TrackEdit(c)
		top = c.TrackLine(top)
	}
	check := func(row int) {
		t.Helper()
		r, col := b.Position()
		if r != row || col != 1 || b.SelectedText() != "bc" || top != row {
			t.Fatalf("other view at %d:%d selection %q top %d, expected row %d", r, col, b.SelectedText(), top, row)
		}
	}
	a.BeginEditGroup()
	a.Insert("abc\n")
	check(3)
	a.Insert("中\n")
	check(4)
	a.Move("ctrl+end", false)
	a.Insert("more\n")
	a.EndEditGroup()
	check(4)
	a.Undo()
	check(2)
	a.Redo()
	check(4)
	if events != 5 {
		t.Fatalf("expected one event per mutation, got %d", events)
	}
	a.Undo()
	a.SelectRange(0, 4)
	a.Delete(false)
	check(1)
	a.Undo()
	check(2)
}

func TestViewTracksDisjointReplacements(t *testing.T) {
	a, b := sharedViews("前\n中间\n后")
	b.SelectRange(2, 4)
	a.ReplaceAll([]TextEdit{
		{Start: 0, End: len("前"), Text: "🦊\n新"},
		{Start: len("前\n中间\n"), End: len(a.Text), Text: "结尾"},
	})
	if a.Text != "🦊\n新\n中间\n结尾" || b.SelectedText() != "中间" || b.Anchor != 4 {
		t.Fatal("multi-edit collapsed a selection in untouched text")
	}
	a.Undo()
	if a.Text != "前\n中间\n后" || b.SelectedText() != "中间" || b.Anchor != 2 {
		t.Fatal("undo collapsed a selection in untouched text")
	}
	a.Redo()
	if b.SelectedText() != "中间" || b.Anchor != 4 {
		t.Fatal("redo lost the interior selection")
	}
}

func TestViewClosesEditGroupWhenWriterChanges(t *testing.T) {
	a, b := sharedViews("text")
	a.BeginEditGroup()
	a.Insert("abc")
	b.Move("ctrl+end", false)
	b.Insert("def")
	b.Undo()
	if a.Text != "abctext" || a.Cursor != 3 {
		t.Fatal("an edit by a second view joined the first view's undo step")
	}
	b.Undo()
	if a.Text != "text" || a.Cursor != 0 {
		t.Fatal("undo from a second view did not track the first view")
	}
}

func TestWorkspaceEditTracksAllViewsOnlyAfterSaving(t *testing.T) {
	path, open := undoHistoryFixture(t, "abc\nabc\nabc\n")
	a := open()
	b := a.Clone()
	a.SetPosition(1, 1)
	b.SelectRange(9, 11)
	a.OnChange = func(source *View, c TextChange) {
		b.TrackEdit(c)
		if source != a || source.Dirty() {
			t.Fatal("workspace edit reported before the file was saved")
		}
	}
	edits := []TextEdit{{Text: "abc\n"}}
	writeUndoTestFile(t, path, "external edit")
	if err := a.SaveWorkspaceEdit(edits); err == nil || a.Cursor != 5 || b.Cursor != 11 {
		t.Fatal("failed workspace edit moved either view")
	}
	writeUndoTestFile(t, path, a.Text)
	if err := a.SaveWorkspaceEdit(edits); err != nil || a.Cursor != 9 || b.Cursor != 15 || b.SelectedText() != "bc" {
		t.Fatalf("saved workspace edit did not update both views: %v", err)
	}
}

func TestReopenedViewTracksRepeatedTextInBothHistoryStacks(t *testing.T) {
	_, open := undoHistoryFixture(t, "abc\nabc\nabc\n")
	a := open()
	a.BeginEditGroup()
	a.Insert("abc")
	a.Insert("\n")
	a.EndEditGroup()
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	a = open()
	b := a.Clone()
	b.SetPosition(2, 1)
	a.OnChange = func(source *View, change TextChange) { b.TrackEdit(change) }
	a.Undo()
	if row, col := b.Position(); row != 1 || col != 1 {
		t.Fatal("reloaded undo removed the last repeated line instead of the first")
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	a = open()
	b = a.Clone()
	b.SetPosition(1, 1)
	a.OnChange = func(source *View, change TextChange) { b.TrackEdit(change) }
	a.Redo()
	if row, col := b.Position(); row != 2 || col != 1 {
		t.Fatal("reloaded redo inserted a repeated line at the wrong position")
	}
}
