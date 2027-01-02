# Connect an Agent to a Kumonosu Workspace

This guide shows how to build a durable Kumonosu workspace, keep adding bundles to it from the CLI, and
serve it to an agent over MCP. A workspace is the long-lived unit: one manifest, one SQLite index and
a set of named bundle sources.

```text
bundles/notes ─┐
bundles/docs  ─┼─► kumonosu.workspace.yaml + index.db ─► kumonosu mcp --workspace ─► agent
bundles/work  ─┘
```

The full behavioral contract is in the
[Workspace and Source Registry specification](https://github.com/prulloac/kumonosu-docs/blob/main/specs/workspace.md).

> **Availability:** workspace support ships in `v0.7.0`. For development builds, use
> `go install github.com/prulloac/kumonosu/cmd/kumonosu@main`.

## 1. Install Kumonosu

Linux or WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/prulloac/kumonosu/main/scripts/install.sh | sh
kumonosu --version
```

Windows PowerShell:

```powershell
irm https://raw.githubusercontent.com/prulloac/kumonosu/main/scripts/install.ps1 | iex
```

`kumonosu` is a single static binary. The installer puts it in a user-level bin directory and never needs
`sudo` or administrator rights. For a development build, use the `go install` command above and
adjust the binary path in the OpenCode configuration to `$(go env GOPATH)/bin/kumonosu`.

## 2. Create a workspace

```sh
kumonosu workspace init ~/kumonosu-workspace
```

This writes `~/kumonosu-workspace/kumonosu.workspace.yaml`:

```yaml
version: 1
sources: {}
```

The index defaults to `~/kumonosu-workspace/.kumonosu/index.db`. You can choose another path:

```yaml
version: 1
index: ~/.kumonosu/workspaces/project.db
sources: {}
```

`kumonosu.workspace.yaml` is the source of truth for which bundles belong to the workspace. It is a
normal file, so you can commit it or edit it by hand.

## 3. Add bundles

```sh
kumonosu source add notes ~/notes --workspace ~/kumonosu-workspace
kumonosu source add docs ~/project/docs --workspace ~/kumonosu-workspace
kumonosu source add work ~/work/knowledge --workspace ~/kumonosu-workspace
```

Each `source add`:

1. validates the alias and path;
2. writes the source into `kumonosu.workspace.yaml`;
3. ingests the bundle into the workspace index;
4. records the source as `active`; a failed first ingest leaves it `indexing` and unserved.

Check the registry:

```sh
kumonosu source list --workspace ~/kumonosu-workspace
kumonosu source list --workspace ~/kumonosu-workspace --json
kumonosu source show notes --workspace ~/kumonosu-workspace --json
```

Aliases must match `[a-z0-9][a-z0-9-]*`. `contract`, `kumonosu` and `workspace` are reserved. The same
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
kumonosu ingest --workspace ~/kumonosu-workspace --permissive --json  # keep dirty docs as synthetic
kumonosu ingest --workspace ~/kumonosu-workspace --strict --json      # fail on invalid documents
```

## 4. Update the workspace without restarting the agent

Remove a source from the registry and stop serving it:

```sh
kumonosu source remove work --workspace ~/kumonosu-workspace
```

Its index rows are retained. Delete them too with `--prune`:

```sh
kumonosu source remove work --workspace ~/kumonosu-workspace --prune
```

Re-index every source in the workspace:

```sh
kumonosu ingest --workspace ~/kumonosu-workspace --json
kumonosu sync --workspace ~/kumonosu-workspace --json
kumonosu rebuild --workspace ~/kumonosu-workspace --json
```

If you edit `kumonosu.workspace.yaml` by hand, run one of those commands to apply the change when no
server is watching:

```sh
$EDITOR ~/kumonosu-workspace/kumonosu.workspace.yaml
kumonosu ingest --workspace ~/kumonosu-workspace --json
```

When `kumonosu mcp --workspace --watch` is running, it watches the manifest and every active source root,
indexes newly added sources, marks manifest-removed aliases `removed`, syncs changed roots and swaps
the served set without restarting the server. A failed first index stays `indexing` and unserved; a
failure after a successful index marks the source `degraded` and keeps its last snapshot.

## 5. Start the MCP server

MCP always reads SQLite; there is no in-memory server mode. In workspace mode the server uses the
manifest `index` (default `<workspace>/.kumonosu/index.db`) unless `--db` overrides it. Bundle MCP
mode (`kumonosu mcp --bundle`) instead requires an explicit `--db`, a configured `db` in the config
file, or `KUMONOSU_DB`; the built-in `~/.kumonosu/index.db` default does not implicitly enable bundle
MCP persistence, and startup exits `2` if none is configured.

For a local agent that speaks MCP over stdio:

```sh
kumonosu mcp --workspace ~/kumonosu-workspace --stdio
```

Keep the workspace index current and pick up newly added sources:

```sh
kumonosu mcp --workspace ~/kumonosu-workspace --watch --stdio
```

For a local TCP service:

```sh
kumonosu mcp --workspace ~/kumonosu-workspace --listen 127.0.0.1:7331 --token change-me
```

- `--workspace` accepts a directory or the manifest file.
- `--db` overrides the index declared in the manifest.
- `--watch` requires a writable index and reconciles the manifest and every active source root.
  Bundle `--watch` requires an explicit `--db`; workspace watch uses the manifest index.
- Non-loopback `--listen` requires `--token`.
- The server is read-only to clients: they cannot add bundles or choose filesystem paths.
- The removed `--no-db` flag is rejected with exit `2`; a config file containing `no_db` or a set
  `KUMONOSU_NO_DB` fails startup with `CONFIG_INVALID` (exit `2`).

Only one process writes the index at a time. `kumonosu mcp --workspace --watch` acquires the writer lock
at startup; if another writer holds it, startup exits `1` with `INDEX_LOCKED`. Non-watch readers are
unaffected.

## 6. Connect OpenCode

OpenCode V2 uses `mcp.servers`. If Kumonosu is installed in WSL and OpenCode runs on Windows, launch it
through `wsl.exe`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "kumonosu": {
        "type": "local",
        "command": [
          "wsl.exe",
          "-d", "Ubuntu",
          "--",
          "/home/YOU/.local/bin/kumonosu",
          "mcp",
          "--workspace", "/home/YOU/kumonosu-workspace",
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
opencode mcp add kumonosu --global -- \
  wsl.exe -d Ubuntu -- \
  /home/YOU/.local/bin/kumonosu mcp \
  --workspace /home/YOU/kumonosu-workspace \
  --watch --stdio
```

Then confirm the connection:

```sh
opencode mcp list
```

Or open `/mcps` in OpenCode. Configuration reloads automatically; no restart is needed.

If Kumonosu is installed natively on Windows, use `kumonosu.exe` and Windows paths:

```jsonc
"command": ["kumonosu", "mcp", "--workspace", "C:\\Users\\YOU\\kumonosu-workspace", "--watch", "--stdio"]
```

## 7. What the agent can do

Tools:

| Tool | Use |
| --- | --- |
| `kumonosu_search` | Search the persisted snapshot; hybrid (keyword + BM25 + fuzzy) is the default |
| `kumonosu_explain` | Explain ranking evidence; use only to debug ranking |
| `kumonosu_show` | Read one concept, including metadata, links and backlinks |
| `kumonosu_list` | Filter metadata by type, tag or status without a query |
| `kumonosu_graph` | Graph navigation: `operation` `neighbors` (default), `path` or `backlinks` |
| `kumonosu_audit` | Conformance and graph-quality report |

Workspace servers are read-only; `kumonosu_store` is exposed only by default on single-bundle SQLite
servers (and can be disabled with `--read-only`). Legacy tool names (`kumonosu_sources`,
`kumonosu_contract`, `kumonosu_relate`, `kumonosu_path`, `kumonosu_backlinks`) remain callable aliases but are
not advertised in `tools/list`.

Resources:

- `kumonosu://workspace/sources` — the live source registry with counts and provider, URI, ref and
  commit provenance for git-backed sources; plain single-bundle servers return `[]`.
- `kumonosu://workspace/concepts` — the concept catalog across active sources.
- `kumonosu://workspace/stats` — aggregate and per-source counts.
- `kumonosu://contract` — operations contract metadata.
- `kumonosu://source/<alias>/concept/<id>` — one concept from a named source.
- `kumonosu://source/<alias>/bundle/index` and `.../bundle/stats`.
- `kumonosu://blob/<id>` — opaque blob bytes.

`kumonosu://bundle/index` is the bundle's root `index.md` entries, not a concept catalog. In workspace
mode it is rejected: use `kumonosu://workspace/concepts` or the source form.

Tell the agent to read `kumonosu://workspace/sources` when it needs the source catalog, then use
`kumonosu_list` or `kumonosu_search` to find a concept before reading it with `kumonosu_show`. Use
`kumonosu_graph` for neighborhoods, shortest paths and backlinks. Pass `source` on a tool call to
scope it:

```json
{
  "name": "kumonosu_search",
  "arguments": {"query": "token rotation", "source": "notes", "mode": "hybrid"}
}
```

An unqualified target that exists in more than one source fails with `INVALID_REQUEST`; the agent
must qualify it as `alias:id`.

## 8. Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `WORKSPACE_NOT_FOUND` | No manifest at or above the current directory. Pass `--workspace` or run `kumonosu workspace init`. |
| `WORKSPACE_INVALID` | Unknown `version`, duplicate alias/path or a malformed manifest. Fix `kumonosu.workspace.yaml`. |
| `INVALID_REQUEST: invalid source alias` | Use lowercase letters, digits and dashes; do not use reserved aliases. |
| `SOURCE_NOT_FOUND` | The alias is not registered. Run `kumonosu source list`. |
| `INDEX_LOCKED` | Another writer holds the index; stop it or wait for its reconcile pass. |
| Source status `degraded` | A later sync failed after a successful index; the last snapshot stays served. Fix the root and sync again. |
| Source status `indexing` with a running server | The first sync has not completed or failed; the source is not served. Fix the root and run `kumonosu ingest --workspace <dir> --json`. |
| Agent sees no keyword hits | Documents lack `type`/`keywords`, or the bundle was indexed permissively. Fix the frontmatter and re-ingest. |
| MCP server never starts | Check absolute paths, that the binary is on the agent's `PATH` (or use `wsl.exe`), and that `--stdio` is present. Bundle mode also needs `--db`, configured `db` or `KUMONOSU_DB`; workspace mode uses the manifest index unless `--db` overrides it. Diagnostics go to stderr. |
| `INVALID_REQUEST: bundle derived index incomplete` | The index migrated from an older schema or has an outdated derived-index marker. Run `kumonosu rebuild --workspace ~/kumonosu-workspace --json` (or `kumonosu rebuild <path> --db <file>` for a bundle) before serving. |
| `CONFIG_INVALID: ... no_db ...` or `KUMONOSU_NO_DB ...` | Both were removed. Remove `no_db` from the config file and unset `KUMONOSU_NO_DB`; run `kumonosu ingest` or `kumonosu sync` to index before reading. |

## Related

- [Workspace and Source Registry specification](https://github.com/prulloac/kumonosu-docs/blob/main/specs/workspace.md)
- [MCP Server specification](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-server.md)
- [Multiple Bundle Sources specification](https://github.com/prulloac/kumonosu-docs/blob/main/specs/multi-bundle.md)
- [Workspace and Source Registry decision](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/adr/0007-workspace-and-source-registry.md)
- [Agent skills](https://github.com/prulloac/kumonosu-skills) — tested CLI workflows for agents
- [CLI reference](../../README.md#shipped-commands)
