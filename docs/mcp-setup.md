# MCP Setup

## Overview

gitcode-mcp provides two MCP transport modes:

1. **stdio** — single-client, local process. Recommended for editor integrations that spawn the server as a child process.
2. **HTTP/SSE** — multi-client, shared cache. Recommended when multiple agents or clients need to query the same local cache.

Both modes serve the same MCP tools over the same JSON-RPC 2.0 protocol.

For restricted agent instances, see [instance capability policy](capability-policy.md):
trusted YAML allow/deny profiles hide tools and enforce the same ceiling at
CLI/service/IPC/worker/Admin boundaries. Policy status is content-free; profiles
cannot be selected by an MCP caller.

The isolated LocalGit epic also has an explicit `service.mode: local` profile.
It discovers only its local project tools, not the remote/cache catalog below;
see [Local project setup and tool contracts](local-git-project-format.md#climcp-first-usable-checkpoint-g4).
No cache, credentials or embedding provider is bootstrapped by that profile.
Final feature rollout still requires the epic's integrated review/CI evidence.
Private Git bundle export/restore is a [confirmed CLI handoff](local-git-project-format.md#private-git-backup-and-restore-g7),
not an MCP file-upload or storage-selector tool. After restore or derived-cache
loss, the same project tools preserve exact citations/history and original-key
receipt replay; source authority never moves into the derived index.

Local project search defaults to cache/provider-free `fulltext` through
`local_project_search`. Explicit `hybrid` and write-policy-gated
`local_project_index` use only a registered pre-provisioned local-boundary
profile and the existing disposable repository-document index; they never set
up models or contact GitCode. See the linked G5 contract for bounds, exact
entity citations and requested/effective-mode fallback.

`local_project_list` / `local_project_search` also accept issue metadata
`status`, exact `labels`, `labels_match: all|any`, and literal case-sensitive
`title_contains`. They evaluate the exact Git snapshot, not the cached-source
queries below. List applies predicates before pagination (`kind=issue` is
required); search applies them before lexical/semantic candidates. Omit search
text with actual predicates for `metadata_only` results without an index or
provider request. Get/history do not accept these query fields. See
[LocalGit metadata bounds, CLI examples and citation semantics](local-git-project-format.md#issue-metadata-predicates).

For a strict-local listing, use `local_project_list` with the exact registered
`project` selector and `kind: "issue"` for issues. Calling the GitCode cache tool
`list_sources` in strict-local mode does not contact the daemon or GitCode.
The error points to the local listing tool when it is permitted; a policy
that hides the local tool is not bypassed.

## Cached source query contract

CLI `list` / `search` (`search_sources` alias) and MCP `list_sources` /
`search_sources` share source filters and service results. Both accept
`provenance` (`--provenance`) and extensible cached `kind` values. Built-in
kinds include `issue`, `issue_comment`, `wiki`, `pull_request`, and
`pr_comment`; locally ingested kinds remain valid. Omit a filter to include all values. A filter with no
matching records is not a request to sync or repair the cache.

Both default to 20 results, accept explicit limits 1..100 and a nonnegative
offset. Successful lists, searches, and standalone backlinks report
`has_more`, `page_scope`, and `next_offset` when more rows are available.
MCP and CLI text results put the continuation and cache coverage before
the result rows, so a client showing only the start of one reply can still
see whether it should continue. Read each reply separately; a client can
still omit a later reply entirely when displaying several long replies together.
Reuse the same query and filters with the returned offset; a terminal page
omits `next_offset`, even if it is full. CLI `list` no longer treats an
omitted limit as an unbounded dump. Explicit zero/negative/excessive limits
return `invalid_query`. Aggregate sync-status keeps its separate coverage
contract and is not truncated by the source-list default.

Search defaults to hybrid with visible fallback evidence; explicit `full_text`
does not call an embedding provider. CLI JSON and MCP `structuredContent`
contain the same service result, including provenance, citations and fallback.
The MCP text hit includes a JSON-quoted `stable_source_id` (the structured
hit's `id`). Pass that string value unchanged to `get_source` with the same
`repo_id`; the displayed path is not a cache identity.
Error envelopes differ: CLI uses `failure_class` and an exit code, while MCP
uses JSON-RPC `error.data.code`.

`cached_matches` covers the local matching records, including metadata-only
queries and lexical fallbacks. `hybrid_candidate_window` covers the ranked
candidates of the effective hybrid call only. Changing the offset can
expand that window and change the fusion order; an exhausted hybrid window
does not prove there are no other matches. Neither scope is a snapshot
cursor or provider inventory: cache changes between calls can shift rows.

Lists, searches, and standalone backlinks report `cache_read.state`:
`matches`, `cache_empty` (no source records in the selected repository
cache), `no_cached_matches` (no first-page match in a nonempty cache), or
`page_exhausted` (no rows at the requested nonzero offset in this page
scope). A plain list against an empty repository cache retains its
`cache_empty` error; exact source and backlink target misses retain
`not_found` with `cache_read.state=record_not_cached`.
All these outcomes report `cache_read.remote_coverage=unknown`. A recent
`updated_at` on a cached record says nothing about uncached records.
For a cache miss, follow the explicit scoped refresh in `remediation` when
available. A read-limited instance hands off to an operator or authorized
instance instead. Keep the same cache, including any CLI `--cache-path`
override. After a successful exact refresh, retry with its returned stable
source ID rather than guessing which alias the cache stored. No cached read
runs the refresh itself.

### Issue metadata selection

`list_sources` and `search_sources` accept `status`, `labels` (at most 32
distinct names), `labels_match: all|any` (default `all`), and `title_contains`.
Predicates combine by AND. Labels match exact case-sensitive Unicode names:
spaces, commas and punctuation are literal, with no case folding or Unicode
normalization. Names must be nonblank, at most 128 characters, without NUL or
newlines. `title_contains` is a literal case-sensitive substring of at most
512 characters, not FTS, regex or wildcard syntax. Omitted/empty lists and
empty strings remove that predicate; null metadata arguments are invalid.
Unknown label names produce a valid empty result.

```json
{"repo_id":"example/repo","kind":"issue","status":"open","labels":["bug"]}
```

Pass this to `list_sources` to list cached open issues labelled `bug`. To
`search_sources`, pass the same object plus `title_contains: "Bootstrap"`
to constrain titles. Omit `query` for metadata-only selection: both list and
metadata-only search need neither embeddings nor live GitCode. Add `query`
for ordinary hybrid/full-text retrieval within the selected metadata cohort.
Filters are applied before candidate limits/top-k and again to semantic/ID
boosts; provider fallback cannot widen them. Pagination follows filtering.

```sh
gitcode-mcp list --repo example/repo --kind issue --status open --filter-label bug
gitcode-mcp search --repo example/repo --status open --filter-label mcp --title-contains Bootstrap
gitcode-mcp search --repo example/repo --status open --filter-label 'area, 中文' --filter-label bug --labels-match any 'retry failures'
```

`--filter-label` is repeatable and never comma-splits; the existing write
`--labels` option is unchanged. Results include applied `filters` with scope
`cached_sources` and `label_evidence=positive_membership_only_unknown_excluded`.
Only positively cached membership qualifies. Nil/legacy unknown labels do not
prove absence, and no result or empty page certifies complete/current remote
coverage. Explicit sync refreshes metadata; queries never repair/sync it.
Search Lab in protected Admin offers the same filters and bounded pagination;
metadata-only comparisons do not embed. These are cached-source operations,
not new fields on the separately versioned `local_project_*` Git-authority
contracts. Local project queries retain their existing declared capabilities.

Standalone CLI `backlinks` and MCP `source_backlinks` use the same default 20,
explicit 1..100 and nonnegative overflow-safe offset policy. They return the
actual requested page of incoming sources, ordered by stable source id, with
the canonical target id and applied limit/offset. Aliases remain repo-scoped;
an exhausted page is an empty array. This query never syncs GitCode. The
embedded backlinks are only included in the explicit full detail view.

### Typed incoming relationships

Use `source_relationships` (MCP) or `relationships` (CLI) when you need
typed edges rather than the legacy backlinks summary. Pass the exact cached
target stable ID, not a provider ID, URL, or shorthand. For example:

```json
{"repo_id":"example/project","target_id":"ISSUE-42","edge_type":"mention","source_kind":"pr_comment"}
```

```sh
gitcode-mcp relationships --repo example/project ISSUE-42 --edge-type mention --source-kind pr_comment
```

Filter with exact `edge_type`, `source_kind` and/or `origin`. The latter
distinguishes `stored_link` (such as a parent or milestone) from
`extracted_text` (a parsed body mention). An edge has one row per source,
target, type and origin; a parent and mention from the same source remain
two rows. `evidence.kind` identifies the basis, and extracted evidence
also includes an opaque revision fingerprint. There is no verified provider
relation ingestion in this cache; `provider_confirmed` currently returns
no edges. Source provenance does not prove a provider relation.

The page uses the usual default 20, limit 1–100, and `has_more` /
`next_offset` on unchanged cached rows. Inspect `coverage.mentions`
separately, even when `relationships` is empty: `backfill_state` distinguishes
`schema_unavailable`, `not_started`, `in_progress`, `complete` and
`not_applicable`; `target_locator` says whether the stable target has an
unambiguous cached number. Backfill state describes durable historical
traversal, not whether new writes already have mention entries. Completed
traversal is subject to per-source limits and cannot establish remote or
exhaustive text coverage. Never infer absence from an empty local page.

This is a cache-only graph read, not lexical or hybrid ranking. It never
loads source bodies, fetches GitCode, runs a migration, or advances backfill.
No new graph viewer is introduced in Admin.

### Bounded cached detail and PR discussions

CLI and MCP default to `view=bounded` for `get` / `get_source` and
`pr-discussions` / `list_pr_discussions`. These reads never fetch from GitCode
or an embedding provider. The byte budget measures the compact JSON result
(not CLI indentation, MCP text, or the protocol envelope): 16384 bytes by
default, configurable from 1024 through 65536 via `max_bytes` / `--max-bytes`.
If source or thread metadata cannot fit with a unit of progress, the call
returns an explicit error. Raise the budget or deliberately use the legacy view.

- **Read a body:** `get_source` with `repo_id` and `id` returns the cached
  record with a UTF-8 body slice; it does not hydrate embedded links or
  backlinks. Use `source_backlinks` to page incoming metadata. When
  `body_page.has_more` is true, call again with the same ID and
  `body_offset: <body_page.next_body_offset>` (`--body-offset` in CLI).
  Concatenate the structured `body` values directly. Offsets count bytes in
  the cached body, not code points or bytes in the escaped JSON. A window
  containing malformed UTF-8 returns `cached_body_invalid_utf8`, not an
  unusable continuation. The legacy view still uses normal JSON rendering.
- **Read PR discussion metadata:** pass `repo_id` and the PR `number`;
  `limit` counts comments across grouped threads (default 20, range 1–100).
  With the same `unresolved_only` filter, pass the returned `next_offset` as
  `offset` when `has_more` is true. Thread fragments preserve ID, resolution
  and reply target; `partial` means the page did not return the entire cached
  thread. `comment_offset` and `cached_comment_count` are within the thread.
  `root_comment_id` is available on later fragments when the cached group
  has one parentless comment; it is not guessed for ambiguous groups.
  `bodies_omitted` means read each needed comment with `get_source` using its
  `source_id`, not its provider `id`. If an older cache retains metadata but
  has lost the source row, `body_unavailable` marks the comment; its ID and
  thread context remain visible without advertising a usable body.

Both continuations are for an unchanged cache, not snapshot cursors or proof
of live completeness. Discussion grouping reads metadata for the selected PR
to preserve thread-level state, but it does not load source bodies. To migrate
an existing caller that parses embedded outgoing or incoming links or all
discussion replies in one call, explicitly use `view: "full"`
(`--view full` in CLI) while moving to the paged path. The full view preserves
the old shape and is not byte- or item-limited. Admin does not expose a
grouped discussion/detail reader; no Admin endpoint changes here.

## Stdio mode

### Starting the server

```sh
gitcode-mcp --mcp
```

Or equivalently:

```sh
gitcode-mcp mcp serve --transport stdio
```

For MCP help without starting the server:

```sh
gitcode-mcp mcp --help
```

### Client configuration (generic)

Configure your MCP client to launch:

```json
{
  "command": "gitcode-mcp",
  "args": ["--mcp", "--cache-path", "/path/to/cache.db"]
}
```

Stdio mode uses stdin/stdout for JSON-RPC frames. stderr carries diagnostics.

### Repo-local cache configuration

When the MCP client launches `gitcode-mcp` from inside a Git worktree, the server can use a repo-local cache without a per-client `--cache-path`. Bootstrap the worktree once:

```sh
gitcode-mcp repo init-local \
  --repo example-owner/example-repo \
  --owner example-owner \
  --name example-repo
```

Then launch:

```json
{
  "command": "gitcode-mcp",
  "args": ["--mcp"]
}
```

The command creates `.gitcode/gitcode-mcp.yaml` with `cache_mode: repo-local`, records the repository binding in `<git-worktree>/.gitcode/mcp/cache.db`, and ensures generated state is ignored:

```gitignore
.gitcode/mcp/
```

It does not sync data. Run `gitcode-mcp sync --repo example-owner/example-repo ...` separately when the cache should be populated.

Command-line `--cache-path`, `GITCODE_MCP_CACHE_DIR`, and global `cache_path` still override repo-local discovery.

## HTTP/SSE mode

### Starting the server

```sh
gitcode-mcp mcp serve --transport http-sse --bind 127.0.0.1:9020
```

Use a localhost bind address unless you explicitly intend to expose the server to other clients.

To use another fixed port:

```sh
gitcode-mcp mcp serve --transport http-sse --bind 127.0.0.1:9021
```

### Endpoints

| Endpoint | Method | Description |
|---|---|---|
| `/health` | GET | Returns 200 if the server process is alive |
| `/ready` | GET | Reports MCP transport/diagnostic readiness without opening the cache or resolving credentials |
| `/sse` | GET | SSE endpoint for server-to-client events |
| `/message` | POST | JSON-RPC request endpoint |

### Health check

```sh
curl http://127.0.0.1:9020/health
```

Expected: HTTP 200.

### Readiness check

```sh
curl http://127.0.0.1:9020/ready
```

Returns a JSON object with `ready` boolean and optional `code`/`message`.

Expected readiness codes:

| Code | Meaning |
|---|---|
| `transport_ready` | Transport ready; cache/provider readiness is evaluated only by a requested dependent tool |
| `bootstrap_busy` | Transport ready while another requested tool initializes its dependencies |
| A cache/bootstrap diagnostic | Transport and daemon observations remain ready, but dependent tools are degraded |
| `service_unavailable` | Transport is closing |
| `operation_cancelled` | Readiness request was cancelled |

`ready: true` does not prove cache or live-write readiness. Discovery and daemon
observations remain available with an unusable cache. See
[Daemon observation](daemon-observation.md) for bounds and typed handoffs.

### Client configuration (generic HTTP/SSE)

Configure your MCP client with the server URL:

```json
{
  "transport": "sse",
  "url": "http://127.0.0.1:9020"
}
```

### MCP tool access

MCP tool access defaults to `write`, which exposes both read and write tools. This changes discovery only: every mutation still requires `write_mode: "live"` and passes the existing credential, provider, idempotency, audit, and cache-readiness gates.

Select a read-only MCP session explicitly:

```yaml
mcp:
  tools:
    access: read
```

or:

```sh
GITCODE_MCP_TOOL_ACCESS=read gitcode-mcp --mcp
```

In read-only mode the server exposes cache/read/status tools and hides live/cache mutation tools from `tools/list`. A direct `tools/call` for a disabled mutation tool returns `tool_disabled_by_policy` before argument validation, credential resolution, network access, or cache mutation. Set access to `write` explicitly when overriding a read-only parent configuration.

Read-only Codex MCP example:

```json
{
  "command": "gitcode-mcp",
  "args": ["--mcp"],
  "env": {
    "GITCODE_MCP_TOOL_ACCESS": "read"
  }
}
```

Write-enabled Codex MCP example:

```json
{
  "command": "gitcode-mcp",
  "args": ["--mcp"],
  "env": {
    "GITCODE_MCP_TOOL_ACCESS": "write"
  }
}
```

Use separate config files or keyring accounts when different agents need different credentials:

```json
{
  "command": "gitcode-mcp",
  "args": ["--mcp"],
  "env": {
    "GITCODE_MCP_CONFIG": "/path/to/gitcode-mcp-write.yaml",
    "GITCODE_MCP_TOOL_ACCESS": "write",
    "GITCODE_MCP_KEYRING_ACCOUNT": "codex-write"
  }
}
```

The keyring account is non-secret metadata. The token remains in the OS keyring entry selected by `credential.keyring_service` and `credential.keyring_account`.

Zed stdio example for a repo-local cache:

```json
{
  "gitcode-mcp": {
    "command": "gitcode-mcp",
    "args": ["--mcp"],
    "env": {
      "GITCODE_MCP_TOOL_ACCESS": "read"
    }
  }
}
```

MCP startup and discovery do not resolve credentials or initialize the cache.
An explicitly requested live lifecycle tool resolves credentials lazily and
selects the live provider; missing credentials never fall back to fixture writes.
Use `--offline` or `--fixture` only for deterministic fixture sessions. `doctor`
reports `tool_access`, provider mode, and an explicit cache bootstrap diagnostic
when needed. Feedback submission readiness is evaluated by `feedback_status`,
not as a hidden discovery-side credential lookup. Explicit `prepare_feedback`
uses that same readiness projection; neither operation probes GitCode.

### Least-privilege cache refresh

`read` is a coarse **no mutation** ceiling, not merely "no remote writes".
It deliberately hides `sync_live`, which performs `remote_read` and
`local_cache_write`, but **not** `remote_write`. Existing cached reads work
without it. Sync/feedback discovery publishes these finite effects under
`_meta.gitcode_mcp.effects`; denied calls include `effects` without executing
the tool. These annotations describe effects, not permission or readiness.

An operator who authorizes local refresh but not GitCode mutations can use this
trusted machine/deployment policy (see [policy authority and restart rules](capability-policy.md)):

```yaml
mcp:
  tools:
    access: write
capabilities:
  schema: 1
  profile: cached_reader_sync
  profiles:
    cached_reader_sync:
      allow: [repo_status, sync_live, list_sources, get_source, search_sources]
```

Here `write` only lifts the coarse transport ceiling; the explicit allowlist
still denies remote mutations, feedback submission, indexing and machine setup.
An existing tighter trusted ceiling still wins. Clients cannot widen grants
by changing arguments/environment; ask the operator and restart the instance.
Do not replace a deliberate read-only role with broad write access.

After the repository is already bound and a credential is configured, call:

```json
{"repo_id":"example/project","issues":true,"max_pages":1,"max_records":100,"per_page":100}
```

with `sync_live`, inspect its bounded traversal/continuation result, then use
`get_source` with a returned stable id or `list_sources`/`search_sources`.
For a known issue, `{"repo_id":"example/project","remote_alias":"issue:7"}`
is a targeted sync instead. No `write_mode=live` is needed for this remote-read
operation. Missing credential/binding/schema prerequisites need their explicit
handoff; sync never silently grants authority or changes remote GitCode data.
Use `mode=full_text` when search must avoid an embedding-provider request.

### MCP tools exposed

Tools are available in both transport modes. Read-only mode lists the cache/read/status subset; write mode lists all current tools:

| Tool | Description |
|---|---|
| `service_observability` | Bounded daemon summary separating execution and observation health; no cache/provider bootstrap |
| `service_metrics` | Fixed-catalog sampled metrics and up to 60 minute buckets; unavailable values stay null |
| `service_events` | Bounded retained events with finite outcome/failure filters, opaque joins, and whole-query cursor fencing |
| `search_sources` | Hybrid source search by default; lexical results always participate, semantic chunks are grouped into source citations, and `mode=full_text` disables the embedding branch |
| `get_source` | Get a bounded cached source body by stable id; continue using the returned byte offset |
| `list_pr_discussions` | Page cached PR review metadata and reply targets; request bodies separately |
| `list_sources` | List cached sources with kind/status/limit/offset |
| `list_chunks` | List cached index chunks |
| `search_chunks` | Search cached index chunks by full-text/token query; not fuzzy or semantic |
| `get_snippet` | Get a cached chunk snippet |
| `stale_index_report` | Report missing or stale index state |
| `recent_changes` | List recently updated cached sources |
| `link_check` | Check cached source links for unresolved targets |
| `cache_status` | Report cache storage, WAL, count, and index-warning status |
| `source_backlinks` | List sources that link to the given id |
| `source_relationships` | Page typed incoming relationships by stable target and report mention coverage |
| `resolve_id` | Resolve a stable id or alias to its local record |
| `sync_status` | Check sync status for a source or the whole cache |
| `export_snapshot` | Export a deterministic snapshot |
| `diff_snapshot` | Diff two snapshots |
| `repo_status` | Discover configured stable repository IDs, or report a selected binding's binary, schema and cache status |
| `get_repo_metadata` | Explicit bounded live repository identity, optional provider-reported `private` and default branch; not an independent accessibility check or cache binding status |
| `list_repo_labels` | Explicit complete bounded live standalone-label list with cache refresh, including read-only descriptions |
| `create_repo_label` | Audited standalone label definition by name/color; never assigns an issue; caller key and live intent required |
| `maintenance_status` | Report sanitized daemon-managed cache, backfill frontier, content generation, and RAG coverage state |
| `maintenance_plan` | Build a deterministic, path-free plan for the selected MCP cache and requested refresh/RAG policy |
| `enable_cache_maintenance` | Apply an already rendered plan with `write_mode=live` and an idempotency key; machine-level installs/downloads return a CLI handoff |
| `repository_docs_sources` | Discover opaque repository-document selectors for `repo_id`, scoped to the MCP process's selected cache; no local path is returned |
| `repository_docs_policy` | Resolve the committed repository-document corpus policy at an exact local Git revision without fetching; `repo_id` auto-selects a sole authority |
| `repository_docs_plan` | Plan bounded index cost and typed exclusions without embedding calls; `repo_id` auto-selects a sole authority |
| `repository_docs_status` | Inspect metadata-only revision-set and vector coverage using opaque Git/worktree references; `repo_id` auto-selects a sole authority |
| `repository_docs_search` | Search exact local Git blobs with bounded digest-verified citations; `repo_id` auto-selects a sole authority and `mode=fulltext` requires no provider or index |
| `repository_docs_index` | Submit daemon-owned indexing; `repo_id` auto-selects a sole authority, while ambiguous cases require an exact opaque selector; document text is never persisted |
| `sync_live` | Explicit remote read + local cache write, never a remote mutation; foreground omission is a bounded preview with traversal/continuation evidence |
| `feedback_status` | Report side-effect-free preparation/submission readiness, build-owned destination and prerequisite handoffs |
| `prepare_feedback` | Prepare and deduplicate a context-rich public-safe dogfood report; incomplete context returns targeted questions without creating an issue |
| `submit_feedback` | Submit a complete prepared report through the audited write lifecycle; missing context is a hard no-write boundary |
| `create_issue` | Create a live issue through the audited write lifecycle |
| `add_issue_comment` | Add a live issue comment through the audited write lifecycle |
| `update_issue_comment` | Update a live issue comment through the audited write lifecycle |
| `update_issue` | Update live issue metadata through the audited write lifecycle |
| `create_pr` | Create a live pull request through the audited write lifecycle |
| `update_pr` | Update live pull request metadata through the audited write lifecycle |
| `merge_pr` | Merge an authorized reviewed PR at a required expected head SHA through the existing audited lifecycle |
| `list_milestones` | List live repository milestones and refresh cached milestone records |
| `list_push_remote_mirrors` | List live repository push mirrors and refresh credential-redacted cached records |
| `trigger_push_remote_mirror` | Trigger one configured push mirror through the audited write lifecycle |
| `wait_push_remote_mirror` | Poll sanitized mirror status until finished, failed, or timed out |
| `create_milestone` | Create a live milestone through the audited write lifecycle |
| `update_milestone` | Update live milestone metadata through the audited write lifecycle |
| `set_issue_milestone` | Assign a live issue milestone through the audited write lifecycle |
| `clear_issue_milestone` | Clear a live issue milestone through the audited write lifecycle |
| `add_pr_comment` | Add a live pull request comment through the audited write lifecycle |
| `add_pr_review_comment` | Create a live inline pull request review comment through the audited write lifecycle |
| `reply_pr_review_comment` | Reply inside a live pull request review discussion with list readback |
| `link_pr_issue` | Link a pull request to an issue through the GitCode relation API with fallback |
| `create_page` | Create a live wiki page through the audited write lifecycle |
| `update_page` | Update a live wiki page through the audited write lifecycle |
| `delete_page` | Delete a live wiki page through the audited write lifecycle |
| `add_label` | Add a label to a live issue through the audited write lifecycle |
| `index_repo` | Build or refresh the local cache index, including explicit full-text repair; local write only |
| `auth_status` | Report redacted credential presence and source metadata |
| `doctor` | Report structured server health diagnostics |

MCP write tools require `write_mode: "live"` and use the same service write path as CLI live writes: idempotency keys, provider confirmation, audit records, cache refresh, typed errors, and public-safe diagnostics. `feedback_status` and `prepare_feedback` are intentionally read-only and remain visible in read-only MCP sessions. Feedback readiness distinguishes `configuration_conflict`, `disabled`, `sink_missing`, `repository_unbound`, `credential_missing`, `provider_unavailable`, and `ready` without a provider probe; `tools/list` embeds that state in the `submit_feedback` definition before a model selects it. `submit_feedback` is visible only in write-enabled sessions, requires `write_mode: "live"` plus a caller-provided idempotency key, and can write only to the immutable build-owned repository (`urandon/gitcode-mcp` in official builds). Conflicting legacy runtime destinations block submission; callers cannot retarget feedback. Exact fingerprint matches return the existing issue. With `duplicate_policy: suggest`, likely matches require review or `duplicate_override: "create"`; `return_existing` selects the strongest likely match without writing. `repo_status` identifies the running binary and cache together: it reports effective binary version/commit metadata, detected and expected cache schema versions, cached issue/comment counts, and the durable issue-comment queue summary. This makes an outdated binary, pending comment drain, and missing cached comments distinguishable without consulting the live API. `sync_live` exposes unambiguous `issue_comments` and `pr_comments` selectors. Its legacy `comments` selector follows the selected parent collection: `issues + comments` drains issue comments, `pulls + comments` syncs pull request comments, and selecting both parent kinds with the generic flag is rejected before any sync work. `comments` without a parent retains pull request comment compatibility. `list_milestones` is read-only and does not require `write_mode`; it refreshes cached milestone records from the live list response. `create_issue` requires `title` and accepts `body`, `labels`, optional `milestone`, and `idempotency_key`. `update_issue` accepts the same milestone selector or `clear_milestone: true`; the fields are mutually exclusive. Milestones are resolved and validated in the configured repository before issue mutation, then verified by issue readback. Successful and idempotently replayed receipts return the resolved stable/remote milestone identity or an explicit cleared marker. `create_milestone` requires `title` and `due_on` because GitCode rejects milestone creation without a due date. The dedicated `set_issue_milestone` and `clear_issue_milestone` tools remain available and use the same resolver/readback contract because GitCode can return `milestone: null` in the immediate issue PATCH response even when assignment succeeds. `add_pr_review_comment` requires `number`, `body`, `path`, and a 1-based current-side file `line`; the adapter derives GitCode's provider coordinates and requires path/line readback before success. The deprecated `position` input is not a diff-hunk offset and, if supplied, must equal `line`. Optional `start_line` must be at or before `line`, and `end_line` must equal `line`. `list_pr_discussions` distinguishes its presentation `id` from `reply_discussion_id` and reports `replyable`; use the provider reply id only when true. `reply_pr_review_comment` requires `number`, `discussion_id`, `parent_comment_id`, and `body`; synthetic ids are live-resolved when possible and otherwise return `discussion_reply_unavailable` before POST. Successful replies still validate the parent, avoid a matching duplicate, and require discussion readback. `link_pr_issue` defaults to `strategy: "auto"`, which first calls the GitCode PR issue relation endpoint. If that endpoint is unsupported, it falls back to a deterministic PR-body marker plus `Fixes #N`. Use `strategy: "description_fallback"` to force the fallback behavior.

Repository binding diagnostics use the runtime context captured when the MCP
server starts, not the current request directory. `repo_status {}` discovers
bindings in the effective cache, without a provider call. It returns
`nothing_bound` only if no bindings exist, otherwise `selection_required`,
the first 100 sorted stable IDs in `available_bindings`, and the total
`available_binding_count`. No binding is selected automatically, even if
there is only one. Choose the intended stable ID and pass it as `repo_id`.
Discovery is subject to the same capability policy as selected status.

An unknown selected value remains `missing`. The response preserves
`selected_repo_id`, returns bounded `available_bindings` hints, and includes
`suggested_repo_id` only for an unambiguous exact name or alias match. Callers
must retry explicitly; the server never silently reroutes repository-scoped
operations. `doctor` reports the same missing-binding recovery fields and
skips derivative cache, sync, and index probes. Registry failures remain
typed errors, not an empty binding list. The runtime response continues to
identify the effective cache path, path source and configuration reference.

Issue read results make identity roles explicit. `get_source`, `list_sources`, `recent_changes`, and `resolve_id` return `stable_source_id` for cache links and `issue_number` for GitCode's repository-local write route; legacy `id` and `remote_alias` remain for compatibility. Issue-targeting MCP writes accept either `number` or `issue_id`. Use `number` only for the repository-local issue number. Use `issue_id` for a stable id such as `ISSUE-76` or a known cached alias such as `issue:76` or `gitcode_issue_id:...`. Resolution is cache-first. If both selectors are present they must identify the same issue, and a cached provider id accidentally supplied as `number` is rejected with an `invalid_query` hint before any remote write.

`update_issue` durably claims its canonical preimage before PATCH. Ambiguous
PATCH/readback outcomes remain fenced; same-key recovery is GET-only and
reports `recovered_after_ambiguous_write`, `write_ambiguous_remote`,
`write_ambiguous_readback_failed`, or `write_conflict` as machine-readable
states.
When canonical milestone readback fails after an issue PATCH, the error may
include `issue_readback` with observed `state`, `milestone_present`, and
`milestone_matches`. For example, `closed`, `true`, `false` means closing was
observed but membership did not match the request, not that the whole write
succeeded. The same bounded fields are available in CLI JSON diagnostics.
Preserve the original key for GET-only reconciliation; an absent observation
does not imply either success or rollback.

For authorized repository bootstrap, `get_repo_metadata` and `list_repo_labels`
are explicit live reads requiring `repo_id`, available under read-only policy.
They do not substitute `repo_status` binding coordinates for provider evidence.
Metadata returns `provider_id`, `owner`, `name`, `full_name`, `private` and
`default_branch`. Optional `private` is the point-in-time boolean returned by GitCode,
not independent proof of anonymous accessibility or historical settings changes.
It was withdrawn in v0.4.1 and restored by the later owner decision in #198.
Missing or null `private` is simply omitted; true and false are preserved exactly.
A present non-boolean or mismatched required identity/default-branch data fails
closed. It is an observation, not a lease or permission for a later write.

`list_repo_labels` fetches bounded pages until an explicit empty terminal page
(requesting 100/page, at most 20 pages) before
publishing a complete list. Malformed, repeated, foreign-repository, duplicate
or bound-exhausted data is an error, never evidence that a label is absent.
Descriptions are read-only. Cached `LABEL-<provider-id>` sources remain readable
through `get_source` without GitCode access; labels are not assigned to issues.

```json
{"repo_id":"example-owner/example-repo","name":"state:ready","color":"#0f766e","write_mode":"live","idempotency_key":"bootstrap-label-ready"}
```

Pass that object to `create_repo_label`. It requires all five fields and accepts
no description, issue number, arbitrary destination or replacement-label set.
An existing name is a conflict, not an implicit recolor. The service durably
claims the key before one form-urlencoded POST, then requires canonical exact
ID/name/color/repository readback and atomic audit/cache publication. Preserve
the same key and arguments after ambiguity or publication failure: recovery is
GET-only and cannot issue another POST. Server-side key enforcement is not
assumed. The Admin remains a local operator console, not a remote-label editor.

`merge_pr` requires `repo_id`, positive repository-local `number`,
`write_mode: "live"`, a caller-provided `idempotency_key`, and full expected
source head `sha` (40 or 64 hexadecimal characters). Optional `strategy` is
`merge` (default), `squash`, or `rebase`. Unlike the CLI's optional guard, MCP
does not allow an unguarded merge. Check independent review and CI for that
exact SHA before calling; the tool does not certify them or bypass provider
protections. It accepts no destination URL, force, or skip-check input.
The SHA guard checks canonical preflight, not a demonstrated provider-side
conditional write; an external head change between GET and PUT remains a
provider race. Do not infer server-side compare-and-swap from this guard.

This is the same shared service and adapter used by `merge-pr`: one claimed
PUT, canonical merged-state readback, durable cache settlement, and GET-only
recovery after ambiguity. Preserve the same key and arguments when recovering;
never switch keys to blindly repeat a merge. A confirmed receipt includes PR
identity, revision when supplied by the provider, and audit/cache evidence.
`get_source` for `PR-N` immediately returns the confirmed merged graph.
Read-only MCP sessions hide this capability and reject direct calls before
validation or service access. Admin stays a local operator console, not a
remote PR merge UI. See [PR/MR workflow](pr-mr-workflow.md).

### Operational error contract

Milestone list records expose `remote_id` (provider identity), optional `iid`
(repository-local browser identity), and canonical `browser_url` using the
provider-ID path plus verified `?iid=`. Stable `MILESTONE-<remote_id>` remains
authoritative for API selectors; iid is not an API mutation ID. Create/update
and settled same-key replays follow the same URL policy. Explicit listing
refreshes old cached locator aliases; routine cached reads do not contact GitCode.

Milestone writes reject oversized descriptions before HTTP with field-specific
guidance: the maximum is 2000 UTF-16 code units, not bytes/runes. Creation is
open-only (state may be omitted). `update_milestone` requires `title` and `due_on`
for every update; obtain unchanged values explicitly from `list_milestones`
when preserving them. Omitted/empty description preserves it. Both commands use
canonical requested-field readback and durable claims; same-key reconciliation
of a known identity is GET-only. An ambiguous create without a confirmed
identity stays fenced for manual list reconciliation rather than blind retry.

Domain and local-operational failures use JSON-RPC code `-32000`, with a
stable category in the top-level message and a machine-readable `error.data`
object. Agents should branch on `error.data.code` or `failure_class`, not parse
the human `message`:

```json
{
  "code": "missing_repository_binding",
  "failure_class": "missing_repository_binding",
  "operation": "cache_status",
  "repo_id": "example-owner/example-repo",
  "message": "repository binding is not configured",
  "remediation": "call repo_status ...; CLI fallback: gitcode-mcp doctor ..."
}
```

Known cache, repository-binding, local-service IPC, sync, write, and provider
diagnostics retain their typed codes. An unclassified failure is
`internal_error`; it is never mislabeled as `sync_required`. Cache corruption
and local-service connection errors return sanitized summaries rather than raw
database paths, socket addresses, or provider payloads. `cache_status`,
`stale_index_report`, `service_status`, `service_jobs`, and
`service_job_status` include their operation name, and repo-scoped tools include
the selected `repo_id`. Follow `remediation` for the MCP-first recovery and use
the stated CLI fallback when the MCP operation itself is unavailable.

Cache contention errors expose `cache_ref`, holder `operation`, `repo_id`,
`started_at`, and `pid` when known. They never expose the lock/cache path,
filesystem DSN, URL-style query parameters or fragments, or an arbitrary
lock-owner hint. `cache_ref` is an opaque correlation value derived from the
durable cache identity when available.

After an uncertain top-level comment submission, repeat `add_issue_comment`
or `add_pr_comment` with `write_mode: "recover_only"`, the original key, parent
and exact body in the original repository and cache. In the CLI, use
`--recover-only` on `add-issue-comment` or `add-pr-comment`. Recovery-only
uses the original write permission and credential but never sends a POST,
even when the receipt is missing. Do not generate a new key after ambiguity.

A saved POST-bound comment ID can be checked with one bounded parent-page
GET. Only a unique match for the ID, parent, kind and body can settle the audit
receipt and refresh the cache. An absent page match does not prove remote
absence, and body text alone is never confirmation. Follow
`comment_recovery.action` to wait, recover only, check the original cache,
or involve an operator. A completed same-key replay does not contact GitCode.
Successful MCP text receipts for these two tools show the confirmed
`comment_id` (structured `remote_id`), distinct from the parent issue or PR
number. This also applies to a completed same-key replay. An interrupted or
unconfirmed attempt is not a successful text receipt.

Before `add_pr_review_comment` performs a POST, it requires the parent `PR-<number>` record in the selected cache. A missing parent returns typed `parent_pr_not_cached` with an MCP-first targeted-sync remediation (`sync_live` with `pulls=true` and `remote_alias=pr:N`) plus the CLI fallback; no audit claim or provider write has occurred. Retry the review write with the same idempotency key after syncing `pr:N`.

Foreground collection `sync_live` and CLI `sync` share page size 100 (explicit
`per_page`: 1–100). For a one-slice preview, call
`sync_live({repo_id:"example-owner/example-repo", issues:true})` or run
`gitcode-mcp sync --repo example-owner/example-repo --issues`. Omit both max
bounds (or set both to zero). The preview caps logical issue/PR list pages at
one per selected collection, not HTTP attempts. An explicit `max_pages:1` can
read more list pages when issue revisions are already cached.

Inspect `traversal_status`, `stop_reason`, and `foreground_work`. It reports
the selection, effective limits, primary list HTTP attempts (including
failures/retries), and separate parent-comment and other HTTP attempts. Neither
`pages_listed` nor `per_page` caps total network requests. Wiki tree/body work
and per-parent discussion reads can require additional calls. A bounded stop
offers the same permitted tool/selection with explicit bounds; it restarts
from the head and is not a cursor. Inspect failures before retrying; ask the
operator if policy denies sync. `complete` speaks only about the selected
traversal/frontier, not all remote data.

A caller deadline is preserved; without one, foreground collection work has a
30-second operation budget. Exact targets and daemon stages retain their own
contracts. See [Cache And Sync Model](cache-and-sync-model.md).

Omitting collection selectors chooses only the configured eligible defaults:
issues and/or wiki from the canonical repository binding. It never implies
pulls or comments. Explicit selectors are validated together before provider
work; an unavailable requested scope returns `invalid_query` instead of being
silently skipped. No eligible default scope is also an error, not a successful
no-op. New daemon requests resolve the same intent before enqueue/coalescing;
already admitted durable workflows keep their explicit collection snapshots.
Immediate daemon responses use admitted `sync_selected_collections`, not guessed
defaults or asynchronous outcome rows. If an older daemon omits that metadata,
MCP returns an empty collection list and `service_sync_selection_unavailable`;
inspect the job and update the daemon rather than assuming both collections ran.

For bounded discussion refresh, call `sync_live` with `pr_comments: true` and `remote_alias: "pr:N"`. The PR must already be cached; the operation calls the per-PR comments adapter once and does not enumerate other cached pull requests. Exact selectors cannot be combined with collection bounds or daemon mode.

Exact PR-comment refresh validates its cached parent before waiting up to five
seconds for a shared-cache writer (a caller deadline or cancellation ends it
earlier). Only local admission is retried, before any provider read. Exhaustion
retains typed, sanitized `cache_owned`/`cache_busy` evidence and safe recovery
guidance: retry the same read after the writer completes, not the preceding
comment mutation. Collection sync remains fail-fast at admission. Successful
live general/inline comments and confirmed thread replies carry `live` origin
immediately in cached reads; no follow-up sync is needed to correct provenance.

`list_push_remote_mirrors` is also read-only and requires only `repo_id`. It
removes destination URL user-info, query strings, and fragments before returning
or caching mirror records. `trigger_push_remote_mirror` requires
`write_mode: "live"` and a caller-provided `idempotency_key`; `mirror_id` may be
omitted only for a repository with exactly one configured mirror.
`wait_push_remote_mirror` accepts an optional RFC3339 `after` barrier and a
bounded `timeout_seconds`. Trigger and wait results contain no destination
field. See [Push Mirror Operations](push-mirrors.md).

Some CLI operations are intentionally not exposed through normal MCP write access. Credential management, raw escape hatches, destructive local cache maintenance, cache resets, and schema migrations must remain CLI-only unless a future capability registry entry documents a stricter MCP confirmation and safety contract.

### Correlation IDs

HTTP/SSE requests carry an `X-Request-ID` header. If not provided by the client, the server generates one. All request logs include the correlation ID.

## First MCP read

After syncing an offline fixture and indexing:

1. Start the MCP server.
2. Open `/sse` and read the announced `/message?session_id=...` endpoint.
3. POST a `tools/call` request for `get_snippet` with `repo_id`, `source_id`, `line_start`, and `line_end`.
4. Verify the SSE response contains the expected fixture snippet.

Example JSON-RPC request (HTTP/SSE):

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "get_snippet",
    "arguments": {
      "repo_id": "example-owner/example-repo",
      "source_id": "ISSUE-42",
      "line_start": 1,
      "line_end": 3
    }
  }
}
```

## Server lifecycle

- The HTTP/SSE server runs until the process receives SIGINT or SIGTERM.
- Sync, index, and write operations are explicit MCP tool calls or CLI commands; routine reads never trigger them automatically.
- Multiple MCP clients can read concurrently from the shared cache.
- Writer operations are serialized and require explicit live intent.

## GitHub CI through a separate MCP connection

For a GitCode repository mirrored to GitHub Actions, use the client's existing
GitHub MCP connection for CI. These are **external connector capabilities**, not
tools served by `gitcode-mcp`, and they require their own repository access.
Discover the actual tool schemas first; names and availability vary by client.
Do not install a GitHub CLI, request browser cookies, or add a GitHub token to
the GitCode configuration just to inspect CI.

The qualified connector exposes `github_fetch` for run metadata,
`github_fetch_workflow_run_jobs`, `github_fetch_workflow_job_steps`, and
`github_fetch_workflow_job_logs`. It also advertises
`github_rerun_failed_workflow_run_jobs` and `github_rerun_workflow_job`.
Log access needs a linked connection with access to the repository; advertised
rerun tools additionally require repository **Actions write** permission.
Discovery alone does not prove that a call is authorized.

### Inspect an exact run

1. Record the intended repository and full commit SHA. List runs through
   `github_fetch` using the repository `/actions/runs?head_sha=FULL_SHA` resource,
   selecting the intended workflow, branch and event. A PR-only helper cannot
   establish push, merged-main or tag CI. Follow pagination within a declared
   budget (for example, three pages of 100); exhaustion means incomplete evidence,
   not absence or success.
2. Read the selected `/actions/runs/RUN_ID` and verify `id`, `head_sha`, workflow
   `path`, `event`, `head_branch`, `run_attempt`, `status` and `conclusion`.
   Inspect failed jobs and steps from that attempt. Convenience job-list tools
   can return only the first page: use paginated GET metadata if needed, or
   report incomplete coverage.
3. Fetch only a selected failed job's log, with at most two log calls per
   diagnosis. The connector can return the whole job log, not a server-side
   bounded excerpt. Do not claim a transport byte cap that its schema lacks.
   Keep raw logs out of tracked files, caches, issues and reports; publish only
   an allowlisted diagnosis (test identifier, failure class, safe counts and
   run/job link), at most 20 lines / 4 KiB. Omit arbitrary messages, paths,
   payloads and unknown text rather than relying on secret-pattern redaction.

### Request one explicit rerun

Rerun is a remote write, not part of watching or reading CI. Obtain task/owner
authorization for the exact target. Inspect the workflow at its SHA, including
dependent jobs and called workflows, for publishing/deployment side effects and
concurrency cancellation; do not use such workflows as permission probes.
Immediately re-read the run: it must still match the full SHA and observed
attempt and be terminal with a failed job. Check for conflicting active work.

Record a sanitized intent in the owning GitCode issue **before** one connector
call: repository, full SHA, run/job id, observed attempt, reason and authorized
scope. Prefer failed-job rerun over rerunning successful jobs; a job rerun may
also run dependent jobs. Record the response and GET readback afterwards.
Require the same run/SHA and an increased attempt, then poll that attempt to a
terminal conclusion (for example, every 30 seconds for at most 10 minutes).
Report its actual conclusion; a failed rerun is diagnostic evidence, not green
CI. Pending/unknown evidence blocks merge and release.

These connector operations have no `gitcode-mcp` idempotency key, durable write
claim, or atomic expected-SHA/attempt guard. An issue comment is an audit record,
**not an exactly-once fence**. Use one owner per target; do not concurrently
rerun it. After a timeout, interruption or ambiguous response, use GET-only
reconciliation and escalate if the outcome remains unknown; never blindly
repeat the write. After a definite 403, stop and report the connection's missing
permission. An owner may adjust the integration outside this workflow; do not
silently change credentials or switch to another mutation tool.

Qualification in issue #142 recovered the original failed-test log through
MCP. One test-only rerun was rejected with `FORBIDDEN` / HTTP 403 and readback
remained on the old attempt. Log inspection is verified; successful rerun
acceptance remains permission-blocked, not certified by this documentation.
See [GitHub's run/rerun API contract](https://docs.github.com/en/rest/actions/workflow-runs).
