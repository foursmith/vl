//go:build vl_dev

package app

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/foursmith/vl/internal/editor"
	gitservice "github.com/foursmith/vl/internal/git"
	"github.com/foursmith/vl/internal/theme"
)

type gallerySample int

const (
	galleryPicker gallerySample = iota
	galleryMenu
	galleryDialog
	galleryTabs
	galleryStatus
	gallerySampleCount
)

type componentGallery struct {
	samples       [gallerySampleCount]*Model
	themes        []*theme.Theme
	themeIndex    int
	focus         gallerySample
	width, height int
	feedback      string
	statusMode    int
	group, story  int
	storyModel    *Model
}

// NewComponentGallery opens the workbench renderers on in-memory examples.
func NewComponentGallery(selected *theme.Theme, icons bool) tea.Model {
	g := &componentGallery{width: 80, height: 24, themes: []*theme.Theme{selected}}
	for _, id := range []string{theme.DefaultDarkID, theme.DefaultLightID} {
		if selected.ID != id {
			g.themes = append(g.themes, theme.Builtin(id))
		}
	}
	repo := &gitservice.Repository{Root: "."}
	for i := range g.samples {
		g.samples[i] = newModel(context.Background(), repo, icons, true)
		g.applyTheme(g.samples[i])
	}
	// This picker uses static commands so filtering and input stay local.
	picker := g.samples[galleryPicker]
	picker.input.Placeholder = "Search commands"
	picker.modal = "minimap"
	picker.palette = []action{
		{label: "Go to File", key: "Ctrl+G"},
		{label: "Find in Files", key: "Ctrl+2"},
		{label: "Toggle Word Wrap"},
		{label: "Open Recent Workspace", key: "Ctrl+R"},
	}
	picker.input.Focus()

	menu := g.samples[galleryMenu]
	menu.contextMenu = &contextMenu{x: 2, y: 1, actions: []action{
		{label: "Open", key: "Enter"},
		{label: "Rename", key: "F2"},
		{label: "Copy Path"},
		{label: "Restore", disabled: "Restore is unavailable for this file"},
	}}
	for i := range menu.contextMenu.actions {
		a := &menu.contextMenu.actions[i]
		a.run = g.report(a.label + " selected")
	}

	g.samples[galleryDialog].openConfirmation("Replace this match?", "1 match in main.go", g.report("Cancelled"),
		confirmationAction{label: "Replace", run: g.report("Replace confirmed")})

	tabs := g.samples[galleryTabs]
	tabs.editorOnly = false
	tabs.tabs = []tab{
		{doc: (&editor.Document{Path: "main.go"}).NewView()},
		{doc: (&editor.Document{Path: "lib.go"}).NewView(), preview: true},
		{doc: (&editor.Document{Path: "ui.go", Buffer: editor.Buffer{Text: "package ui"}}).NewView()},
	}
	tabs.activeTab = 0

	status := g.samples[galleryStatus]
	status.tabs = []tab{{doc: (&editor.Document{Path: "main.go"}).NewView()}}
	status.activeTab = 0
	g.resize()
	return g
}

func (g *componentGallery) Init() tea.Cmd { return nil }

func (g *componentGallery) report(text string) func() tea.Cmd {
	return func() tea.Cmd {
		g.feedback = text
		return nil
	}
}

func (g *componentGallery) applyTheme(m *Model) {
	selected := g.themes[g.themeIndex]
	m.colors, m.colorTheme = selected.Palette(), selected
	m.renderFrame = frameCache{}
	for i := range m.tabs {
		m.tabs[i].renderedRows = nil
	}
	m.styleInput()
}

func (g *componentGallery) cycleTheme() {
	g.themeIndex = (g.themeIndex + 1) % len(g.themes)
	for _, sample := range g.samples {
		g.applyTheme(sample)
	}
	m := g.storyModel
	if m == nil {
		return
	}
	g.applyTheme(m)
	if m.modal == "themes" {
		m.appearance.light = m.colorTheme.IsLight()
		m.input.Placeholder = m.themePickerTitle()
		m.refreshThemeChoices()
	}
	if g.group == galleryEditorGroup && g.currentStory().kind == "pathCompletion" && m.activeTab >= 0 {
		refreshGalleryPathCompletionTheme(m)
	}
}

func (g *componentGallery) resize() {
	if g.group != galleryOverviewGroup {
		g.resizeStory()
		return
	}
	for _, p := range g.panes() {
		m := g.samples[p.sample]
		m.width, m.height = p.width-2*p.inset(), p.height
		switch p.sample {
		case galleryPicker:
			// The sample area represents the body without the workbench status row.
			m.height++
			m.syncPicker()
		case galleryMenu:
			m.ensureContextMenu()
		case galleryTabs:
			m.ensureTabVisible()
		}
	}
}

func (g *componentGallery) focusSample(sample gallerySample) {
	if g.focus == sample {
		return
	}
	g.focus, g.feedback = sample, ""
	if g.focus == galleryPicker {
		g.samples[galleryPicker].input.Focus()
	} else {
		g.samples[galleryPicker].input.Blur()
	}
	g.resize()
}

func (g *componentGallery) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		g.width, g.height = msg.Width, msg.Height
		g.resize()
	case tea.ColorProfileMsg:
		for _, sample := range g.samples {
			sample.monochrome = msg.Profile <= colorprofile.ASCII
		}
		if g.storyModel != nil {
			g.storyModel.monochrome = msg.Profile <= colorprofile.ASCII
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "ctrl+c", "ctrl+q":
			for _, sample := range g.samples {
				sample.Close()
			}
			if g.storyModel != nil {
				g.storyModel.Close()
			}
			return g, tea.Quit
		case "f3":
			g.cycleTheme()
		case "f8":
			g.selectGroup((g.group + 1) % len(galleryGroups))
		case "shift+f8":
			g.selectGroup((g.group + len(galleryGroups) - 1) % len(galleryGroups))
		case "f6":
			g.moveSample(1)
		case "shift+f6":
			g.moveSample(-1)
		default:
			if g.group != galleryOverviewGroup {
				g.storyKey(msg)
			} else if g.fitsTerminal() {
				g.sampleKey(msg)
			}
		}
	case tea.PasteMsg:
		m := g.storyModel
		if g.group == galleryEditorGroup && g.currentStory().kind != "pathCompletion" {
			pasteGalleryFileFind(m, msg)
			break
		}
		if g.group == galleryOverviewGroup && g.focus == galleryPicker && g.fitsTerminal() {
			m = g.samples[galleryPicker]
		}
		if m != nil && m.input.Focused() {
			m.updateDialogInput(msg)
			g.feedback = ""
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			switch {
			case msg.Y == 1:
				g.clickGroup(msg.X)
			case g.group != galleryOverviewGroup:
				g.clickStory(msg)
			default:
				g.click(msg)
			}
		}
	case tea.MouseMotionMsg:
		if g.group == galleryOverviewGroup {
			g.hover(msg.X, msg.Y)
		}
	}
	return g, nil
}

func (g *componentGallery) sampleKey(msg tea.KeyPressMsg) {
	m, k := g.samples[g.focus], msg.String()
	switch g.focus {
	case galleryPicker, galleryMenu, galleryDialog:
		g.popupKey(m, msg)
	case galleryTabs:
		if k == "left" || k == "right" {
			step := 1
			if k == "left" {
				step = -1
			}
			m.activeTab = (m.activeTab + step + len(m.tabs)) % len(m.tabs)
			m.ensureTabVisible()
		}
	case galleryStatus:
		if k == "enter" {
			g.cycleStatus()
		}
	}
}

func (g *componentGallery) chooseMenu(m *Model) {
	menu := m.contextMenu
	m.runContextMenu()
	m.contextMenu = menu
	if m.notice != "" {
		g.feedback, m.notice = m.notice, ""
	}
}

func (g *componentGallery) cycleStatus() {
	m := g.samples[galleryStatus]
	g.statusMode = (g.statusMode + 1) % 4
	vim := &m.tabs[0].vim
	vim.InsertMode = g.statusMode == 1
	vim.VisualMode = g.statusMode >= 2
	vim.VisualLine = g.statusMode == 3
}

func (g *componentGallery) hover(x, y int) {
	for _, sample := range g.samples {
		sample.hoverX, sample.hoverY = -1, -1
	}
	for _, p := range g.panes() {
		x, y, ok := p.local(x, y)
		if ok {
			m := g.samples[p.sample]
			m.hoverX, m.hoverY = x-p.inset(), y
		}
	}
}

func (g *componentGallery) click(msg tea.MouseClickMsg) {
	for _, p := range g.panes() {
		x, y, ok := p.local(msg.X, msg.Y)
		if !ok {
			continue
		}
		g.focusSample(p.sample)
		m := g.samples[p.sample]
		switch p.sample {
		case galleryPicker, galleryMenu, galleryDialog:
			g.clickPopup(m, x, y)
		case galleryTabs:
			if slot, ok := m.tabSlotAt(x - p.inset()); y == 0 && ok {
				if slot.control == 0 {
					m.activeTab = slot.index
				} else {
					m.activeTab = (m.activeTab + slot.control + len(m.tabs)) % len(m.tabs)
					m.ensureTabVisible()
				}
			}
		case galleryStatus:
			if y >= 0 {
				g.cycleStatus()
			}
		}
		return
	}
}
