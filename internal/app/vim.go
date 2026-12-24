package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/foursmith/vl/internal/editor"
)

func (m *Model) textInserting() bool {
	return m.editing() && (m.vimDisabled || m.tabs[m.activeTab].vim.InsertMode)
}

func (m *Model) setVimDisabled(disabled bool) {
	if m.vimDisabled == disabled {
		return
	}
	m.vimDisabled = disabled
	m.cancelFlash()
	m.cancelLeader()
	m.pathCompletion = nil
	m.renderFrame = frameCache{}
	for t := range m.allTabs {
		t.verticalGoal = editorVerticalGoal{}
		d := t.doc
		if d == nil && t.diff != nil {
			d = t.diff.review
		}
		if d == nil {
			continue
		}
		if !disabled {
			t.vim.Reset(d)
			continue
		}
		d.EndEditGroup()
		if t.vim.VisualMode {
			start, end := d.Selection()
			if d.Cursor < d.Anchor {
				start, end = end, start
			}
			d.SelectRange(start, end)
		}
		t.vim = editor.Vim{}
	}
	if m.editorDocument() != nil {
		m.ensureTextCursor()
	}
}

func (m *Model) quickVimCommand(query string) action {
	var label string
	var run func() tea.Cmd
	switch strings.TrimSpace(query) {
	case ":w", ":w!":
		label, run = "Save", m.save
	case ":vs", ":vsplit":
		label, run = "Split Right", func() tea.Cmd { return m.splitEditor(m.activeTab, false) }
	case ":sp", ":split":
		label, run = "Split Down", func() tea.Cmd { return m.splitEditor(m.activeTab, true) }
	case ":only", ":on":
		label, run = "Join All Editor Groups", func() tea.Cmd { m.joinGroups(); return nil }
	case ":q":
		label, run = "Close Editor", func() tea.Cmd { return m.vimQuit(false) }
	case ":q!":
		label, run = "Discard changes and close", func() tea.Cmd { return m.vimQuit(true) }
	case ":wq", ":wq!":
		label, run = "Save and close", func() tea.Cmd { return m.saveEditor(true) }
	default:
		return action{}
	}
	return action{label: m.tr(label), run: run}
}

func (m *Model) vimQuit(discard bool) tea.Cmd {
	t := m.activeEditorTab()
	if t == nil {
		return m.quit()
	}
	if !discard && t.dirty() && !m.sharedDocument(t.doc) {
		m.notice = m.tr("Unsaved changes. Use :wq to save or :q! to discard.")
		return nil
	}
	m.removeTabAt(m.activeTab)
	return m.finishClose()
}

func (m *Model) vimRegisterPending() bool {
	t := m.activeEditorTab()
	return t != nil && t.vim.RegisterPending()
}

func (m *Model) vimKey(k string) (bool, tea.Cmd) {
	t := &m.tabs[m.activeTab]
	v := &t.vim
	d := m.editorDocument()
	motion := m.wrappedScreenMotion()
	if motion != nil && v.MoveScreenLine(d, k, motion) {
		t.verticalGoal.cursor = d.Cursor
		m.ensureTextCursor()
		return true, nil
	}
	register := v.Register()
	if register == editor.ClipboardRegister && !v.CommandPending() && (k == "p" || k == "P") {
		return true, m.vimClipboardPut(d, k == "p", v.TakePutCount())
	}
	if !v.InsertMode && !v.CommandPending() && (k == "pgup" || k == "pgdown") {
		rows := pageDelta(k, m.contentHeight())
		if motion != nil {
			v.ScrollPage(d, rows, motion)
			t.verticalGoal.cursor = d.Cursor
			m.ensureTextCursor()
			return true, nil
		}
		before, _ := d.Position()
		v.MovePage(d, rows)
		if v.RegisterPending() {
			v.CancelPending()
		}
		m.moveAcrossFolds(before)
		m.ensureTextCursor()
		return true, nil
	}
	if k == "f" {
		if operator, ok := v.FlashOperator(); ok {
			m.startFlash(operator, register)
			return true, nil
		}
	}
	if !v.InsertMode && !v.VisualMode && (k == ":" || k == "/" || k == "n") && !v.CommandPending() {
		v.CancelPending()
		if k == ":" {
			return true, m.openQuickPicker(":")
		}
		if k == "/" {
			m.openFileFind()
			return true, nil
		}
		return true, m.findNext()
	}
	before, _ := d.Position()
	vertical := !v.InsertMode && !v.CommandPending() && (k == "j" || k == "k" || k == "up" || k == "down")
	v.HanDictionary = m.hanDictionary
	handled, value := v.Handle(d, k, m.vimRegister)
	if !handled {
		return false, nil
	}
	if vertical {
		m.moveAcrossFolds(before)
	}
	// A gj/gk prefix and numeric count keep the preceding screen column.
	if k != "g" && (len(k) != 1 || k[0] < '0' || k[0] > '9') {
		t.verticalGoal = editorVerticalGoal{}
	}
	m.ensureTextCursor()
	if action := v.TakeFoldAction(); action != "" && m.editing() {
		m.editorFold(action)
	}
	if k == "." {
		register = editor.UnnamedRegister
	}
	return true, m.storeVimRegister(value, register)
}

func (m *Model) storeVimRegister(value editor.VimRegisterValue, register editor.VimRegister) tea.Cmd {
	if value.Text == "" {
		return nil
	}
	m.vimRegister = value
	if register == editor.ClipboardRegister {
		return writeClipboard(value.Text, nil)
	}
	return nil
}

func (m *Model) vimClipboardPut(d *editor.View, after bool, count int) tea.Cmd {
	if !m.editableDocumentFocused(d) {
		return nil
	}
	v := &m.tabs[m.activeTab].vim
	visual, linewise := v.VisualMode, v.VisualLine
	return readClipboard(guardDocumentClipboard(d, func(m *Model, text string) tea.Cmd {
		v := &m.tabs[m.activeTab].vim
		if m.vimDisabled || m.leaderActive() || m.flash != nil || v.InsertMode || v.CommandPending() || v.RegisterPending() ||
			v.VisualMode != visual || v.VisualLine != linewise {
			return nil
		}
		// The system clipboard exposes plain text, so its line type is inferred here.
		v.Put(d, editor.VimRegisterValue{Text: text, Linewise: strings.HasSuffix(text, "\n")}, after, count)
		m.ensureTextCursor()
		return nil
	}))
}
