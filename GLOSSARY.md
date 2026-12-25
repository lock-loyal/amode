# amode

amode 是面向终端开发者的 AI Agent 场景模式切换器：按目录绑定模式，`amode apply` 把模式内容写入项目目录，由 pi、codex 等 agent 原生加载。

## Language

**Mode**:
按工作场景打包的一组提示词、技能与 MCP 配置，是 amode 切换的基本单位；在模式库中就是一个目录，目录名即模式名。
_Avoid_: 场景、配置包

**Mode Library**:
`~/.amode/modes/` 下的 **Mode** 集合，唯一真源；`amode apply` 写入时读取。
_Avoid_: 配置仓库、全局配置

**Binding**:
目录与 **Mode** 的关联记录，存于全局 `~/.amode/bindings.json`，只按当前工作目录精确查询，不继承父目录；作为全局记账，项目实际生效的写入状态以 **Manifest** 为准。
_Avoid_: 投影

**Project Write**:
把 **Mode** 内容写入项目目录的动作与结果：`AGENTS.md` 末尾的标记块、`.agents/skills/<技能名>/`，以及 `.pi/mcp.json` 与 `.codex/config.toml` 中的 MCP 条目；直接运行 pi 或 codex 即生效，无需经 amode 启动。简称「写入」。
_Avoid_: 注入、投影

**Manifest**:
`~/.amode/projects/<项目绝对路径>/manifest.json` 上记录 **Project Write** 状态的清单：模式名、写入的技能、写入的 MCP 条目及其内容 hash；`apply` 的差异计算、`clean` 的还原、`status` 的不一致检测以该清单为本地真源，不依赖模式库与 **Binding**。简称「写入清单」。
_Avoid_: 状态文件、锁文件

**External Entry**:
项目自有技能或 MCP 条目与 **Mode** 内容一致时在 **Manifest** 中登记的条目（`origin` 为 `external`）；所有权归项目，`clean` 时保留。简称「外部一致条目」。
_Avoid_: 借用条目

**MCP**:
模式目录下 `mcp.json` 中声明的 MCP 服务器配置；统一 JSON 模型，服务器条目由可移植字段与可选的 Pi/Codex 专属对象组成；`amode apply` 按 Pi 与 Codex 原生格式写入项目文件。
_Avoid_: 插件配置、MCP 服务

**Skill Source**:
`owner/repo` 形式或 `http(s)://github.com/...`、`http(s)://gitlab.com/...` 形式的仓库地址，`amode add skills` 从中拉取技能；一个来源可含多个技能，技能在仓库内的位置不固定。
_Avoid_: 技能市场、注册表、源

**Install**:
把 **Skill Source** 中的技能复制进目标模式的 `skills/<技能名>/` 的动作；安装结果与手工放置的技能同构，写入项目时不区分两者。
_Avoid_: 同步、部署、挂载

**Uninstall**:
删除模式内 `skills/<技能名>/` 目录的动作，是 **Install** 的逆操作；模式内的 `skills/` 目录保留。
_Avoid_: 移除、删除技能

**Group**:
技能在 **Skill Source** 中的分类，取技能的父目录名，仓库根直属归「其他」。
_Avoid_: 分类、类别、标签

## 约定

- 许可证采用 MITNC-1.0（SPDX `LicenseRef-MITNC-1.0`），见仓库根 `LICENSE`。
- 不提供 Anthropic / Claude 兼容、引入与使用。
