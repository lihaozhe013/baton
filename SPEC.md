# Baton — 面向个人与 Agent 的串行任务编排系统 (SPEC.md)

> **Current implementation note (English):** This repository implements the
> specification below with one deliberate adjustment: only OpenCode is supported
> as the external agent in this build. Its invocation is hardcoded to
> `opencode run --auto --model opencode-go/deepseek-v4.1-flash#max <prompt>`
> (provider `opencode-go`, model DeepSeek V4.1 Flash, reasoning effort `max`,
> 30-minute timeout). Agent configuration is not user-customizable, and other
> adapters are deferred to a later iteration.

> **项目命名建议**：**Baton（接力棒）**
> *寓意：不开分支、不搞并行混战，像接力赛一样，人写好任务交棒给 Agent，Agent 串行做完再交回结果。*
> *备选名称：RelayDeck、SerialOps、Conduit*

---

## 1. 需求总结与核心理念

**Baton** 是一个轻量级、本地优先的“人机协作 Jira”。它的核心哲学是**反复杂化、反并行混乱**，顺应人类“异步派活、串行落地”的自然工作流：

1. **零 Worktree，纯串行执行**：所有任务严格按照队列顺序，直接在当前 Git 仓库中串行执行（执行前可选拉取最新代码或直接基于当前工作区继续）。彻底告别多 Worktree 切换、端口冲突和 Merge Hell。
2. **高频派活，随时编排**：人类可以随时随地“疯狂写任务”、拖拽调整队列优先级、随时暂停/恢复队列，甚至给已完成的旧任务追加后续需求，无需守在终端前盯着 Agent。
3. **外置 Agent 架构**：系统本身不内置大模型或 Agent 逻辑，而是作为**调度器与上下文管理器**，通过 CLI 协议调用外部成熟的 Coding Agent（如 Claude Code、Codex CLI、Gemini CLI、Aider 等），并可在界面中为每个任务单独指定执行者。
4. **默认无人值守（Non-Interactive）**：Agent 默认以无提问、自动批准/沙箱模式运行。任务结束后，Agent 自动将执行摘要、变更文件和结果回复到任务评论区，并更新任务状态。
5. **无状态追加（Fresh Session + Context Injection）**：当人类在某个任务下追加后续指令时，系统**不复用** Agent 原有的长会话（避免上下文污染、Token 爆炸及跨 Agent 无法续接的问题），而是开启一个全新的 Agent 会话，并将该任务下历史的所有需求描述、对话记录与执行摘要组装为 Prompt 注入新会话。

---

## 2. 可行性评估

**结论：非常好做，架构清晰，投入产出比极高，非常适合个人在 1~2 周内跑通 MVP。**

### 为什么好做？
* **串行消除 80% 复杂度**：因为同一时间只有一个 Agent 在操作仓库，你不需要处理并发锁、多 Worktree 生命周期管理、多路 Git 冲突解决等最头疼的问题。
* **Go + SQLite 是绝配**：Go 的 `os/exec` 管理子进程、信号控制（超时/强杀）、标准输出流式捕获极其成熟；SQLite 单文件存储无需运维，配合 `go:embed` 最终可以打包成一个单二进制文件，在任意项目目录下敲一句 `baton` 即可启动。
* **外置 CLI 生态成熟**：主流 Coding Agent（Claude Code、Codex、Gemini CLI 等）均已原生支持 Headless / Print / Non-interactive 模式，接入成本极低。

### 需要重点关注的 3 个技术细节（避坑指南）
1. **防止 Agent 卡死等待输入**：即使开启无提问模式，某些工具在遇到权限或异常时仍可能等待 `stdin`。后端调用子进程时需关闭 `stdin`（或注入空输入）、配置正确的非交互 Flag，并加上**任务级超时控制（Timeout）**与界面上的**强制终止（Kill）**按钮。
2. **执行结果的“结构化回填”**：如何让外置 Agent 汇报干活状况？最稳妥的做法是**双轨制**：
   * *基础方案（零侵入）*：后端捕获 Agent 的最终 `stdout` 输出 + 执行前后的 `git diff --stat`，直接作为 Agent 的回复写入任务评论区，并根据进程退出码（Exit Code 0 / 非 0）自动流转状态。
   * *进阶方案*：通过 System Prompt 约定 Agent 在最后输出特定标记的 Markdown 总结，或提供本地 CLI/MCP 回调接口让 Agent 主动汇报。
3. **Git 工作区脏污保护**：如果上一个任务失败导致代码改了一半，下一个任务直接接着干可能会乱。建议在每个任务执行前记录 `HEAD` Commit，任务结束后可配置“自动提交 WIP Commit”或“失败时暂停队列等待人工介入”。

---

## 3. 技术栈选型

| 层级 | 技术选型 | 说明 |
| :--- | :--- | :--- |
| **后端语言** | **Go (1.24+)** | 单二进制部署、极佳的并发与子进程管理能力 |
| **后端路由** | `net/http` (标准库) 或 `chi` | 轻量、无过度封装，原生支持 SSE 实时日志推送 |
| **数据库** | **SQLite** (`modernc.org/sqlite`) | 纯 Go 实现（无 CGO 依赖），开箱即用，存储任务与日志 |
| **前端包管理** | **Bun** | 极速安装依赖与脚本运行 |
| **前端构建** | **Vite** | 极速 HMR 与生产构建 |
| **前端框架** | **React 19 + TypeScript 7** | 最新 React 特性 + TS 7 (`tsgo`) 极速类型检查 |
| **前端生态** | Tailwind CSS + `@dnd-kit` + TanStack Query | 快速构建类 Linear/Jira 的现代 UI 与丝滑拖拽排序 |

---

## 4. 核心功能模块设计

### 4.1 任务状态机 (Task Lifecycle)
* `BACKLOG`：草稿箱（随便写，暂不进入执行队列）
* `QUEUED`：待执行（已进入串行队列，按 `position` 排序等待调度）
* `RUNNING`：执行中（全局同一时间最多只有 1 个任务处于此状态）
* `DONE`：已完成（Agent 正常退出并汇报结果；用户随时可在此状态下追加后续，触发重新入队）
* `FAILED`：执行失败（进程非 0 退出、超时或被人工中断；默认触发队列暂停，防止雪崩）

### 4.2 队列调度器 (Serial Worker)
* **全局开关**：队列支持 `Running` / `Paused` 两种模式。用户可先暂停队列，疯狂写完 10 个任务并排好顺序，再一键启动。
* **拖拽编排**：支持在 `QUEUED` 列表中拖拽调整顺序、置顶（插队）。正在 `RUNNING` 的任务不可拖拽，但可点击“中止”。
* **Git 前置策略（可配置）**：任务启动前可选执行 `git pull --rebase`（适合多端同步）或保持现状直接干活（默认）。

### 4.3 外置 Agent 适配层 (Agent Adapter)
通过本地配置文件（如 `.baton/agents.yaml` 或数据库配置）定义支持的 Agent，前端任务卡片提供下拉框选择：

```yaml
agents:
  - id: claude-code
    name: "Claude Code"
    command: "claude"
    args: ["-p", "{{prompt}}", "--dangerously-skip-permissions"]
    timeout_minutes: 30
  - id: gemini-cli
    name: "Gemini CLI"
    command: "gemini"
    args: ["-p", "{{prompt}}", "--yolo"]
    timeout_minutes: 30
  - id: codex
    name: "Codex CLI"
    command: "codex"
    args: ["--quiet", "--approval-mode", "full-auto", "{{prompt}}"]
    timeout_minutes: 30
```

### 4.4 追加后续与上下文注入 (Stateless Follow-up)
当用户在一个已有历史记录的任务下输入新指令并点击“追加并入队”时：
1. 新指令作为一条 `role: user` 的消息存入 `task_messages`。
2. 任务状态重新变更为 `QUEUED`（排在队尾，或由用户选择插队）。
3. 当调度器轮到该任务时，**Prompt Assembler** 会动态拼接完整的上下文（Markdown 格式）传给全新的 Agent 进程：
   * 原始任务标题与描述
   * 历史对话与执行记录（时间顺序：用户需求 -> Agent 总结 -> 用户追加 -> ...）
   * 明确的收尾指令（要求 Agent 直接在当前仓库修改代码，无需提问，完成后输出简明修改报告）

---

## 5. 数据库表结构设计 (SQLite)

```sql
-- 1. 任务表
CREATE TABLE tasks (
    id TEXT PRIMARY KEY,              -- UUID 或短 ID (如 TASK-1)
    title TEXT NOT NULL,              -- 任务标题
    description TEXT NOT NULL,        -- 初始详细需求
    status TEXT NOT NULL,             -- BACKLOG | QUEUED | RUNNING | DONE | FAILED
    position REAL NOT NULL,           -- 队列排序权重 (支持 LexoRank 或浮点数方便拖拽)
    agent_id TEXT NOT NULL,           -- 指定的 Agent ID
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 2. 任务消息/追加历史表 (用于界面展示 & 下次执行的上下文注入)
CREATE TABLE task_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    role TEXT NOT NULL,               -- user | agent | system
    agent_id TEXT,                    -- 如果是 agent 回复，记录是哪个 agent 干的
    content TEXT NOT NULL,            -- Markdown 内容
    git_commit_before TEXT,           -- 执行前 HEAD
    git_commit_after TEXT,            -- 执行后 HEAD
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- 3. 执行日志表 (记录每次运行的原始 stdout/stderr 与退出状态)
CREATE TABLE execution_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    status TEXT NOT NULL,             -- RUNNING | SUCCESS | FAILED | KILLED | TIMEOUT
    exit_code INTEGER,
    raw_log TEXT,                     -- 完整终端日志
    started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    finished_at DATETIME
);
```

---

## 6. 核心 API 接口规划

* **任务与队列**
  * `GET /api/tasks` — 获取所有任务（按状态与 `position` 分组）
  * `POST /api/tasks` — 创建新任务（可选择直接入队或放入 Backlog）
  * `PATCH /api/tasks/:id` — 修改标题、描述、指定 Agent 或状态
  * `POST /api/tasks/reorder` — 拖拽更新队列顺序
  * `POST /api/tasks/:id/followup` — 追加后续需求并重新入队
* **调度控制**
  * `GET /api/queue/status` — 获取队列运行状态（Paused / Running）及当前执行任务
  * `POST /api/queue/toggle` — 暂停 / 恢复队列调度
  * `POST /api/queue/abort` — 强制终止当前正在运行的 Agent 进程
* **实时日志与配置**
  * `GET /api/runs/:runId/stream` — **SSE (Server-Sent Events)** 实时推送当前 Agent 的终端输出流
  * `GET /api/agents` — 获取可用的外置 Agent 列表

---

## 7. 推荐项目目录结构

采用前后端同仓（Monorepo）结构，最终由 Go 编译为单个可执行文件：

```text
baton/
├── cmd/
│   └── baton/
│       └── main.go           # 程序入口、CLI 参数解析、嵌入前端静态资源
├── internal/
│   ├── config/               # 加载 agents.yaml 与全局配置
│   ├── db/                   # SQLite 初始化与 SQL 迁移
│   ├── model/                # 数据结构定义
│   ├── runner/               # 核心：外置 Agent 进程执行、超时控制、日志流广播
│   ├── scheduler/            # 核心：串行队列轮询器与 Prompt 组装器
│   ├── git/                  # Git 状态检查、拉取代码、获取 diff 摘要
│   └── server/               # HTTP API 路由与 SSE 推送
├── web/                      # 前端目录 (Bun + Vite + React 19 + TS 7)
│   ├── package.json
│   ├── tsconfig.json
│   ├── vite.config.ts
│   └── src/
│       ├── api/              # API 请求封装与 SSE Hook
│       ├── components/       # 看板/列表、拖拽队列、任务详情抽屉、实时终端日志
│       └── App.tsx
├── SPEC.md
└── go.mod
```

---

## 8. MVP 迭代路线图

### Phase 1：跑通核心闭环（第 1 周）
* 搭建 Go + SQLite 基础框架与 `web/` 前端脚手架。
* 实现任务的增删改查，支持将任务加入队列。
* 实现最简 `runner`：接入 1 个你最常用的外置 Agent（如 Claude Code），跑通“串行取任务 -> 执行 -> 捕获输出写入评论 -> 标记 DONE”。

### Phase 2：编排与无状态追加（第 2 周）
* 前端引入 `@dnd-kit`，实现队列拖拽排序与队列暂停/恢复开关。
* 实现 **Follow-up 追加功能** 与 **Prompt 上下文组装器**（支持跨 Agent 接力）。
* 接入 SSE，在网页端实时查看当前 Agent 的工作日志，并支持一键强杀。

### Phase 3：体验打磨与安全护栏（后续迭代）
* 支持多 Agent 配置界面与自定义 Prompt 模板。
* 增加 Git 保护机制（任务失败自动暂停队列、展示本次任务修改的文件 Diff 列表）。
* 增加桌面通知（Webhook / 系统弹窗），任务队列全部跑完或出错时提醒你回来验收。
