# amode 工具链 v3 规格

## 范围

amode 的模式由「提示词与技能」扩展为「提示词、技能与 MCP 配置」。模式库支持可选 `mcp.json`；`apply` 将模式 MCP 按 Pi 与 Codex 原生格式写入项目，`clean` 按条目备份还原，`status` 检出不一致；新增 `amode add mcp`，原 `amode add` 改为 `amode add skills` 并支持完整仓库地址；`amode init <模式名> --from <项目路径>` 从已有项目生成模式；统一选择器标题与详情文案；采用 MITNC-1.0 并移除 Claude/Anthropic 兼容面。

## 许可证与 Claude 兼容

- 仓库根提供 MITNC-1.0 `LICENSE`，保留原文条款，仅将版权行写为 `Copyright (c) 2026 fangfan`，保留 SPDX 标识符 `LicenseRef-MITNC-1.0`。
- Go 源文件不添加逐文件 SPDX 头。`make dist` 每个平台压缩包内附带 `LICENSE`。
- 技能分组不再读取 `.claude-plugin/marketplace.json` 或任何插件清单：路径含 `/` 的技能取父目录名并标题化分组，仓库根直属技能归「其他」；活跃代码与测试不出现 `.claude-plugin`、manifest、marketplace 字样。
- 项目不提供 Anthropic / Claude 兼容：不读取、不扫描、不提示 `.claude/`、`.claude-plugin/`、`CLAUDE.md`、`.mcp.json`。删除本地 `.claude/` 目录，`.gitignore` 保留 `.claude/` 忽略行。
- 生效文档（`GLOSSARY.md`、`docs/product/PRD-v1.0.md`、`README.md`）写明 MITNC-1.0、不提供 Claude 兼容以及 MCP 能力；历史版本与历史记录文档不改。

## CLI 命令面与分发

- 命令分发以完整命令串为键：先匹配两段命令，再回退单段命令；解析返回命令串与剩余参数。后续子命令只新增映射。
- `amode add` 改为 `amode add skills`，不保留旧别名；`add` 仅作为命令组前缀。`amode add`、`amode add <owner/repo>` 与缺少位置参数的 `amode add skills` 均向 stderr 打印完整 usage 并退出 1。
- 与 `add skills` 对应的文件、类型与函数按 skills 语义命名；共享 helper（技能/模式项转换、选择索引调度、TTY 判定、spinner 接缝等）保持原名。
- usage 关键形式：`amode add skills <owner/repo|仓库URL> [--skill <技能名>...] [-m <模式名>...] [--force]`、`amode add mcp <名称> (--url <URL> | -- <命令> [参数...]) ...`、`amode add mcp --from <文件> ...`、`amode init <模式名> [--from <项目路径>] [--force]`。
- 空选择或取消时不写文件、退出码 0；`add skills`/`remove` 空选择输出 `未选择任何 skill`；`add mcp` 输出 `已取消` / `未选择任何 mcp` / `未选择任何模式`。

## 仓库地址规则

- 接受的技能来源：`owner/repo`，以及 `http://` 或 `https://` 开头且 host 为 `github.com` 或 `gitlab.com`（大小写不敏感）的完整仓库地址；GitHub 要求至少 `owner/repo` 两段路径，GitLab 允许两段以上嵌套 group。
- 拒绝其他 host、SSH 地址、本地路径、空路径、`.`/`..` 路径段、空白与控制字符、百分号编码（含 `%`）、`-` 开头、userinfo、query 与 fragment。
- 完整地址先去首尾空白（含换行、制表），再去尾部 `/` 与 `.git`，保持输入协议重新拼为 `<scheme>://<host>/<path>.git`；`owner/repo` 同样去尾部 `/` 与 `.git` 后映射到 `https://github.com/<owner/repo>.git`，但不对首尾空白做 trim。首尾空白去除后地址内部的空白与控制字符一律拒绝。
- 展示名（spinner、选择器外框与错误信息）使用用户输入原文；非法来源报错为 `来源 %q 不受支持，只接受 owner/repo 或 http(s)://github.com/...、http(s)://gitlab.com/... 地址`。
- 私有仓库认证依赖本机 git 凭证助手；`GIT_TERMINAL_PROMPT=0` 保持不变。

## 选择器标题与文案

- 选择接口接受选项：外框标题、列表标题、场景单位；零值分别回退 `条目选择器`、`条目列表`、`条目`。
- 外框标题格式 `<标题> (已选 N)`，列表标题格式 `<标题> (位置)`；标题过长时截断标题本体并保留计数后缀与 `…`；退化单列布局不显示标题。
- 详情框标题固定 `详情预览`；条目详情显示 `Description`；组行详情为 `选择 <组名> 下的 N 个 <单位>`；Select All 详情为 `选择或清空全部 N 个 <单位>`。
- 单位按场景使用英文 `skill` / `mcp` 以及中文 `模式` / `项目`；选择器标题与详情不使用中文「技能」。不设 MCP 服务器选择器。

| 场景 | 外框标题 | 列表标题 | 单位 |
| --- | --- | --- | --- |
| `add skills` 选择技能 | 仓库参数原文 | `请选择需要的 skill` | `skill` |
| `add skills` 选择模式 | `skill 安装到模式库` | `请选择需要安装到的模式` | `模式` |
| `remove` 选择模式 | `skill 卸载` | `请选择需要卸载 skill 的模式` | `模式` |
| `remove` 选择技能 | `skill 删除` | `请选择需要删除的 skill` | `skill` |
| `del` 清理项目 | `模式删除` | `请选择需要清理的项目` | `项目` |
| 项目同步（`add`/`remove` 后） | `skill 同步到项目` | `请选择需要同步的项目` | `项目` |
| `add mcp` 选择模式 | `mcp 安装到模式库` | `请选择需要安装到的模式` | `模式` |

## 模式内 MCP 存储

- 模式目录顶层白名单为 `MODE.md`、`skills/` 与可选 `mcp.json`；`mcp.json` 缺失表示无 MCP，`{"mcpServers":{}}` 合法，`init` 不主动创建。
- `mcp.json` 必须是普通文件（符号链接按非普通文件拒绝）与合法 JSON，对象不得含重复键；顶层仅允许 `mcpServers` 对象。
- 服务器支持可移植字段 `command`、`args`、`env`、`cwd`、`url`、`headers`、`enabled`，可选 `pi`、`codex` 对象承载后端专属字段；`pi`/`codex` 不得包含可移植字段。服务器与顶层未知字段判非法。
- 服务器名匹配 `[A-Za-z0-9_][A-Za-z0-9_-]*`（首字符不得为 `-`）；`-` 与 `_` 归一后不得重名。每个条目必须且只能有 `command` 或 `url` 之一。
- 字段类型严格校验：`command`/`cwd`/`url` 为字符串，`args` 为字符串数组，`env`/`headers` 为字符串映射，`enabled` 为布尔，`pi`/`codex` 为对象；未知字段判非法。
- 解析失败返回内容非法错误，带文件名与原因；`amode info` 与 `amode status` 共用模式展示：原有三行后追加 `MCP：<字典序名称列表>`（以 `, ` 连接）或 `MCP：无`。

## amode add mcp

- 两种互斥形态：
  - 单条：`amode add mcp <名称> (--url <URL> | -- <命令> [参数...]) [--header KEY=VALUE]... [--env KEY=VALUE]... [--cwd <目录>] [-m <模式名>]... [--force]`
  - 批量：`amode add mcp --from <文件> [--server <名称>...] [-m <模式名>]... [--force]`
- 单条：名称必须为唯一非空位置参数；`--url` 与 `-- <命令>` 必须且只能给一个；`--env`/`--cwd` 仅 stdio，`--header` 仅 HTTP；`--url` 只校验非空字符串，不校验 URL 协议与格式。重复单值 flag（`--url`/`--cwd`/`--from`）报用法错误，重复 `--env`/`--header` 键报错，`--env`/`--header` 值必须为 `KEY=VALUE`。写入模式时 `enabled` 为 `true`，stdio 写 `command`/`args`/`env`/`cwd`，HTTP 写 `url`/`headers`。
- 批量：`--from` 与单条位置参数、`--url`、`--` 命令、`--header`/`--env`/`--cwd` 互斥；读取顶层仅含 `mcpServers` 的统一 JSON，含 `$schema`/`autoEnableCodemode` 等额外顶层键按模式规则拒绝，不读取 Codex TOML。来源按模式 `mcp.json` 规则整份校验；空文件、空 `mcpServers`、非法内容报错且不写模式；`--server` 可重复，缺省导入全部，未知名称报错。
- 模式选择：`-m` 可重复；缺省时 TTY 多选模式（文案见选择器表），非 TTY 报错提示缺 `-m`；无模式时给出空模式库提示。
- 合并：逐服务器写入各目标模式 `mcp.json`；目标模式目录不存在返回未找到错误且不创建；目标 `mcp.json` 不存在则创建，保留同文件其他服务器并统一格式。同名（精确同名或 `-`/`_` 归一后同名）默认跳过，输出 `跳过 <名称> 到 <模式>（已存在，--force 覆盖）`；`--force` 只覆盖该条目，归一重名时用新拼写替换旧条目并保留其他条目；新写入输出 `已添加 <名称> 到 <模式>`；全部跳过退出码 0。
- 写入前完成来源、目标模式、冲突与合并后整体校验；逐模式临时文件加 rename 原子写，任一步失败回滚已写文件并退出 1；不引入 `.amode-*` 临时目录。完成后执行项目同步。

## MCP 写入项目

- 模式含非空 MCP 服务器时，`apply` 同时写入 `.pi/mcp.json` 与 `.codex/config.toml`（不存在时创建目录与文件）；模式无 MCP 时不创建、不修改这两个文件，也不读取它们。重写保留其他键、其他服务器、其他表与注释。
- 字段转译：

| 统一字段 | Pi `.pi/mcp.json` | Codex `.codex/config.toml` |
| --- | --- | --- |
| `command`/`args`/`cwd`/`url` | 原样 | 原样 |
| `env` 字面量 | `env` | `env` |
| `env` 整值 `${VAR}` | `env` 原样 | `env_vars`（键名必须与 `VAR` 相同） |
| `headers` 字面量 | `headers` | `http_headers` |
| `headers` 整值 `${VAR}` | `headers` 原样 | `env_http_headers` |
| `enabled` | `enabled` | `enabled` |
| `pi` 对象 | 合并进 Pi 条目 | 不写 |
| `codex` 对象 | 不写 | 合并进 `[mcp_servers.<name>]` 表 |

- `env`/`headers` 仅支持字面量与整值 `${VAR}`；amode 不展开引用、不保存密钥。Codex 无法表达的引用（`env` 键名与变量名不同、文本内嵌 `${VAR}`、`!` 开头命令替换）在预检阶段报错，不静默降级。`codex` 专属对象中的数值无法以 int64 精确表示时预检报错。
- 依赖 `github.com/pelletier/go-toml/v2` 解析 Codex TOML。Pi 文件保留未知顶层键与未托管服务器条目内的未知字段；被 amode 管理的条目按模式渲染整体替换（不合并条目内额外字段，`--force` 覆盖前备份原条目）；重写后统一 2 空格缩进、顶层键字典序并带尾换行。
- Codex 只改写 `[mcp_servers.<name>]` 及其子表；拒绝根级 `mcp_servers = {...}`、`mcp_servers.foo = {...}`、`[mcp_servers]` 表内条目定义与 `[[mcp_servers.foo]]` 数组表写法，允许服务器表/子表内合法点号键（改写该表时规范化为子表）；修改后重新解析校验。两项目文件若已存在但不是合法 JSON/TOML 或非普通文件，预检报错且不覆盖。
- 冲突按服务器名判定：与项目自有条目语义一致时登记为 `external` 并保留项目内容；不一致时默认拒绝整个 `apply`、列出冲突且不写任何文件。`--force` 覆盖并在首次覆盖时把原条目备份到 `<状态目录>/mcp-backups/<pi|codex>/<名称>`（原本该端无条目时写 `null`）；备份根目录独立于技能备份 `backups/`，权限 0600。
- 预检阶段完成模式与冲突校验、文件解析、转译、备份存在性检查；任一校验或转译失败整体退出 1。写入阶段用临时文件加 rename 原子写，失败沿用写入回滚机制回滚全部文件与新建目录/备份；写入清单最后写入。模式移除 `forced` 条目而备份缺失或损坏时，保留项目条目与清单条目并输出 `Kept`，不删除仍存在的另一份备份。
- `.pi/mcp.json`、`.codex/config.toml` 被 git 跟踪时输出警告但不修改 git 配置；首次 `apply` 的 `.gitignore` 建议不包含 MCP 文件。新建项目 MCP 文件默认权限 0644。
- `apply` 动作输出：`已写入 MCP <名称>`、`已覆盖 MCP <名称>（原内容备份到 <路径>）`、`已删除 MCP <名称>`、`已还原 MCP <名称>`；保留项输出 `保留 mcp/<名称>：<原因>`。

## MCP 生命周期

- `Manifest` 增加 `mcp,omitempty` 条目列表，旧清单无该字段时兼容；每条记录 `name`、`piHash`、`codexHash` 与 `origin`（`written`/`forced`/`external`），两个 hash 为服务器在对应项目文件中渲染条目的规范化摘要。清单校验增加名称合法性、去重、归一不重名与来源枚举。
- `created` 路径白名单加入 `.pi`、`.pi/mcp.json`、`.codex`、`.codex/config.toml`。
- `Inspect` 对非 `external` 条目比对项目条目与清单 hash：缺失记 `DiffRemoved`，不一致记 `DiffModified`；项目文件无法解析时标记修改并追加 `mcp：配置文件无法解析`（差异汇总与技能名为 `mcp` 的条目命名空间分离）。模式侧按写入规则渲染后与清单 hash 比对：新增、变更、删除或转译失败记 `DiffStale` 并标记过期；`external` 跳过。逐项差异名称使用 `mcp/<名称>` 前缀。
- `clean` 对 `written` 从两文件删除条目；条目被手改且无 `--force` 时保留并提示 `内容已被修改，--force 删除`。对 `forced` 按 `mcp-backups/<pi|codex>/<名称>` 逐端还原原始条目（`null` 表示原本无条目则删除），保留用户后续其他改动；目标被手改且无 `--force` 保留并提示 `还原目标已被修改，备份留在 <路径>，--force 覆盖还原`。备份缺失或损坏、还原后与项目已有条目归一重名时保留提示并保留清单条目与备份，不写文件（`--force` 不绕过）。`external` 保留并移出清单。
- `clean` 遇到项目 MCP 配置不可解析时保留全部非 `external` MCP 条目、不修改 MCP 文件，其他资源继续清理；回收 amode 创建且无用户内容的空 MCP 文件（空对象或仅空 `mcpServers`、Codex 仅空白），预存在文件保留；`.pi`、`.codex` 空目录按现有空目录回收机制清理；不可读或仍被保留的 MCP 路径跳过回收，不阻断其他清理。回收后从清单 `created` 剔除对应路径（`AGENTS.md` 同理）。清单空判定加入 MCP 列表为空；状态目录清理同步回收空的 `mcp-backups/` 目录。
- `syncProjects` 复用项目同步流程，模式 MCP 新增/变更/删除自动联动；`remove` 只操作技能，对 MCP 幂等；`del` 项目清理复用清理流程，确认提示与技能计数不变；非 TTY 绑定项目列表提示不变。

## amode init --from

- `amode init <模式名> --from <项目路径>`，模式名与 `--from` 顺序任意；未知 flag、缺值、重复 `--from`、多余位置参数、`--force` 无 `--from` 均走 usage 并退出 1；`init -- <模式名>` 保持旧行为。不带 `--from` 时保持原空模式创建与 `已创建模式 <模式名>` 输出；`--force` 仅在带 `--from` 时有效。进入读取项目前先校验模式名合法。
- 提示词只读项目根 `AGENTS.md`：含 amode 标记块 `<!-- amode:begin mode=<模式名> -->` 至 `<!-- amode:end -->` 时取唯一块内文本，否则取整份；标记块异常按块解析规则报错，不回退整份。缺失或去空白后为空不算有效提示词，此时 `MODE.md` 写为空文件。不读 `.pi/APPEND_SYSTEM.md`。
- 技能只读项目 `.agents/skills/` 子树，复用发现与复制规则（落地名取 frontmatter `name`，缺失取目录名；`metadata.json`、`.git`、`__pycache__`、`__pypackages__` 不复制；沿用符号链接解引用规则），导入全部含 `SKILL.md` 的技能，落地名按技能名规则校验且重复报错。不读 `.pi/skills/`、项目根 `skills/` 或其他目录。
- 不读取、不扫描、不提示 `.claude/`、`.claude-plugin/`、`CLAUDE.md`、`.mcp.json`；不读取全局 MCP 配置。
- MCP 只读项目 `.pi/mcp.json` 与 `.codex/config.toml`，文件缺失跳过；文件存在但非法 JSON/TOML、非普通文件或被拒写法时报错并中止生成，不创建模式。两文件都无服务器条目不写 `mcp.json`。
- Pi 反译：可移植字段原样保留；其余 Pi 专属字段收入 `pi` 对象；顶层 `$schema`、`autoEnableCodemode` 不导入；无 `command` 与 `url` 的仅覆盖条目跳过并逐行输出 `跳过仅覆盖的 Pi MCP 条目 <名称>`。
- Codex 反译：`command`/`args`/`cwd`/`url`/`enabled` 原样；`env` 字面量保留；`env_vars` 映射为 `env[KEY] = "${KEY}"`；`http_headers` 映射为 `headers`；`env_http_headers` 映射为 `headers[X] = "${VAR}"`；其余专属字段收入 `codex` 对象；只认 `[mcp_servers.<name>]` 表，内联、点号或数组表写法报错，其他表不导入。`env`/`env_vars`、`headers`/`env_http_headers` 同键冲突报错；TOML 中无法无损转为 JSON 的值（如日期时间、NaN/Inf）报错。仅覆盖恒定视为空配置，与 Pi 同名有效条目并存时报错。
- 多后端同名服务器按名称取并集；仅单后端存在时直接导入并保留该后端专属对象；同名合并可移植字段（一侧缺失取另一侧），字段值不同、传输方式不同或合并后违反校验视为冲突并整体报错，不静默覆盖；合并后按 `-`/`_` 归一检查不重名。
- 导入结果按模式 `mcp.json` 规则校验，并预检可被 `apply` 渲染：Codex 无法表达的引用（键名与变量名不同、文本内嵌 `${VAR}`、`!` 命令替换）及非法变量名等导入阶段即整体报错，不生成无法 `apply` 的模式。
- 提示词（去空白非空）、技能、MCP 至少一项有效，否则报错退出 1 且不创建模式目录；缺少提示词或技能时仍生成完整模式结构（空 `MODE.md`、保留 `skills/`、目录格式合法）；导入技能与 MCP 写入按校验规则，`mcp.json` 仅在导入到至少一个服务器时以临时文件加 rename 原子写生成。
- 目标模式已存在默认报错 `模式 <模式名> 已存在` 并退出 1，不创建或修改目录。`--force` 在模式库同级临时目录生成完整模式，成功后原子替换现有模式目录并删除旧目录；替换前补齐旧模式目录权限，第二次 rename 失败时恢复权限并回滚旧模式；旧模式删除失败降级为 stderr 警告，仍输出 `已生成模式 <模式名>` 并退出 0。替换不保留旧模式备份、不交互确认。
- 检测到未完成模式操作目录（目标内 `.amode-backup`/`.amode-removing`、同级 `.amode-del-<模式名>` 以及 `.amode-init-<模式名>-*`、`.amode-init-old-<模式名>-*` 残留）时报错且不创建或替换；初始化临时目录清理失败不遗留残留。源项目全程只读；成功后输出 `已生成模式 <模式名>`。

## 错误与退出码

- 用法错误（未知命令或 flag、参数互斥、重复单值 flag、缺必填值、非法位置参数）打印完整 usage 到 stderr，退出 1；未知命令与 `amode add` 等旧形式同样退出 1。
- 命令运行失败向 stderr 输出 `错误：<原因>` 并退出 1，不打印成功文案与不写文件（或按事务回滚）。
- 常见错误：模式名非法 `模式名 %q 非法（不得为空、.、.. 或含路径分隔符）`；目标模式已存在 `模式 <模式名> 已存在`；目标模式不存在返回未找到错误；非法技能来源列三种可接受形式；`mcp.json` 无效带文件路径与原因；项目无有效内容 `项目 <路径> 没有可导入内容（提示词、技能、MCP 至少一项有效）`；`add mcp` 非法来源/空来源/未知 `--server` 报错且不写模式；`add mcp` 缺少 `-m` 且非 TTY 时报错提示缺 `-m`。
- `status` 遇到模式内容非法、清单损坏或 MCP 配置无法解析时输出警告并退出 0（可 `amode clean` 解绑/清理）；`info` 遇到非法或不存在模式报错退出 1。
- `clean` 有保留项（`Kept`）时退出 1 并输出 `部分内容未清理`；取消、空选择、全部跳过均为退出码 0；`init --from` 旧目录清理告警不改变成功退出码 0。

## 非目标与约束

- 不提供存量模式库与项目写入迁移命令；不设 MCP 全局配置管理，不读取或写入 `~/.pi`、`~/.codex`、`~/.config` 等全局配置。
- 不实现 Pi 与 Codex 以外后端、Windows、IDE 集成、hooks、模式自带扩展、prompts、themes。
- 不实现 `amode search`、`amode update`、安装记录与锁文件、模式库版本化与团队共享、GUI、选择器搜索过滤。
- 不做技能正文的 Claude/Anthropic 内容审计；除 `AGENTS.md` 标记块与项目约定路径外不扫描其他项目配置。
