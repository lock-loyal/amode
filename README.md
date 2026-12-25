# amode

[![Release](https://img.shields.io/github/v/release/lock-loyal/amode)](https://github.com/lock-loyal/amode/releases)
[![License](https://img.shields.io/badge/license-MITNC--1.0-blue)](LICENSE)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Linux-lightgrey)](#安装)

[安装](#安装) · [快速开始](#快速开始) · [模式库](#模式库) · [常用命令](#常用命令) · [常见问题](#常见问题)

把现有项目里配好的提示词、技能与 MCP 配置保存为模式，在任意项目一条命令写入，`pi` 与 `codex` 直接加载。`amode` 是面向终端开发者的 AI Agent 场景模式切换器。

## 安装

```bash
curl -fsSL https://raw.githubusercontent.com/lock-loyal/amode/main/install.sh | sh
amode version
```

更新时再次执行同一安装命令。卸载时删除安装目录中的 `amode` 与 `~/.amode/`。

## 快速开始

```bash
cd ~/my-main-project
amode init coding --from .        # 已生成模式 coding
cd ~/new-project
amode apply coding                # 已绑定 coding
pi                                # 或 codex
amode status                      # 模式、提示词、技能、MCP、状态：一致
amode clean                       # 已解绑 coding
```

`--from` 读取项目的 `AGENTS.md`、`.agents/skills/`、`.pi/mcp.json` 与 `.codex/config.toml`。空模式用 `amode init <模式名>` 创建。切换模式执行 `amode apply <新模式名>`。

## 模式库

```text
~/.amode/modes/coding/
├── MODE.md            # 提示词
├── skills/            # 技能
└── mcp.json           # MCP 配置，可选
```

模式目录可直接编辑，修改在下次 `amode apply` 时生效。`amode clean` 撤回写入并恢复项目原状态。

## 常用命令

```bash
amode add skills owner/repo      # 从 GitHub / GitLab 仓库安装技能
amode add mcp ctx --url <URL>    # 添加 MCP，或 -- <命令>... 或 --from <文件>
amode remove                     # 卸载技能
amode del coding                 # 删除模式
amode info coding                # 查看模式的提示词、技能与 MCP
amode list                       # 列出模式
```

`add skills`、`add mcp`、`remove` 修改模式库后在交互终端多选绑定项目并重新写入，`del` 多选清理绑定项目。

## 常见问题

**如何切换工作场景？** 执行 `amode apply <新模式名>`，旧模式的写入被替换。

**如何覆盖项目已有的同名技能或 MCP？** 加 `--force`。覆盖前自动备份原内容，`clean` 时还原。

**如何让多个项目同步模式更新？** 在 `add skills`、`add mcp`、`remove` 的终端多选里选中绑定项目，或到各项目重新执行 `amode apply <模式名>`。

## 许可证

[MITNC-1.0](LICENSE)（MIT + No Claude，SPDX `LicenseRef-MITNC-1.0`）。
