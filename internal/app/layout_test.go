package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	gitservice "github.com/foursmith/vl/internal/git"
)

func (m *Model) sidebarLines() []string {
	return m.renderSidebar(nil)
}

func (m *Model) mainLines() []string {
	if m.mainShowsSidebar() {
		return m.sidebarLinesWidth(m.mainWidth())
	}
	content := m.contentLines()
	if m.editorOnly {
		return content
	}
	return append([]string{m.tabBar(), m.contentToolbar()}, content...)
}

func TestNavigationShowsChangesAndOpenPullRequestCounts(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	for _, tc := range []struct {
		count int
		want  string
	}{{0, "    "}, {1, "1   "}, {99, "99  "}, {100, "99+ "}} {
		m.snapshot.Changes = make([]gitservice.Change, tc.count)
		m.openPullRequestCount = tc.count
		lines := m.sidebarLines()
		offset := m.sideX()
		if got := plain(lines[0])[offset+8 : offset+13]; got != "G   H" {
			t.Fatalf("changes count displaced the navigation icons: %q", got)
		}
		cells := uv.NewStyledString(lines[1]).Lines(ansi.GraphemeWidth)[0]
		for _, start := range []int{offset + 2*sidebarNavigationWidth, offset + 4*sidebarNavigationWidth} {
			if got := plain(lines[1])[start : start+sidebarNavigationWidth]; got != tc.want {
				t.Errorf("count %d at column %d rendered %q, want %q", tc.count, start, got, tc.want)
			}
			for x, ch := range tc.want {
				background := m.colors.Panel
				if ch != ' ' {
					background = m.colors.SidebarSelection(true)
				}
				if !sameColor(cells[start+x].Style.Bg, lipgloss.Color(background)) {
					t.Errorf("count %d: wrong background at column %d", tc.count, start+x)
				}
			}
		}
	}
}

func TestNavigationAndTabsShareCompactHeaderWithoutTitleBar(t *testing.T) {
	m := tabWorkspace(t, 1)
	m.openFile("file0.go")
	drain(t, m, m.refreshTree())
	lines := strings.Split(m.View().Content, "\n")
	first := ansi.Strip(lines[tabRow])
	if !strings.Contains(first, "E") || !strings.Contains(first, "file0.go") || strings.Contains(first, "Commands") {
		t.Fatalf("navigation and tabs are not aligned: %q", first)
	}
	sidebar := m.sidebarLines()
	for _, item := range m.navigation() {
		x := m.sideX() + item.x
		if strings.TrimRight(ansi.Strip(ansi.Cut(sidebar[0], x, x+item.width)), " ") != item.glyph {
			t.Fatalf("navigation icon %q did not start at column %d", item.glyph, x)
		}
	}
	if strings.TrimSpace(plain(sidebar[1])) != "" {
		t.Fatal("the second navigation row should be empty")
	}
	if len(lines) != m.height || m.bodyHeight() != m.height-1 {
		t.Fatal("title bar space was not reclaimed")
	}
	second := ansi.Strip(lines[tabRow+1])
	if !strings.Contains(second, "file0.go") || !strings.Contains(plain(m.sidebarLines()[headerHeight]), m.items[0].label) {
		t.Fatalf("file tree and breadcrumbs start at the wrong row: %q", second)
	}
	if !strings.Contains(ansi.Strip(lines[editorContentRow]), "package main") {
		t.Fatal("editor content starts at the wrong row")
	}
	m.click(tea.MouseClickMsg{X: m.mainX() + 7, Y: editorContentRow, Button: tea.MouseLeft})
	line, col := m.document().Position()
	if line != 0 || col != 0 {
		t.Fatalf("editor click offset: %d:%d", line, col)
	}
	for _, slot := range m.tabLayout() {
		if slot.control == 0 && slot.index == m.activeTab {
			m.click(tea.MouseClickMsg{X: m.mainX() + slot.x + slot.width - 3, Y: tabRow, Button: tea.MouseLeft})
			break
		}
	}
	if len(m.tabs) != 0 {
		t.Fatal("centered close button did not close tab")
	}
}

func TestPickerOutsideClickDismissesWithoutClickThrough(t *testing.T) {
	for _, point := range []struct{ x, y int }{{0, 0}, {23, 0}, {23, 23}, {119, 35}} {
		m := tabWorkspace(t, 0)
		m.openPalette()
		before := m.section
		_, cmd := m.Update(tea.MouseClickMsg{X: point.x, Y: point.y, Button: tea.MouseLeft})
		if m.modal != "" || m.input.Focused() || m.section != before || cmd != nil {
			t.Fatalf("click at %d,%d did not just dismiss picker", point.x, point.y)
		}
	}
	m := tabWorkspace(t, 0)
	executed := false
	m.openPalette()
	m.palette = []action{{label: "Run", run: func() tea.Cmd { executed = true; return nil }}}
	l := m.pickerLayout(m.filteredActions())
	m.Update(tea.MouseClickMsg{X: l.x + 2, Y: l.y + 3, Button: tea.MouseLeft})
	if !executed || m.modal != "" {
		t.Fatal("command click did not execute and dismiss")
	}
}

func TestPopupsShareTopAnchor(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	for _, tc := range []struct {
		size tea.WindowSizeMsg
		top  int
	}{
		{tea.WindowSizeMsg{Width: 100, Height: 30}, 3},
		{tea.WindowSizeMsg{Width: 70, Height: 11}, 2},
		{tea.WindowSizeMsg{Width: 30, Height: 8}, 0},
	} {
		m.Update(tc.size)
		assertPopup := func(x, y, width, height int) {
			t.Helper()
			if x != (tc.size.Width-width)/2 || y != tc.top || y+height > tc.size.Height-1 {
				t.Fatalf("%dx%d: %s frame at %d,%d (%dx%d) must be centered at row %d with status below", tc.size.Width, tc.size.Height, m.modal, x, y, width, height, tc.top)
			}
			lines := strings.Split(m.View().Content, "\n")
			top := plain(ansi.Cut(lines[y], x, x+width))
			bottom := plain(ansi.Cut(lines[y+height-1], x, x+width))
			if !strings.HasPrefix(top, "╭") || !strings.HasSuffix(top, "╮") || !strings.HasPrefix(bottom, "╰") || !strings.HasSuffix(bottom, "╯") {
				t.Fatalf("%dx%d: %s frame is not visible at the shared anchor: %q / %q", tc.size.Width, tc.size.Height, m.modal, top, bottom)
			}
		}

		m.openPalette()
		m.palette = []action{{label: "Sample alpha"}}
		for range 18 {
			m.palette = append(m.palette, action{label: "Sample beta"})
		}
		for _, filter := range []struct {
			query string
			count int
		}{{">", 19}, {">alpha", 1}, {">missing", 0}} {
			m.input.SetValue(filter.query)
			m.syncPicker()
			rows := m.filteredActions()
			if len(rows) != filter.count {
				t.Fatalf("expected %d picker results, got %d", filter.count, len(rows))
			}
			l := m.pickerLayout(rows)
			assertPopup(l.x, l.y, l.width, 4+max(1, l.count))
		}
		m.dismissDialog()

		m.prompt("newFile", "New File", "example.go")
		l := m.dialogLayout()
		assertPopup(l.x, l.y, l.width, len(l.content)+2)
		m.prompt("commit", "Commit staged changes", "Fix anchor")
		l = m.dialogLayout()
		assertPopup(l.x, l.y, l.width, len(l.content)+2)
		m.ask("Replace this match?", "Replace", func() tea.Cmd { return nil })
		l = m.dialogLayout()
		assertPopup(l.x, l.y, l.width, len(l.content)+2)
		m.dismissDialog()
	}
}

func TestDialogClicksDismissOnlyOutside(t *testing.T) {
	for _, kind := range []string{"renameEntry", "newFile", "newFolder", "pasteFile", "branch", "commit", "stash", "confirm"} {
		m := tabWorkspace(t, 0)
		confirmed := false
		title := "Dialog"
		if kind == "branch" {
			title = "New branch name · Based on release/stable · sample-project"
		}
		if kind == "confirm" {
			m.ask(title, "Confirm", func() tea.Cmd { confirmed = true; return nil })
		} else {
			m.prompt(kind, title, "")
		}
		layout := m.dialogLayout()
		view := m.View()
		top := plain(ansi.Cut(strings.Split(view.Content, "\n")[layout.y], layout.x, layout.x+layout.width))
		if !strings.HasPrefix(top, "╭") {
			t.Fatalf("%s dialog has no rounded frame", kind)
		}
		if kind != "confirm" && !m.gitInputDialog() {
			if len(layout.content) != 1 || !strings.HasPrefix(top, "╭─ "+title+" ─") || strings.TrimSpace(plain(layout.content[0])) != "" {
				t.Fatalf("%s must render the full title in the top border and a single input: %q", kind, top)
			}
			cells := uv.NewStyledString(layout.content[0]).Lines(ansi.GraphemeWidth)[0]
			for _, cell := range cells {
				if !sameColor(cell.Style.Bg, lipgloss.Color(m.colors.Panel)) {
					t.Fatalf("%s dialog input must share the frame background", kind)
				}
			}
		}
		m.Update(tea.MouseClickMsg{X: layout.x + 1, Y: layout.y + 1, Button: tea.MouseLeft})
		if m.modal != kind || confirmed {
			t.Fatalf("%s dialog was canceled or accepted by an inside click", kind)
		}
		_, cmd := m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
		if m.modal != "" || m.input.Focused() || confirmed || cmd != nil || len(m.confirmationActions) != 0 {
			t.Fatalf("%s dialog was not canceled by an outside click", kind)
		}
	}
	m := tabWorkspace(t, 1)
	m.openFile("file0.go")
	press(m, "x")
	doc := m.document()
	m.closeTab()
	layout := m.dialogLayout()
	m.Update(tea.MouseClickMsg{X: layout.x + 1, Y: layout.y + 1, Button: tea.MouseLeft})
	if !hasSaveConfirmation(m) || m.document() != doc || !doc.Dirty() {
		t.Fatal("clicking inside the save dialog changed its state")
	}
	m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if m.modal != "" || len(m.closeQueue) != 0 || m.document() != doc || !doc.Dirty() {
		t.Fatal("canceling dirty close lost unsaved document")
	}
}

func TestConfirmationFooterRendersPrimaryLastInCenteredRow(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 30, Height: 8}} {
		m.Update(size)
		for _, test := range []struct {
			labels      []string
			visualOrder []int
		}{
			{[]string{"Replace", "Cancel"}, []int{1, 0}},
			{[]string{"Save", "Don't Save", "Cancel"}, []int{1, 2, 0}},
		} {
			labels := test.labels
			if len(labels) == 2 {
				m.ask("Replace this match?", "Replace", func() tea.Cmd { return nil })
			} else {
				m.askSaveChanges("Save changes to important-file.go?", func(string) tea.Cmd { return nil })
			}
			l := m.dialogLayout()
			if want := min(76, size.Width-4); l.width != want {
				t.Fatalf("%dx%d: confirmation width = %d, want %d", size.Width, size.Height, l.width, want)
			}
			if len(l.buttons) != len(labels) || m.confirmationButton != 0 {
				t.Fatalf("%dx%d: unexpected button count or default focus for %v", size.Width, size.Height, labels)
			}
			cancel := l.buttons[len(l.buttons)-1]
			if l.y+cancel.y >= m.height-1 {
				t.Fatalf("%dx%d: footer is outside the terminal frame", size.Width, size.Height)
			}
			line := strings.Split(m.View().Content, "\n")[l.y+cancel.y]
			cells := uv.NewStyledString(line).Lines(ansi.GraphemeWidth)[0]
			selected := lipgloss.Color(m.colors.PopupSelection)
			if !sameColor(cells[l.x+l.buttons[0].x].Style.Bg, selected) || sameColor(cells[l.x+cancel.x].Style.Bg, selected) {
				t.Fatalf("%dx%d: the first action must still be highlighted when the dialog opens", size.Width, size.Height)
			}
			const gap = 3
			available := l.width - 2 - gap*(len(labels)-1)
			width := min(12, available/len(labels))
			x := 1 + (available-width*len(labels))/2
			for _, actionIndex := range test.visualOrder {
				button, label := l.buttons[actionIndex], labels[actionIndex]
				if button.y != cancel.y || button.x != x || button.width != width {
					t.Fatalf("%dx%d: %s is outside its centered slot: %+v", size.Width, size.Height, label, button)
				}
				got := strings.TrimSpace(plain(ansi.Cut(line, l.x+x, l.x+x+width)))
				if want := strings.TrimSpace(ansi.Truncate(label, width, "")); got != want {
					t.Fatalf("%dx%d: slot for %s shows %q, want %q", size.Width, size.Height, label, got, want)
				}
				x += width + gap
			}
		}
	}
}

func TestGitInputDialogsShareLayout(t *testing.T) {
	const target = "pkg/ui"
	const branchBase = "release/compatibility-2026.12"
	for _, tc := range []struct {
		name, kind, title, value, action string
		disabled                         bool
	}{
		{"branch", "branch", "New branch name · Based on " + branchBase, "feature/ui", "Create", false},
		{"commit", "commit", "Commit staged changes", "fix: align", "Commit", false},
		{"empty commit", "commit", "Commit staged changes", "", "Commit", true},
		{"stash", "stash", "Stash changes", "", "Stash", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tabWorkspace(t, 0)
			t.Cleanup(m.Close)
			m.snapshot.Branch = "main"
			m.snapshot.RepositoryStates = map[string]gitservice.Snapshot{target: {Branch: "topic"}}
			switch tc.kind {
			case "branch":
				m.promptCreateBranch(target, gitservice.Ref{Name: branchBase, OID: "53b4e59"})
				m.input.SetValue(tc.value)
			case "commit":
				m.snapshot.Changes = []gitservice.Change{{Repository: target, Path: target + "/main.go", Index: 'M', Worktree: ' '}}
				m.commitDrafts[target] = tc.value
				m.commitInRepository(target)
			case "stash":
				m.stashWithOptions(target, tc.title, "--include-untracked")
			}
			if m.modal != tc.kind {
				t.Fatalf("expected %s dialog, got %q", tc.kind, m.modal)
			}
			for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 30, Height: 10}, {Width: 30, Height: 8}} {
				m.Update(size)
				l := m.dialogLayout()
				wantWidth := min(size.Width-4, max(50, ansi.StringWidth(tc.title)+6))
				if l.width != wantWidth {
					t.Fatalf("%dx%d: dialog width = %d, want %d", size.Width, size.Height, l.width, wantWidth)
				}
				if len(l.content) != 5 || l.input.x != l.x+3 || l.input.y != l.y+3 || len(l.buttons) != 2 {
					t.Fatalf("%dx%d: input and buttons must fit a seven-row dialog: %+v", size.Width, size.Height, l)
				}
				view := m.View()
				lines := strings.Split(view.Content, "\n")
				if len(lines) != size.Height || l.y+6 >= size.Height-1 {
					t.Fatalf("%dx%d: dialog should fit above the status bar", size.Width, size.Height)
				}
				for _, line := range lines {
					if ansi.StringWidth(line) != size.Width {
						t.Fatalf("%dx%d: dialog changed the frame width", size.Width, size.Height)
					}
				}
				popupLine := func(i int) string {
					return plain(ansi.Cut(lines[l.y+i], l.x, l.x+l.width))
				}
				top := popupLine(0)
				if !strings.HasPrefix(top, "╭─ ") || size.Width >= 80 && !strings.Contains(top, tc.title) {
					t.Fatalf("%dx%d: title is missing from the top border: %q", size.Width, size.Height, top)
				}
				titleCells := uv.NewStyledString(lines[l.y]).Lines(ansi.GraphemeWidth)[0]
				if titleCells[l.x+3].Style.Attrs&uv.AttrBold == 0 {
					t.Fatalf("%dx%d: title must be bold", size.Width, size.Height)
				}
				if got := popupLine(1); !strings.HasPrefix(got, "│  "+target+" · topic") {
					t.Fatalf("%dx%d: wrong Git destination: %q", size.Width, size.Height, got)
				}
				blank := "│" + strings.Repeat(" ", l.width-2) + "│"
				for _, y := range []int{2, 4} {
					if got := popupLine(y); got != blank {
						t.Fatalf("%dx%d: expected a blank row around the input at row %d, got %q", size.Width, size.Height, y, got)
					}
				}
				if got := popupLine(6); !strings.HasPrefix(got, "╰") || !strings.HasSuffix(got, "╯") {
					t.Fatalf("%dx%d: bottom border is missing: %q", size.Width, size.Height, got)
				}
				value := tc.value
				if value == "" {
					value = m.input.Placeholder
				}
				input := lines[l.input.y]
				if got := plain(ansi.Cut(input, l.input.x, l.x+l.width-2)); !strings.HasPrefix(got, value) {
					t.Fatalf("%dx%d: input text is not aligned with the destination: %q", size.Width, size.Height, got)
				}
				inputCells := uv.NewStyledString(input).Lines(ansi.GraphemeWidth)[0]
				panel := lipgloss.Color(m.colors.Panel)
				for x, cell := range inputCells[l.x+1 : l.x+l.width-1] {
					if !sameColor(cell.Style.Bg, panel) {
						t.Fatalf("%dx%d: input cell %d must use the panel background", size.Width, size.Height, x+1)
					}
				}
				if view.Cursor == nil || view.Cursor.X != l.input.x+ansi.StringWidth(tc.value) || view.Cursor.Y != l.input.y {
					t.Fatalf("%dx%d: caret did not align with the input: %+v", size.Width, size.Height, view.Cursor)
				}
				for i, label := range []string{"Cancel", tc.action} {
					button := l.buttons[i]
					if button.y != 5 || button.x < 1 || button.x+button.width > l.width-1 {
						t.Fatalf("%dx%d: %s button is outside the body: %+v", size.Width, size.Height, label, button)
					}
					buttonText := plain(ansi.Cut(lines[l.y+button.y], l.x+button.x, l.x+button.x+button.width))
					if !strings.Contains(buttonText, label) {
						t.Fatalf("%dx%d: %s button hit box does not match %q", size.Width, size.Height, label, buttonText)
					}
				}
				cancel, submit := l.buttons[0], l.buttons[1]
				if cancel.x != l.input.x-l.x || cancel.x+cancel.width >= submit.x {
					t.Fatalf("%dx%d: Cancel must align with the input text without overlapping %s", size.Width, size.Height, tc.action)
				}
				if submit.x+submit.width != l.width-2 {
					t.Fatalf("%dx%d: submit button does not align with the input's right edge", size.Width, size.Height)
				}
				cells := uv.NewStyledString(lines[l.y+submit.y]).Lines(ansi.GraphemeWidth)[0]
				background := m.colors.PopupSelection
				if tc.disabled {
					background = m.colors.Panel
				}
				if !sameColor(cells[l.x+submit.x+1].Style.Bg, lipgloss.Color(background)) {
					t.Fatalf("%dx%d: %s submit button has the wrong disabled state", size.Width, size.Height, tc.kind)
				}
			}
		})
	}
}

func TestGitInputSecondaryTextIsSubduedInLightModern(t *testing.T) {
	m := tabWorkspace(t, 0)
	t.Cleanup(m.Close)
	m.setTestTheme("light_modern")
	const target = "pkg/ui"
	m.snapshot.RepositoryStates = map[string]gitservice.Snapshot{target: {Branch: "topic"}}
	m.promptCreateBranch(target, gitservice.Ref{})
	l := m.dialogLayout()
	lines := strings.Split(m.View().Content, "\n")
	destination := uv.NewStyledString(lines[l.input.y-2]).Lines(ansi.GraphemeWidth)[0]
	actions := uv.NewStyledString(lines[l.y+l.buttons[0].y]).Lines(ansi.GraphemeWidth)[0]
	repoX := l.input.x
	cancelX, submitX := l.x+l.buttons[0].x, l.x+l.buttons[1].x
	assertSubdued := func(label string, primary, secondary uv.Cell) {
		t.Helper()
		if primary.Style.Fg == nil || secondary.Style.Fg == nil || !sameColor(primary.Style.Bg, secondary.Style.Bg) {
			t.Fatalf("%s must use colored text on the same surface as its primary label", label)
		}
		pr, pg, pb, _ := primary.Style.Fg.RGBA()
		sr, sg, sb, _ := secondary.Style.Fg.RGBA()
		if sr <= pr || sg <= pg || sb <= pb {
			t.Errorf("%s must be lighter than its primary label in Light Modern", label)
		}
	}
	assertSubdued("branch", destination[repoX], destination[repoX+ansi.StringWidth(target+" · ")])
	assertSubdued("Esc hint", actions[cancelX], actions[cancelX+ansi.StringWidth("Cancel ")])
	assertSubdued("disabled Create", actions[cancelX], actions[submitX+1])
}

func TestGitInputKeyboardSubmission(t *testing.T) {
	for _, kind := range []string{"branch", "commit", "stash"} {
		t.Run(kind, func(t *testing.T) {
			m := tabWorkspace(t, 0)
			t.Cleanup(m.Close)
			m.prompt(kind, "Git action", "  ")
			if kind == "stash" {
				if cmd := press(m, "enter"); cmd == nil || m.modal != "" || !m.busy {
					t.Fatal("empty stash message should allow keyboard submission")
				}
				return
			}
			if cmd := press(m, "enter"); cmd != nil || m.modal != kind || !m.input.Focused() || m.busy {
				t.Fatalf("blank %s input should keep focus without submitting", kind)
			}
			press(m, "esc")
			if m.modal != "" || m.input.Focused() {
				t.Fatalf("Escape did not dismiss the %s dialog", kind)
			}
		})
	}
}

func TestCommitDialogButtonsKeepDraftAndAlignCaret(t *testing.T) {
	m := tabWorkspace(t, 0)
	defer m.Close()
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	m.prompt("commit", "Commit staged changes", "")
	l := m.dialogLayout()
	clickButton := func(index int) tea.Cmd {
		button := l.buttons[index]
		_, cmd := m.Update(tea.MouseClickMsg{X: l.x + button.x, Y: l.y + button.y, Button: tea.MouseLeft})
		return cmd
	}
	if cmd := clickButton(1); cmd != nil || m.modal != "commit" || !m.input.Focused() {
		t.Fatal("empty Commit should keep the dialog open")
	}
	const prefix, suffix = "修正", "布局"
	textX := l.input.x
	m.Update(tea.PasteMsg{Content: suffix})
	m.Update(tea.MouseClickMsg{X: textX, Y: l.input.y, Button: tea.MouseLeft})
	m.Update(tea.PasteMsg{Content: prefix})
	for _, y := range []int{l.input.y - 1, l.input.y + 1} {
		_, cmd := m.Update(tea.MouseClickMsg{X: textX, Y: y, Button: tea.MouseLeft})
		if cmd != nil || m.modal != "commit" || !m.input.Focused() {
			t.Fatalf("clicking the blank row at %d changed the dialog", y)
		}
	}
	view := m.View()
	if view.Cursor == nil || view.Cursor.X != textX+ansi.StringWidth(prefix) || view.Cursor.Y != l.input.y {
		t.Fatalf("caret did not align with the input: %+v", view.Cursor)
	}
	clickButton(0)
	if m.modal != "" || m.commitDrafts[""] != prefix+suffix {
		t.Fatal("Cancel did not preserve the commit draft")
	}
}
