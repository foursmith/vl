# Use VL

[Install VL](INSTALL.md), then run this from a project directory.

```sh
vl .
```

Use `vl --icons=false .` if your terminal font lacks [file icons](INSTALL.md#optional-dependencies).

Press `Ctrl+P` to find actions, `F7` for actions on the current item, or `Ctrl+Q` to quit.

## Browse and search code

- **Preview files.** Press `Ctrl+1` for Explorer. Move with `j` and `k` to preview files in one tab, then press `Enter` to keep a file open. Use `Ctrl+R` to switch to a recent workspace.
- **Jump to a line.** Press `Ctrl+G` and type a name or path, such as `main.go:42:8`. Press `F4` in the picker to include ignored files.
- **Search your edits.** Press `Ctrl+F` to search the current file or `Ctrl+Shift+F` to search the workspace, including unsaved edits. Expand **Search Details** for file filters. [Find and Replace](KEYBINDINGS.md#find-and-replace)
- **Navigate long files.** Click the minimap to jump or drag its viewport to scroll. With a Markdown file open, press `o` from Explorer to focus the Outline, then select a heading and press `Enter`. [Minimap settings](CONFIGURATION.md#edit-settings) · [Outline keys](KEYBINDINGS.md#explorer)

## Review Git changes

Press `Ctrl+3` and select a changed file, then press `F2` to focus its diff. Use `[` or `]` to jump between hunks, `Enter` outside Visual mode to expand unchanged context, or `F7` to switch between inline and side-by-side views. [Diff editor keys](KEYBINDINGS.md#diff-editor)

### Stage part of a file

1. Open an unstaged diff and move to the first changed line you want to stage.
2. Press `V` in Vim mode and extend the selection with `j` or `k`, or drag to select lines with the mouse.
3. Press `s` to stage the selected changes. The rest of the file stays unstaged.

### Trace a file’s history

Select or open the file and run **Git: Show File History** from `Ctrl+P`. Move through the timeline to preview changes to that file, or press `Ctrl+4` to see commits for the whole repository.

### Review a pull request

In a workspace with a GitHub remote, press `Ctrl+5` and select a PR to browse its file diffs. [GitHub CLI setup](GITHUB-PULL-REQUESTS.md)

## Edit and preview files

- **Edit at a position.** Run `vl main.go:42:8`. Text files open in Vim Normal mode. Press `i` to type, `Esc` to return to Normal mode, and `Ctrl+S` to save. To turn off Vim keys, run **Preferences: Toggle Vim Mode** from `Ctrl+P`. [Editing keys](KEYBINDINGS.md#text-editing) · [Vim guide](VIM.md)
- **Navigate and edit with Vim.** Press `f` for [Flash](VIM.md#flash), `za` to toggle a [fold](VIM.md#folds), or `cs"'` to change surrounding double quotes to single quotes. [Surround](VIM.md#surround)
- **Preview images.** Open an image from Explorer. Press `+` or `-` to zoom, or `0` to fit. Markdown also displays inline images on supported terminals. [Image controls](KEYBINDINGS.md#image-preview) · [Optional dependencies](INSTALL.md#optional-dependencies)

## Connect other tools

### Send a selection to an Agent

Ask your agent about the file, selection, or diff you have open in VL. [Copy the installation prompt](AGENT-CONTEXT.md#install-the-skill)

### Preview files in Yazi

Preview highlighted code as you browse, then open the file in VL for a closer look. [Yazi setup](YAZI.md)

### Restore a workspace in Rex

Reopen the workbench in the same pane with its tabs and file positions after a Rex Server restart. [Rex setup](REX-RESUME.md)

## Customize VL

[Themes and layout](CONFIGURATION.md) · [Remap keys](KEYBINDINGS.md#shortcuts-you-can-currently-customize) · [Chinese word segmentation](CHINESE-WORD-SEGMENTATION.md) · [Automatic input method switching](INPUT-METHOD.md)
