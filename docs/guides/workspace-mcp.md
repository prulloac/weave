# Connect an Agent to a Weave Workspace

This guide shows how to build a durable Weave workspace, keep adding bundles to it from the CLI, and
serve it to an agent over MCP. A workspace is the long-lived unit: one manifest, one SQLite index and
a set of named bundle sources.

```text
bundles/notes ─┐
bundles/docs  ─┼─► weave.workspace.yaml + index.db ─► weave mcp --workspace ─► agent
bundles/work  ─┘
```

The full behavioral contract is in the
[Workspace and Source Registry specification](https://github.com/prulloac/weave-docs/blob/main/specs/workspace.md).

> **Availability:** workspace support ships in `v0.7.0`. For development builds, use
> `go install github.com/prulloac/weave/cmd/weave@main`.

## 1. Install Weave

Linux or WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/prulloac/weave/main/scripts/install.sh | sh
weave --version
```

Windows PowerShell:

```powershell
irm https://raw.githubusercontent.com/prulloac/weave/main/scripts/install.ps1 | iex
```

`weave` is a single static binary. The installer puts it in a user-level bin directory and never needs
`sudo` or administrator rights. For a development build, use the `go install` command above and
adjust the binary path in the OpenCode configuration to `$(go env GOPATH)/bin/weave`.

## 2. Create a workspace

```sh
weave workspace init ~/weave-workspace
```

This writes `~/weave-workspace/weave.workspace.yaml`:

```yaml
version: 1
sources: {}
```

The index defaults to `~/weave-workspace/.weave/index.db`. You can choose another path:

```yaml
version: 1
index: ~/.weave/workspaces/project.db
sources: {}
```

`weave.workspace.yaml` is the source of truth for which bundles belong to the workspace. It is a
normal file, so you can commit it or edit it by hand.

## 3. Add bundles

```sh
weave source add notes ~/notes --workspace ~/weave-workspace
weave source add docs ~/project/docs --workspace ~/weave-workspace
weave source add work ~/work/knowledge --workspace ~/weave-workspace
```

Each `source add`:

1. validates the alias and path;
2. writes the source into `weave.workspace.yaml`;
3. ingests the bundle into the workspace index;
4. records the source as `active`; a failed first ingest leaves it `indexing` and unserved.

Check the registry:

```sh
weave source list --workspace ~/weave-workspace
weave source list --workspace ~/weave-workspace --json
weave source show notes --workspace ~/weave-workspace --json
```

Aliases must match `[a-z0-9][a-z0-9-]*`. `contract`, `weave` and `workspace` are reserved. The same
absolute path cannot be registered under two aliases.

### Bundles must look like OKF

Each concept needs frontmatter with `type` and `keywords`:

```markdown
---
type: Note
title: Token rotation
keywords:
  - tokens
  - security
---

Rotate API tokens every ninety days.
```

Ingestion is permissive by default: a document without valid frontmatter becomes a synthetic
document with a warning and does not participate fully in keyword search. Re-index explicitly when
you want to choose the mode:

```sh
weave ingest --workspace ~/weave-workspace --permissive --json  # keep dirty docs as synthetic
weave ingest --workspace ~/weave-workspace --strict --json      # fail on invalid documents
```

## 4. Update the workspace without restarting the agent

Remove a source from the registry and stop serving it:

```sh
weave source remove work --workspace ~/weave-workspace
```

Its index rows are retained. Delete them too with `--prune`:

```sh
weave source remove work --workspace ~/weave-workspace --prune
```

Re-index every source in the workspace:

```sh
weave ingest --workspace ~/weave-workspace --json
weave sync --workspace ~/weave-workspace --json
weave rebuild --workspace ~/weave-workspace --json
```

If you edit `weave.workspace.yaml` by hand, run one of those commands to apply the change when no
server is watching:

```sh
$EDITOR ~/weave-workspace/weave.workspace.yaml
weave ingest --workspace ~/weave-workspace --json
```

When `weave mcp --workspace --watch` is running, it watches the manifest and every active source root,
indexes newly added sources, marks manifest-removed aliases `removed`, syncs changed roots and swaps
the served set without restarting the server. A failed first index stays `indexing` and unserved; a
failure after a successful index marks the source `degraded` and keeps its last snapshot.

## 5. Start the MCP server

MCP always reads SQLite; there is no in-memory server mode. In workspace mode the server uses the
manifest `index` (default `<workspace>/.weave/index.db`) unless `--db` overrides it. Bundle MCP
mode (`weave mcp --bundle`) instead requires an explicit `--db`, a configured `db` in the config
file, or `WEAVE_DB`; the built-in `~/.weave/index.db` default does not implicitly enable bundle
MCP persistence, and startup exits `2` if none is configured.

For a local agent that speaks MCP over stdio:

```sh
weave mcp --workspace ~/weave-workspace --stdio
```

Keep the workspace index current and pick up newly added sources:

```sh
weave mcp --workspace ~/weave-workspace --watch --stdio
```

For a local TCP service:

```sh
weave mcp --workspace ~/weave-workspace --listen 127.0.0.1:7331 --token change-me
```

- `--workspace` accepts a directory or the manifest file.
- `--db` overrides the index declared in the manifest.
- `--watch` requires a writable index and reconciles the manifest and every active source root.
  Bundle `--watch` requires an explicit `--db`; workspace watch uses the manifest index.
- Non-loopback `--listen` requires `--token`.
- The server is read-only to clients: they cannot add bundles or choose filesystem paths.
- The removed `--no-db` flag is rejected with exit `2`; a config file containing `no_db` or a set
  `WEAVE_NO_DB` fails startup with `CONFIG_INVALID` (exit `2`).

Only one process writes the index at a time. `weave mcp --workspace --watch` acquires the writer lock
at startup; if another writer holds it, startup exits `1` with `INDEX_LOCKED`. Non-watch readers are
unaffected.

## 6. Connect OpenCode

OpenCode V2 uses `mcp.servers`. If Weave is installed in WSL and OpenCode runs on Windows, launch it
through `wsl.exe`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "weave": {
        "type": "local",
        "command": [
          "wsl.exe",
          "-d", "Ubuntu",
          "--",
          "/home/YOU/.local/bin/weave",
          "mcp",
          "--workspace", "/home/YOU/weave-workspace",
          "--watch",
          "--stdio"
        ]
      }
    }
  }
}
```

Add it with the CLI instead:

```sh
opencode mcp add weave --global -- \
  wsl.exe -d Ubuntu -- \
  /home/YOU/.local/bin/weave mcp \
  --workspace /home/YOU/weave-workspace \
  --watch --stdio
```

Then confirm the connection:

```sh
opencode mcp list
```

Or open `/mcps` in OpenCode. Configuration reloads automatically; no restart is needed.

If Weave is installed natively on Windows, use `weave.exe` and Windows paths:

```jsonc
"command": ["weave", "mcp", "--workspace", "C:\\Users\\YOU\\weave-workspace", "--watch", "--stdio"]
```

## 7. What the agent can do

Tools:

| Tool | Use |
| --- | --- |
| `weave_search` | Search the persisted snapshot; hybrid (keyword + BM25 + fuzzy) is the default |
| `weave_explain` | Explain ranking evidence; use only to debug ranking |
| `weave_show` | Read one concept, including metadata, links and backlinks |
| `weave_list` | Filter metadata by type, tag or status without a query |
| `weave_graph` | Graph navigation: `operation` `neighbors` (default), `path` or `backlinks` |
| `weave_audit` | Conformance and graph-quality report |

Workspace servers are read-only; `weave_store` is exposed only by default on single-bundle SQLite
servers (and can be disabled with `--read-only`). Legacy tool names (`weave_sources`,
`weave_contract`, `weave_relate`, `weave_path`, `weave_backlinks`) remain callable aliases but are
not advertised in `tools/list`.

Resources:

- `weave://workspace/sources` — the live source registry with counts and provider, URI, ref and
  commit provenance for git-backed sources; plain single-bundle servers return `[]`.
- `weave://workspace/concepts` — the concept catalog across active sources.
- `weave://workspace/stats` — aggregate and per-source counts.
- `weave://contract` — operations contract metadata.
- `weave://source/<alias>/concept/<id>` — one concept from a named source.
- `weave://source/<alias>/bundle/index` and `.../bundle/stats`.
- `weave://blob/<id>` — opaque blob bytes.

`weave://bundle/index` is the bundle's root `index.md` entries, not a concept catalog. In workspace
mode it is rejected: use `weave://workspace/concepts` or the source form.

Tell the agent to read `weave://workspace/sources` when it needs the source catalog, then use
`weave_list` or `weave_search` to find a concept before reading it with `weave_show`. Use
`weave_graph` for neighborhoods, shortest paths and backlinks. Pass `source` on a tool call to
scope it:

```json
{
  "name": "weave_search",
  "arguments": {"query": "token rotation", "source": "notes", "mode": "hybrid"}
}
```

An unqualified target that exists in more than one source fails with `INVALID_REQUEST`; the agent
must qualify it as `alias:id`.

## 8. Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `WORKSPACE_NOT_FOUND` | No manifest at or above the current directory. Pass `--workspace` or run `weave workspace init`. |
| `WORKSPACE_INVALID` | Unknown `version`, duplicate alias/path or a malformed manifest. Fix `weave.workspace.yaml`. |
| `INVALID_REQUEST: invalid source alias` | Use lowercase letters, digits and dashes; do not use reserved aliases. |
| `SOURCE_NOT_FOUND` | The alias is not registered. Run `weave source list`. |
| `INDEX_LOCKED` | Another writer holds the index; stop it or wait for its reconcile pass. |
| Source status `degraded` | A later sync failed after a successful index; the last snapshot stays served. Fix the root and sync again. |
| Source status `indexing` with a running server | The first sync has not completed or failed; the source is not served. Fix the root and run `weave ingest --workspace <dir> --json`. |
| Agent sees no keyword hits | Documents lack `type`/`keywords`, or the bundle was indexed permissively. Fix the frontmatter and re-ingest. |
| MCP server never starts | Check absolute paths, that the binary is on the agent's `PATH` (or use `wsl.exe`), and that `--stdio` is present. Bundle mode also needs `--db`, configured `db` or `WEAVE_DB`; workspace mode uses the manifest index unless `--db` overrides it. Diagnostics go to stderr. |
| `INVALID_REQUEST: bundle derived index incomplete` | The index migrated from an older schema or has an outdated derived-index marker. Run `weave rebuild --workspace ~/weave-workspace --json` (or `weave rebuild <path> --db <file>` for a bundle) before serving. |
| `CONFIG_INVALID: ... no_db ...` or `WEAVE_NO_DB ...` | Both were removed. Remove `no_db` from the config file and unset `WEAVE_NO_DB`; run `weave ingest` or `weave sync` to index before reading. |

## Related

- [Workspace and Source Registry specification](https://github.com/prulloac/weave-docs/blob/main/specs/workspace.md)
- [MCP Server specification](https://github.com/prulloac/weave-docs/blob/main/specs/mcp-server.md)
- [Multiple Bundle Sources specification](https://github.com/prulloac/weave-docs/blob/main/specs/multi-bundle.md)
- [Workspace and Source Registry decision](https://github.com/prulloac/weave-docs/blob/main/architecture/adr/0007-workspace-and-source-registry.md)
- [Agent skills](https://github.com/prulloac/weave-skills) — tested CLI workflows for agents
- [CLI reference](../../README.md#shipped-commands)
