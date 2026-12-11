package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestMonochromeSelectionRemainsVisibleWithoutColor(t *testing.T) {
	m := tabWorkspace(t, 2)
	defer m.Close()
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	m.openPalette()
	before := plain(m.View().Content)
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	after := plain(m.View().Content)
	if before == after || !strings.Contains(after, "> ") {
		t.Fatal("command selection is invisible without colors")
	}
	// The marker occupies existing padding; result hit testing stays aligned.
	l := m.pickerLayout(m.filteredActions())
	if !strings.HasPrefix(strings.Split(after, "\n")[l.y+4][l.x:], "│>") {
		t.Fatal("marker did not follow the selected command")
	}
	press(m, "esc")
	side := explorerWorkspace(t)
	defer side.Close()
	side.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	side.selected = 0
	before = plain(side.View().Content)
	side.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if before == plain(side.View().Content) {
		t.Fatal("sidebar selection is invisible without colors")
	}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if m.monochrome {
		t.Fatal("color capability change did not restore normal presentation")
	}
}

func TestConfirmationLongUnicodeTargetCanBeReadBeforeConfirming(t *testing.T) {
	m := tabWorkspace(t, 0)
	defer m.Close()
	title := "Delete untracked file " + strings.Repeat("目录👨‍👩‍👧‍👦/", 30) + "重要文件.txt?"
	for _, size := range [][2]int{{120, 36}, {60, 20}, {30, 8}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		confirmed := false
		m.ask(title, "Confirm", func() tea.Cmd { confirmed = true; return nil })
		m.confirmationDetail = "This file cannot be recovered by Git."
		var seen strings.Builder
		readLines := 0
		for {
			l := m.dialogLayout()
			if l.y != min(3, max(0, m.bodyHeight()-8)) || l.y+len(l.content)+2 > m.bodyHeight() {
				t.Fatalf("scrolling at %v moved the confirmation or hid the status row", size)
			}
			frame := strings.Split(m.View().Content, "\n")
			if len(frame) != size[1] {
				t.Fatal("dialog escaped terminal height")
			}
			for _, line := range frame {
				if ansi.StringWidth(line) != size[0] {
					t.Fatal("wrapped Unicode dialog escaped terminal width")
				}
			}
			padding := 0
			if m.height >= 10 {
				padding = 1
			}
			for i, line := range l.content[padding:min(padding+l.page, len(l.content))] {
				if l.top+i >= readLines {
					seen.WriteString(strings.TrimSpace(plain(line)))
					readLines++
				}
			}
			if !strings.Contains(plain(strings.Join(l.content, "\n")), "Cancel") {
				t.Fatal("scrolling hid the cancel button")
			}
			if l.top == l.maxTop {
				break
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		}
		if !strings.Contains(strings.ReplaceAll(seen.String(), " ", ""), strings.ReplaceAll(title, " ", "")) || !strings.Contains(strings.ReplaceAll(seen.String(), " ", ""), "cannotberecovered") {
			t.Fatalf("scrolling at %v did not expose the complete target and warning: %q", size, seen.String())
		}
		if confirmed {
			t.Fatal("reading confirmation performed the destructive action")
		}
		press(m, "esc")
		if confirmed || m.modal != "" {
			t.Fatal("confirmation could not be canceled after scrolling")
		}
	}
}

func TestWrappedUnsavedDialogButtonsMatchTheirVisiblePosition(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	m.openFile("file0.go")
	press(m, "x")
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	m.closeTab()
	m.modalTitle = "Save changes to a/very/long/目录/important-file.go?"
	l := m.dialogLayout()
	if !strings.Contains(plain(l.content[len(l.content)-1]), "Cancel") {
		t.Fatal("narrow dialog clipped an action")
	}
	button := l.buttons[2]
	line := strings.Split(m.View().Content, "\n")[l.y+button.y]
	buttonText := plain(ansi.Cut(line, l.x+button.x, l.x+button.x+button.width))
	label := strings.Index(buttonText, "Cancel")
	if label < 0 {
		t.Fatal("narrow dialog Cancel button is outside its hit area")
	}
	m.clickModal(tea.MouseClickMsg{X: l.x + button.x + ansi.StringWidth(buttonText[:label]), Y: l.y + button.y, Button: tea.MouseLeft})
	if m.modal != "" || m.document() == nil || !m.document().Dirty() {
		t.Fatal("visible cancel button discarded or closed the document")
	}
	m.closeTab()
	m.modalTitle = "Save changes to a/very/long/目录/important-file.go?"
	l = m.dialogLayout()
	button = l.buttons[1]
	m.clickModal(tea.MouseClickMsg{X: l.x + button.x, Y: l.y + button.y, Button: tea.MouseLeft})
	if m.modal != "" || len(m.tabs) != 0 {
		t.Fatal("visible discard button did not close the dirty document")
	}
}

func TestConfirmationButtonsNavigateAndPreserveCloseChoices(t *testing.T) {
	m := tabWorkspace(t, 1)
	defer m.Close()
	confirmed := false
	m.ask("Continue?", "Confirm", func() tea.Cmd { confirmed = true; return nil })
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	press(m, "enter")
	if confirmed || m.modal != "" {
		t.Fatal("confirmation cancel button did not cancel")
	}
	m.ask("Continue?", "Confirm", func() tea.Cmd { confirmed = true; return nil })
	press(m, "enter")
	if !confirmed || m.modal != "" {
		t.Fatal("confirmation button did not run action")
	}
	for i := range 2 {
		confirmed = false
		m.ask("Delete file file.txt?", "Delete", func() tea.Cmd { confirmed = true; return nil })
		l := m.dialogLayout()
		button := l.buttons[i]
		m.clickModal(tea.MouseClickMsg{X: l.x + button.x, Y: l.y + button.y, Button: tea.MouseLeft})
		if confirmed != (i == 0) || m.modal != "" {
			t.Fatal("confirmation button hit target differs from rendered position")
		}
	}
	m.openFile("file0.go")
	m.document().Insert("unsaved")
	m.closeTab()
	l := m.dialogLayout()
	cancel := l.buttons[2]
	cancelX := l.x + cancel.x
	line := strings.Split(m.View().Content, "\n")[l.y+cancel.y]
	cancelText := plain(ansi.Cut(line, cancelX, cancelX+cancel.width))
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	for _, tc := range []struct {
		key  rune
		want int
	}{{tea.KeyRight, 1}, {tea.KeyTab, 2}, {tea.KeyRight, 0}, {tea.KeyLeft, 2}} {
		m.Update(tea.KeyPressMsg{Code: tc.key})
		if m.confirmationButton != tc.want {
			t.Fatalf("confirmation navigation with %v selected %d, want %d", tc.key, m.confirmationButton, tc.want)
		}
	}
	line = strings.Split(m.View().Content, "\n")[l.y+cancel.y]
	want := strings.TrimSpace(ansi.Truncate("> "+strings.TrimSpace(cancelText), cancel.width, ""))
	if got := strings.TrimSpace(plain(ansi.Cut(line, cancelX, cancelX+cancel.width))); got != want {
		t.Fatalf("monochrome Cancel slot shows %q, want %q", got, want)
	}
	press(m, "enter")
	if m.modal != "" || m.document() == nil || !m.document().Dirty() {
		t.Fatal("close cancel did not preserve document")
	}
	m.closeTab()
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	press(m, "enter")
	if m.modal != "" || len(m.tabs) != 0 {
		t.Fatal("close discard button did not discard")
	}
}
