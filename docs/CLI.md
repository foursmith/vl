# Command line

## Open a workspace or file

| Command | What it does |
| --- | --- |
| `vl` | Reopen the most recent workspace that still exists. Run `vl .` if there is no recent workspace. |
| `vl .` | Open the current directory as a workspace. |
| `vl path/to/project` | Open another directory as a workspace. |
| `vl path/to/file` | Open a single file in the editor. |
| `vl path/to/file:42:8` | Open a file at line 42, column 8. Line and column numbers start at 1, and the column is optional. |

Put options before the path. Quote paths containing spaces, such as `vl "my project"`. Put `--` before a path that matches a subcommand name, as in `vl -- skill`.

## Startup options

| Option | What it does |
| --- | --- |
| `-h`, `--help` | Show command-line help. |
| `-v`, `--version` | Print the version. |
| `--lang en`, `--lang zh-CN` | Set and save the interface language. VL uses English until you choose a language. |
| `--icons=false` | Use plain-text icons when you haven’t selected a Nerd Font. |
| `--theme ID` | Start with a bundled or previously imported theme, such as `dark_modern` or `light_modern`. |

## Read editor context

Open your workspace with `vl .`. Run `vl context --json` from another terminal in the same workspace to retrieve the active view, cursor, selected text, and tabs. The selection comes from the editor buffer and includes unsaved text. Selections over 16 KiB are truncated and marked with `truncated: true`.

The command selects the deepest open workspace containing your current directory. Use `vl context --workspace /path/to/project --json` to select a specific workspace. When the same workspace is open in multiple vl instances, the command reads the one you interacted with most recently.

Diff positions give the source file line and side, `base` or `target`. Coordinates start at 1, and a selection ends just after its last character. File paths are relative to the workspace when possible.

### Use context in an agent

Run `vl skill` to print the `vl-context` skill. [Agent installation prompt](AGENT-CONTEXT.md#install-the-skill)

## Resume a workspace in Rex

Set up a Rex resume rule to reopen a VL workspace in the same pane after a server restart. [Rex setup](REX-RESUME.md)

## Print a file preview

`vl preview` prints the file to standard output. To print lines 41 through 60 with their original line numbers, run the following from this repository’s root.

```sh
vl preview --skip 40 --lines 20 --line-numbers cmd/vl/main.go
```

Place preview options after `preview` and before the file path.

| Option | What it does |
| --- | --- |
| `-h`, `--help` | Show preview help. |
| `--skip N` | Skip the first `N` lines. Defaults to `0`. |
| `--lines N` | Print up to `N` source lines. The default, `0`, prints through the end of the file. |
| `--width N` | Limit the output to `N` columns, including line numbers. Defaults to `0` for unlimited width. |
| `--wrap` | Wrap long lines at the specified width. Requires `--width` of at least `2`. |
| `--line-numbers` | Show original source line numbers. |
| `--tab-size N` | Set the tab width for formatted output. Accepts `1` through `32` and defaults to `4`. |
| `--color MODE` | Use `auto` (the default), `always`, or `never`. Use `always` to keep ANSI colors in a pipe. |
| `--theme ID` | Use a syntax theme when color is enabled. Defaults to the saved theme for the current appearance. |

To override a file’s syntax, click the language in the editor’s status bar or run **Editor: Change Syntax Highlighting…**. VL saves the choice per file and uses it for `vl preview`.
