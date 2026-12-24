# VL 配置

## 编辑配置

按 `Ctrl+,` 打开 `~/.config/vl/vl.config.json`。配置支持 JSONC 注释和尾逗号。手动修改后，按 `Ctrl+S` 保存，再从命令面板执行**工作台：重新加载 VL**。

按 `Ctrl+P` 打开命令面板，输入「外观」即可选择颜色主题、切换侧边栏位置或显示和隐藏侧边栏。

自动换行默认关闭。在文本文件或文本 Diff 中，按 `Alt+Z` 或从命令面板运行**编辑器：切换自动换行**。文本文件、内联 Diff 和左右分栏 Diff 共用 `editor.wordWrap`。折行显示会保留文件里的原始换行。

终端启用颜色且编辑区达到 76 列时，右侧默认显示带语法高亮的缩略图。在命令面板执行**外观：选择代码缩略图样式…**，可选择**自动**、**点阵**或**关闭**。自动优先使用 Kitty 图形，否则用盲文字符绘制点阵。也可以在配置文件中将 `appearance.minimapStyle` 设为 `"dots"` 固定使用点阵，或将 `appearance.minimap` 设为 `false` 关闭缩略图。点击可跳转，拖动阴影区域可滚动。缩略图和编辑器左侧都为 `HEAD` 中已有的文件标记逐行改动，包括已暂存的改动。

## 自定义键位和输入法

- 在命令面板运行「首选项：切换 Vim 模式」，启用或关闭 [Vim 键位](VIM.md)。
- 参见[自定义工作台快捷键](KEYBINDINGS.md#目前支持以下快捷键自定义)，了解如何打开快捷键文件和修改键位。
- [开启中文分词](CHINESE-WORD-SEGMENTATION.md)，按中文词语移动光标和选词。
- [配置输入法自动切换](INPUT-METHOD.md)，在回到键盘导航时切换输入法。

## 预览和集成

- 文件图标和图片预览所需的工具见[可选依赖](INSTALL.md#可选依赖)。
- [Agent 上下文](AGENT-CONTEXT.md) · [Yazi 预览与打开](YAZI.md) · [Rex 工作区恢复](REX-RESUME.md) · [GitHub PR 审阅](GITHUB-PULL-REQUESTS.md)
