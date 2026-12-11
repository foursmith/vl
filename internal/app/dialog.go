package app

import (
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/foursmith/vl/internal/editor"
	"github.com/foursmith/vl/internal/theme"
	"github.com/foursmith/vl/internal/ui"
)

type dialogLayout struct {
	x, y, width, top, maxTop, page int
	title                          string
	content                        []string
	buttons                        []dialogButton
	input                          inputArea
}

type dialogButton struct{ x, y, width int }

type confirmationAction struct {
	label    string
	shortcut key.Binding
	run      func() tea.Cmd
}

func (m *Model) confirmationDialog() bool {
	return m.modal == "confirm" && len(m.confirmationActions) > 0
}

func (m *Model) showDialog(kind, title string) {
	if kind != "quick" {
		m.clearQuickFilePicker()
	}
	if kind != "githubPublish" {
		m.githubPublish = nil
	}
	m.cancelLeader()
	m.resizingSidebar = false
	m.modal, m.modalTitle = kind, title
	m.dialogTop = 0
}

func (m *Model) openConfirmation(title, detail string, cancel func() tea.Cmd, actions ...confirmationAction) {
	m.showDialog("confirm", title)
	m.confirmationDetail = detail
	m.confirmationButton = 0
	m.confirmationActions = append(actions, confirmationAction{label: m.tr("Cancel"), shortcut: dismissKey, run: cancel})
	m.input.Blur()
}

func (m *Model) dismissDialog() {
	m.clearQuickFilePicker()
	m.confirmationActions = nil
	m.githubPublish = nil
	m.renamePath = ""
	m.modal = ""
	m.input.Blur()
}

func (m *Model) ask(title, label string, run func() tea.Cmd) tea.Cmd {
	cancel := func() tea.Cmd {
		m.dismissDialog()
		return nil
	}
	m.openConfirmation(title, "", cancel, confirmationAction{label: label, run: func() tea.Cmd {
		m.dismissDialog()
		return run()
	}})
	return nil
}

func (m *Model) askSaveChanges(title string, choose func(string) tea.Cmd) {
	cancel := func() tea.Cmd { return choose("cancel") }
	m.openConfirmation(title, m.tr("Unsaved changes will be lost."), cancel,
		confirmationAction{label: m.tr("Save"), shortcut: dialogKeys.Save, run: func() tea.Cmd { return choose("save") }},
		confirmationAction{label: m.tr("Don't Save"), shortcut: dialogKeys.Discard, run: func() tea.Cmd { return choose("discard") }},
	)
}

func (m *Model) saveDialogDocument(d *editor.Document) bool {
	if m.busy {
		m.confirmationDetail = m.tr("Wait for the current Git operation before saving")
		m.dialogTop = 0
		return false
	}
	if err := m.saveDocument(d); err != nil {
		m.confirmationDetail = m.tr("Failed to save %s: %s", filepath.Base(d.Path), m.tr(err.Error()))
		m.dialogTop = 0
		return false
	}
	return true
}

func (m *Model) confirmLeavingWorkspace(title string, leave func() tea.Cmd) tea.Cmd {
	m.askSaveChanges(title, func(choice string) tea.Cmd {
		if choice == "cancel" {
			m.dismissDialog()
			return nil
		}
		if m.busy {
			m.confirmationDetail = m.tr("Wait for the current operation to finish")
			m.dialogTop = 0
			return nil
		}
		if choice == "save" {
			for _, t := range m.tabs {
				if t.dirty() && !m.saveDialogDocument(t.doc) {
					return nil
				}
			}
		}
		m.dismissDialog()
		return leave()
	})
	return nil
}

func (m *Model) gitInputDialog() bool {
	return m.modal == "branch" || m.modal == "commit" || m.modal == "stash"
}

func (m *Model) gitInputSubmitDisabled() bool {
	return (m.modal == "branch" || m.modal == "commit") && strings.TrimSpace(m.input.Value()) == ""
}

// Use a shared top edge and reserve room for taller dialogs on short terminals.
func (m *Model) modalTop() int { return min(3, max(0, m.bodyHeight()-8)) }

func (m *Model) activateConfirmation(index int) tea.Cmd {
	m.confirmationButton = index
	return m.confirmationActions[index].run()
}

func (m *Model) updateConfirmation(k string) tea.Cmd {
	count := len(m.confirmationActions)
	switch {
	case matchesShortcut(k, navigationKeys.Right), matchesShortcut(k, searchKeys.NextField):
		m.confirmationButton = (m.confirmationButton + 1) % count
		return nil
	case matchesShortcut(k, navigationKeys.Left), matchesShortcut(k, searchKeys.PreviousField):
		m.confirmationButton = (m.confirmationButton + count - 1) % count
		return nil
	case matchesShortcut(k, dialogKeys.Accept):
		return m.activateConfirmation(m.confirmationButton)
	}
	for i, action := range m.confirmationActions {
		if matchesShortcut(k, action.shortcut) {
			return m.activateConfirmation(i)
		}
	}

	l := m.confirmationLayout()
	top := l.top
	delta := pageDelta(k, l.page)
	switch {
	case matchesShortcut(k, navigationKeys.Up):
		top--
	case matchesShortcut(k, navigationKeys.Down):
		top++
	case delta != 0:
		top += delta
	case matchesShortcut(k, pickerKeys.First):
		top = 0
	case matchesShortcut(k, pickerKeys.Last):
		top = l.maxTop
	}
	m.dialogTop = min(max(0, top), l.maxTop)
	return nil
}

func (m *Model) clickModal(msg tea.MouseClickMsg) tea.Cmd {
	if m.isPicker() {
		return m.clickPicker(msg)
	}
	l := m.dialogLayout()
	if msg.Button == tea.MouseLeft {
		if l.input.width > 0 && msg.X < l.x+l.width-1 {
			m.clickInput(&m.input, l.input, msg.X, msg.Y)
		}
		for i, button := range l.buttons {
			x, y := l.x+button.x, l.y+button.y
			if msg.Y != y || msg.X < x || msg.X >= x+button.width {
				continue
			}
			if m.confirmationDialog() {
				return m.activateConfirmation(i)
			}
			if i == 1 {
				return m.updateModal(tea.KeyPressMsg{Code: tea.KeyEnter})
			}
			return m.updateModal(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
	}
	if msg.X >= l.x && msg.X < l.x+l.width && msg.Y >= l.y && msg.Y < l.y+len(l.content)+2 {
		return nil
	}
	return m.updateModal(tea.KeyPressMsg{Code: tea.KeyEscape})
}

// Rendering and button hit testing share the same wrapped, height-bounded layout.
func (m *Model) dialogLayout() dialogLayout {
	if m.confirmationDialog() {
		return m.confirmationLayout()
	}
	if m.gitInputDialog() {
		return m.gitInputLayout()
	}

	label := safe(m.modalTitle)
	w := max(8, min(m.width-4, 76, max(44, ansi.StringWidth(label)+6)))
	x, y := (m.width-w)/2, m.modalTop()
	input := inputArea{x: x + 3, y: y + 1, width: w - 7}
	bg := m.colors.Panel
	title := theme.TextStyle(m.colors.PopupForeground, bg).Render(label)
	content := row("  "+m.inputView(m.input, input), w-2, m.colors.InputForeground, bg)
	return dialogLayout{width: w, x: x, y: y, title: title, content: []string{content}, input: input}
}

func (m *Model) gitInputLayout() dialogLayout {
	target, submit := m.stashRepository, m.tr("Stash")
	switch m.modal {
	case "branch":
		target, submit = m.branchRepository, m.tr("Create")
	case "commit":
		target, submit = m.commitRepository, m.tr("Commit")
	}
	popup := m.colors.Panel
	secondary := m.colors.Muted
	if m.colorTheme.Type == "vs" || m.colorTheme.Type == "vs-dark" {
		secondary = theme.WithOpacity(m.colors.PopupForeground, .67)
	}
	muted := theme.TextStyle(secondary, popup)
	destination := theme.TextStyle(m.colors.PopupForeground, popup).Render(safe(m.repositoryName(target)))
	if branch := m.repositoryBranch(target); branch != "" {
		destination += muted.Render(" · " + safe(branch))
	}
	label := safe(m.modalTitle)
	w := max(8, min(m.width-4, 76, max(50, ansi.StringWidth(label)+6, ansi.StringWidth(destination)+6)))
	l := dialogLayout{
		width: w,
		x:     (m.width - w) / 2,
		y:     m.modalTop(),
		title: theme.TextStyle(m.colors.PopupForeground, popup).Bold(true).Render(label),
	}
	inner := w - 2
	const textInset = 2 // From the inside of the frame to the title's text column.
	const buttonInset = textInset - 1
	paint := func(text, fg string) string { return row(text, inner, fg, popup) }
	subtitle := ansi.Truncate(destination, max(0, inner-2*textInset), "…")
	inset := strings.Repeat(" ", textInset)
	blank := paint("", m.colors.PopupForeground)
	l.content = []string{paint(inset+subtitle, m.colors.PopupForeground), blank}
	inputRow := len(l.content) + 1
	input := m.input
	inputWidth := max(1, inner-2*textInset-1)
	l.input = inputArea{x: l.x + 1 + textInset, y: l.y + inputRow, width: inputWidth}
	input.styles.text = theme.TextStyle(m.colors.InputForeground, popup)
	l.content = append(l.content, paint(inset+m.inputView(input, l.input), m.colors.InputForeground), blank)
	cancel := m.tr("Cancel")
	cancelLabel, submitLabel := cancel+muted.Render(" Esc"), " "+submit+" ↵ "
	cancelWidth, submitWidth := ansi.StringWidth(cancelLabel), ansi.StringWidth(submitLabel)
	gap := max(1, inner-buttonInset-textInset-cancelWidth-submitWidth)
	fg, bg := m.colors.PopupSelectionForeground, m.colors.PopupSelection
	disabled := m.gitInputSubmitDisabled()
	if disabled {
		fg, bg = secondary, popup
	}
	button := theme.TextStyle(fg, bg).Bold(!disabled).Underline(m.monochrome && !disabled).Render(submitLabel)
	buttonRow := len(l.content) + 1
	l.content = append(l.content, paint(inset+cancelLabel+strings.Repeat(" ", gap)+button, m.colors.PopupForeground))
	l.buttons = []dialogButton{
		{x: 1 + textInset, y: buttonRow, width: cancelWidth},
		{x: 1 + textInset + cancelWidth + gap, y: buttonRow, width: submitWidth},
	}
	return l
}

func (m *Model) confirmationLayout() dialogLayout {
	title, detail := safe(m.modalTitle), safe(m.confirmationDetail)
	w := max(6, min(76, m.width-4))
	l := dialogLayout{width: w, x: (m.width - w) / 2, y: m.modalTop()}
	center := func(text, fg string) string {
		text = ansi.Truncate(text, w-4, "…")
		padding := max(0, (w-2-ansi.StringWidth(text))/2)
		return row(strings.Repeat(" ", padding)+text, w-2, theme.Readable(fg, m.colors.Panel), m.colors.Panel)
	}
	var message []string
	for i, text := range []string{title, detail} {
		if text == "" {
			continue
		}
		fg := m.colors.Foreground
		if i == 1 {
			fg = m.colors.Muted
		}
		for _, line := range strings.Split(ansi.Hardwrap(text, max(1, w-6), true), "\n") {
			message = append(message, center(line, fg))
		}
	}
	// Reserve space for the buttons; long targets remain scrollable.
	padding := 1
	if m.height < 10 {
		padding = 0
	}
	l.page = max(1, m.bodyHeight()-l.y-4-2*padding)
	if len(message) > l.page {
		l.page = max(1, l.page-1)
	}
	l.maxTop = max(0, len(message)-l.page)
	l.top = min(max(0, m.dialogTop), l.maxTop)
	blank := row("", w-2, m.colors.Foreground, m.colors.Panel)
	for range padding {
		l.content = append(l.content, blank)
	}
	l.content = append(l.content, message[l.top:min(len(message), l.top+l.page)]...)
	if l.maxTop > 0 {
		l.content = append(l.content, center(m.tr("↑/↓ Scroll"), m.colors.Muted))
	}
	l.content = append(l.content, blank)
	labels := make([]string, len(m.confirmationActions))
	for i, action := range m.confirmationActions {
		labels[i] = action.label
	}
	buttons := ui.ButtonGroup{Width: w - 2, Selected: m.confirmationButton, Palette: m.colors, Monochrome: m.monochrome}
	buttonRow, slots := buttons.Render(labels)
	for _, slot := range slots {
		l.buttons = append(l.buttons, dialogButton{x: 1 + slot.X, y: 1 + len(l.content), width: slot.Width})
	}
	l.content = append(l.content, buttonRow)
	for range padding {
		l.content = append(l.content, blank)
	}
	return l
}
