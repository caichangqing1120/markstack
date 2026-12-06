# MarkStack 墨栈 — Bilingual Release Guide

使用 Go 1.26 与 Viva 构建的原生编辑器，同时面向 Chinese & English long-form writers。

- [x] 支持 UTF-8 BOM 与 Windows `CRLF`
- [x] 支持 `[[双链]]` 与 `![[笔记#章节]]` 嵌入
- [ ] 待完成：真机输入法回归清单

<details>
<summary>展开查看 HTML 融合表格</summary>

<table>
<tr><th>Platform</th><th>Watcher</th></tr>
<tr><td>macOS</td><td>kqueue + scan</td></tr>
<tr><td>Linux</td><td>inotify</td></tr>
<tr><td>Windows</td><td>ReadDirectoryChangesW</td></tr>
</table>

</details>
