# amode v1.0 实现规格

本规格描述 amode v1.0 的最终实现约束：在 Go 模块 `amode` 中提供模式库、目录绑定记录与 `pi` 启动参数注入，不修改工作目录，不启动真实 agent 进行测试。
## 1. 包结构与职责

```text
amode/
├── go.mod                 module amode
├── cmd/amode/
│   ├── main.go            子命令分发、paths、输出、os.Exit、syscall.Exec
│   └── main_test.go       集成测试
└── internal/
    ├── bindings/          store.go、store_test.go
    ├── modelib/           lib.go、lib_test.go
    └── piargs/            build.go、build_test.go
```

`cmd/amode` 独占 HOME 与 agentDir 解析、输出、退出码、`syscall.Exec`。三个 `internal` 包不读环境变量、不写 stdout、不调用 `os.Exit`。包名用单个单词，文件名用下划线分隔。

## 2. 路径来源

| 路径 | 取值 |
|---|---|
| home | 每次调用时 `os.UserHomeDir()`，不缓存 |
| 模式库 | `<home>/.amode/modes` |
| 绑定记录 | `<home>/.amode/bindings.json` |
| 锁文件 | `<home>/.amode/bindings.json.lock` |
| agentDir | 透传参数 `--agent-dir <path>` → `PI_CODING_AGENT_DIR` → `<home>/.pi/agent` |

- agentDir 只影响 `amode pi` 注入的全局提示词路径；`amode status` 的提示词行恒取模式提示词，不随 `PI_CODING_AGENT_DIR` 变化。
- `--agent-dir` 只识别 `--agent-dir <path>` 形式，多个取最后一个，`--` 之后的参数不参与识别。
- 透传的 `--agent-dir` 值与 `PI_CODING_AGENT_DIR` 的值展开开头 `~` 后转为绝对路径。

## 3. 绑定记录

```go
// internal/bindings
type Store struct{ Path string }
func NewStore(path string) *Store
func (s *Store) Load() (map[string]string, error)
func (s *Store) Update(fn func(map[string]string) error) error
```

- `Load`：文件不存在返回空 map 与 nil error。文件不是合法 JSON、顶层不是对象、或任一值不是字符串（包括 `null`、数字、布尔、对象）时返回错误，错误信息带文件路径。
- `Update`：在 `<path>.lock` 上 `syscall.Flock(fd, LOCK_EX)`；加锁后 `Load`，调用 `fn`，仅当 `fn` 返回 nil 时写盘；defer 解锁。`fn` 出错时不覆盖原文件。
- 写盘：在目标同目录创建临时文件，权限 `0600`，写入后 `Sync`、`Close`、`os.Rename`。锁文件权限 `0600`。
- `<home>/.amode` 不存在时按需以 `0700` 创建。绑定清空后写 `{}`，不删除文件。
- 键是目录的规范化绝对路径：`filepath.EvalSymlinks` 成功则取结果，失败退回 `filepath.Abs` + `Clean`；不含尾部斜杠。
- 绑定文件损坏时，`apply` / `clean` / `status` / `pi` 均报错退出 1，不覆盖文件；`pi` 此时不裸启动。

## 4. 模式库

```go
// internal/modelib
type Mode struct {
    Name    string   // 模式目录名
    Dir     string   // 绝对路径
    Prompt  string   // APPEND_SYSTEM.md 绝对路径；空表示无提示词
    Skills  []string // 技能目录绝对路径，字典序
}
var ErrNotFound = errors.New("模式不存在")
var ErrInvalidContent = errors.New("模式内容非法")
func List(libDir string) ([]string, error)
func Load(libDir, name string) (Mode, error)
func Resolve(libDir, name string) (Mode, error)
func Skills(modeDir string) ([]string, error)
```

- `List`：列出 `libDir` 下的目录名并 `sort.Strings`；解析符号链接后是目录的条目也列出，断链跳过；只列目录，不校验内容；`libDir` 不存在返回空切片与 nil error。
- 模式名为空、含 `/`、为 `.` 或 `..` 时返回 `ErrNotFound`。
- `Load`：模式目录不存在返回 `ErrNotFound`；校验顶层白名单，非法条目返回 `ErrInvalidContent`，错误信息带条目名，只报第一条。
- 顶层白名单为 `APPEND_SYSTEM.md` 与 `skills`；以 `.` 开头的顶层条目忽略。
- `Resolve`：只收集提示词与技能，不校验顶层白名单，供 `status` 使用；`Load` 等价于 `Resolve` 加白名单校验。
- `Skills`：收集 `<modeDir>/skills` 下的直接子目录（含解析符号链接后的目录），仅含普通文件 `SKILL.md` 的条目进入结果，按字典序；`Resolve` 与 `piargs` 共用该判定。
- `skills/` 不存在：无技能，合法；`skills/` 是普通文件：`ErrInvalidContent`；缺少 `SKILL.md` 的子目录静默跳过。
- `APPEND_SYSTEM.md` 不存在：无提示词，合法；不是普通文件或不可读：`ErrInvalidContent`；空文件合法，仍作为提示词段。
- `Dir`、`Prompt`、`Skills` 均为绝对路径。

## 5. 命令规范

每子命令使用独立 `flag.FlagSet` 并输出到 stderr。正常结果写 stdout，错误写 stderr，退出码为 1，另有说明除外。无子命令、未知子命令、用法错误（参数数量不符或 `status` / `list` 带任意参数）时 stderr 打印用法并退出 1。`apply` 少于或多于一个模式名、`clean` 多于一个路径均属用法错误。

### apply

`amode apply <mode>`：按 §3 归一化当前目录作为键；当前目录已删除导致无法取得路径时报错退出 1。调用 `modelib.Load`，`ErrNotFound` 输出 `错误：模式 <mode> 不存在（amode list 查看可用模式）`，`ErrInvalidContent` 输出其错误信息，两者均不写绑定并退出 1。在 `bindings.Update` 回调用读取旧绑定并写入新绑定，读写处于同一把锁内。原无绑定或原绑定即 `<mode>` 输出 `已绑定 <mode>`；原绑定为其他模式输出 `已从 <旧模式> 切换到 <mode>`。

### clean

`amode clean [路径]`：路径取参数或 cwd，相对路径按调用时 cwd 解析。先取 `filepath.Abs` + `Clean`，再尝试 `EvalSymlinks`；若目标不存在导致 `EvalSymlinks` 失败，解析最近的已存在祖先后再拼回剩余部分。两种键形态都参与匹配。命中时删除全部命中的键，每个模式输出一行 `已解绑 <mode>`；两种形态都命中时按候选顺序处理，同一模式只输出一次。未命中输出 `当前目录未绑定模式`，退出 0。未命中或已删除目录的残留记录均可通过 `clean <路径>` 清除。不删除模式目录、提示词或技能资源。

### status

`amode status` 输出三行，全角冒号，顺序固定：

```text
模式：coding
提示词：/Users/fangfan/.amode/modes/coding/APPEND_SYSTEM.md
技能：tdd, review
```

- 提示词行取 `<模式目录>/APPEND_SYSTEM.md` 绝对路径或 `无`；技能行按目录名字典序以 `", "` 连接，无技能写 `无`。缺失值写 `无`，不省略该行。
- 未绑定：单行 `未绑定模式`，退出 0。
- 绑定存在但模式目录不存在：输出 `模式：<mode>` 与一行 `⚠ 模式目录不存在，可 amode clean 解绑`，退出 0。
- 模式目录存在但 `Resolve` 返回 `ErrInvalidContent`（如 `skills` 是文件、提示词不是普通文件或不可读）：输出 `模式：<mode>` 与 `⚠ 模式内容非法，可 amode clean 解绑`，退出 0。
- 不校验非法顶层条目，含非法顶层条目的模式仍输出三行。

### list

`amode list`：每行一个模式名，`sort.Strings` 字节序；空模式库无输出，退出 0；不校验模式内容。

### pi

`amode pi [pi 参数...]`

- 参数整体透传，不注册 flag，从首个透传参数起全部原样保留；按 §2 解析 agentDir。
- 读绑定失败报错退出 1，不裸启动。
- 无绑定：stderr 输出 `当前目录未绑定模式，可用 amode apply <模式名> 绑定`，通过 `syscall.Exec` 裸启动 `pi`，参数为透传参数。
- 有绑定但模式目录不存在：stderr 输出 `错误：模式 <mode> 不存在（amode list 查看可用模式）` 与 `可执行 amode clean 解绑`，退出 1。
- 有绑定：调用 `piargs.BuildArgs` 生成参数后 `syscall.Exec`；`BuildArgs` 返回错误时退出 1。
- `pi` 路径通过 `exec.LookPath("pi")` 查找，失败报错退出 1；`argv[0]` 为 `pi`。不 `chdir`，不传 `-a` / `-na`。

## 6. argv 装配

```go
// internal/piargs
func BuildArgs(modeDir, cwd, agentDir string, userArgs []string) ([]string, error)
```

`modeDir` 为空表示未绑定，直接返回 `userArgs`，不追加任何参数。返回切片不含程序名。有绑定时按序追加：

1. `--no-skills`。
2. 模式技能：由 `modelib.Skills` 收集的每个技能目录追加一个 `--skill <modeDir>/skills/<name>`，字典序。
3. 项目技能：`<cwd>/.agents/skills`、`<cwd>/.pi/skills`，存在且是目录时各追加一个 `--skill`，顺序如列；空目录照传。
4. 提示词：`<agentDir>/APPEND_SYSTEM.md`、`<modeDir>/APPEND_SYSTEM.md`、`<cwd>/.pi/APPEND_SYSTEM.md`，存在且是普通文件时各追加一个 `--append-system-prompt`；空文件照传，三层不去重、不比较内容。
5. `userArgs` 原样追加。

所有路径均为绝对路径。`modeDir` 目录不存在时返回错误；`<modeDir>/skills` 存在但不是目录时返回 `ErrInvalidContent`。不传 `-a` / `-na`，不 `chdir`。

## 7. 测试与验收

- `internal/*` 使用表驱动单元测试，输入为临时目录树，断言返回值与错误；`piargs` 直接断言 argv 切片本身。
- `cmd/amode` 集成测试通过 `go build -o <tmp>/amode ./cmd/amode` 构建真实二进制；假 `pi` 是可执行 shell 脚本，逐行将 `$@` 写入 `$AMODE_ARGV_FILE`，放在 `PATH` 最前，不引入额外配置项。
- HOME 隔离使用 `t.Setenv("HOME", t.TempDir())`；测试自建 `<home>/.amode/modes/<mode>/`。
- 「工作目录无产物」通过递归快照比对断言：采集相对路径、大小、权限位、修改时间，`apply` 前后与 `clean` 前后相等。
- 端到端切片覆盖 `apply → pi → status → clean` 往返与无绑定裸启动：校验绑定输出、模式缺失与绑定损坏不启动 `pi`、`PATH` 无 `pi` 退出 1、用户透传参数位于生成参数之后、`status` 字段完整、`clean` 删除记录且不动模式资源；argv 用整切片相等断言。

## 8. 范围与已知缺口

- 不包含安装分发、Windows 支持、`init` / `doctor`、MCP 注入、Codex 转译、Hooks、Pi 扩展、prompts、themes、直接执行 `pi` 或 IDE 集成注入。
- 已知但 v1.0 不处理：大小写不敏感文件系统上 `/Repo` 与 `/repo` 是否同一绑定键；git worktree 下的绑定键；`~/.amode/modes/` 整体缺失时的首次使用提示。三项均不额外处理。
