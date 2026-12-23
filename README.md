# Baton

Baton is a local-first, serial task queue for handing work to a coding agent.
It is a small "human-agent Jira": write tasks whenever you want, arrange the
queue, and let one agent work through it directly in your Git working tree.

No worktrees, no parallel agent races, and no merge conflicts between agents.
Tasks run strictly one at a time in the repository where Baton is started.

## Current agent support

This build supports **OpenCode only**. The adapter is built in and fixed:

```text
opencode run --auto --model opencode-go/deepseek-v4.1-flash#max <prompt>
```

That means:

- Provider: `opencode-go`
- Model: DeepSeek V4.1 Flash (`deepseek-v4.1-flash`)
- Reasoning effort: `max` (the `#max` model variant)
- Permissions: `--auto`
- Timeout: 30 minutes per run
- Stdin: closed so the agent cannot wait for interactive input

The command, provider, model, and reasoning effort are hardcoded and cannot be
changed from the UI or API. Additional agent adapters are intentionally deferred
to a later iteration.

## Features

- Serial queue with a `BACKLOG -> QUEUED -> RUNNING -> DONE/FAILED` lifecycle.
- Queue pause/resume control, plus abort for the currently running process.
- Drag-and-drop queue ordering with mouse, touch, and keyboard support, plus a
  one-click "move to top" action.
- Stateless follow-ups: each follow-up starts a fresh OpenCode process and
  injects the original request plus the full stored conversation and execution
  history into the new prompt.
- Live terminal output over Server-Sent Events (SSE).
- Structured agent reports containing the final response, execution status,
  before/after Git commits, and a `git diff --stat` change summary.
- Optional `git pull --rebase` before each task and automatic queue pause on
  failure (both configurable in the settings menu).
- SQLite persistence, a single Go binary, and an embedded React web interface.
- Local-only by default (`127.0.0.1`).

## Requirements

- Go 1.24 or newer
- Bun 1.4 or newer (only needed to rebuild the web interface)
- `opencode` v2.4.5 or newer on `PATH`, with access to the `opencode-go`
  provider and the DeepSeek V4.1 Flash model
- Git (optional, but required for diff summaries and the pull-before-run option)

## Quick start

Build the single binary:

```bash
make build
```

This installs the locked frontend dependencies, builds the Vite app into
`web/dist`, and embeds it into `bin/baton`.

Run Baton from inside the repository you want the agent to modify:

```bash
cd /path/to/your/project
/path/to/baton/bin/baton
```

Open <http://127.0.0.1:8080>.

By default Baton stores its database at `<repo>/.baton/baton.db`. Add `.baton/`
to your project's `.gitignore` if you do not want the local queue database to
appear as an untracked directory. Baton excludes `.baton/` from its own diff
summaries.

The prebuilt `web/dist` files are checked in, so `go build -o bin/baton ./cmd/baton`
also works without rerunning the frontend build.

## Command-line options

```text
baton [flags]

  --addr string       HTTP listen address (default "127.0.0.1:8080")
  --repo string       Repository directory to operate in (default current directory)
  --data-dir string   Directory for Baton data (default "<repo>/.baton")
  --version           Print version and exit
```

Environment variables `BATON_ADDR`, `BATON_REPO`, and `BATON_DATA_DIR` provide
defaults for the matching flags.

## How it works

1. **Write tasks.** New tasks land in Backlog or go straight into the queue.
2. **Arrange the queue.** Queued tasks can be paused, resumed, reordered, or
   pushed to the front while the scheduler is paused.
3. **Run serially.** The scheduler claims the first queued task, records its
   pre-run `HEAD`, opens an execution run, and optionally runs
   `git pull --rebase`.
4. **Assemble a fresh prompt.** The original title and description plus every
   stored user follow-up and agent report are rendered into one Markdown prompt.
   Each run starts a new OpenCode process; previous sessions are never reused.
5. **Stream and capture.** Standard output and standard error are streamed to
   the browser over SSE and stored as the run's raw log. A closed stdin and a
   30-minute timeout prevent hangs; aborting or timing out kills the entire
   child process group.
6. **Report back.** On completion, Baton writes an agent message containing the
   final output and Git change summary, marks the task `DONE` on exit code 0 or
   `FAILED` otherwise, and pauses the queue after failures when that option is
   enabled.

### Follow-up context injection

Adding a follow-up stores it as a `user` message and returns the task to the
queue (at the tail by default, or at the front with "Queue at the front"). The
next run receives:

- the original task title and description;
- all previous messages in chronological order, labeled by role and timestamp;
- explicit non-interactive working rules and a request for a concise Markdown
  report.

## Configuration

The settings menu stores two global options in SQLite:

| Setting | Default | Description |
| --- | --- | --- |
| Pull latest code before each task | Off | Runs `git pull --rebase` before starting the agent. |
| Pause queue on failure | On | Pauses scheduling when a run fails, times out, or is aborted. |

Queue running/paused state is persisted across restarts. If Baton restarts while
a run was active, the interrupted run and task are marked failed and the task
receives a system note.

The agent list is fixed. `GET /api/agents` returns only the built-in OpenCode
adapter; requests that specify another `agent_id` are rejected with HTTP 400.

## HTTP API

All endpoints return JSON unless noted. Errors have the shape
`{"error": "message"}`.

| Method | Endpoint | Purpose |
| --- | --- | --- |
| `GET` | `/api/health` | Health and version. |
| `GET` | `/api/agents` | Built-in agent list (OpenCode only). |
| `GET` | `/api/settings` | Settings plus repository path and Git status. |
| `PATCH` | `/api/settings` | Update `git_pull_before_run` / `pause_on_failure`. |
| `GET` | `/api/tasks` | All tasks ordered by lifecycle group and queue position. |
| `POST` | `/api/tasks` | Create a task in Backlog or directly in the queue. |
| `POST` | `/api/tasks/reorder` | Reorder queued tasks with `{"ids": [...]}`. |
| `GET` | `/api/tasks/{id}` | Task detail with messages and run summaries. |
| `PATCH` | `/api/tasks/{id}` | Update title, description, or status. |
| `DELETE` | `/api/tasks/{id}` | Delete a non-running task. |
| `POST` | `/api/tasks/{id}/followup` | Append a follow-up and re-queue the task. |
| `GET` | `/api/queue/status` | Queue state, active task/run, and counts. |
| `POST` | `/api/queue/toggle` | Toggle queue state (or pass `{"running": bool}`). |
| `POST` | `/api/queue/abort` | Kill the currently running agent. |
| `GET` | `/api/runs/{runId}` | One run including its raw log. |
| `GET` | `/api/runs/{runId}/stream` | SSE stream of run output (live or replayed). |

### Examples

Create a queued task:

```bash
curl -X POST http://127.0.0.1:8080/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{
    "title": "Add login throttling",
    "description": "Limit failed login attempts per IP and add tests.",
    "enqueue": true
  }'
```

Add a follow-up:

```bash
curl -X POST http://127.0.0.1:8080/api/tasks/TASK-1/followup \
  -H 'Content-Type: application/json' \
  -d '{"content": "Also expose a metrics counter.", "pin": false}'
```

SSE streams emit `event: log` with JSON data `{"stream": "stdout", "data": "..."}`
and finish with `event: end` containing `run_id`, `status`, `exit_code`, and an
optional `error`. Completed runs replay their stored raw log automatically.

## Project layout

```text
cmd/baton/            CLI entrypoint and embedded web server startup
internal/config/      Fixed OpenCode adapter configuration
internal/db/          SQLite schema, queries, settings, recovery
internal/git/         Git snapshots, pull, diff/untracked summaries
internal/model/       Shared API/domain types
internal/runner/      Process execution, timeouts, process groups, SSE broker
internal/scheduler/   Serial worker, prompt builder, follow-up context injection
internal/server/      HTTP API, SSE endpoints, SPA/static serving
web/                  React 19 + TypeScript + Vite + Tailwind frontend and embed package
```

## Development

Backend only (uses the embedded build in `web/dist`):

```bash
go run ./cmd/baton --repo /path/to/repo
```

Frontend development with HMR:

```bash
# terminal 1: backend on 127.0.0.1:8080
go run ./cmd/baton --repo /path/to/repo

# terminal 2: Vite dev server on 127.0.0.1:5173 with /api proxy
cd web
bun install --frozen-lockfile
bun run dev
```

Run checks:

```bash
make test                  # go test ./...
cd web && bun run typecheck
make build                 # rebuild frontend and binary
```

Backend tests cover the SQLite store, Git helpers, runner timeout/abort/streaming
behavior, prompt assembly, scheduler lifecycle, failure pause, follow-up
injection, HTTP task CRUD, queue controls, SSE streaming, and static serving.
The scheduler and server tests run a fake `opencode` executable that verifies
the exact hardcoded arguments.

## Security and limitations

- Baton binds to `127.0.0.1` by default and has no authentication. Do not expose
  it to untrusted networks without adding an authenticating reverse proxy.
- The agent runs with automatic approval directly in your current working tree.
  Commit or stash important local changes before queuing tasks.
- There is no parallel execution or worktree isolation by design.
- Only OpenCode is supported. Multi-agent support, per-task agent selection, and
  user-editable agent definitions are deferred.
- Prompts are passed to `opencode` as command-line arguments, so extremely large
  accumulated histories remain subject to the operating system's argument-size
  limit.

## License

MIT. See [LICENSE](LICENSE).
