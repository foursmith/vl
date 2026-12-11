//go:build vl_dev

package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/foursmith/vl/internal/app"
	"github.com/foursmith/vl/internal/theme"
)

const usage = `Usage: make components [ARGS="--theme ID --icons=false"]

Open the interactive terminal component gallery.
Use F8 to switch groups, F6 to browse samples, F3 to switch themes, and Esc to exit.
`

func main() {
	themeID := flag.String("theme", theme.DefaultDarkID, "")
	icons := flag.Bool("icons", true, "")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(os.Stderr, "The component gallery requires an interactive terminal")
		os.Exit(1)
	}
	selected, err := theme.Load(*themeID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Load theme:", err)
		os.Exit(2)
	}
	var options []tea.ProgramOption
	if os.Getenv("NO_COLOR") != "" {
		options = append(options, tea.WithColorProfile(colorprofile.ASCII))
	}
	if _, err := tea.NewProgram(app.NewComponentGallery(selected, *icons), options...).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Component gallery:", err)
		os.Exit(1)
	}
}
