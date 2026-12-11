package app

import "github.com/foursmith/vl/internal/ui"

func (m *Model) composeOverlay(base, popup []string, x, y int) []string {
	return ui.Overlay(base, popup, x, y, m.width, m.colors.Foreground, m.colors.Background)
}
