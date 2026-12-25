# Issue tracker: Local Markdown

Issues, tickets and specs for this repo live as markdown files under `docs/agents/<feature>/`, versioned by git commits.

## Directory layout

```text
docs/
├── agents/
│   ├── issue-tracker.md        tracker config（顶层文件，不进 feature 目录）
│   ├── triage-labels.md
│   ├── domain.md
│   └── <feature>/
│       ├── spec.md
│       ├── map.md              /wayfinder 的路线图
│       ├── issues/            请求面与决策问答：bug / enhancement / 决策 issue，带 Status
│       └── tickets/           施工面：任务拆分的实现条目，带 Blocked by
├── human/                     宣传稿、研究笔记、复盘
└── product/                   PRD
```

## Path mapping

Skill text uses `.scratch/<feature>/` for its tracker root. In this repo that root is `docs/agents/<feature>/`, and the subdirectory depends on what the skill is publishing:

| Skill text | Path in this repo |
| --- | --- |
| `.scratch/<feature>/` | `docs/agents/<feature>/` |
| an issue (`/triage`, `/to-spec`) | `docs/agents/<feature>/issues/NN_<slug>.md` |
| a ticket from `/to-tickets` | `docs/agents/<feature>/tickets/NN_<slug>.md` |
| the map and its child issues (`/wayfinder`) | `docs/agents/<feature>/map.md` + `docs/agents/<feature>/issues/NN_<slug>.md` |
| the spec | `docs/agents/<feature>/spec.md` |

## Layout

- 目录与文件名使用下划线连接，不用连字符
- One feature per directory: `docs/agents/<feature>/`
- Requests and decision Q&A go in `issues/`, work items go in `tickets/`; the split is by kind, not by size
- `tickets/` holds task breakdown only: `docs/agents/<feature>/tickets/<NN>_<slug>.md`, numbered from `01`, never a single combined tickets file
- `Status:` near the top of each issue file holds one role string from `triage-labels.md`, or `claimed`/`resolved` for wayfinder decision issues
- `Category:` beside `Status:` holds `bug` or `enhancement`; it is optional and only set once the issue is triaged
- `Type:` near the top of a wayfinder decision issue holds `research`, `prototype`, `grilling` or `task`; implementation tickets carry `Blocked by:` instead
- Conversation history appends under a `## Comments` heading at the bottom

## Conventions

- **Create an issue**: write the file under `issues/`, then commit it as `docs(issues): add <slug>`
- **Create a ticket**: write the file under `tickets/`, then commit it as `docs(tickets): add <slug>`
- **Read an issue or ticket**: read the file at the referenced path
- **List open work**: `git ls-files 'docs/agents/*/issues/*.md' 'docs/agents/*/tickets/*.md'`, then filter on the `Status:` line
- **Change state**: edit the `Status:` line, commit
- **Comment**: append under `## Comments`, commit
- **Finish a ticket**: tick its acceptance checkboxes, commit; the file stays as the record
- **Close as wontfix**: set `Status: wontfix`, append the reason under `## Comments`, commit

## When a skill says "publish to the issue tracker"

A request awaiting triage or a decision Q&A from a map becomes `docs/agents/<feature>/issues/NN_<slug>.md`. A task-split work item derived from a spec or a map becomes `docs/agents/<feature>/tickets/NN_<slug>.md`. Commit after writing.

## When a skill says "fetch the relevant ticket"

Read the file at the referenced path. The user normally passes the path or the `NN` number directly.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a file with one **child** file per decision issue.

- **Map**: `docs/agents/<feature>/map.md`, holding the Notes / Decisions-so-far / Fog body
- **Child decision issue**: `docs/agents/<feature>/issues/NN_<slug>.md`, numbered from `01`, with the question in the body. A `Type:` line records the issue type (`research`/`prototype`/`grilling`/`task`); a `Status:` line records `open`/`claimed`/`resolved`
- **Blocking**: a `Blocked by: NN, NN` line near the top. A decision issue is unblocked when every file it lists is `resolved`
- **Frontier**: scan `docs/agents/<feature>/issues/` for files that are open, unblocked, and unclaimed; first by number wins
- **Claim**: set `Status: claimed`, commit before any work
- **Resolve**: append the answer under `## Answer`, set `Status: resolved`, append a context pointer (gist + link) to the map's Decisions-so-far in `map.md`, commit
