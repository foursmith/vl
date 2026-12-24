# Configure VL

## Edit settings

Press `Ctrl+,` to open `~/.config/vl/vl.config.json`. It accepts JSONC comments and trailing commas. After making a manual edit, save with `Ctrl+S`, then run **Workbench: Reload VL** from the command palette.

For visual settings, press `Ctrl+P` and choose **Appearance: Select Color Theme…**, **Appearance: Toggle Sidebar Position**, or **Appearance: Toggle Sidebar Visibility**.

Word wrap is off by default. In a text file or diff, press `Alt+Z` or run **Editor: Toggle Word Wrap** from the command palette. The shared `editor.wordWrap` setting also applies to both inline and side-by-side diffs. Wrapped lines keep their original line breaks in the file.

The syntax-colored minimap appears on the right in color terminals when the editor area is at least 76 columns wide. Run **Appearance: Select Minimap Style…** from the command palette to choose **Automatic**, **Dots**, or **Off**. Automatic uses Kitty graphics when available and Braille dots otherwise. To edit the configuration directly, set `appearance.minimapStyle` to `"dots"` for dots or `appearance.minimap` to `false` to hide the minimap. Click to jump or drag the shaded viewport to scroll. The minimap and editor gutter mark line changes, including staged edits, in files that exist in `HEAD`.

## Customize keys and input

- Run **Preferences: Toggle Vim Mode** from the command palette to enable or disable [Vim keybindings](VIM.md).
- See [how to remap workbench shortcuts](KEYBINDINGS.md#shortcuts-you-can-currently-customize) for the keyboard shortcuts file and configuration example.
- [Enable Chinese word segmentation](CHINESE-WORD-SEGMENTATION.md) for motions and selection.
- [Set up automatic input method switching](INPUT-METHOD.md) for keyboard navigation.

## Add previews and integrations

- See [optional dependencies](INSTALL.md#optional-dependencies) for file icons and image previews.
- [Agent context](AGENT-CONTEXT.md) · [Yazi previews and openers](YAZI.md) · [Rex workspace restore](REX-RESUME.md) · [GitHub pull requests](GITHUB-PULL-REQUESTS.md)
