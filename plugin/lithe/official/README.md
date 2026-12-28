# Lithe 默认内置集成

MarkStack 的 ZIP 可以作为 Lithe Desktop 的 `defaultBundled` 插件随发行包内置。Lithe 的发行构建会把官方目录中的插件 ZIP 嵌入桌面程序，首次启动时按 bundled 规则安装到插件目录。

`cmd/dev-sign-plugin` 只产生临时开发签名。本目录不包含发行方私钥和正式签名。正式发行必须由 Lithe 的发布流程使用官方 publisher key 对解压后的包目录生成 `lithe-plugin-signature.json`，然后重新打 ZIP，并把归档 SHA-256、内容树摘要和公钥写入 bundled index。

推荐集成方式是把本目录中的 catalog entry 合并到 Lithe 的 `module/official-plugins.json`，把 `localArchive` 指向由 `scripts/prepare-lithe-default-plugin.py` 生成、完成 publisher 签名后的目标平台 ZIP。脚本输出会附带 `SIGNING-REQUIRED.txt`，未完成签名前不能发布。
