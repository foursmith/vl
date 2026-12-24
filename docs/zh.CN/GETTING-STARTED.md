# 使用 VL

[安装 VL](INSTALL.md) 后，在项目目录下运行以下命令。

```sh
vl .
```

如果终端字体缺少[文件图标](INSTALL.md#可选依赖)，用 `vl --icons=false .` 显示纯文本图标。

按 `Ctrl+P` 查找操作，按 `F7` 查看当前项的菜单，按 `Ctrl+Q` 退出。

## 浏览和搜索代码

- **预览文件。** 按 `Ctrl+1` 打开资源管理器，用 `j`、`k` 移动，在同一个标签页里预览文件，按 `Enter` 保留当前文件。用 `Ctrl+R` 切换最近打开的工作区。
- **跳到指定行。** 按 `Ctrl+G` 输入文件名或路径，例如 `main.go:42:8`。在文件选择器里按 `F4` 可显示被忽略的文件。
- **搜索未保存的改动。** 用 `Ctrl+F` 查找当前文件，用 `Ctrl+Shift+F` 搜索整个工作区，包括未保存的内容。展开「搜索详情」可以筛选文件。[查找和替换](KEYBINDINGS.md#查找和替换)
- **浏览长文件。** 点击缩略图跳转，或拖动视口滚动。读 Markdown 时，在资源管理器里按 `o` 进入大纲，选中标题后按 `Enter` 跳转。[缩略图设置](CONFIGURATION.md#编辑配置) · [大纲快捷键](KEYBINDINGS.md#资源管理器)

## 审阅 Git 改动

按 `Ctrl+3`，选一个改动文件，再按 `F2` 把焦点移到 Diff。用 `[`、`]` 在改动块之间跳转，在可视模式之外按 `Enter` 展开未改动的上下文，或按 `F7` 切换内联和并排视图。[Diff 编辑器快捷键](KEYBINDINGS.md#diff-编辑器)

### 暂存文件里的几行改动

1. 打开未暂存的 Diff，移到要暂存的第一条改动行。
2. 用 Vim 键位时，按 `V` 再用 `j`、`k` 扩展选区，也可以用鼠标拖选。
3. 按 `s` 暂存选中的改动，其余改动仍留在未暂存区。

### 查看文件历史

选中或打开文件，按 `Ctrl+P` 运行「Git：查看文件历史」。在时间线里选中提交，可以预览该文件当时的改动。要看整个仓库的提交历史，按 `Ctrl+4`。

### 审阅 PR

在有 GitHub 远程地址的工作区按 `Ctrl+5`，选择 PR 后就能查看各文件的 Diff。[GitHub CLI 配置](GITHUB-PULL-REQUESTS.md)

## 编辑和预览文件

- **打开文件直接改。** 用 `vl main.go:42:8` 跳到指定行列。文本文件默认进入 Vim 普通模式，按 `i` 开始编辑，按 `Esc` 返回普通模式，按 `Ctrl+S` 保存。想关闭 Vim 键位，可以在 `Ctrl+P` 里运行「首选项：切换 Vim 模式」。[文字编辑快捷键](KEYBINDINGS.md#文字编辑) · [Vim 指南](VIM.md)
- **用 Vim 键位跳转和编辑。** 用 `f` 触发 [Flash](VIM.md#flash)，按 `za` 切换[折叠](VIM.md#折叠)，或用 `cs"'` 把外层双引号换成单引号。[Surround](VIM.md#surround)
- **查看图片。** 在资源管理器打开图片，用 `+`、`-` 缩放，按 `0` 适应窗口。支持图形协议的终端也可以内嵌显示 Markdown 图片。[图片预览操作](KEYBINDINGS.md#图片预览) · [可选依赖](INSTALL.md#可选依赖)

## 和其他工具一起用

### 把选区交给 Agent

直接问 Agent 你在 VL 中打开的文件、选区或 Diff。[复制安装提示词](AGENT-CONTEXT.md#安装-skill)

### 在 Yazi 中预览

浏览文件时预览带语法高亮的代码，也可以直接用 VL 打开文件。[Yazi 配置](YAZI.md)

### 用 Rex 恢复工作区

Rex Server 重启后，在原分屏恢复工作区、标签页和文件位置。[Rex 配置](REX-RESUME.md)

## 自定义 VL

[主题和界面布局](CONFIGURATION.md) · [修改快捷键](KEYBINDINGS.md#目前支持以下快捷键自定义) · [中文分词](CHINESE-WORD-SEGMENTATION.md) · [自动切换输入法](INPUT-METHOD.md)
