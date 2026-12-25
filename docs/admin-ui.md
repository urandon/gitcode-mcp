# Embedded admin UI

The admin UI is a Svelte 5/SvelteKit static SPA compiled into `internal/adminui/assets` and embedded in the Go binary. A source install (`go install ./...`) does not require Node.js because the reviewed production assets are checked in. Frontend contributors use `scripts/build-admin-ui.sh`; CI uses `scripts/check-admin-ui-assets.sh` to reject stale generated assets.

## Dependency maintenance

The manifest and lockfile describe both browser code and development tools.
An npm audit count is not a product exploitability assessment: the installed
console has no Node, Vite, Vitest, adapter-node or Vercel server. Conversely,
`dev: true` in the lockfile is not proof that a dependency is absent from the
browser bundle. Svelte/Kit client code can include transitive dependencies.

For each advisory, trace every locked copy and its parent, compare the affected
range with the maintainer's fixed release, and inspect the actual caller and
deployment prerequisites. Use compatible backports rather than an unrelated
framework upgrade or a forced transitive-major override. Rebuild the checked-in
assets and run the license, type/unit, semantic browser and Go gates. A source
merge does not update an already installed binary.

The offline `dependency-baseline.test.ts` regression protects the reviewed
release lines from #225: adapter-static 3.0.11, Kit 2.70.4, Vite 7.3.7, Vitest
and mocker 4.1.12, devalue 5.9.3, and source-map-js 1.2.2 or newer within their
respective majors. It checks nested copies too; the old Vitest 3 tinypool and
vite-node copies must be gone. This is a fixed regression baseline, **not** a
live vulnerability scanner or a claim that future advisories cannot apply.

Audit data can lag a verified backport. For example, the npm/global advisory
range for [prerender cache-header escaping](https://github.com/sveltejs/kit/security/advisories/GHSA-27mw-82g8-phjj)
still flags Kit 2, but the maintainer advisory's version table and
[2.70.4 release](https://github.com/sveltejs/kit/releases/tag/%40sveltejs%2Fkit%402.70.4)
identify the backport. The installed renderer escapes the cache header in its
HTML attribute. Classify that copy as patched, not as an unpatched exception;
do not suppress the audit report to conceal the metadata discrepancy.

Other Kit 2 findings have prerequisites this SPA does not use:
[enhanced form actions](https://github.com/sveltejs/kit/security/advisories/GHSA-pfhg-q3qv-9q6r),
[remote form parsing](https://github.com/sveltejs/kit/security/advisories/GHSA-3r8g-jcqq-3p5j),
and [private remote query batching](https://github.com/sveltejs/kit/security/advisories/GHSA-6cf5-gc4q-fm3x).
Its transitive [cookie serializer](https://github.com/advisories/GHSA-pxg6-pf52-xh8x)
is server-side; this console's session cookies are owned by Go. The UI has
`ssr = false`, no server routes, remote functions, enhanced actions or untrusted
`setHeaders` calls. These findings are **not patched or suppressed** by the
dependency baseline. Re-triage before introducing any of those features,
Node/Vercel deployment, or a new cookie/devalue caller; a Kit 3 migration must
include its own compatibility and security assessment. Keep development servers
loopback-only and never use them to serve an installed operator console.

## Runtime ownership

The existing `gitcode-mcp service run` process owns both the local JSON-RPC control socket and the optional admin HTTP listener. `gitcode-mcp admin open` connects to that daemon; it never starts a second coordinator or opens the cache independently.

```sh
gitcode-mcp service run
gitcode-mcp admin open
gitcode-mcp admin status --format json
```

`admin open` starts the listener lazily on `127.0.0.1` with a dynamic port. For foreground debugging, `service run --admin` starts it eagerly. `--admin-bind 127.0.0.1:9000` selects a stable loopback address. Non-loopback binds are rejected unless the operator also supplies the conspicuous `--admin-unsafe-allow-non-loopback` override; this override is intended only for controlled development environments and does not add TLS or remote-user authentication.

The listener is disabled at daemon startup by default. Its optional runtime configuration is deliberately explicit:

| `service run` option | Default | Effect |
| --- | --- | --- |
| `--admin` | off | Start eagerly instead of waiting for `admin open`. |
| `--admin-bind` | `127.0.0.1:0` | Select loopback host and port; port `0` asks the OS for a free port. |
| `--admin-unsafe-allow-non-loopback` | off | Permit a non-loopback bind without adding remote security. |

To keep the listener disabled, omit `--admin` and do not invoke `admin open`. A lazily or eagerly started listener stops with its owning daemon and is not persisted as a second service; restart the daemon without `--admin` to return to the disabled state.

The isolated `service.mode: local` host is stricter: without `service run
--admin`, it constructs no Admin controller and `admin open` cannot enable one
lazily. The explicit local opt-in accepts only loopback IPs and rejects the
unsafe override. Its minimal snapshot and **Local projects** cohort do not load
GitCode caches, credentials, remote jobs or maintenance. See the
[G6 contract](local-git-project-format.md#protected-local-projects-admin-g6) for
closed typed endpoints, source-edit confirmation, Git receipt replay, bounded
indexing and CLI-only setup boundaries. The ordinary cache host shows this
cohort as unavailable rather than falling back to remote operations.

Use `admin open --no-browser` when a browser must be opened manually. The printed URL contains a one-time token in its fragment. The SPA removes the fragment from browser history before exchanging it for a bounded SameSite Strict, HttpOnly session cookie. The launch token expires after one minute and cannot be replayed.

## Browser boundary

The admin listener applies these controls:

- loopback bind and Host validation by default;
- Origin and Fetch Metadata validation for mutations;
- a per-session CSRF token for unsafe requests;
- a generated hash-based Content Security Policy for the SvelteKit bootstrap, self-only resources, no CORS, no framing, and no referrer propagation;
- immutable caching for hashed SvelteKit assets, explicit no-store revalidation for `index.html`, and SPA fallback routing;
- readiness payloads that contain local operational state but never credentials, launch tokens, session cookies, or CSRF material.

## Observation and supervision API

The authenticated `/api/admin/v1` surface is an in-process transport over the coordinator. Observation requests do not invoke CLI or MCP subprocesses and do not contact GitCode or an embedding provider while rendering a page. Mutation endpoints are capability-gated, CSRF-bound, plan/apply controls; the browser never receives authority to install services, download models, change credentials, migrate or delete caches, unbind repositories, or choose an arbitrary filesystem path.

| Endpoint | Purpose |
| --- | --- |
| `GET /session` | Return the authenticated browser session's API version and CSRF value; never returns the session cookie material. |
| `GET /snapshot` | Coarse overview: service, attention, caches/repositories, jobs, maintenance, feedback readiness, diagnostics, capabilities, and a content revision. |
| `GET /observability` | Independent bounded execution/observation health, sampled resources, and browser-only reviewed event catalog. |
| `GET /observability/metrics` | Nullable per-boot metric series and at most 60 UTC-minute buckets. |
| `GET /observability/events` | One bounded catalog-event page; finite filters and an opaque request cursor. |
| `GET /caches` and `/caches/{cache_ref}` | Managed cache topology and safe storage/readiness metadata. |
| `GET /caches/{cache_ref}/repositories/{repo_id}` | Binding, collection counts, five independent coverage lanes, active work, contention, retry, and last-stage errors. |
| `GET /jobs` and `/jobs/{job_id}` | Structured bounded job history and progress; list filters accept state, type, cache, repository, and failure class. |
| `POST /jobs/{job_id}/cancel` | Request graceful cancellation of an active daemon-owned sync or RAG job. |
| `POST /jobs/{job_id}/retry` | Request one safe current maintenance reconciliation for a terminal sync or RAG job; an active retained backoff rejects the write, otherwise equivalent active work is coalesced. |
| `GET /maintenance` | Read-only canonical registrations, aliases, legacy redirects, conflict state, and policy summaries. |
| `POST /maintenance/plan` | Render the current maintenance policy effect ledger for one opaque cache/repository target. |
| `POST /maintenance/apply` | Re-plan and apply the exact confirmed maintenance plan with an idempotency key. |
| `POST /maintenance/{registration_id}/conflict-resolution/plan` | Revalidate one explicitly selected sanitized candidate against its private cache/config/source bundle and render the generation-fenced canonicalization effects. |
| `POST /maintenance/{registration_id}/conflict-resolution/apply` | Re-plan and atomically promote the confirmed candidate, redirects, history, clone fences, and durable domain receipt. |
| `POST /maintenance/{registration_id}/disable` | Disable one retained registration and return a durable receipt. |
| `POST /maintenance/{registration_id}/reconcile` | Reconcile current truth; equivalent active work is coalesced. |
| `POST /bindings/plan` | Validate and render an add/update/no-op binding plan without contacting GitCode. |
| `POST /bindings/apply` | Re-plan and atomically write the confirmed local binding with an idempotency key. |
| `POST /feedback/setup/plan` | Deprecated compatibility endpoint; enablement plan for the already-bound build-owned destination only, not advertised as a UI control. |
| `POST /feedback/setup/apply` | Deprecated compatibility endpoint; re-plan and apply exact build-destination enablement with durable receipts. Conflicting legacy fields or runtime retargeting are rejected; never submits an issue. |
| `POST /search/compare` | Run the same bounded query as full-text and requested hybrid retrieval against one managed cache; never syncs or repairs. |
| `POST /graph/query` | Read a bounded cached entity graph in `snapshot`, `summary`, `nodes`, or `edges` mode. A snapshot is capped at 10,000 nodes and 25,000 typed edges; node pages default to 500 (max 2,000) and edge pages to 1,000 (max 5,000). Invalid limits, filters, and superseded revision cursors fail with typed errors. |
| `POST /graph/layout` | Run the experimental EDA-like placer for the browser's current visible graph: at most 2,000 finite node coordinates and 60,000 weighted edges. It is session/CSRF protected, returns deterministic grid coordinates, iterative placement/TWL statistics, and bounded crossing counts, and never reads cache or provider state. |
| `POST /rag/provider/smoke` | Probe configured embedding-provider/model metadata without sending cached source text. |
| `POST /rag/repair/plan` | Inspect current namespace and generation coverage and render an explicit bounded repair effect ledger. |
| `POST /rag/repair/apply` | Re-plan and enqueue at most the confirmed number of missing or stale chunks with an idempotency key. |
| `GET /diagnostics` | Current/recovered typed failures and sanitized remediation. |
| `GET /capabilities` | Capability and safety catalog with explicit UI availability. |
| `GET /events?after=CURSOR` | Bounded SSE invalidation/progress replay. |

Event cursors are opaque and monotonic. A reconnect within the retained window replays missed compact events. An expired cursor produces `snapshot_required`, after which the browser reloads the coarse snapshot. The browser exposes a quiet stream disconnect as a textual warning while native reconnection continues, offers an explicit snapshot refresh, and advances freshness from a local clock so an unchanged observation becomes visibly stale after five minutes. The stream never carries raw logs or cached record bodies.

### Service observation

The sixth navigation destination, **Service**, reads the three bounded
observation endpoints after session establishment, independently of the broad
snapshot and its cache/feedback/credential readiness. A direct Service URL does
not request the broad snapshot. Context links use only authority already listed
by another Admin section; until that authority exists, they remain explicitly
unavailable. Unsupported daemons show a compatibility state rather than an
empty healthy dashboard. The browser-only `admin_observation_version: "1"`,
`event_filters`, `event_templates`, and `event_detail_values` metadata do not change the strict
`observability.v1` IPC, CLI or MCP summary contract. The total Admin summary,
including this catalog, remains capped at 128 KiB.
Selector-bearing deep links wait for that delivered finite catalog; unknown enum
values are discarded without being echoed or sent to the events endpoint.
Older daemons' HTML-200 SPA fallback is an explicit unsupported state.

Timeline rows show typed phase, collection, outcome, failure class, attempt and
maintenance predecessor details independently of neutral log severity. Safe
copy preserves these closed dimensions, including previous failure class.
Resource-gauge freshness uses the summary's own metric sample and receipt, not
the separately returned metrics history. Any observed boot, generation or loss
boundary stops continuation, including on the first page, until explicit restart.
Changing selection, filters or browser history does not acknowledge that boundary
and cannot bypass the restart requirement.
The boundary and restart barrier live for the Admin page session, including
leaving Service and returning through navigation or history. Event pages are
still discarded when leaving Service; no browser storage is used.

Execution health and observation health are separate. Incident cards retain
active/recovered state, first/last authority timestamps, last success and
scheduled retry. Repository-document inspection and indexing remain independent
phases. Observed boots describe retained collector evidence, not an OS restart
count. Nullable probes and incomplete intervals say **Not observed**, not zero.
Metric definitions show type, unit, origin, reset and window. Histograms expose
non-cumulative duration boundaries; counts and durations never assert success.
Sample and browser-receipt freshness are independent of the broad snapshot.

The event timeline holds one page, with at most 50 requested events, not an
ever-growing browser log. Finite filters, paired UTC timestamps (at most seven
days), opaque correlation references, page request cursor and selected evidence
use bounded `obs_*` URL fields. Back/forward restores that selection. A sparse
empty page with remaining retained records offers **Continue retained scan**;
it never scans further automatically. SSE invalidations refresh the same request
cursor, coalesce while a read is in flight, and fence late responses after
selection changes or navigation. Every browser read has a four-second deadline.
Cursor expiry, boot/generation change and event loss stop continuation and require
an explicit **Restart retained timeline**. A disconnect preserves returned data
with a warning; it does not manufacture a failed job.

Jobs, Maintenance, Caches, documentation sources and supported Diagnostics rows
offer read-only Service context links. Reverse navigation joins opaque refs to
exact, unique, already-listed entities. Source-specific links preserve
`doc_source_ref`; a disappearing or ambiguous source stays unavailable and
cannot select a sibling or submit a source-less action. Service itself exposes
no cancel, retry, reconcile, setup, provider probe, repair or installation action.

**Copy safe context** creates a schema-1 allowlist from the returned summary and
at most one currently returned event or incident, capped at 16 KiB. It never
copies a broad Admin snapshot, raw log/error, display coordinate, path or provider
body. Missing selections fail explicitly. Text, DOM roles, selected state and
keyboard focus remain authoritative across Light/Dark/System and narrow layouts;
the semantic browser suite captures no raster artifacts.

Every mutation requires the authenticated session cookie, a same-origin request, the session CSRF value returned by `GET /session`, a public target id, and a fresh idempotency key. The daemon persists only hashes of idempotency material and bounded sets of 256 public receipts. Replaying a retained key returns the original receipt after restart; reusing it for a different target, action, or plan is rejected. A cancel receipt distinguishes a completed cancellation from a request still converging. Retry and reconcile do not force an identical historical execution: they reconcile current truth, then report whether work was created, coalesced, or no longer needed. A new retry intent is rejected before receipt reservation or maintenance work while its retained stage, collection, or legacy progress deadline is still in the future. An already prepared durable intent may still settle after restart without duplicating work.

Maintenance apply always renders the plan again and rejects changes to cache identity, canonical repository binding, effective non-secret configuration, provider/model revision, daemon protocol/state, or requested policy as `stale_plan`. Its effect ledger labels inspection, local configuration writes, job enqueueing, provider data transfer, local service changes, and downloads separately. Machine-level effects remain blocked with an exact CLI handoff. Alias-derived legacy registrations render as one canonical row with known aliases; old public registration references redirect to that row.

A conflicting migration remains disabled until the dedicated conflict-resolution plan is rendered and confirmed. The UI distinguishes harmless aliases, policy/source conflicts, temporarily unresolved identity, and UUID-global clone conflicts. It presents paired sanitized candidates and preselects none. Source-authority hashes and opaque source references are visible so a source-only choice is informed. Clone choices are physical cache-authority cards with the complete list of repository/policy/config/source members that will be retained; selecting a path cannot merge distinct repositories.

Planning reopens the selected private cache, verifies its UUID, current canonical repository bindings, config snapshot hashes, and exact candidate generation. Apply repeats that verification behind a cache-writer admission fence and remains blocked until active workers or synchronous Admin cache writers quiesce. It atomically persists the selected repository authority (or complete clone path cohort), canonical/legacy redirects, path-bound repository-document admissions and enrollment receipts, conservative retry state, unselected clone-path retirement, and the domain idempotency receipt in `managed-caches.json`. A persistence failure rolls all mutations back; replay after restart returns the retained receipt. Typed stale/candidate-change responses close the confirmation dialog, invalidate the old plan, refresh the snapshot, clear the stale candidate selection, and require a new explicit review. The browser never receives a cache/repository path, config reference/snapshot, or source path. Legacy conflicts that predate lossless candidate storage stay blocked with an explicit recovery message instead of fabricating a selectable winner.

Binding plan/apply accepts `cache_ref`, never `cache_path`. An omitted API URL uses the effective GitCode v5 default for a new binding and preserves an existing custom route on update. Owner/name derivation, normalized scopes, unique aliases, schema compatibility, and ambiguous cache identity are checked before the atomic SQLite transaction. Applying a stale plan, an alias collision, or a reused key with changed intent produces a typed conflict. Unbind remains deliberately unavailable.

Feedback readiness is a side-effect-free snapshot projection. It distinguishes
`configuration_conflict`, `disabled`, `repository_unbound`,
`credential_missing`, `provider_unavailable` and `ready`; legacy
`sink_missing` snapshots remain readable. The Maintenance workbench shows
report preparation and submission availability separately. Its destination is
read-only build identity, officially `urandon/gitcode-mcp`. It offers no
repository selector, feedback setup plan/confirmation or report submission.
Prerequisite CLI handoffs retain binding, credential and explicit enablement
requirements. Matching legacy config is accepted; conflicts block submission
instead of silently redirecting an external write. Deprecated backend setup
calls are still destination-guarded for older clients, but not UI capabilities.

Search comparison is observation-only. It opens an already managed cache read-only and runs full-text and requested hybrid retrieval side by side. It reports requested/effective mode, typed fallback reason, RAG state, namespace and generation coverage, lexical/semantic/fusion scores, ranks, and bounded citations. A comparison never performs GitCode reads, sync, provider setup, model download, indexing, or repair. Hybrid retrieval sends only the query to the configured embedding provider; full-text retrieval is local.

Search Lab uses the same cached-source query contract as CLI `search` and MCP
`search_sources`, with a comparison limit of 1–20 per mode. It displays the
empty repository cache, no cached matches, or an empty offset page separately
from **remote coverage: unknown** and from RAG chunk coverage. Each column
labels its own `page_scope` (cached matches or the hybrid candidate window).
**Next results** follows a reported `next_offset` with `has_more`, even if
only one mode has more results; it never uses the number of hits to guess
continuation. A full terminal page, unavailable continuation evidence, or
conflicting next offsets do not permit guessing a next page.

Coverage and Collections retain their independent freshness and frontier
evidence. Documentation and Local projects query distinct Git authorities.
Bounded issue/PR detail and discussions, backlinks and typed incoming
relationships remain CLI/MCP reads; Admin does not expose a parallel viewer
or a recovery action for an exact record miss.

Provider smoke asks only for model metadata and sends no cached source text. If the provider or model is unavailable, the UI returns a sanitized failure class and the fixed `gitcode-mcp rag setup --yes` CLI handoff. It never installs, starts, or downloads provider components.

RAG repair is a separate explicit plan/confirm/apply action. Its ledger names the configured-provider data boundary and the maximum cached-text chunk count. Apply recomputes the current plan, rejects stale coverage or provider state, records a durable idempotent receipt, and enqueues one background RAG job limited to the confirmed slice. Deferred or failed chunks keep coverage partial and remain visible for a later bounded repair. Repair does not contact GitCode and cannot purge or rebuild every namespace.

Ordinary responses expose `cache_ref` and a one-way path fingerprint, never an absolute cache path. Current coverage truth is kept separate from active contention, a scheduled retry, and the last stage error, so a transient maintenance failure cannot hide a still-current RAG namespace.

## UX cohort coverage

A feature creates a new UX cohort when it introduces a distinct user-visible resource, state, action, lifecycle, query scope, or remediation path. Its design and implementation decomposition must explicitly assess the embedded admin UI rather than assume that CLI or MCP coverage is sufficient.

For a user-facing cohort, the decomposition must include an independently trackable admin-UI task. The task should cover observation and permitted controls, navigation and deep-link state, capability and API projection, loading/empty/partial/stale/error states, accessibility, tests, embedded asset checks, and release gates. The UI may be capability-gated or delivered after its backend dependency, but that dependency and rollout gate must be explicit.

If a cohort is intentionally transport-only, internal, or CLI-only for safety, the active issue must record that rationale and describe any UI observation or handoff that remains necessary. A feature must not silently disappear from the operator console merely because its backend or CLI path shipped first.

## Read-only operator views

The observation UI is organized around product state rather than CLI command groups:

- **Overview** leads with current attention, service/cache readiness, active work, cache/repository cohort summaries, and recovered failures.
- **Caches** shows the safe cache → repository topology. Repository details keep head freshness, tail completeness, secondary coverage, projection generation, and RAG generation as five independent lanes.
- **Collections** shows bounded per-kind counts and head/tail frontier evidence. A bounded tail stop is always labelled partial; only end-of-collection evidence is presented as complete.
- **Documentation** shows repository-owned policy, exact commit or tracked-overlay authority, metadata/vector coverage, namespace, revision-set history, and daemon jobs. Initial worktree registration remains a local CLI action because the browser cannot choose or receive arbitrary absolute filesystem paths. After registration, the UI can confirm immediate HEAD/policy reconciliation, open the scoped index job for ordinary cancel/inspection controls, and search an explicit Git revision with digest-verified citations. Offline full-text becomes available from the registered Git authority even before a semantic set is published; semantic readiness is a separate signal and hybrid requests visibly fall back to lexical retrieval. The browser sends only an opaque registration id plus bounded search intent; the daemon resolves local paths from its private registry.
- **Search status / Search Lab** first explains full-text versus hybrid readiness, then lets an operator run a bounded side-by-side experiment. Score provenance, citations, fallback, namespace/generation coverage, provider smoke, and bounded repair remain distinct actions with explicit data boundaries.
- **Graph** shows a repository-scoped, cache-only connectivity explorer over cached entity summaries and typed relationships. It separates `mention` (extracted text), `parent`, and `milestone` (stored link) layers, keeps source → target direction visible in the entity card, and excludes self-mentions from connectivity without hiding their count. The default-on `Collapse comments into weighted edges` toggle removes `issue_comment` and `pr_comment` nodes and derives mention edges from each comment's parent issue/PR to its mention targets; identical parent→target pairs aggregate into one edge whose weight is the number of comment mentions (shown as `×N` in the relation card and as wider lines). Comments without mention targets do not create replacement edges. Turning collapse off restores the raw comment nodes and edges; kind-filter options and visible counts reflect the active view. Search by stable ID or title, node-kind and edge-layer filters, keyboard canvas navigation, clickable neighbor lists, focusable entity cards, neighborhood-only scope, and zoom/pan/fit all work without a per-entity browser request. Wheel, Ctrl-wheel/trackpad pinch, and macOS gesture-event zoom use the same bounded transform, including when the canvas is remounted after a snapshot refresh. Labels are automatic: at most 14 collision-free labels whose node anchor is inside the current viewport; selected/hovered entities take priority, then highest-degree visible entities, and pan/zoom recomputes what is shown. The default Force overview is the one-shot deterministic d3-force heuristic over the loaded snapshot (link attraction, many-body repulsion, center and axis pulls; 65 ticks up to 5,000 nodes, 35 above). The Clustered force overview is a grouping-aware alternative: a deterministic Louvain local-moving pass assigns visible nodes to communities, each community gets a packed anchor and spiral initial layout, a bounded d3-force simulation adds link attraction, charge, collision and weak anchor pull, and translucent convex hulls show the resulting groups. The optional Components + BFS overview computes weak components from the visible edges and packs each as a BFS-ordered grid from its highest-degree entity; the neighborhood view places the selected entity at the center and its visible neighbors on radial rings. An additional experimental EDA-like overview starts from a Force placement, then sends only the current visible node coordinates and weighted edges to the authenticated daemon endpoint `POST /api/admin/v1/graph/layout`. The Go placer alternates eight weighted neighbor-centroid targets with LSAP grid legalization and bounded deterministic TWL swaps, keeping the best round; edges remain straight and there is no router. It reports crossing counts for bounded edge sets as placement evidence, without an explicit crossing term in the objective. The prototype is capped at 2,000 visible nodes for now and falls back to Force with an on-screen notice above that cap. None of these layouts is a semantic coordinate system or persisted layout. Opening the tab makes one bounded snapshot request when it fits; an explicitly labelled fallback reads bounded node/edge pages when the snapshot cap is exceeded. Freshness shows the graph revision, generated time, mention-backfill coverage, the last retained sync, and the existing Maintenance handoff; it never claims remote completeness.
- **Activity** presents bounded structured history. **Maintenance** adds capability-derived policy, binding, and feedback-delivery workbenches: edit intent, render the effect ledger, confirm the exact plan id, and inspect receipts or CLI handoffs. Feedback shows preparation/submission separately, build-owned destination read-only, configuration conflicts, and prerequisite handoffs without destination selection or setup confirmation. Maintenance also shows canonical repository identity, aliases, legacy registration redirects, explicit conflict kinds, and the candidate plan/confirm workflow when `admin_maintenance_conflict_resolution` is enabled. **Jobs** adds URL-preserved filters and detail, retained progress, throughput/ETA where derivable, rate-limit/retry/interruption state, and explicit cancel/retry controls only where the daemon reports them safe. Durable sync detail carries the real collection and stage update time from the coordinator, plus public blocker references, so multiple same-cache waiters remain distinguishable without exposing cache or staging paths. Each list row exposes an explicit detail affordance, typed failure/collection, and the next safe action before navigation. Active backoff disables whole-job and affected-collection retry and names the exact deadline plus coalescing behavior. Its lifecycle panel exposes the effective success/diagnostic TTLs, terminal and diagnostic caps, oldest retained time, and expiry/truncation evidence. An expired job deep link is explicitly labelled not retained and explains that cache/frontier/audit state is unaffected.
- **Diagnostics** separates current from recovered typed failures, gives fixed public-safe CLI handoffs, and shows the capability/safety catalog.

Local deep links use URL search parameters: `view`, opaque `cache`, public repository id `repo`, canonical or legacy `registration`, repository `tab`, diagnostic state, public `job`, job state/type/cache/repository/failure filters, and Search Lab `q`, `kind`, `provenance`, and `limit`. A legacy registration deep link is replaced with its canonical public id and an in-page redirect explanation. No cache path, credential, provider endpoint, raw source body, or session material is included. Browser reload and back/forward navigation preserve this state. The UI explicitly renders loading, empty, partial/degraded, stale, recovered, interrupted, waiting, and API-version-mismatch states; status meaning is always present as text rather than color alone.

Maintenance selection and submitted intent share one opaque cache/repository
identity across Caches navigation, registration links, reload and history. The
target remains URL-addressable before enrollment too. A same-target snapshot
refresh preserves unsaved policy edits; changing target clears its old plan,
receipt and target-bound confirmation. A replaced or unavailable registration ID
also invalidates its pending confirmation, even within the same cache/repository.
Late planning or control responses cannot
replace the current target or edited policy's state. An explicit unavailable
repository, cache or registration remains unavailable until the operator selects
a current target; it never silently falls back to another repository. Immutable
conflict-resolution plans retain their durable key for lost-response replay.

The graph endpoint is `POST /api/admin/v1/graph/query` over the shared
`ReadSourceGraph` service contract. It is an authenticated, same-origin,
CSRF-bound read over one managed cache; it never opens a provider client,
loads source bodies, or mutates cache state. Its response carries a snapshot
revision, explicit limits, counts by node kind / edge type / origin, mention
backfill coverage, and self-mention count. The revision is a content-derived
digest of graph-visible node metadata, canonical typed edges, and mention
coverage. Node rows include the cached RFC 3339 `created_at` and `updated_at`
timestamps; both are part of the revision digest, so a timestamp-only update
invalidates a continuation cursor. Counts, rows, digest, and continuation checks share one read
transaction. A cursor is tied to that revision and to its mode/filter
fingerprint; when either changes, continuation is rejected and the view must
restart from a fresh snapshot. Compatible caches that predate the mention
projection remain readable for stored structural links and report
`schema_unavailable` mention coverage. The graph view is capability-gated by the existing
`source_relationships` grant and is bounded to 2,000 node or 5,000 edge rows per
request (defaults 500 and 1,000). A 10,000-node / 25,000-edge convenience
snapshot avoids turning a normal open into a page walk; larger graphs receive a
typed `too_large` state and continue through the bounded pages.
Page limits bound the returned rows, not the scan cost of the offset model:
revision/digest verification and counting currently traverse the graph once per
page to guarantee that no two cache revisions are mixed. A persisted graph
revision summary is a possible follow-up if that local-daemon cost becomes a
measured problem; correctness is not relaxed to optimize it.

The graph view keeps its existing Force, Clustered force, Components + BFS,
and EDA-like overviews. **Lifecycle timeline** places nodes by `created_at`
in non-terminal and terminal lanes (with an explicit unknown-status lane when
present), draws faint lifetime bars toward `updated_at`, and distinguishes
exact status by lightness while kind uses hue and shape. **Hilbert curve** is
the only space-filling layout: it sorts by `(created_at, id)`, places nodes
through a Hilbert traversal, and draws a regional creation-time background
field interpolated in HSLuv. The field is stronger than the earlier 0.09
prototype and remains below the lightest edge alpha. If any visible node lacks
a valid creation timestamp, either time layout reports the count and falls
back to Force instead of inventing a position or time.

Edge-layer counts distinguish edges visible in the current view from the total
typed edges in the cached graph. An enabled layer with zero visible edges says
so rather than implying those edges are drawn; the graph draws an edge only
when both endpoint nodes survive scope, kind and comment-collapse filtering.
Where parent edges are comment-sourced, the UI explains that comment collapse
and Core scope hide their source nodes and offers an explicit action to switch
to All scope, turn off comment collapse, and enable the parent layer. This is
an explicit expansion, not a default change or a fabricated parent self-loop.

The Admin shell's labelled sidebar toggle folds navigation to an icon rail on
every view and remembers that browser-local choice across reloads. **Focus
graph** is a separate, non-persisted view action: it hides Admin navigation,
the repository header/tabs, and the graph entity inspector, widens the graph
row, and provides its own exit. It does not change the saved sidebar
preference. Focus keeps the active filter state, layout selector, encoding and
time-field legends, and selection; exiting restores the full filter controls
and entity inspector. A resize with an untouched view refits and, for time
layouts, reflows the graph to the new canvas. Once the operator has zoomed or
panned, Focus, sidebar collapse, and ordinary window resize retain that view
instead of silently resetting it; the explicit Fit control still refits.

## Themes

The visible selector has exactly three choices: **Light**, **Dark**, and **System**. **System is the default** when no preference is saved or an invalid value is found. It follows `prefers-color-scheme`; explicit Light and Dark choices are stored only in browser-local storage. A small external head script applies the choice before the application starts, avoiding a first-paint theme flash while keeping the CSP free of inline script allowances.

Typography, icon roles, surface hierarchy, component cohorts, and cross-view visual QA are specified in the [Admin UI design system](admin-ui-design-system.md). New screens and tabs must use that shared system rather than introduce view-local density or icon conventions.

## Release and upgrade checks

The committed static assets are part of the Go binary's reviewed source surface. Before an admin-UI release, run `scripts/check-admin-ui-assets.sh`, the frontend unit and Playwright suites, and the Go test/race/vet suites. Dependency licenses, accessibility states, binary/asset size, startup, and idle RSS have explicit budgets and measurement notes in [Admin UI release gates](admin-ui-release-gates.md).

Upgrades replace the binary and its embedded assets atomically; there is no separate web deployment or Node.js runtime. Existing sessions are intentionally short-lived and API-version mismatch forces a reload. To disable the UI, restart the daemon without `--admin` and do not run `admin open`; cached data, bindings, jobs, and maintenance registrations remain intact.
