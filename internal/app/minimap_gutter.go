package app

import (
	"cmp"
	"strings"

	"github.com/foursmith/vl/internal/theme"
)

type minimapGutterKey struct {
	geometry                 minimapGeometry
	firstMark                *byte
	foreground, background   string
	added, modified, deleted string
}

type minimapGutterCache struct {
	key  minimapGutterKey
	rows []string
}

func (m *Model) minimapGutter(t *tab, geometry minimapGeometry) []string {
	marks := t.editorDiff.marksFor(t.doc.Document, len(t.doc.Lines()))
	key := minimapGutterKey{
		geometry: geometry, foreground: m.colors.Foreground,
		background: m.colors.MinimapBackground,
		added:      m.colors.GutterAdded, modified: m.colors.GutterModified, deleted: m.colors.GutterDeleted,
	}
	if len(marks) > 0 {
		// Editor diff publishes a new immutable slice for each result.
		key.firstMark = &marks[0]
	}
	cache := &t.minimap.gutter
	if cache.rows == nil || cache.key != key {
		cache.key = key
		cache.rows = renderMinimapGutter(t, key, marks)
	}
	return cache.rows
}

func renderMinimapGutter(t *tab, key minimapGutterKey, marks []byte) []string {
	// A compressed row can contain several changes. Deletion takes precedence,
	// then modification, then addition. Visit every mark, including rows the
	// minimap skips when sampling the code.
	const changeOrder = "+~-"
	layout := key.geometry.layout
	changes := make([]int, layout.height)
	for line, mark := range marks {
		priority := strings.IndexByte(changeOrder, mark) + 1
		if priority == 0 {
			continue
		}
		display := t.editorDisplayRow(line)
		y := int(int64(display) * int64(layout.height) / int64(layout.extent))
		changes[y] = max(changes[y], priority)
	}
	styles := [4]string{theme.Style(key.foreground, key.background).Render(" ")}
	for i, color := range [...]string{key.added, key.modified, key.deleted} {
		styles[i+1] = theme.Style(cmp.Or(color, key.foreground), key.background).Render("▎")
	}
	rows := make([]string, layout.height)
	for y, priority := range changes {
		rows[y] = styles[priority]
	}
	return rows
}
