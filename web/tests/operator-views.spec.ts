import { expect, test, type Page } from '@playwright/test';
import { mkdir, readFile } from 'node:fs/promises';
import path from 'node:path';
import { resolveBrowserTestPolicy } from '../src/lib/browser-test-policy';

const browserPolicy = resolveBrowserTestPolicy(process.env);
const qaOutput = browserPolicy.operatorQAOutput;
const qaReference = browserPolicy.referencePath;
const visualBaselines = browserPolicy.visualBaselines;

const snapshot = {
  api_version: '1', revision: 'snapshot-operator', generated_at: new Date().toISOString(),
  service: { version: 'test', protocol: 'admin.v1', running: true, installed: true, install_kind: 'user', admin_secure: true },
  attention: [{ id: 'attention-1', severity: 'warning', entity_type: 'maintenance', entity_id: 'reg-1', code: 'cache_busy', message: 'RAG retry is waiting for the cache writer.', remediation: 'Wait for the scheduled retry.' }],
  caches: [{ cache_ref: 'cache-111111112222', path_fingerprint: 'sha256:public', storage_mode: 'managed', readiness: 'ready', schema_version: 17, wal_capable: true, journal_mode: 'wal', record_count: 42, chunk_count: 80, repository_count: 1,
    repositories: [{ repo_id: 'example/repo', display_name: 'Example repository', aliases: [], scopes: ['issues', 'wiki'], binding_state: 'bound',
      counts: { records: 42, comments: 8, chunks: 80, by_kind: [{ kind: 'issue', count: 30 }, { kind: 'wiki', count: 12 }], secondary: { pending: 2, deferred: 1, complete: 5, total: 8 } },
      coverage: {
        head: { state: 'current', status: 'fresh', records_listed: 42, updated_at: new Date().toISOString() },
        tail: { state: 'partial', status: 'partial', stop_reason: 'max_pages', pages_listed: 3 },
        secondary: { state: 'partial', status: 'deferred', missing: 3 },
        projection: { state: 'current', status: 'current', current_generation: 8, covered_generation: 8 },
        rag: { state: 'current', status: 'ready', current_generation: 8, covered_generation: 8, eligible: 80, embedded: 80 }
      },
      execution: { active_job_ids: ['job-000001'], contention: { state: 'waiting', operation: 'rag' }, scheduled_retry: { stage: 'rag', at: new Date(Date.now() + 60000).toISOString() }, last_stage_errors: [{ stage: 'rag', failure_class: 'cache_busy', message: 'RAG maintenance recorded cache_busy.' }] },
      collections: [{ kind: 'issue', count: 30, head: { state: 'current', status: 'fresh' }, tail: { state: 'partial', status: 'backfilling', stop_reason: 'max_pages' } }, { kind: 'wiki', count: 12, head: { state: 'current', status: 'fresh' }, tail: { state: 'current', status: 'complete' } }],
      documentation: { state: 'ready', registered: true, registration_id: 'reg-1', source_registration_id: 'source-docs', source_registration_generation: 3, sources: [{ source_registration_id: 'source-docs', source_registration_generation: 3, state: 'ready', git_store_ref: 'git-store-public' }, { source_registration_id: 'source-secondary', source_registration_generation: 1, state: 'registered', git_store_ref: 'git-store-secondary' }], reconcile_state: 'ready', target_commit_oid: '0123456789abcdef0123456789abcdef01234567', next_poll_at: new Date(Date.now() + 60_000).toISOString(), revision_set_id: 'repo-doc-set-public', commit_oid: '0123456789abcdef0123456789abcdef01234567', requested_revision: 'HEAD', policy_source: 'committed', policy_hash: 'policy-public-safe', git_store_ref: 'git-store-public', overlay: false, namespace_id: 'embns-public', eligible_files: 4, eligible_chunks: 10, embedded_chunks: 8, reused_chunks: 2, failed_chunks: 0, excluded_files: 2, exclusions: [{ reason: 'lfs_pointer', count: 1 }, { reason: 'too_large', count: 1 }], missing_objects: 0, updated_at: new Date().toISOString(), revision_set_count: 2, search_available: true, semantic_available: true, retention: { committed_sets_per_identity: 8, overlay_max_age_hours: 24, terminal_max_age_hours: 168, vector_byte_ceiling: 536870912 }, index_handoff: 'gitcode-mcp repo-docs index --repo example/repo --registration-id reg-1 --source-registration-id source-docs --source-registration-generation 3', search_handoff: 'gitcode-mcp repo-docs search --repo example/repo --registration-id reg-1 --source-registration-id source-docs --source-registration-generation 3 "QUERY"' },
      recent_sync_events: [{ id: 'sync-1', kind: 'issue', status: 'succeeded', completed_at: new Date().toISOString(), zero_delta: false }]
    }]
  }],
  jobs: [
    { id: 'job-000001', type: 'rag-index', cache_ref: 'cache-111111112222', repo_id: 'example/repo', registration_id: 'reg-1', status: 'running', created_at: new Date(Date.now() - 120000).toISOString(), started_at: new Date(Date.now() - 110000).toISOString(), updated_at: new Date().toISOString(), steps: 80, completed: 40, work_ref: 'work-active', cancellable: true, retryable: false, progress_retained: 2, progress_limit: 256, throughput_per_second: 0.36, eta_seconds: 111, progress: [{ type: 'started', phase: 'running', collection: 'rag-index' }, { type: 'records', phase: 'running', collection: 'rag-index', records_fetched: 40, rate_limit_state: 'ready' }] },
    { id: 'job-000002', type: 'sync', cache_ref: 'cache-111111112222', repo_id: 'example/repo', registration_id: 'reg-1', status: 'failed', created_at: new Date(Date.now() - 240000).toISOString(), updated_at: new Date(Date.now() - 180000).toISOString(), finished_at: new Date(Date.now() - 180000).toISOString(), failure_class: 'provider_unavailable', failure_collection: 'issues', failure_message: 'The provider was unavailable while syncing issues.', retry_after: '30s', inspect_command: 'gitcode-mcp service job job-000002 --format json', remediation_command: 'gitcode-mcp service maintenance --format json', work_ref: 'work-terminal', cancellable: false, retryable: true, sync_health: 'failed', sync_collections: [{ collection: 'issues', outcome: 'permanent_failure', frontier_ref: 'frontier-public-issues', records_listed: 3, committed: 0, failed: 1, error_class: 'provider_unavailable', attempt: 2, retry_budget: 4, retryable: true, updated_at: new Date(Date.now() - 180000).toISOString() }], progress_retained: 1, progress_limit: 256, progress: [{ type: 'failed', phase: 'failed', collection: 'issues', records_failed: 1, retry_after: '30s', attempt: 2, rate_limit_state: 'waiting' }] },
    { id: 'job-000003', type: 'sync', cache_ref: 'cache-111111112222', repo_id: 'example/repo', registration_id: 'reg-1', status: 'interrupted', created_at: new Date(Date.now() - 360000).toISOString(), updated_at: new Date(Date.now() - 300000).toISOString(), finished_at: new Date(Date.now() - 300000).toISOString(), work_ref: 'work-interrupted', cancellable: false, retryable: true, progress_retained: 1, progress_limit: 256, progress: [{ type: 'interrupted', phase: 'interrupted', collection: 'sync' }] },
    { id: 'job-000004', type: 'repository-docs-index', cache_ref: 'cache-111111112222', repo_id: 'example/repo', registration_id: 'reg-1', status: 'succeeded', created_at: new Date(Date.now() - 90_000).toISOString(), started_at: new Date(Date.now() - 85_000).toISOString(), updated_at: new Date(Date.now() - 60_000).toISOString(), finished_at: new Date(Date.now() - 60_000).toISOString(), steps: 10, completed: 8, work_ref: 'repository-docs-public-work', cancellable: false, retryable: false, progress_retained: 2, progress_limit: 256, progress: [{ type: 'started', phase: 'indexing', collection: 'repository-docs-index' }, { type: 'succeeded', phase: 'succeeded', collection: 'repository-docs-index', records_fetched: 6, records_skipped: 2 }] },
    { id: 'job-000005', type: 'sync', cache_ref: 'cache-111111112222', repo_id: 'example/repo', registration_id: 'reg-1', status: 'running', created_at: new Date(Date.now() - 45_000).toISOString(), started_at: new Date(Date.now() - 40_000).toISOString(), updated_at: new Date().toISOString(), steps: 12, completed: 12, work_ref: 'durable-sync-public-work', cancellable: true, retryable: false, progress_retained: 3, progress_limit: 256, sync_stage: { stage_ref: 'stage-public-safe', collection: 'issues', phase: 'waiting_commit', fetched: 12, staged: 12, committed: 0, staged_bytes: 8192, attempt: 2, retry_budget: 6, retry_after: new Date(Date.now() + 60_000).toISOString(), blocker_class: 'cache_busy', blocking_operation: 'rag-index', blocking_job_ref: 'job-000001', fetched_at: new Date(Date.now() - 35_000).toISOString(), staged_at: new Date(Date.now() - 34_000).toISOString(), updated_at: new Date(Date.now() - 33_000).toISOString() }, progress: [{ type: 'phase', phase: 'fetching', collection: 'issues', records_fetched: 12 }, { type: 'phase', phase: 'staged', collection: 'issues', records_fetched: 12 }, { type: 'phase', phase: 'waiting_commit', collection: 'issues', retry_after: new Date(Date.now() + 60_000).toISOString(), attempt: 2 }] }
  ],
  maintenance: [{ registration_id: 'reg-1', cache_ref: 'cache-111111112222', repo_id: 'example/repo', enabled: true, state: 'retry_scheduled', generation: 4, policy: { sync_enabled: true, sync_mode: 'head-and-backfill', rag_enabled: true, collections: ['issues', 'wiki'], head_max_pages: 3, tail_slice_pages: 10, profile: 'easy-rag' } }],
  feedback: { state: 'ready', prepare_available: true, submit_available: true, sink: 'gitcode_issues', repo_id: 'example/repo', checks: [{ id: 'enabled', status: 'passed' }, { id: 'sink', status: 'passed' }, { id: 'repository_binding', status: 'passed' }, { id: 'credential', status: 'passed' }, { id: 'provider', status: 'passed' }], setup_repositories: ['example/repo'], setup_available: true },
  diagnostics: [
    { id: 'diag-current', severity: 'warning', entity_type: 'maintenance', entity_id: 'reg-1', failure_class: 'cache_busy', message: 'A cache writer is active.', retryable: true, current: true, remediation: 'Wait for the scheduled retry.' },
    { id: 'diag-recovered', severity: 'warning', entity_type: 'cache', entity_id: 'cache-111111112222', failure_class: 'provider_unavailable', message: 'The provider recovered.', retryable: true, current: false }
  ],
  capabilities: [
    { id: 'rag_search', category: 'rag', safety_class: 'read_only', description: 'Search cached RAG chunks.', ui_enabled: false, ui_reason: 'Search lab is delivered separately.', cli_name: 'rag-search', cli_enabled: true, mcp_name: 'rag_search', mcp_enabled: true },
    { id: 'admin_maintenance_plan_apply', category: 'admin', safety_class: 'background_job', description: 'Plan and apply maintenance.', ui_enabled: true, cli_name: 'maintenance', cli_enabled: true, mcp_enabled: false },
    { id: 'admin_maintenance_conflict_resolution', category: 'admin', safety_class: 'audited_write', description: 'Resolve maintenance identity conflicts.', ui_enabled: true, cli_enabled: false, mcp_enabled: false },
    { id: 'admin_binding_plan_apply', category: 'admin', safety_class: 'audited_write', description: 'Plan and apply bindings.', ui_enabled: true, cli_name: 'repo', cli_enabled: true, mcp_enabled: false },
    { id: 'admin_feedback_setup', category: 'admin', safety_class: 'audited_write', description: 'Plan and apply trusted feedback setup.', ui_enabled: true, cli_name: 'feedback setup', cli_enabled: true, mcp_enabled: false },
    { id: 'admin_registration_controls', category: 'admin', safety_class: 'background_job', description: 'Reconcile and disable registrations.', ui_enabled: true, cli_name: 'maintenance', cli_enabled: true, mcp_enabled: false },
    { id: 'admin_search_compare', category: 'admin', safety_class: 'read_only', description: 'Compare search modes.', ui_enabled: true, cli_name: 'search_sources', cli_enabled: true, mcp_enabled: false },
    { id: 'admin_provider_smoke', category: 'admin', safety_class: 'read_only', description: 'Smoke provider.', ui_enabled: true, cli_name: 'rag', cli_enabled: false, mcp_enabled: false },
    { id: 'admin_rag_bounded_repair', category: 'admin', safety_class: 'background_job', description: 'Bounded RAG repair.', ui_enabled: true, cli_name: 'rag', cli_enabled: true, mcp_enabled: false },
    { id: 'repository_docs_search', category: 'rag', safety_class: 'read_only', description: 'Search registered repository docs.', ui_enabled: true, cli_name: 'repo-docs', cli_enabled: true, mcp_name: 'repository_docs_search', mcp_enabled: true },
    { id: 'repository_docs_index', category: 'rag', safety_class: 'background_job', description: 'Index registered repository docs.', ui_enabled: true, cli_name: 'repo-docs', cli_enabled: true, mcp_name: 'repository_docs_index', mcp_enabled: true }
  ]
};

test('capability catalog distinguishes shared source reads from browser-only smoke', async ({ page }) => {
  const catalogSnapshot: any = structuredClone(snapshot);
  catalogSnapshot.capabilities.push({ id: 'list_sources', category: 'read', safety_class: 'read_only', description: 'Cached source list with shared pagination and provenance.', ui_enabled: false, ui_reason: 'No standalone Admin action; composed browser workbenches have their own declared capability and bounds.', cli_name: 'list', cli_enabled: true, mcp_name: 'list_sources', mcp_enabled: true });
  await mockAdmin(page, catalogSnapshot);
  await page.goto('/?view=Diagnostics');
  const table = page.getByRole('table', { name: 'Capability safety and availability' });
  const source = table.getByRole('row').filter({ has: page.getByRole('rowheader', { name: /list_sources/ }) });
  await expect(source.getByRole('cell').nth(0)).toHaveText('Read Only');
  await expect(source.getByRole('cell').nth(1)).toContainText('No standalone Admin action');
  await expect(source.getByRole('cell').nth(2)).toHaveText('list');
  await expect(source.getByRole('cell').nth(3)).toHaveText('list_sources');
  await expect(source.getByRole('button')).toHaveCount(0);
  const smoke = table.getByRole('row').filter({ has: page.getByRole('rowheader', { name: /admin_provider_smoke/ }) });
  await expect(smoke.getByRole('cell').nth(1)).toHaveText('Available');
  await expect(smoke.getByRole('cell').nth(2)).toHaveText('Unavailable');
  await expect(smoke.getByRole('cell').nth(3)).toHaveText('Unavailable');
});

test('canonical registration deep links redirect and conflict resolution requires an explicit candidate', async ({ page }) => {
  const conflictSnapshot: any = structuredClone(snapshot);
  conflictSnapshot.maintenance = [{
    registration_id: 'reg-canonical', cache_ref: 'cache-111111112222', repo_id: 'example/repo', aliases: ['legacy/repo'], legacy_registration_ids: ['reg-legacy'], enabled: false, state: 'identity_conflict', generation: 7,
    policy: { sync_enabled: true, sync_mode: 'head', rag_enabled: false, collections: ['issues'] },
    identity_conflict: {
      kind: 'identity_conflict', details_available: true, candidate_registration_ids: ['reg-canonical', 'reg-legacy'], policy_hashes: ['policy-a', 'policy-b'], config_hashes: ['config-a', 'config-b'], path_fingerprints: ['path-a'],
      candidates: [
        { candidate_ref: 'candidate-a', registration_id: 'reg-canonical', repo_id: 'example/repo', policy: { sync_enabled: true, sync_mode: 'head', rag_enabled: false, collections: ['issues'] }, policy_hash: 'policy-a', config_hash: 'config-a', path_fingerprint: 'path-a', source_authority_hash: 'source-authority-a', source_refs: ['source-docs-a'], was_enabled: true },
        { candidate_ref: 'candidate-b', registration_id: 'reg-legacy', repo_id: 'legacy/repo', policy: { sync_enabled: false, sync_mode: 'off', rag_enabled: false, collections: [] }, policy_hash: 'policy-b', config_hash: 'config-b', path_fingerprint: 'path-a', source_authority_hash: 'source-authority-b', source_refs: ['source-docs-b'], was_enabled: false }
      ]
    }
  }];
  await mockAdmin(page, conflictSnapshot);
  let planBody: Record<string, unknown> = {};
  let applyBody: Record<string, unknown> = {};
  await page.route('**/api/admin/v1/maintenance/reg-canonical/conflict-resolution/plan', async (route) => {
    planBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.maintenance-conflict-resolution-plan.v1', plan_id: 'conflict-plan-1', status: 'ready', registration_id: 'reg-canonical', canonical_registration_id: 'reg-canonical', conflict_kind: 'identity_conflict', expected_generation: 7, selected: conflictSnapshot.maintenance[0].identity_conflict!.candidates![0], effects: [{ class: 'identity', summary: 'Promote the selected candidate.', status: 'planned' }] } }) });
  });
  await page.route('**/api/admin/v1/maintenance/reg-canonical/conflict-resolution/apply', async (route) => {
    applyBody = route.request().postDataJSON();
	delete conflictSnapshot.maintenance[0].identity_conflict;
	Object.assign(conflictSnapshot.maintenance[0], { enabled: true, state: 'enrolled', generation: 8 });
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { outcome: 'resolved', receipt_id: 'maintenance-conflict-receipt-1', plan_id: 'conflict-plan-1', registration_id: 'reg-canonical', replayed: false } }) });
  });
  await page.goto('/?view=Maintenance&registration=reg-legacy');
  await expect(page).toHaveURL(/registration=reg-canonical/);
  await expect(page.getByText('Redirected legacy registration reg-legacy to canonical reg-canonical.')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Policy or source conflict' })).toBeVisible();
  await expect(page.getByText(/source source-authority-a/)).toBeVisible();
  await expect(page.getByText(/source-docs-a/)).toBeVisible();
  const candidateRadios = page.getByRole('radio', { name: /previously/ });
  await expect(candidateRadios).toHaveCount(2);
  await expect(candidateRadios.nth(0)).not.toBeChecked();
  await expect(candidateRadios.nth(1)).not.toBeChecked();
  await expect(page.getByRole('button', { name: 'Review selected candidate' })).toBeDisabled();
  await candidateRadios.nth(0).check();
  await page.getByRole('button', { name: 'Review selected candidate' }).click();
  expect(planBody).toEqual({ candidate_ref: 'candidate-a', expected_generation: 7 });
  await expect(page.getByText('conflict-plan-1')).toBeVisible();
  await page.getByRole('button', { name: 'Confirm resolution' }).click();
  await expect(page.getByRole('heading', { name: 'Resolve this identity conflict?' })).toBeVisible();
  await page.getByRole('button', { name: 'Confirm selected candidate' }).click();
  expect(applyBody).toMatchObject({ candidate_ref: 'candidate-a', expected_generation: 7, plan_id: 'conflict-plan-1' });
  expect(String(applyBody.idempotency_key)).toMatch(/^admin-conflict_resolution_apply-/);
	await expect(page.getByRole('heading', { name: 'Policy or source conflict' })).toHaveCount(0);
  await expect(page.getByText('Receipt maintenance-conflict-receipt-1')).toBeVisible();
});

test('stale conflict apply closes confirmation, refreshes candidates, and requires a new plan', async ({ page }) => {
  const conflictSnapshot: any = structuredClone(snapshot);
  conflictSnapshot.maintenance = [{
    registration_id: 'reg-canonical', cache_ref: 'cache-111111112222', repo_id: 'example/repo', enabled: false, state: 'identity_conflict', generation: 7,
    policy: { sync_enabled: true, sync_mode: 'head', rag_enabled: false, collections: ['issues'] },
    identity_conflict: { kind: 'identity_conflict', details_available: true, candidate_registration_ids: ['reg-canonical', 'reg-legacy'], policy_hashes: ['a', 'b'], config_hashes: ['a', 'b'], path_fingerprints: ['path-a'], candidates: [
      { candidate_ref: 'candidate-a', registration_id: 'reg-canonical', repo_id: 'example/repo', policy: { sync_enabled: true, sync_mode: 'head', rag_enabled: false, collections: ['issues'] }, policy_hash: 'a', config_hash: 'a', path_fingerprint: 'path-a', source_authority_hash: 'source-a', source_refs: ['docs-a'], was_enabled: true },
      { candidate_ref: 'candidate-b', registration_id: 'reg-legacy', repo_id: 'legacy/repo', policy: { sync_enabled: false, sync_mode: 'off', rag_enabled: false, collections: [] }, policy_hash: 'b', config_hash: 'b', path_fingerprint: 'path-a', source_authority_hash: 'source-b', source_refs: ['docs-b'], was_enabled: false }
    ] }
  }];
  await mockAdmin(page, conflictSnapshot);
  await page.route('**/api/admin/v1/maintenance/reg-canonical/conflict-resolution/plan', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.maintenance-conflict-resolution-plan.v1', plan_id: 'stale-conflict-plan', status: 'ready', registration_id: 'reg-canonical', canonical_registration_id: 'reg-canonical', result_registration_ids: ['reg-canonical'], conflict_kind: 'identity_conflict', expected_generation: 7, selected: conflictSnapshot.maintenance[0].identity_conflict.candidates[0], effects: [{ class: 'identity', summary: 'Promote selected candidate.', status: 'planned' }] } }) }));
  await page.route('**/api/admin/v1/maintenance/reg-canonical/conflict-resolution/apply', (route) => route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: { code: 'stale_plan', message: 'Candidate generation changed.', remediation: 'Refresh and render a new plan.' } }) }));
  await page.goto('/?view=Maintenance&registration=reg-canonical');
  await page.getByRole('radio', { name: /example\/repo/ }).check();
  await page.getByRole('button', { name: 'Review selected candidate' }).click();
  await page.getByRole('button', { name: 'Confirm resolution' }).click();
  await page.getByRole('button', { name: 'Confirm selected candidate' }).click();
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await expect(page.getByRole('alert').filter({ hasText: 'Conflict resolution failed' })).toContainText('Refresh and render a new plan.');
  await expect(page.getByText('stale-conflict-plan')).not.toBeVisible();
  await expect(page.locator('input[name="conflict-candidate"]:checked')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Review selected candidate' })).toBeDisabled();
});

test('ambiguous conflict apply keeps the exact plan and idempotency key for replay', async ({ page }) => {
	const conflictSnapshot: any = structuredClone(snapshot);
	conflictSnapshot.caches[0].repositories.push({ ...structuredClone(conflictSnapshot.caches[0].repositories[0]), repo_id: 'example/second', display_name: 'Second repository' });
	const member = (repo: string, registration: string) => ({ candidate_ref: `member-${registration}`, registration_id: registration, repo_id: repo, policy: { sync_enabled: false, sync_mode: 'off', rag_enabled: false, collections: [] }, policy_hash: `policy-${registration}`, config_hash: `config-${registration}`, path_fingerprint: 'path-a', source_authority_hash: `source-${registration}`, source_refs: [`docs-${registration}`], was_enabled: true });
	const retainedMembers = [member('example/repo', 'reg-retained-first'), member('example/second', 'reg-retained-second')];
	conflictSnapshot.maintenance = [{
		registration_id: 'clone-conflict-retry', cache_ref: 'cache-111111112222', repo_id: 'example/repo', enabled: false, state: 'cache_clone_conflict', generation: 7,
		policy: { sync_enabled: true, sync_mode: 'head', rag_enabled: false, collections: ['issues'] },
		identity_conflict: { kind: 'cache_clone_conflict', details_available: true, candidate_registration_ids: ['reg-retained-first', 'reg-retained-second'], policy_hashes: ['a'], config_hashes: ['a'], path_fingerprints: ['path-a'], candidates: [
			{ candidate_ref: 'clone-path-a', selection_kind: 'physical_cache_authority', registration_id: '', repo_id: '', policy: {}, policy_hash: '', config_hash: '', path_fingerprint: 'path-a', source_authority_hash: 'source-path-a', source_refs: [], was_enabled: true, cohort_registration_ids: ['reg-retained-first', 'reg-retained-second'], cohort_repo_ids: ['example/repo', 'example/second'], members: retainedMembers }
		] }
	}];
	let emitSnapshotChanged!: () => void;
	const snapshotChanged = new Promise<void>((resolve) => { emitSnapshotChanged = resolve; });
	await mockAdmin(page, conflictSnapshot, snapshotChanged);
	const reviewedCandidate = structuredClone(conflictSnapshot.maintenance[0].identity_conflict.candidates[0]);
	await page.route('**/api/admin/v1/maintenance/clone-conflict-retry/conflict-resolution/plan', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.maintenance-conflict-resolution-plan.v1', plan_id: 'retry-conflict-plan', status: 'ready', registration_id: 'clone-conflict-retry', canonical_registration_id: 'clone-conflict-retry', result_registration_ids: ['reg-retained-first', 'reg-retained-second'], conflict_kind: 'cache_clone_conflict', expected_generation: 7, selected: reviewedCandidate, effects: [{ class: 'identity', summary: 'Promote selected physical authority.', status: 'planned' }] } }) }));
	const applyBodies: Array<Record<string, unknown>> = [];
	const applyURLs: string[] = [];
	await page.route('**/api/admin/v1/maintenance/*/conflict-resolution/apply', async (route) => {
		applyURLs.push(route.request().url());
		applyBodies.push(route.request().postDataJSON());
		if (applyBodies.length === 1) {
			conflictSnapshot.maintenance = retainedMembers.map((candidate: any, index: number) => ({ registration_id: candidate.registration_id, cache_ref: 'cache-111111112222', repo_id: candidate.repo_id, enabled: true, state: 'enrolled', generation: 8 + index, policy: candidate.policy }));
			await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: { code: 'temporarily_unavailable', message: 'Receipt delivery was interrupted.', remediation: 'Retry this confirmation.' } }) });
			emitSnapshotChanged();
			return;
		}
		await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { outcome: 'resolved', receipt_id: 'maintenance-conflict-receipt-replayed', plan_id: 'retry-conflict-plan', registration_id: 'clone-conflict-retry', registration_ids: ['reg-retained-first', 'reg-retained-second'], replayed: true } }) });
	});
	await page.goto('/?view=Maintenance&registration=clone-conflict-retry');
	await page.locator('input[name="conflict-candidate"]').check();
	await page.getByRole('button', { name: 'Review selected candidate' }).click();
	await page.getByRole('button', { name: 'Confirm resolution' }).click();
	await page.getByRole('button', { name: 'Confirm selected candidate' }).click();
	const dialog = page.getByRole('dialog');
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('alert')).toContainText('Receipt delivery was interrupted.');
	await expect(dialog).toContainText('retry-conflict-plan');
	await expect(page.getByRole('heading', { name: 'Cache clone conflict' })).toHaveCount(0);
	await dialog.getByRole('button', { name: 'Confirm selected candidate' }).click();
	await expect(dialog).not.toBeVisible();
	expect(applyBodies).toHaveLength(2);
	expect(applyBodies[1]).toEqual(applyBodies[0]);
	expect(applyBodies[1]).toMatchObject({ plan_id: 'retry-conflict-plan', idempotency_key: applyBodies[0].idempotency_key });
	expect(applyURLs).toEqual([
		'http://127.0.0.1:4173/api/admin/v1/maintenance/clone-conflict-retry/conflict-resolution/apply',
		'http://127.0.0.1:4173/api/admin/v1/maintenance/clone-conflict-retry/conflict-resolution/apply'
	]);
	await expect(page.getByRole('status').filter({ hasText: 'maintenance-conflict-receipt-replayed' })).toContainText('replayed safely');
});

test('clone conflict choices are physical path cohorts and show every retained repository authority', async ({ page }) => {
  const cloneSnapshot: any = structuredClone(snapshot);
  const member = (repo: string, registration: string, source: string) => ({ candidate_ref: `member-${registration}`, registration_id: registration, repo_id: repo, policy: { sync_enabled: repo.endsWith('first'), sync_mode: repo.endsWith('first') ? 'head' : 'off', rag_enabled: false, collections: [] }, policy_hash: `policy-${registration}`, config_hash: `config-${registration}`, path_fingerprint: 'path-a', source_authority_hash: source, source_refs: [`${source}-ref`], was_enabled: true });
  const pathA = [member('owner/first', 'reg-first', 'source-first'), member('owner/second', 'reg-second', 'source-second')];
  const pathB = pathA.map((value: any) => ({ ...value, candidate_ref: `${value.candidate_ref}-clone`, path_fingerprint: 'path-b' }));
  cloneSnapshot.maintenance = [{ registration_id: 'clone-conflict-1', legacy_registration_ids: ['deep-legacy-reg-first'], cache_ref: 'cache-111111112222', repo_id: 'owner/first', enabled: false, state: 'cache_clone_conflict', generation: 9, policy: pathA[0].policy, identity_conflict: { kind: 'cache_clone_conflict', details_available: true, candidate_registration_ids: ['reg-first', 'reg-second'], policy_hashes: ['p'], config_hashes: ['c'], path_fingerprints: ['path-a', 'path-b'], candidates: [
    { candidate_ref: 'clone-path-a', selection_kind: 'physical_cache_authority', registration_id: '', repo_id: '', policy: {}, policy_hash: '', path_fingerprint: 'path-a', source_authority_hash: 'cohort-source-a', was_enabled: true, cohort_registration_ids: ['reg-first', 'reg-second'], cohort_repo_ids: ['owner/first', 'owner/second'], members: pathA },
    { candidate_ref: 'clone-path-b', selection_kind: 'physical_cache_authority', registration_id: '', repo_id: '', policy: {}, policy_hash: '', path_fingerprint: 'path-b', source_authority_hash: 'cohort-source-b', was_enabled: true, cohort_registration_ids: ['reg-first', 'reg-second'], cohort_repo_ids: ['owner/first', 'owner/second'], members: pathB }
  ] } }];
  await mockAdmin(page, cloneSnapshot);
  await page.goto('/?view=Maintenance&registration=deep-legacy-reg-first');
  await expect(page.getByRole('heading', { name: 'Cache clone conflict' })).toBeVisible();
  await expect(page.getByText('Select one physical cache authority')).toBeVisible();
  const cloneChoices = page.locator('input[name="conflict-candidate"]');
  await expect(cloneChoices).toHaveCount(2);
  await expect(page.getByText(/owner\/first · Head sync/).first()).toBeVisible();
  await expect(page.getByText(/owner\/second · Off sync/).first()).toBeVisible();
  await expect(page.getByText(/source-first/).first()).toBeVisible();
  await expect(cloneChoices.first()).not.toBeChecked();
});

async function mockAdmin(page: Page, value = snapshot, snapshotChanged?: Promise<void>) {
  await page.route('**/api/admin/v1/session', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', csrf_token: 'csrf-test' }) }));
  await page.route('**/api/admin/v1/snapshot', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify(value) }));
	let emittedSnapshotChanged = false;
	await page.route('**/api/admin/v1/events', async (route) => {
		if (snapshotChanged && !emittedSnapshotChanged) {
			emittedSnapshotChanged = true;
			await snapshotChanged;
			await route.fulfill({ status: 200, contentType: 'text/event-stream', body: 'event: snapshot_changed\ndata: {}\n\n' });
			return;
		}
		await route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': ready\n\n' });
	});
}

test('feedback delivery renders every readiness state without exposing private coordinates', async ({ page }) => {
  const view: any = structuredClone(snapshot);
  await mockAdmin(page, view);
  const states = ['configuration_conflict', 'disabled', 'sink_missing', 'repository_unbound', 'credential_missing', 'provider_unavailable', 'ready'] as const;
  for (const state of states) {
    view.feedback = {
      state, prepare_available: true, submit_available: state === 'ready',
      sink: state === 'disabled' ? '' : 'gitcode_issues', repo_id: state === 'repository_unbound' ? 'example/missing' : 'example/repo',
      checks: [{ id: 'enabled', status: state === 'disabled' ? 'blocked' : 'passed' }, { id: 'sink', status: (state === 'sink_missing' || state === 'configuration_conflict') ? 'blocked' : 'passed' }, { id: 'repository_binding', status: state === 'repository_unbound' ? 'blocked' : 'passed' }, { id: 'credential', status: state === 'credential_missing' ? 'blocked' : 'passed' }, { id: 'provider', status: state === 'provider_unavailable' ? 'blocked' : 'passed' }],
      remediation: state === 'ready' ? '' : `Resolve ${state}.`, handoff: state === 'ready' ? '' : 'gitcode-mcp feedback status',
      setup_repositories: ['example/repo'], setup_available: true
    };
    await page.goto('/?view=Maintenance');
    const workbench = page.locator('section[aria-labelledby="feedback-delivery-title"]');
    await expect(workbench.getByRole('heading', { name: 'Feedback delivery' })).toBeVisible();
    await expect(workbench.locator('.control-heading .status-chip')).toHaveText(state.replaceAll('_', ' '));
    await expect(workbench).toContainText('Report preparationAvailable');
    await expect(workbench).toContainText(`Issue submission${state === 'ready' ? 'Available' : 'Unavailable'}`);
    await expect(workbench.getByLabel('Feedback readiness checks').locator('article')).toHaveCount(5);
    await expect(workbench.getByLabel('Feedback readiness checks').locator('.status-chip.good')).toHaveCount(state === 'ready' ? 5 : 4);
    await expect(workbench.getByLabel('Feedback readiness checks').locator('.status-chip.bad')).toHaveCount(state === 'ready' ? 0 : 1);
    await expect(workbench).not.toContainText('/Users/');
    await expect(workbench).not.toContainText('Authorization:');
    await expect(workbench).not.toContainText('api.gitcode.com');
  }
});

test('feedback destination is read-only even with legacy setup capabilities', async ({ page }) => {
  const view: any = structuredClone(snapshot);
  view.feedback.repo_id = 'urandon/gitcode-mcp';
  let setupRequests = 0;
  await mockAdmin(page, view);
  await page.route('**/api/admin/v1/feedback/setup/**', async (route) => { setupRequests++; await route.abort(); });
  await page.goto('/?view=Maintenance');
  const workbench = page.locator('section[aria-labelledby="feedback-delivery-title"]');
  await expect(workbench).toContainText('urandon/gitcode-mcp');
  await expect(workbench).toContainText('owned by this build');
  await expect(workbench.getByRole('combobox')).toHaveCount(0);
  await expect(workbench.getByRole('button', { name: /setup|apply|submit/i })).toHaveCount(0);
  await expect(workbench.getByLabel('Trusted feedback repository')).toHaveCount(0);
  expect(setupRequests).toBe(0);
});

test('schema-blocked cache exposes a path-free confirmed CLI handoff', async ({ page }) => {
  const blocked: any = structuredClone(snapshot);
  blocked.service = { ...blocked.service, version: '0.4.0', commit: 'target-commit-abcdef', schema_min: 19, schema_max: 19 };
  blocked.caches = [{
    cache_ref: 'cache-public-schema', path_fingerprint: 'sha256:public-schema', storage_mode: 'managed', readiness: 'cache_schema_blocked',
    schema_version: 18, expected_schema_version: 19, daemon_binary_version: '0.3.0', daemon_binary_commit: 'daemon-commit-abcdef', quiesce_state: 'required',
    schema_recovery: { state: 'migration_required', phase: 'awaiting_confirmation', target_schema_version: 19, target_binary_version: '0.4.0', target_binary_commit: 'target-commit-abcdef', target_schema_min: 19, target_schema_max: 19, target_compatible: true, backup_state: 'pending', migration_state: 'pending', restart_state: 'pending', data_state: 'intact', identity_state: 'retained' },
    wal_capable: false, record_count: 0, chunk_count: 0, repository_count: 0, repositories: []
  }];
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (value: string) => { (window as Window & { __schemaRecoveryCopied?: string }).__schemaRecoveryCopied = value; } } });
  });
  await mockAdmin(page, blocked);
  await page.goto('/?view=Caches');

  const panel = page.locator('.schema-recovery-panel');
  await expect(panel.getByRole('heading', { name: 'Cache schema upgrade required' })).toBeVisible();
  await expect(panel).toContainText('Detected18');
  await expect(panel).toContainText('Target19');
  await expect(panel).toContainText('0.4.0 · target-commi');
  await expect(panel).toContainText('19..19');
  await expect(panel).toContainText('Required');
  await expect(panel).toContainText('BackupPending');
  await expect(panel).toContainText('MigrationPending');
  await expect(panel).toContainText('RestartPending');
  await expect(panel.getByText('gitcode-mcp migrate-cache --confirm')).toBeVisible();
  await expect(page.locator('body')).not.toContainText('/Users/');
  await expect(page.locator('body')).not.toContainText('/private/');

  await panel.getByRole('button', { name: 'Review upgrade handoff' }).click();
  const dialog = page.getByRole('dialog', { name: 'Copy confirmed migration handoff?' });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('18 → 19');
  await expect(dialog).toContainText('19..19');
  await expect(dialog).toContainText('0.4.0 · target-commi');
  await dialog.getByRole('button', { name: 'Copy confirmed handoff' }).click();
  await expect(dialog).not.toBeVisible();
  expect(await page.evaluate(() => (window as Window & { __schemaRecoveryCopied?: string }).__schemaRecoveryCopied)).toBe('gitcode-mcp migrate-cache --confirm');
  await expect(panel.getByRole('button', { name: 'Copied recovery handoff' })).toBeFocused();
});

test('schema recovery distinguishes unsafe refusal, interrupted upgrade, and compatible restart', async ({ page }) => {
  const lifecycle: any = structuredClone(snapshot);
  lifecycle.caches = [
    { cache_ref: 'cache-unsafe', readiness: 'cache_schema_blocked', schema_version: 20, expected_schema_version: 19, quiesce_state: 'required', schema_recovery: { state: 'unsafe_refused', phase: 'refused', target_schema_version: 19, target_schema_min: 19, target_schema_max: 19, target_compatible: false, backup_state: 'not_started', migration_state: 'refused', restart_state: 'not_started', data_state: 'intact', identity_state: 'retained', remediation: 'Install a compatible binary.' }, wal_capable: false, record_count: 0, chunk_count: 0, repository_count: 0, repositories: [] },
    { cache_ref: 'cache-interrupted', readiness: 'cache_schema_blocked', schema_version: 19, expected_schema_version: 19, quiesce_state: 'complete', schema_recovery: { state: 'interrupted_upgrade', phase: 'migration_complete_service_restart_failed', target_schema_version: 19, target_binary_version: '0.4.0', target_binary_commit: 'target-commit-abcdef', target_schema_min: 19, target_schema_max: 19, target_compatible: true, backup_state: 'verified', migration_state: 'complete', restart_state: 'interrupted', data_state: 'intact', identity_state: 'preserved' }, wal_capable: false, record_count: 42, chunk_count: 80, repository_count: 0, repositories: [] },
    { cache_ref: 'cache-restarted', readiness: 'ready', schema_version: 19, expected_schema_version: 19, schema_recovery: { state: 'compatible_restart', phase: 'healthy', target_schema_version: 19, target_binary_version: '0.4.0', target_binary_commit: 'target-commit-abcdef', target_schema_min: 19, target_schema_max: 19, target_compatible: true, backup_state: 'verified', migration_state: 'complete', restart_state: 'compatible', data_state: 'available', identity_state: 'preserved' }, wal_capable: true, journal_mode: 'wal', record_count: 42, chunk_count: 80, repository_count: 0, repositories: [] }
  ];
  await mockAdmin(page, lifecycle);
  await page.goto('/?view=Caches');

  const unsafe = page.locator('.topology-cache').filter({ hasText: 'cache-unsafe' });
  await expect(unsafe.getByRole('heading', { name: 'Cache downgrade refused' })).toBeVisible();
  await expect(unsafe).toContainText('UNSAFE MIGRATION REFUSED · DATA INTACT');
  await expect(unsafe).toContainText('Compatible targetUnavailable for this daemon');
  await expect(unsafe).toContainText('MigrationRefused');
  await expect(unsafe.getByRole('button', { name: /handoff/ })).toHaveCount(0);

  const interrupted = page.locator('.topology-cache').filter({ hasText: 'cache-interrupted' });
  await expect(interrupted.getByRole('heading', { name: 'Cache schema recovery needs resume' })).toBeVisible();
  await expect(interrupted).toContainText('BackupVerified');
  await expect(interrupted).toContainText('MigrationComplete');
  await expect(interrupted).toContainText('RestartInterrupted');
  await expect(interrupted).toContainText('IdentityPreserved');
  await expect(interrupted.getByRole('button', { name: 'Review resume handoff' })).toBeVisible();

  const restarted = page.locator('.topology-cache').filter({ hasText: 'cache-restarted' });
  await expect(restarted.getByRole('heading', { name: 'Cache schema recovery complete' })).toBeVisible();
  await expect(restarted).toContainText('COMPATIBLE RESTART · DATA AVAILABLE');
  await expect(restarted).toContainText('RestartCompatible');
  await expect(restarted).toContainText('DataAvailable');
  await expect(restarted).toContainText('IdentityPreserved');
  await expect(page.locator('body')).not.toContainText('/Users/');
  await expect(page.locator('body')).not.toContainText('/private/');
});

test('foreground preview list-page stop remains partial in coverage', async ({ page }) => {
  const preview = structuredClone(snapshot);
  preview.caches[0].repositories[0].coverage.tail = { state: 'partial', status: 'bounded', stop_reason: 'max_list_pages', pages_listed: 1 };
  await mockAdmin(page, preview);
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await expect(page.getByText('Partial · stopped by Max List Pages')).toBeVisible();
});

test('operator views keep coverage truth, deep links, and recovery states', async ({ page }) => {
  await mockAdmin(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Attention queue' })).toBeVisible();
  await expect(page.getByText('RAG retry is waiting for the cache writer.')).toBeVisible();
  if (qaOutput) {
    await mkdir(qaOutput, { recursive: true });
    await page.setViewportSize({ width: 1487, height: 1058 });
    await page.screenshot({ path: path.join(qaOutput, 'operator-overview.png'), fullPage: true });
  }

  await page.getByRole('button', { name: 'Caches' }).click();
  await expect(page).toHaveURL(/view=Caches/);
  await page.getByRole('button', { name: /Example repository/ }).click();
  await expect(page.getByRole('heading', { name: 'Corpus coverage' })).toBeVisible();
  await expect(page.getByText('Partial · stopped by Max Pages')).toBeVisible();
  await expect(page.getByText('Last stage error is historical context')).toBeVisible();
  if (qaOutput) await page.screenshot({ path: path.join(qaOutput, 'repository-coverage.png'), fullPage: true });

  await page.getByRole('tab', { name: 'Collections' }).click();
  await expect(page).toHaveURL(/tab=collections/);
  await expect(page.getByRole('table', { name: 'Cached collection counts and coverage' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Collections and frontiers' })).toBeVisible();

  await page.getByRole('tab', { name: 'Search status' }).click();
  await expect(page.getByRole('heading', { name: 'Search Lab' })).toBeVisible();
  await expect(page.getByText('A query never syncs GitCode, starts provider setup, or repairs an index.')).toBeVisible();
  await page.getByRole('tab', { name: 'Activity' }).click();
  await expect(page.getByText('Recent sync events')).toBeVisible();

  await page.getByRole('button', { name: 'Diagnostics' }).click();
  await expect(page.getByText('A cache writer is active.')).toBeVisible();
  await page.getByRole('button', { name: 'Recovered' }).click();
  await expect(page.getByText('The provider recovered.')).toBeVisible();
  await expect(page).toHaveURL(/diagnostics=recovered/);

  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await expect(page.getByRole('button', { name: 'Overview' })).toBeVisible();
  if (qaOutput) await page.screenshot({ path: path.join(qaOutput, 'diagnostics-narrow.png'), fullPage: true });

  if (qaOutput && qaReference) {
    const reference = (await readFile(qaReference)).toString('base64');
    const implementation = (await readFile(path.join(qaOutput, 'operator-overview.png'))).toString('base64');
    const comparePage = await page.context().newPage();
    await comparePage.setViewportSize({ width: 2974, height: 1058 });
    await comparePage.setContent(`<!doctype html><style>html,body{margin:0;background:#111}main{display:flex;width:2974px;height:1058px}figure{position:relative;margin:0;width:1487px;height:1058px;overflow:hidden}img{display:block;width:1487px;height:1058px;object-fit:cover;object-position:top}figcaption{position:absolute;top:12px;left:12px;padding:7px 10px;border-radius:5px;background:rgba(20,25,24,.86);color:#fff;font:600 13px system-ui}</style><main><figure><img src="data:image/png;base64,${reference}"><figcaption>Selected direction</figcaption></figure><figure><img src="data:image/png;base64,${implementation}"><figcaption>Operator overview</figcaption></figure></main>`);
    await comparePage.screenshot({ path: path.join(qaOutput, 'operator-overview-comparison.png'), fullPage: true });
    await comparePage.close();
  }
});

test.describe('date-collision regression', () => {
  test.use({ timezoneId: 'UTC', locale: 'en-US' });

test('repository documentation cohort exposes versioned authority, coverage, and safe handoffs', async ({ page }) => {
  // October 10 dates share the coverage value's text prefix. Keep this
  // collision deterministic instead of depending on the runner's calendar.
  const fixtureNow = new Date('2026-10-10T12:00:00Z');
  await page.clock.install({ time: fixtureNow });
  const docsSnapshot = structuredClone(snapshot);
  docsSnapshot.generated_at = fixtureNow.toISOString();
  docsSnapshot.caches[0].repositories[0].documentation.updated_at = fixtureNow.toISOString();
  docsSnapshot.caches[0].repositories[0].documentation.next_poll_at = new Date(fixtureNow.getTime() + 60_000).toISOString();
  const docsJob = docsSnapshot.jobs.find((job) => job.id === 'job-000004')!;
  docsJob.status = 'running'; docsJob.cancellable = true; docsJob.finished_at = undefined;
  docsSnapshot.jobs.push({ ...docsJob, id: 'job-000099', repo_id: 'other/repository', work_ref: 'wrong-repository-work', updated_at: new Date(Date.now() + 60_000).toISOString() });
  await mockAdmin(page, docsSnapshot);
  let indexBody: Record<string, string> = {};
  let cancelledJob = '';
  await page.route('**/api/admin/v1/repository-docs/reg-1/index', async (route) => {
    indexBody = route.request().postDataJSON();
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { outcome: 'accepted', job_id: 'job-000004', job_status: 'succeeded' } }) });
  });
  await page.route('**/api/admin/v1/repository-docs/reg-1/search', async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    expect(route.request().postDataJSON()).toMatchObject({ query: 'private registration', revision: 'HEAD', mode: 'hybrid', limit: 8, include_worktree: false, source_registration_id: 'source-docs', source_registration_generation: 3 });
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      repo_id: 'example/repo', corpus_kind: 'repository_docs', query: 'private registration', requested_revision: 'HEAD', effective_revision: '0123456789abcdef0123456789abcdef01234567', requested_mode: 'hybrid', effective_mode: 'hybrid', authority: 'git', revision_set_id: 'repo-doc-set-public', policy_hash: 'policy-public-safe', policy_source: 'committed', namespace_id: 'embns-public', coverage: { state: 'ready', eligible_files: 4, eligible_chunks: 10, embedded_chunks: 8, reused_chunks: 2, failed_chunks: 0, missing_objects: 0 }, warning_details: [{ code: 'git_object_unavailable', message: 'Fetch the required object and retry.' }], hits: [{ rank: 1, chunk_id: 'chunk-public-safe', snippet: 'The daemon resolves Git authority from a private registration.', score: 0.031, lexical_score: 1.2, semantic_score: 0.8, citation: { authority: 'git', commit_oid: '0123456789abcdef0123456789abcdef01234567', blob_oid: 'abcdef0123456789abcdef0123456789abcdef01', path: 'docs/architecture.md', line_start: 3, line_end: 4, raw_slice_digest: 'digest-public-safe' } }]
    } }) });
  });
  await page.route('**/api/admin/v1/repository-docs/reg-1/plan', async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    expect(route.request().postDataJSON()).toMatchObject({ revision: 'HEAD', include_worktree: false, source_registration_id: 'source-docs', source_registration_generation: 3 });
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      repo_id: 'example/repo', commit_oid: '0123456789abcdef0123456789abcdef01234567', include_worktree: false,
      git_store_ref: 'git-store-public', eligible_files: 4, eligible_bytes: 8192, excluded_files: 2, missing_objects: 0,
      effective_include: ['README*', 'AGENTS.md', 'docs/**'], effective_exclude: [],
      policy: { source: 'committed', policy_hash: 'policy-public-safe', policy: { schema: 1, enabled: true, preset: 'conventional-docs-v1', include: [], exclude: [] } }
    } }) });
  });
  await page.route('**/api/admin/v1/jobs/job-000004/cancel', async (route) => {
    cancelledJob = 'job-000004';
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', receipt: { outcome: 'accepted', receipt_id: 'receipt-doc-cancel', target_job_id: 'job-000004', job_status: 'cancel_requested' } }) });
  });
  await page.route('**/api/admin/v1/jobs/job-000099/cancel', async (route) => {
    cancelledJob = 'job-000099';
    await route.fulfill({ status: 500, body: 'wrong repository job selected' });
  });
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=documentation');
  await expect(page.getByRole('heading', { name: 'Repository documentation RAG' })).toBeVisible();
  await expect(page.getByText('Committed Git')).toBeVisible();
  const documentation = page.getByRole('region', { name: 'Repository documentation RAG' });
  const coverage = documentation.getByRole('article').filter({ has: page.getByText('Coverage', { exact: true }) });
  await expect(coverage).toHaveCount(1);
  await expect(coverage.getByText('10/10', { exact: true })).toBeVisible();
  await expect(documentation.getByText('10/10/2026', { exact: true })).toBeVisible();
  await expect(page.getByText('repo-doc-set-public')).toBeVisible();
  await expect(page.getByText('Automatic reconciliation')).toBeVisible();
  await expect(page.getByText('Source generation')).toBeVisible();
  await expect(page.getByText('Derived-state retention')).toBeVisible();
  await expect(page.getByText('8 committed sets')).toBeVisible();
  await expect(page.getByText(/vectors ≤ 512 MiB/)).toBeVisible();
  await expect(page.getByLabel('Git authority')).toHaveValue('source-docs');
  await expect(page.getByText('Lfs Pointer')).toBeVisible();
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/api/admin/v1/repository-docs/reg-1/plan') && response.status() === 200),
    page.getByRole('button', { name: 'Preview exact plan' }).click()
  ]);
  await expect(page.getByText('4 eligible files · 8192 bytes')).toBeVisible();
  await expect(page.getByText('Effective include: README*, AGENTS.md, docs/** · exclude: none')).toBeVisible();
  await page.getByRole('button', { name: 'Index current HEAD' }).click();
  await expect(page.getByRole('heading', { name: 'Resolve and index current HEAD?' })).toBeVisible();
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/api/admin/v1/repository-docs/reg-1/index') && response.status() === 200),
    page.waitForResponse((response) => response.url().endsWith('/api/admin/v1/snapshot') && response.status() === 200),
    page.getByRole('button', { name: 'Confirm indexing' }).click()
  ]);
  expect(indexBody.idempotency_key).toMatch(/^admin-repository_docs_index-/);
  expect(indexBody).toMatchObject({ source_registration_id: 'source-docs', source_registration_generation: 3 });
  await page.getByLabel('Query').fill('private registration');
  await Promise.all([
    page.waitForResponse((response) => response.url().endsWith('/api/admin/v1/repository-docs/reg-1/search') && response.status() === 200),
    page.getByRole('button', { name: 'Search Git' }).click()
  ]);
  await expect(page.getByText('The daemon resolves Git authority from a private registration.')).toBeVisible();
  await expect(page.getByText('docs/architecture.md:L3–L4')).toBeVisible();
  await expect(page.getByText('Digest-verified Git citation')).toBeVisible();
  await expect(page.getByText('Git Object Unavailable')).toBeVisible();
  await expect(page.getByText("The browser sends only the opaque registration id. Filesystem authority remains in the daemon's private registry.")).toBeVisible();
  await page.getByRole('button', { name: 'Open index jobs' }).click();
  await expect(page.getByRole('heading', { name: 'Repository Docs Index' })).toBeVisible();
  await expect(page.getByText('repository-docs-public-work')).toBeVisible();
  await expect(page.getByText('wrong-repository-work')).toHaveCount(0);
  await page.getByRole('button', { name: 'Cancel job' }).click();
  await page.getByRole('button', { name: 'Confirm cancel' }).click();
  expect(cancelledJob).toBe('job-000004');
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=documentation');
  await page.reload();
  await expect(page).toHaveURL(/tab=documentation/);
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
});

const repositoryDocsStateMatrix = [
  { name: 'disabled', state: 'disabled', reconcile: 'disabled', registered: true, lexical: true, semantic: false, active: '' },
  { name: 'unavailable', state: 'unavailable', reconcile: 'unavailable', registered: false, lexical: false, semantic: false, active: '' },
  { name: 'empty', state: 'ready', reconcile: 'ready', registered: true, lexical: true, semantic: true, active: '', empty: true },
  { name: 'partial', state: 'partial', reconcile: 'partial', registered: true, lexical: true, semantic: false, active: 'partial' },
  { name: 'building', state: 'building', reconcile: 'indexing', registered: true, lexical: true, semantic: false, active: 'building' },
  { name: 'blocked', state: 'blocked', reconcile: 'blocked', registered: true, lexical: true, semantic: false, active: 'blocked' },
  { name: 'superseded', state: 'superseded', reconcile: 'registered', registered: true, lexical: true, semantic: false, active: 'superseded' },
  { name: 'stale', state: 'ready', reconcile: 'stale', registered: true, lexical: true, semantic: true, active: 'superseded' },
  { name: 'registered-without-ready-set', state: 'not_indexed', reconcile: 'registered', registered: true, lexical: true, semantic: false, active: '' },
  { name: 'ready', state: 'ready', reconcile: 'ready', registered: true, lexical: true, semantic: true, active: '' }
] as const;

const humanizedState = (value: string) => value
  .replaceAll('_', ' ')
  .replaceAll('-', ' ')
  .replace(/\b\w/g, (letter) => letter.toUpperCase());

for (const scenario of repositoryDocsStateMatrix) {
  test(`repository documentation state invariants: ${scenario.name}`, async ({ page }) => {
    const stateSnapshot = structuredClone(snapshot);
    const docs = stateSnapshot.caches[0].repositories[0].documentation as Record<string, unknown>;
    Object.assign(docs, {
      state: scenario.state,
      registered: scenario.registered,
      reconcile_state: scenario.reconcile,
      search_available: scenario.lexical,
      semantic_available: scenario.semantic,
      active_state: scenario.active || undefined,
      active_revision_set_id: scenario.active ? `active-${scenario.name}` : undefined,
      next_poll_at: undefined,
      updated_at: undefined,
      last_error_class: scenario.reconcile === 'unavailable' ? 'repository_docs_source_unavailable' : undefined,
      last_failure_class: scenario.state === 'blocked' ? 'repository_docs_provider_boundary_blocked' : undefined
    });
    if (!scenario.registered) {
      Object.assign(docs, {
        registration_id: undefined, source_registration_id: undefined, source_registration_generation: undefined,
        sources: [], search_handoff: undefined, index_handoff: undefined
      });
    }
    const hasReadySet = scenario.semantic;
    if (!hasReadySet) {
      Object.assign(docs, {
        revision_set_id: undefined, commit_oid: undefined, namespace_id: undefined, policy_hash: undefined,
        eligible_files: 0, eligible_chunks: 0, embedded_chunks: 0, reused_chunks: 0, failed_chunks: 0,
        missing_objects: 0, excluded_files: 0, exclusions: [], revision_set_count: scenario.active ? 1 : 0
      });
    }
    if ('empty' in scenario && scenario.empty) {
      Object.assign(docs, { eligible_files: 0, eligible_chunks: 0, embedded_chunks: 0, reused_chunks: 0, excluded_files: 0, exclusions: [] });
    }

    await mockAdmin(page, stateSnapshot);
    if (scenario.name === 'registered-without-ready-set') {
      await page.route('**/api/admin/v1/repository-docs/reg-1/search', async (route) => {
        expect(route.request().postDataJSON()).toMatchObject({ mode: 'fulltext', query: 'offline lexical contract' });
        await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
          repo_id: 'example/repo', corpus_kind: 'repository_docs', query: 'offline lexical contract', requested_revision: 'HEAD',
          effective_revision: '0123456789abcdef0123456789abcdef01234567', requested_mode: 'fulltext', effective_mode: 'fulltext',
          authority: 'git', coverage: { state: 'not_indexed', eligible_files: 0, eligible_chunks: 0, embedded_chunks: 0, reused_chunks: 0, failed_chunks: 0, missing_objects: 0 }, hits: []
        } }) });
      });
    }
    await page.setViewportSize({ width: 1280, height: 1400 });
    await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=documentation');
    const availability = page.getByLabel('Repository documentation search availability');
    await expect(availability).toContainText(scenario.lexical ? 'Offline full textAvailable' : 'Offline full textUnavailable');
    await expect(availability).toContainText(scenario.semantic ? 'Semantic rankingReady' : 'Semantic rankingLexical fallback');
    if (scenario.lexical) await expect(page.getByRole('button', { name: 'Search Git' })).toBeEnabled();
    else await expect(page.getByRole('button', { name: 'Search Git' })).toBeDisabled();
    const documentation = page.getByRole('region', { name: 'Repository documentation RAG' });
    await expect(documentation.locator('.section-heading .status-chip')).toHaveText(scenario.state.replaceAll('_', ' '));
    const reconciliation = documentation.locator('article').filter({ hasText: 'Automatic reconciliation' });
    await expect(reconciliation.locator('strong')).toHaveText(scenario.registered ? humanizedState(scenario.reconcile) : 'Not registered');
    const activeAttempt = documentation.locator('article').filter({ hasText: 'Active attempt' });
    await expect(activeAttempt.locator('strong')).toHaveText(humanizedState(scenario.active || 'idle'));
    await expect(activeAttempt.locator('p')).toHaveText(scenario.active ? `active-${scenario.name}` : 'No competing generation');
    if (visualBaselines) {
      await expect(page).toHaveScreenshot(`repository-docs-${scenario.name}.png`, { animations: 'disabled', maxDiffPixelRatio: 0.02 });
    }
    if (scenario.name === 'registered-without-ready-set') {
      await page.getByLabel('Mode').selectOption('fulltext');
      await page.getByLabel('Query').fill('offline lexical contract');
      await page.getByRole('button', { name: 'Search Git' }).click();
      await expect(page.getByText('No Git-backed match')).toBeVisible();
    }
  });
}

test('API version mismatch is explicit and blocks ordinary views', async ({ page }) => {
  await mockAdmin(page, { ...snapshot, api_version: '2' });
  await page.goto('/');
  await expect(page.getByRole('alert')).toContainText('UI/API version mismatch');
  await expect(page.getByRole('heading', { name: 'Attention queue' })).toHaveCount(0);
});

test('loading and empty cache estate have explicit states', async ({ page }) => {
  let releaseSnapshot!: () => void;
  const snapshotGate = new Promise<void>((resolve) => { releaseSnapshot = resolve; });
  await page.route('**/api/admin/v1/snapshot', async (route) => {
    await snapshotGate;
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ ...snapshot, revision: 'snapshot-empty', attention: [], caches: [], jobs: [], maintenance: [], diagnostics: [], capabilities: [] }) });
  });
  await page.route('**/api/admin/v1/events', (route) => route.fulfill({ status: 200, contentType: 'text/event-stream', body: ': ready\n\n' }));
  await page.route('**/api/admin/v1/session', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', csrf_token: 'csrf-test' }) }));
  const navigation = page.goto('/');
  await expect(page.locator('.loading-grid')).toBeVisible();
  releaseSnapshot();
  await navigation;
  await expect(page.getByRole('heading', { name: 'No managed caches' })).toBeVisible();
});

test('quiet event-stream disconnect and clock-driven staleness remain explicit', async ({ page }) => {
  const now = Date.parse('2030-01-02T02:04:05Z');
  const disconnectedSnapshot = structuredClone(snapshot);
  disconnectedSnapshot.generated_at = new Date(now - (5 * 60_000) + 1_000).toISOString();
  await page.clock.install({ time: new Date(now) });
  await page.route('**/api/admin/v1/session', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', csrf_token: 'csrf-test' }) }));
  await page.route('**/api/admin/v1/snapshot', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify(disconnectedSnapshot) }));
  await page.route('**/api/admin/v1/events', (route) => route.fulfill({ status: 503, contentType: 'text/plain', body: 'temporarily unavailable' }));
  await page.goto('/?view=Jobs&job=job-000005');
  const connection = page.getByRole('status', { name: 'Live observation connection' });
  await expect(connection).toContainText('Live updates disconnected');
  await expect(connection).toContainText('browser is retrying');
  await expect(page.getByText('Snapshot may be stale')).toHaveCount(0);
  await page.clock.fastForward(5_000);
  await expect(page.getByText('Snapshot may be stale')).toBeVisible();
  await connection.getByRole('button', { name: 'Refresh snapshot' }).click();
  await expect(page.getByRole('heading', { name: 'Waiting for cache writer' })).toBeVisible();
});

test('job detail deep links and cancel uses explicit CSRF-bound confirmation', async ({ page }) => {
  await mockAdmin(page);
  let actionBody: Record<string, string> = {};
  await page.route('**/api/admin/v1/jobs/job-000001/cancel', async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    actionBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', action: 'cancel', receipt: { receipt_id: 'receipt-cancel', action: 'cancel', target_job_id: 'job-000001', result_job_id: 'job-000001', outcome: 'cancellation_requested', job_status: 'running', replayed: false, created_at: new Date().toISOString() } }) });
  });
  await page.goto('/?view=Jobs&job=job-000001');
  await expect(page.getByRole('heading', { name: 'Rag Index' })).toBeVisible();
  await expect(page.getByText('work-active')).toBeVisible();
  if (qaOutput) {
    await mkdir(qaOutput, { recursive: true });
    await page.setViewportSize({ width: 1487, height: 1058 });
    await page.screenshot({ path: path.join(qaOutput, 'job-detail.png'), fullPage: true });
    if (qaReference) {
      const reference = (await readFile(qaReference)).toString('base64');
      const implementation = (await readFile(path.join(qaOutput, 'job-detail.png'))).toString('base64');
      const comparePage = await page.context().newPage();
      await comparePage.setViewportSize({ width: 2974, height: 1058 });
      await comparePage.setContent(`<!doctype html><style>html,body{margin:0;background:#111}main{display:flex;width:2974px;height:1058px}figure{position:relative;margin:0;width:1487px;height:1058px;overflow:hidden}img{display:block;width:1487px;height:1058px;object-fit:cover;object-position:top}figcaption{position:absolute;top:12px;left:12px;padding:7px 10px;border-radius:5px;background:rgba(20,25,24,.86);color:#fff;font:600 13px system-ui}</style><main><figure><img src="data:image/png;base64,${reference}"><figcaption>Selected direction</figcaption></figure><figure><img src="data:image/png;base64,${implementation}"><figcaption>Job supervision detail</figcaption></figure></main>`);
      await comparePage.screenshot({ path: path.join(qaOutput, 'job-detail-comparison.png'), fullPage: true });
      await comparePage.close();
    }
  }
  await page.reload();
  await expect(page).toHaveURL(/job=job-000001/);
  await page.getByRole('button', { name: 'Cancel job' }).click();
  await expect(page.getByRole('dialog')).toContainText('Cancel active work?');
  if (qaOutput) await page.screenshot({ path: path.join(qaOutput, 'job-cancel-confirmation.png'), fullPage: true });
  await page.getByRole('button', { name: 'Confirm cancel' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Cancellation Requested' })).toContainText('Cancellation Requested');
  expect(actionBody.idempotency_key).toMatch(/^admin-cancel-/);
});

test('durable sync wait is recoverable machine-readable progress', async ({ page }) => {
  await mockAdmin(page);
  await page.goto('/?view=Jobs&job=job-000005');
  const stage = page.getByRole('status', { name: 'Durable sync phase' });
  await expect(stage.getByRole('heading', { name: 'Waiting for cache writer' })).toBeVisible();
  await expect(stage).toContainText('Issues · stage-public-safe');
  await expect(stage).toContainText('12 · 8,192 bytes');
  await expect(stage).toContainText('2/6');
  await expect(stage).toContainText('Rag Index · cache-111111112222');
  await expect(stage).toContainText('Retrying');
  await expect(stage).toContainText('job-000001');
  await expect(stage.locator('dl')).toContainText('Stage updated');
  await expect(stage.locator('dl')).not.toContainText('Stage updatedNot recorded');
  await expect(stage).toContainText('No successful commit');
  await expect(page.getByRole('heading', { name: 'Failed' })).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('/Users/');
  await expect(page.locator('body')).not.toContainText('private source body');
});

test('durable sync lifecycle matrix is exposed through semantic DOM state', async ({ page }) => {
  const lifecycleSnapshot: any = structuredClone(snapshot);
  const base = {
    type: 'sync', cache_ref: 'cache-111111112222', repo_id: 'example/repo', registration_id: 'reg-1',
    created_at: new Date(Date.now() - 60_000).toISOString(), updated_at: new Date().toISOString(),
    work_ref: 'durable-lifecycle', cancellable: true, retryable: false, progress_retained: 0, progress_limit: 256
  };
  const staged = { stage_ref: 'stage-semantic', collection: 'issues', fetched: 4, staged: 4, committed: 0, staged_bytes: 2048, attempt: 0, retry_budget: 6 };
  lifecycleSnapshot.jobs = [
    { ...base, id: 'life-queued', status: 'queued' },
    { ...base, id: 'life-admitted', status: 'running' },
    { ...base, id: 'life-fetching', status: 'running', sync_stage: { ...staged, phase: 'fetching' } },
    { ...base, id: 'life-staged', status: 'running', sync_stage: { ...staged, phase: 'staged' } },
    { ...base, id: 'life-waiting', status: 'running', sync_stage: { ...staged, phase: 'waiting_commit' } },
    { ...base, id: 'life-retrying', status: 'running', sync_stage: { ...staged, phase: 'waiting_commit', attempt: 2, blocker_class: 'cache_busy' } },
    { ...base, id: 'life-committing', status: 'running', sync_stage: { ...staged, phase: 'committing' } },
    { ...base, id: 'life-terminal', status: 'succeeded', cancellable: false, sync_stage: { ...staged, phase: 'committed', committed: 4 } },
    { ...base, id: 'life-interrupted', status: 'interrupted', cancellable: false },
    { ...base, id: 'life-cancelled', status: 'cancelled', cancellable: false, sync_stage: { ...staged, phase: 'rejected', terminal_reason: 'cancelled' } },
    { ...base, id: 'life-exhausted', status: 'failed', cancellable: false, sync_stage: { ...staged, phase: 'rejected', attempt: 6, retry_budget: 6, terminal_reason: 'commit_retry_budget_exhausted' } },
    { ...base, id: 'life-recovered', status: 'running', sync_stage: { ...staged, phase: 'waiting_commit', attempt: 1, blocking_job_ref: 'job-prior-writer', blocking_operation: 'sync' }, progress: [{ type: 'recovered', phase: 'running', collection: 'sync' }] }
  ];
  await mockAdmin(page, lifecycleSnapshot);
  const cases = [
    ['life-queued', 'Queued for durable sync', 'Queued', 'Not Staged'],
    ['life-admitted', 'Admitted for durable sync', 'Admitted', 'Not Staged'],
    ['life-fetching', 'Fetching', 'Fetching', 'Fetching'],
    ['life-staged', 'Staged', 'Staged', 'Staged'],
    ['life-waiting', 'Waiting for cache writer', 'Waiting Commit', 'Waiting Commit'],
    ['life-retrying', 'Waiting for cache writer', 'Retrying', 'Waiting Commit'],
    ['life-committing', 'Committing', 'Committing', 'Committing'],
    ['life-terminal', 'Committed', 'Terminal', 'Committed'],
    ['life-interrupted', 'Terminal sync outcome', 'Terminal', 'Not Staged'],
    ['life-cancelled', 'Rejected', 'Terminal', 'Rejected'],
    ['life-exhausted', 'Rejected', 'Terminal', 'Rejected'],
    ['life-recovered', 'Waiting for cache writer', 'Retrying', 'Waiting Commit']
  ] as const;
  for (const [id, heading, lifecycle, raw] of cases) {
    await page.goto(`/?view=Jobs&job=${id}`);
    const panel = page.getByRole('status', { name: 'Durable sync phase' });
    await expect(panel.getByRole('heading', { name: heading })).toBeVisible();
    await expect(panel.locator('dl')).toContainText(`Lifecycle${lifecycle}`);
    await expect(panel.locator('dl')).toContainText(`Raw phase${raw}`);
  }
  await page.goto('/?view=Jobs&job=life-exhausted');
  await expect(page.getByRole('status', { name: 'Durable sync phase' })).toContainText('Commit Retry Budget Exhausted');
  await expect(page.getByRole('status', { name: 'Durable sync phase' }).locator('dl')).toContainText('Retry budget6/6');
  await page.goto('/?view=Jobs&job=life-cancelled');
  await expect(page.getByRole('status', { name: 'Durable sync phase' })).toContainText('Cancelled');
  await page.goto('/?view=Jobs&job=life-recovered');
  await expect(page.getByRole('status', { name: 'Durable sync phase' }).locator('dl')).toContainText('Blocking jobjob-prior-writer');
  await expect(page.locator('section[aria-labelledby="job-timeline-title"]')).toContainText('Running');
});

test('separate cache writers remain independently visible while both are active', async ({ page }) => {
  const concurrentSnapshot: any = structuredClone(snapshot);
  const now = new Date().toISOString();
  concurrentSnapshot.jobs = [
    { id: 'cache-a-sync', type: 'sync', cache_ref: 'cache-aaaaaaaaaaaa', repo_id: 'example/one', status: 'running', created_at: now, updated_at: now, work_ref: 'work-cache-a', cancellable: true, retryable: false, progress_retained: 0, progress_limit: 256 },
    { id: 'cache-b-sync', type: 'sync', cache_ref: 'cache-bbbbbbbbbbbb', repo_id: 'example/two', status: 'running', created_at: now, updated_at: now, work_ref: 'work-cache-b', cancellable: true, retryable: false, progress_retained: 0, progress_limit: 256 }
  ];
  await mockAdmin(page, concurrentSnapshot);
  await page.goto('/?view=Jobs');
  const first = page.getByRole('row').filter({ hasText: 'cache-a-sync' });
  const second = page.getByRole('row').filter({ hasText: 'cache-b-sync' });
  await expect(first).toContainText('cache-aaaaaaaaaaaa');
  await expect(second).toContainText('cache-bbbbbbbbbbbb');
  await expect(first.getByText('Running')).toBeVisible();
  await expect(second.getByText('Running')).toBeVisible();
});

test('same-cache waiters expose their public blocker chain and remain keyboard usable at narrow width', async ({ page }) => {
  const waitingSnapshot: any = structuredClone(snapshot);
  const now = new Date().toISOString();
  const stage = { collection: 'issues', phase: 'waiting_commit', fetched: 3, staged: 3, committed: 0, staged_bytes: 1024, retry_budget: 6, blocker_class: 'cache_busy', blocking_operation: 'sync', fetched_at: now, staged_at: now, updated_at: now };
  waitingSnapshot.jobs = [
    { id: 'waiter-first', type: 'sync', cache_ref: 'cache-shared000001', repo_id: 'example/first', status: 'running', created_at: now, updated_at: now, work_ref: 'work-first', cancellable: true, retryable: false, progress_retained: 0, progress_limit: 256, sync_stage: { ...stage, stage_ref: 'stage-first', attempt: 1, blocking_job_ref: 'writer-active' } },
    { id: 'waiter-second', type: 'sync', cache_ref: 'cache-shared000001', repo_id: 'example/second', status: 'running', created_at: now, updated_at: now, work_ref: 'work-second', cancellable: true, retryable: false, progress_retained: 0, progress_limit: 256, sync_stage: { ...stage, stage_ref: 'stage-second', attempt: 2, blocking_job_ref: 'waiter-first' } }
  ];
  await mockAdmin(page, waitingSnapshot);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/?view=Jobs');
  const second = page.getByRole('button', { name: /waiter-second/ });
  await second.focus();
  await expect(second).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/job=waiter-second/);
  const secondStage = page.getByRole('status', { name: 'Durable sync phase' });
  await expect(secondStage).toContainText('Issues · stage-second');
  await expect(secondStage.locator('dl')).toContainText('Blocking jobwaiter-first');
  expect(await page.locator('html').evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
  await page.goBack();
  await page.getByRole('button', { name: /waiter-first/ }).press('Enter');
  await expect(page.getByRole('status', { name: 'Durable sync phase' }).locator('dl')).toContainText('Blocking jobwriter-active');
});

test('retry delivery replay preserves one key and exposes restart-safe coalescing', async ({ page }) => {
  await mockAdmin(page);
  const retryKeys: string[] = [];
  await page.route('**/api/admin/v1/jobs/job-000002/retry', async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    retryKeys.push(route.request().postDataJSON().idempotency_key);
    if (retryKeys.length === 1) {
      await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: { code: 'temporarily_unavailable', message: 'Receipt delivery was interrupted.', remediation: 'Retry this confirmation.' } }) });
      return;
    }
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', action: 'retry', receipt: { receipt_id: 'receipt-retry', action: 'retry', target_job_id: 'job-000002', result_job_id: 'job-000008', outcome: 'coalesced', job_status: 'queued', replayed: true, created_at: new Date().toISOString() } }) });
  });
  await page.goto('/?view=Jobs');
  await page.getByLabel('State').selectOption('interrupted');
  await expect(page.getByText('job-000003')).toBeVisible();
  await expect(page.getByText('job-000001')).toHaveCount(0);
  await expect(page).toHaveURL(/job_state=interrupted/);
  await page.goto('/?view=Jobs&job=job-000002');
  await expect(page.getByText('Rate limit: Waiting · retry after 30s')).toBeVisible();
  await page.getByRole('button', { name: 'Retry job' }).click();
  await expect(page.getByRole('dialog')).toContainText('Equivalent active work will be coalesced');
  await page.getByRole('button', { name: 'Confirm retry' }).click();
  await expect(page.getByRole('alert')).toContainText('Receipt delivery was interrupted.');
  await expect(page.getByRole('alert')).toContainText('Retry this confirmation.');
  await page.getByRole('button', { name: 'Confirm retry' }).click();
  const retryReceipt = page.getByRole('status').filter({ hasText: 'Coalesced' });
  await expect(retryReceipt).toContainText('Coalesced');
  await expect(retryReceipt).toContainText('job-000008');
  await expect(retryReceipt).toContainText('replayed safely');
  expect(retryKeys).toHaveLength(2);
  expect(retryKeys[1]).toBe(retryKeys[0]);
});

test('a scope-resolved default job exposes only its admitted collection', async ({ page }) => {
  const selected: any = structuredClone(snapshot);
  selected.jobs = [{
    ...structuredClone(snapshot.jobs[1]), id: 'job-000009', status: 'succeeded',
    failure_class: undefined, failure_collection: undefined, failure_message: undefined,
    retryable: false, sync_health: 'healthy', sync_collections: [
      { collection: 'issues', outcome: 'success', frontier_ref: 'frontier-public-issues', records_listed: 1, committed: 1, attempt: 1, retry_budget: 4, retryable: false, last_success_at: new Date().toISOString(), updated_at: new Date().toISOString() }
    ]
  }];
  await mockAdmin(page, selected);
  await page.goto('/?view=Jobs&job=job-000009&job_state=succeeded');
  const collections = page.getByLabel('Collection sync health');
  await expect(collections.getByRole('article')).toHaveCount(1);
  await expect(collections).toContainText('Issues');
  await expect(collections).not.toContainText('Wiki');
  await expect(collections.getByRole('button', { name: 'Retry Wiki' })).toHaveCount(0);
});

test('collection health is URL-filterable and retries only the selected failed collection', async ({ page }) => {
  const collectionSnapshot: any = structuredClone(snapshot);
  const collectionNow = '2030-01-02T02:04:05.000Z';
  const collectionLastSuccessAt = '2030-01-02T01:04:05.000Z';
  const collectionRetryAt = '2030-01-02T03:04:05.000Z';
  collectionSnapshot.jobs.push({
    ...structuredClone(collectionSnapshot.jobs[1]), id: 'job-000006', status: 'running', finished_at: undefined,
    failure_class: undefined, failure_collection: undefined, failure_message: undefined, retryable: false,
    sync_health: 'partial/retrying', sync_collections: [
      { collection: 'issues', outcome: 'success', frontier_ref: 'frontier-public-issues', records_listed: 3, committed: 3, attempt: 1, retry_budget: 4, retryable: false, last_success_at: new Date().toISOString(), updated_at: new Date().toISOString() },
      { collection: 'pulls', outcome: 'success', frontier_ref: 'frontier-public-pulls', records_listed: 5, committed: 5, attempt: 1, retry_budget: 4, retryable: false, last_success_at: new Date().toISOString(), updated_at: new Date().toISOString() },
      { collection: 'wiki', outcome: 'retry_scheduled', frontier_ref: 'frontier-public-wiki', records_listed: 2, committed: 0, failed: 1, error_class: 'network_timeout', attempt: 2, retry_budget: 4, retry_after: collectionRetryAt, retryable: false, updated_at: new Date().toISOString() }
    ]
  });
  collectionSnapshot.jobs.push({
    ...structuredClone(collectionSnapshot.jobs[1]), id: 'job-000007', status: 'succeeded', failure_collection: 'wiki', retryable: true,
    sync_health: 'partial', sync_collections: [
      { collection: 'issues', outcome: 'success', frontier_ref: 'frontier-public-issues', records_listed: 3, committed: 3, attempt: 1, retry_budget: 4, retryable: false, last_success_at: new Date().toISOString(), updated_at: new Date().toISOString() },
      { collection: 'pulls', outcome: 'success', frontier_ref: 'frontier-public-pulls', records_listed: 5, committed: 5, attempt: 1, retry_budget: 4, retryable: false, last_success_at: new Date().toISOString(), updated_at: new Date().toISOString() },
      { collection: 'wiki', outcome: 'permanent_failure', frontier_ref: 'frontier-public-wiki', records_listed: 2, committed: 0, failed: 1, error_class: 'retry_budget_exhausted', attempt: 4, retry_budget: 4, retryable: true, last_success_at: collectionLastSuccessAt, updated_at: new Date().toISOString() }
    ]
  });
  await mockAdmin(page, collectionSnapshot);
  let actionBody: Record<string, unknown> = {};
  await page.route('**/api/admin/v1/jobs/job-000007/retry', async (route) => {
    actionBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', action: 'retry', receipt: { receipt_id: 'receipt-collection-retry', action: 'retry', target_job_id: 'job-000007', result_job_id: 'job-000006', outcome: 'created', job_status: 'queued', replayed: false, created_at: new Date().toISOString() } }) });
  });
  await page.clock.setFixedTime(new Date(collectionNow));
  await page.goto('/?view=Jobs');
  await page.getByLabel('Sync health').selectOption('partial/retrying');
  await page.getByLabel('Collection').selectOption('wiki');
  await expect(page).toHaveURL(/job_sync_health=partial%2Fretrying/);
  await expect(page).toHaveURL(/job_collection=wiki/);
  const retryingRow = page.getByRole('row').filter({ hasText: 'job-000006' });
  await expect(retryingRow).toBeVisible();
  await expect(retryingRow).toContainText('Sync health: Partial / Retrying');
  await expect(page.getByText('job-000002')).toHaveCount(0);
  await page.getByText('job-000006').click();
  const retryingCollections = page.getByLabel('Collection sync health');
  await expect(retryingCollections).toContainText('Issues');
  await expect(retryingCollections).toContainText('Pulls');
  await expect(retryingCollections).toContainText('Wiki');
  await expect(retryingCollections).toContainText('Network Timeout');
  await expect(retryingCollections).toContainText('attempt 2/4');
  await expect(retryingCollections).toContainText(`retry ${new Date(collectionRetryAt).toLocaleString()}`);
  await expect(retryingCollections.getByRole('button', { name: 'Retry Wiki' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Back to retained jobs' }).click();
  await page.getByLabel('Sync health').selectOption('partial');
  await expect(page.getByText('job-000007')).toBeVisible();
  await expect(page.getByText('job-000001')).toHaveCount(0);
  await page.getByText('job-000007').click();
  await expect(page.getByRole('heading', { name: 'Succeeded' })).toBeVisible();
  await expect(page.getByText('Sync health: Partial')).toBeVisible();
  const collections = page.getByLabel('Collection sync health');
  await expect(collections).toContainText('Issues');
  await expect(collections).toContainText('Pulls');
  await expect(collections).toContainText('Wiki');
  await expect(collections).toContainText('Retry Budget Exhausted');
  await expect(collections).toContainText('attempt 4/4');
  const lastSuccess = collections.locator('article').filter({ hasText: 'Wiki' }).locator('time');
  await expect(lastSuccess).toHaveText('1 hour ago');
  await expect(lastSuccess).toHaveAttribute('datetime', collectionLastSuccessAt);
  await expect(lastSuccess).toHaveAttribute('title', new Date(collectionLastSuccessAt).toLocaleString());
  await expect(lastSuccess).toHaveAttribute('aria-label', /Last successful refresh 1 hour ago; exact time/);
  await collections.getByRole('button', { name: 'Retry Wiki' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('heading', { name: 'Retry Wiki only?' })).toBeVisible();
  await expect(dialog).toContainText('Successful collection results remain committed');
  await dialog.getByRole('button', { name: 'Retry Wiki', exact: true }).click();
  expect(actionBody).toMatchObject({ collection: 'wiki' });
  expect(String(actionBody.idempotency_key)).toMatch(/^admin-retry-wiki-/);
  await expect(page.getByRole('status').filter({ hasText: 'receipt-collection-retry' })).toContainText('job-000006');
});

test('failed jobs are discoverable and expose exact inspect and remediation commands', async ({ page }) => {
  await mockAdmin(page);
  await page.goto('/?view=Jobs');
  await expect(page.getByText('Failed').first()).toBeVisible();
  await expect(page.getByText('1').first()).toBeVisible();
  await page.getByRole('button', { name: 'Show failed' }).click();
  await expect(page).toHaveURL(/job_state=failed/);
  const failedRow = page.getByRole('row').filter({ hasText: 'job-000002' });
  await expect(failedRow).toContainText('Provider Unavailable');
  await expect(failedRow).toContainText('Issues · Review Issues and retry');
  await expect(failedRow).toContainText('View details');
  await failedRow.getByRole('button', { name: /View details/ }).click();
  await expect(page.getByText('Provider Unavailable · Issues')).toBeVisible();
  await expect(page.getByText('gitcode-mcp service job job-000002 --format json')).toBeVisible();
  await expect(page.getByText('gitcode-mcp service maintenance --format json')).toBeVisible();
});

test('active retry backoff is explicit and blocks whole and collection retry', async ({ page }) => {
  const backoffSnapshot: any = structuredClone(snapshot);
  const now = '2030-01-02T02:04:05.000Z';
  const retryAt = '2030-01-02T03:04:05.000Z';
  const failed = backoffSnapshot.jobs.find((job: any) => job.id === 'job-000002');
  failed.retryable = false;
  failed.retry_after = retryAt;
  failed.action_reason = `Automatic retry is scheduled for ${retryAt}; equivalent active work remains coalesced.`;
  failed.sync_collections[0].retryable = false;
  failed.sync_collections[0].retry_after = retryAt;
  await mockAdmin(page, backoffSnapshot);
  await page.clock.setFixedTime(new Date(now));
  await page.goto('/?view=Jobs');

  const failedRow = page.getByRole('row').filter({ hasText: 'job-000002' });
  await expect(failedRow).toContainText('Wait for scheduled retry in 1 hour');
  await failedRow.getByRole('button', { name: /View details/ }).click();
  await expect(page.getByText(/Automatic retry is scheduled for .* equivalent active work remains coalesced/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Retry job' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Retry Issues' })).toHaveCount(0);
});

function maintenanceNavigationSnapshot(): any {
  const state: any = structuredClone(snapshot);
  const secondRepo = structuredClone(state.caches[0].repositories[0]);
  Object.assign(secondRepo, { repo_id: 'example/other', display_name: 'Other repository' });
  state.caches[0].repositories.push(secondRepo);
  const secondRegistration = structuredClone(state.maintenance[0]);
  Object.assign(secondRegistration, { registration_id: 'reg-other', repo_id: 'example/other' });
  secondRegistration.policy.profile = 'other-profile';
  state.maintenance.push(secondRegistration);
  const otherCache = structuredClone(snapshot.caches[0]);
  otherCache.cache_ref = 'cache-other';
  otherCache.repositories[0].display_name = 'Other cache repository';
  state.caches.push(otherCache);
  const otherCacheRegistration = structuredClone(snapshot.maintenance[0]);
  Object.assign(otherCacheRegistration, { registration_id: 'reg-other-cache', cache_ref: 'cache-other' });
  otherCacheRegistration.policy.profile = 'other-cache-profile';
  state.maintenance.push(otherCacheRegistration);
  return state;
}

for (const entry of ['repository-list', 'repository-deep-link', 'maintenance-deep-link', 'same-repository-other-cache', 'unenrolled-repository']) {
  test(`maintenance target identity matches the submitted intent after ${entry} navigation`, async ({ page }) => {
    const state = maintenanceNavigationSnapshot();
    const expected = entry === 'same-repository-other-cache'
      ? { cache_ref: 'cache-other', repo_id: 'example/repo', profile: 'other-cache-profile' }
      : { cache_ref: 'cache-111111112222', repo_id: 'example/other', profile: entry === 'unenrolled-repository' ? '' : 'other-profile' };
    if (entry === 'unenrolled-repository') state.maintenance = state.maintenance.filter((item: any) => item.repo_id !== 'example/other');
    await mockAdmin(page, state);
    let plannedBody: Record<string, unknown> | undefined;
    await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
      plannedBody = route.request().postDataJSON();
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
        schema_version: 'gitcode-mcp.maintenance-plan.v1', plan_id: 'maintenance-plan-selected-target', status: 'blocked',
        repo_id: expected.repo_id, cache: { cache_ref: expected.cache_ref }, actions: [], blockers: ['Fixture inspection only.']
      } }) });
    });
    if (entry === 'repository-list') {
      await page.goto('/?view=Caches');
      await page.getByRole('button', { name: /Other repository/ }).click();
    } else if (entry === 'maintenance-deep-link') {
      await page.goto('/?view=Maintenance&registration=reg-other');
    } else {
      await page.goto(`/?view=Caches&cache=${expected.cache_ref}&repo=${encodeURIComponent(expected.repo_id)}`);
    }
    await page.getByRole('button', { name: 'Maintenance', exact: true }).click();
    await expect(page.getByLabel('Managed target')).toHaveValue(`${expected.cache_ref}\u0000${expected.repo_id}`);
    await page.reload();
    await expect(page.getByLabel('Managed target')).toHaveValue(`${expected.cache_ref}\u0000${expected.repo_id}`);
    await page.getByRole('button', { name: 'Render plan', exact: true }).click();
    await expect.poll(() => plannedBody).toMatchObject(expected);
  });
}

test('maintenance target history restores identity and invalidates the previous plan', async ({ page }) => {
  await mockAdmin(page, maintenanceNavigationSnapshot());
  let plannedBody: Record<string, unknown> | undefined;
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    plannedBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      plan_id: 'maintenance-plan-history', status: 'blocked', actions: [], blockers: [], repo_id: plannedBody!.repo_id
    } }) });
  });
  await page.goto('/?view=Maintenance&registration=reg-1');
  const target = page.getByLabel('Managed target');
  await expect(target).toHaveValue('cache-111111112222\u0000example/repo');
  await target.selectOption('cache-111111112222\u0000example/other');
  await page.goBack();
  await expect(target).toHaveValue('cache-111111112222\u0000example/repo');
  await expect(page.getByLabel('RAG profile')).toHaveValue('easy-rag');
  await page.goForward();
  await expect(target).toHaveValue('cache-111111112222\u0000example/other');
  await page.getByRole('button', { name: 'Render plan', exact: true }).click();
  await expect.poll(() => plannedBody).toMatchObject({ cache_ref: 'cache-111111112222', repo_id: 'example/other', profile: 'other-profile' });
  await expect(page.getByText('maintenance-plan-history')).toBeVisible();
  await page.goBack();
  await expect(target).toHaveValue('cache-111111112222\u0000example/repo');
  await expect(page.getByText('maintenance-plan-history')).toHaveCount(0);
});

for (const action of ['Disable', 'Reconcile now']) {
  test(`maintenance target history cancels a pending ${action} confirmation`, async ({ page }) => {
    await mockAdmin(page, maintenanceNavigationSnapshot());
    const writes: string[] = [];
    await page.route('**/api/admin/v1/maintenance/*/disable', async (route) => { writes.push(route.request().url()); await route.abort(); });
    await page.route('**/api/admin/v1/maintenance/*/reconcile', async (route) => { writes.push(route.request().url()); await route.abort(); });
    await page.goto('/?view=Maintenance&registration=reg-1');
    await page.getByLabel('Managed target').selectOption('cache-111111112222\u0000example/other');
    await page.getByRole('button', { name: action, exact: true }).click();
    await expect(page.getByRole('dialog')).toContainText('example/other');
    await page.goBack();
    await expect(page.getByLabel('Managed target')).toHaveValue('cache-111111112222\u0000example/repo');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await page.goForward();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect(writes).toEqual([]);
  });
}

for (const explicitRegistration of [true, false]) {
  test(`maintenance registration replacement cancels confirmation with explicit registration ${explicitRegistration}`, async ({ page }) => {
    const state = maintenanceNavigationSnapshot();
    let emitSnapshotChanged!: () => void;
    const snapshotChanged = new Promise<void>((resolve) => { emitSnapshotChanged = resolve; });
    await mockAdmin(page, state, snapshotChanged);
    const writes: string[] = [];
    await page.route('**/api/admin/v1/maintenance/*/disable', async (route) => { writes.push(route.request().url()); await route.abort(); });
    await page.goto(explicitRegistration ? '/?view=Maintenance&registration=reg-1' : '/?view=Maintenance');
    await page.getByRole('button', { name: 'Disable', exact: true }).click();
    await expect(page.getByRole('dialog')).toContainText('reg-1');
    state.maintenance[0].registration_id = 'reg-replacement';
    const refreshed = page.waitForResponse('**/api/admin/v1/snapshot');
    emitSnapshotChanged();
    await refreshed;
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect(writes).toEqual([]);
    if (explicitRegistration) {
      await expect(page.getByText('Selected maintenance target is unavailable.')).toBeVisible();
      await expect(page.getByRole('button', { name: 'Disable', exact: true })).toBeDisabled();
      await expect(page.getByRole('button', { name: 'Reconcile now', exact: true })).toBeDisabled();
      await page.getByLabel('Managed target').selectOption('cache-111111112222\u0000example/other');
      await expect(page.getByRole('button', { name: 'Disable', exact: true })).toBeEnabled();
    }
  });
}

for (const outcome of ['success', 'failure']) {
  test(`maintenance ignores a late control ${outcome} after history changes target`, async ({ page }) => {
    await mockAdmin(page, maintenanceNavigationSnapshot());
    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    const requests: string[] = [];
    await page.route('**/api/admin/v1/maintenance/*/reconcile', async (route) => {
      requests.push(route.request().url());
      await gate;
      await route.fulfill({ status: outcome === 'success' ? 200 : 422, contentType: 'application/json', body: JSON.stringify(outcome === 'success'
        ? { api_version: '1', result: { outcome: 'reconciled', receipt_id: 'obsolete-control-receipt' } }
        : { error: { code: 'stale_registration', message: 'Obsolete control failure.' } }) });
    });
    await page.goto('/?view=Maintenance&registration=reg-1');
    await page.getByLabel('Managed target').selectOption('cache-111111112222\u0000example/other');
    await page.getByRole('button', { name: 'Reconcile now', exact: true }).click();
    const submitted = page.waitForRequest('**/api/admin/v1/maintenance/*/reconcile');
    await page.getByRole('button', { name: 'Confirm action', exact: true }).click();
    await submitted;
    await page.goBack();
    await expect(page.getByLabel('Managed target')).toHaveValue('cache-111111112222\u0000example/repo');
    const response = page.waitForResponse('**/api/admin/v1/maintenance/*/reconcile');
    release();
    await response;
    await expect(page.getByRole('button', { name: 'Render plan', exact: true })).toBeEnabled();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page.getByText(/obsolete-control-receipt|Obsolete control failure/)).toHaveCount(0);
    expect(requests).toEqual(['http://127.0.0.1:4173/api/admin/v1/maintenance/reg-other/reconcile']);
  });
}

for (const missing of ['repository', 'cache', 'registration', 'removed-repository']) {
  test(`maintenance preserves a missing explicit ${missing} instead of retargeting`, async ({ page }) => {
    const state = maintenanceNavigationSnapshot();
    await mockAdmin(page, state);
    const requests: unknown[] = [];
    await page.route('**/api/admin/v1/maintenance/plan', async (route) => { requests.push(route.request().postDataJSON()); await route.abort(); });
    const key = missing === 'cache' ? 'cache-missing\u0000example/repo' : missing === 'registration' ? '' : `cache-111111112222\u0000example/${missing === 'removed-repository' ? 'other' : 'missing'}`;
    await page.goto(missing === 'registration' ? '/?view=Maintenance&registration=reg-missing' : `/?view=Maintenance&cache=${key.split('\u0000')[0]}&repo=${encodeURIComponent(key.split('\u0000')[1])}`);
    if (missing === 'removed-repository') {
      await expect(page.getByLabel('Managed target')).toHaveValue(key);
      state.caches[0].repositories = state.caches[0].repositories.filter((repo: any) => repo.repo_id !== 'example/other');
      state.maintenance = state.maintenance.filter((item: any) => item.registration_id !== 'reg-other');
      const refreshed = page.waitForResponse('**/api/admin/v1/snapshot');
      await page.getByRole('button', { name: 'Refresh snapshot', exact: true }).first().click();
      await refreshed;
    }
    await expect(page.getByLabel('Managed target')).toHaveValue(key);
    await expect(page.getByText('Selected maintenance target is unavailable.')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Render plan', exact: true })).toBeDisabled();
    expect(requests).toEqual([]);
    await page.getByLabel('Managed target').selectOption('cache-111111112222\u0000example/repo');
    await expect(page.getByRole('button', { name: 'Render plan', exact: true })).toBeEnabled();
    await expect(page.getByText('Selected maintenance target is unavailable.')).toHaveCount(0);
  });
}

test('maintenance same-target refresh preserves unsaved policy edits', async ({ page }) => {
  await mockAdmin(page, maintenanceNavigationSnapshot());
  let plannedBody: Record<string, unknown> | undefined;
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    plannedBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      plan_id: 'maintenance-plan-edited', status: 'blocked', actions: [], blockers: []
    } }) });
  });
  await page.goto('/?view=Maintenance&registration=reg-other');
  await page.getByLabel('RAG profile').fill('draft-profile');
  await page.getByLabel('Head pages').fill('7');
  await page.getByRole('button', { name: 'Overview', exact: true }).click();
  const refreshed = page.waitForResponse('**/api/admin/v1/snapshot');
  await page.getByRole('button', { name: 'Refresh snapshot', exact: true }).first().click();
  await refreshed;
  await page.getByRole('button', { name: 'Maintenance', exact: true }).click();
  await expect(page.getByLabel('Managed target')).toHaveValue('cache-111111112222\u0000example/other');
  await expect(page.getByLabel('RAG profile')).toHaveValue('draft-profile');
  await expect(page.getByLabel('Head pages')).toHaveValue('7');
  await page.getByRole('button', { name: 'Render plan', exact: true }).click();
  await expect.poll(() => plannedBody).toMatchObject({ cache_ref: 'cache-111111112222', repo_id: 'example/other', profile: 'draft-profile', head_max_pages: 7 });
});

for (const outcome of ['success', 'failure']) {
  for (const change of ['target', 'policy']) {
    test(`maintenance ignores a late ${outcome} after ${change} changes`, async ({ page }) => {
      await mockAdmin(page, maintenanceNavigationSnapshot());
      let release!: () => void;
      const gate = new Promise<void>((resolve) => { release = resolve; });
      await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
        await gate;
        await route.fulfill({ status: outcome === 'failure' ? 422 : 200, contentType: 'application/json', body: JSON.stringify(outcome === 'failure'
          ? { error: { code: 'invalid_policy', message: 'Obsolete target error.' } }
          : { api_version: '1', result: { plan_id: 'maintenance-plan-obsolete', status: 'blocked', actions: [], blockers: [] } }) });
      });
      await page.goto('/?view=Maintenance');
      const submitted = page.waitForRequest('**/api/admin/v1/maintenance/plan');
      await page.getByRole('button', { name: 'Render plan', exact: true }).click();
      await submitted;
      if (change === 'target') await page.getByLabel('Managed target').selectOption('cache-111111112222\u0000example/other');
      else await page.getByLabel('RAG profile').fill('edited-while-planning');
      release();
      await expect(page.getByRole('button', { name: 'Render plan', exact: true })).toBeEnabled();
      await expect(page.getByText('maintenance-plan-obsolete')).toHaveCount(0);
      await expect(page.getByText('Obsolete target error.')).toHaveCount(0);
      await expect(page.getByLabel('RAG profile')).toHaveValue(change === 'target' ? 'other-profile' : 'edited-while-planning');
    });
  }
}

test('maintenance scope validation identifies collections and omits an unavailable CLI handoff', async ({ page }) => {
  await mockAdmin(page);
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    await route.fulfill({ status: 422, contentType: 'application/json', body: JSON.stringify({ error: {
      code: 'invalid_policy',
      field: 'collections',
      message: 'The selected collections are incompatible with the repository binding.',
      remediation: 'Remove collections outside the configured repository scopes, or update the binding scopes and render a new plan.',
      blockers: ['The selected collections require the wiki repository scope.']
    } }) });
  });
  await page.goto('/?view=Maintenance');
  await page.getByRole('button', { name: 'Render plan' }).click();
  const alert = page.getByRole('alert');
  await expect(alert).toContainText('Maintenance control failed · Collections');
  await expect(alert).toContainText('The selected collections require the wiki repository scope.');
  await expect(alert.locator('code')).toHaveCount(0);
});

test('unknown maintenance planning failure gives truthful remediation without a phantom handoff', async ({ page }) => {
  await mockAdmin(page);
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    await route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ error: {
      code: 'invalid_request',
      message: 'The requested policy cannot be planned safely.',
      remediation: 'Review the selected repository and policy fields, then render a new plan.'
    } }) });
  });
  await page.goto('/?view=Maintenance');
  await page.getByRole('button', { name: 'Render plan' }).click();
  const alert = page.getByRole('alert');
  await expect(alert).toContainText('Review the selected repository and policy fields, then render a new plan.');
  await expect(alert).not.toContainText('handoff');
  await expect(alert.locator('code')).toHaveCount(0);
});

test('existing maintenance comment collections round-trip into a valid plan request', async ({ page }) => {
  const allCollections = ['issues', 'issue-comments', 'wiki', 'pulls', 'pr-comments'];
  const registered: any = structuredClone(snapshot);
  registered.maintenance[0].policy.collections = allCollections;
  await mockAdmin(page, registered);
  let plannedBody: Record<string, unknown> = {};
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    plannedBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      schema_version: 'gitcode-mcp.maintenance-plan.v1', plan_id: 'maintenance-plan-all-collections', configuration_hash: 'sha256:cfg', status: 'confirmation_required', repo_id: 'example/repo',
      cache: { cache_ref: 'cache-111111112222', path_fingerprint: 'sha256:public', location_kind: 'managed', schema_version: 17, scopes: ['issues', 'wiki'] },
      provider: { embedding_smoke_status: 'skipped' }, policy: { sync_enabled: true }, actions: [], blockers: [], next_action: 'confirm'
    } }) });
  });

  await page.goto('/?view=Maintenance');
  const collections = page.getByRole('group', { name: 'Collections' });
  for (const name of ['Issues', 'Issue Comments', 'Wiki', 'Pulls', 'Pr Comments']) {
    await expect(collections.getByRole('checkbox', { name, exact: true })).toBeChecked();
  }
  await page.getByRole('button', { name: 'Render plan' }).click();
  expect(plannedBody.collections).toEqual(allCollections);
  expect((plannedBody.collections as string[]).some((value) => value.includes('_'))).toBe(false);
  await expect(page.getByText('maintenance-plan-all-collections')).toBeVisible();
});

test('live provider executable mismatch gives configuration guidance, not installation', async ({ page }) => {
  await mockAdmin(page);
  const blocker = 'embedding provider endpoint is running, but its configured executable is unavailable to the service';
  const handoff = 'configure rag.providers.<provider>.executable with an absolute executable path visible to the service, then repair/restart the service';
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      schema_version: 'gitcode-mcp.maintenance-plan.v1', plan_id: 'maintenance-plan-executable-mismatch', status: 'blocked', repo_id: 'example/repo',
      provider: { installed: false, running: true, model_available: true, embedding_smoke_status: 'skipped' },
      actions: [{ id: 'configure-provider-executable', class: 'inspect', status: 'blocked', summary: 'configure the provider executable for the service environment', handoff }],
      blockers: [blocker], next_action: blocker
    } }) });
  });
  await page.goto('/?view=Maintenance');
  await page.getByRole('button', { name: 'Render plan', exact: true }).click();
  await expect(page.getByText('maintenance-plan-executable-mismatch')).toBeVisible();
  await expect(page.getByText('configure the provider executable for the service environment', { exact: true })).toBeVisible();
  await expect(page.getByText(handoff, { exact: true })).toBeVisible();
  await expect(page.getByText('embedding provider is not installed', { exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Confirm & apply', exact: true })).toBeDisabled();
});

test('maintenance plan/apply renders every effect and safely retries one confirmed intent', async ({ page }) => {
  await mockAdmin(page);
  let plannedBody: Record<string, unknown> = {};
  const applyKeys: string[] = [];
  await page.route('**/api/admin/v1/maintenance/plan', async (route) => {
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    plannedBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      schema_version: 'gitcode-mcp.maintenance-plan.v1', plan_id: 'maintenance-plan-safe', configuration_hash: 'sha256:cfg', status: 'confirmation_required', repo_id: 'example/repo',
      cache: { cache_ref: 'cache-111111112222', path_fingerprint: 'sha256:public', location_kind: 'managed', schema_version: 17, scopes: ['issues', 'wiki'] },
      provider: { profile: 'easy-rag', provider: 'ollama', provider_type: 'local', model: 'nomic-embed-text', data_boundary: 'local_network', installed: true, running: true, model_available: true, embedding_smoke_status: 'ready' },
      policy: { sync_enabled: true, sync_mode: 'head-and-backfill', rag_enabled: true }, blockers: [], next_action: 'apply the plan with an idempotency key',
      actions: [
        { id: 'validate-cache', class: 'inspect', status: 'complete', summary: 'validate cache identity, schema, and repository binding' },
        { id: 'enroll-cache', class: 'local_config_write', status: 'required', summary: 'enroll the validated cache and maintenance policy', confirmation_required: true },
        { id: 'enqueue-initial-maintenance', class: 'job_enqueue', status: 'required', summary: 'coalesce initial maintenance work', confirmation_required: true }
      ]
    } }) });
  });
  await page.route('**/api/admin/v1/maintenance/apply', async (route) => {
    const body = route.request().postDataJSON();
    applyKeys.push(body.idempotency_key);
    expect(body.plan_id).toBe('maintenance-plan-safe');
    if (applyKeys.length === 1) {
      await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: { code: 'temporarily_unavailable', message: 'Receipt delivery was interrupted.', remediation: 'Retry this confirmation.' } }) });
      return;
    }
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { status: 'enabled', plan_id: 'maintenance-plan-safe', repo_id: 'example/repo', jobs_started: ['job-000004'], audit_receipt: 'audit-1' } }) });
  });
  await page.goto('/?view=Maintenance');
  await expect(page.getByRole('heading', { name: 'Maintenance policy' })).toBeVisible();
  await page.getByLabel('RAG mode').selectOption('maintain');
  await page.getByRole('button', { name: 'Render plan' }).click();
  expect(plannedBody.cache_ref).toBe('cache-111111112222');
  expect(plannedBody).not.toHaveProperty('cache_path');
  await expect(page.getByText('enroll the validated cache and maintenance policy')).toBeVisible();
  if (qaOutput) {
    await mkdir(qaOutput, { recursive: true });
    await page.setViewportSize({ width: 1487, height: 1058 });
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({ path: path.join(qaOutput, 'maintenance-plan-viewport.png') });
    await page.screenshot({ path: path.join(qaOutput, 'maintenance-plan.png'), fullPage: true });
    if (qaReference) {
      const reference = (await readFile(qaReference)).toString('base64');
      const implementation = (await readFile(path.join(qaOutput, 'maintenance-plan-viewport.png'))).toString('base64');
      const comparePage = await page.context().newPage();
      await comparePage.setViewportSize({ width: 2974, height: 1058 });
      await comparePage.setContent(`<!doctype html><style>html,body{margin:0;background:#111}main{display:flex;width:2974px;height:1058px}figure{position:relative;margin:0;width:1487px;height:1058px;overflow:hidden;background:#f7f6f2}img{display:block;width:1487px;height:1058px;object-fit:cover;object-position:top}figcaption{position:absolute;top:12px;left:12px;padding:7px 10px;border-radius:5px;background:rgba(20,25,24,.86);color:#fff;font:600 13px system-ui}</style><main><figure><img src="data:image/png;base64,${reference}"><figcaption>Selected direction</figcaption></figure><figure><img src="data:image/png;base64,${implementation}"><figcaption>Maintenance plan</figcaption></figure></main>`);
      await comparePage.screenshot({ path: path.join(qaOutput, 'maintenance-plan-comparison.png'), fullPage: true });
      await comparePage.close();
    }
  }
  await page.getByRole('button', { name: 'Confirm & apply' }).first().click();
  await expect(page.getByRole('dialog')).toContainText('Apply this maintenance plan?');
  await page.getByRole('button', { name: 'Confirm action' }).click();
  await expect(page.getByRole('alert')).toContainText('Receipt delivery was interrupted.');
  await expect(page.getByRole('alert')).toContainText('Retry this confirmation.');
  await page.getByRole('button', { name: 'Confirm action' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'audit-1' })).toContainText('audit-1');
  expect(applyKeys).toHaveLength(2);
  expect(applyKeys[1]).toBe(applyKeys[0]);
});

test('binding control defaults API in the plan and stale apply stays non-mutating', async ({ page }) => {
  await mockAdmin(page);
  let planBody: Record<string, unknown> = {};
  await page.route('**/api/admin/v1/bindings/plan', async (route) => {
    planBody = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: {
      schema_version: 'gitcode-mcp.binding-plan.v1', plan_id: 'binding-plan-safe', status: 'ready', cache_ref: 'cache-111111112222', repo_id: 'example/repo', action: 'no_op', blockers: [],
      binding: { repo_id: 'example/repo', owner: 'example', name: 'repo', api_base_url: 'https://api.gitcode.com/api/v5', scopes: ['issues', 'wiki'], aliases: [], display_name: 'Example repository' },
      effects: [{ id: 'validate-binding', class: 'inspect', status: 'complete', summary: 'validate repository identity, API route, scopes, and aliases' }, { id: 'write-binding', class: 'cache_write', status: 'complete', summary: 'binding already matches the requested intent' }, { id: 'gitcode-network', class: 'network_read', status: 'not_performed', summary: 'no GitCode request is performed while planning or applying the binding' }]
    } }) });
  });
  let applyCalls = 0;
  await page.route('**/api/admin/v1/bindings/apply', async (route) => {
    applyCalls++;
    await route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: { code: 'stale_plan', message: 'The reviewed binding plan no longer matches current cache state.', remediation: 'Render and confirm a new binding plan.' } }) });
  });
  await page.goto('/?view=Maintenance');
  await page.getByRole('button', { name: /example\/repo/ }).last().click();
  await page.getByRole('button', { name: 'Render binding plan' }).click();
  expect(planBody.api_base_url).toBe('');
  expect(planBody).not.toHaveProperty('cache_path');
  await expect(page.getByText('https://api.gitcode.com/api/v5')).toBeVisible();
  await expect(page.getByText('zero GitCode requests')).toBeVisible();
  await page.getByRole('button', { name: 'Confirm & apply' }).last().click();
  await page.getByRole('button', { name: 'Confirm action' }).click();
  await expect(page.getByRole('alert')).toContainText('Render and confirm a new binding plan.');
  expect(applyCalls).toBe(1);
});

test('Search Lab selects open issues by exact metadata and pages the filtered cohort', async ({ page }) => {
  await mockAdmin(page);
  const requests: Record<string, unknown>[] = [];
  await page.route('**/api/admin/v1/search/compare', async (route) => {
    const body = route.request().postDataJSON(); requests.push(body);
    const filters = { status: body.status, labels: body.labels, labels_match: body.labels_match, title_contains: body.title_contains, scope: 'cached_sources', label_evidence: 'positive_membership_only_unknown_excluded' };
    const result = { id: `ISSUE-${body.offset + 1}`, path: 'issues/example.md', title: 'Bootstrap issue', kind: 'issue', status: 'open', provenance: 'live', snippet: 'Metadata match', rank: body.offset + 1, match: { exact_match: false, fusion_score: 0 }, citations: [] };
    const read = { state: 'matches', scope: 'selected_repository_cache', remote_coverage: 'unknown' };
    const run = { requested_mode: 'full_text', effective_mode: 'full_text', rag_state: 'not_requested', results: [result], coverage: {}, repair: { state: 'not_needed' }, filters, limit: body.limit, offset: body.offset, has_more: !body.offset, next_offset: body.offset ? undefined : 1, page_scope: 'cached_matches', cache_read: read };
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.admin-search-comparison.v1', repo_id: body.repo_id, cache_ref: body.cache_ref, query: '', full_text: run, hybrid: { ...run, requested_mode: 'hybrid' } } }) });
  });
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=search');
  await page.getByLabel('Issue status').selectOption('open');
  await page.getByLabel('Labels (one exact name per line)').fill('bug\narea, 中文');
  await page.getByLabel('Title contains (case-sensitive)').fill('Bootstrap');
  await page.getByLabel('Limit', { exact: true }).fill('1');
  await page.getByRole('button', { name: 'Compare modes' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Applied metadata:' })).toContainText('positive_membership_only_unknown_excluded');
  await expect(page.getByRole('article', { name: 'Full text results' })).toContainText('More cached matches');
  expect(requests[0]).toMatchObject({ query: '', status: 'open', labels: ['bug', 'area, 中文'], labels_match: 'all', title_contains: 'Bootstrap', limit: 1, offset: 0 });
  await page.getByRole('button', { name: 'Next results', exact: true }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Applied metadata:' })).toContainText('Offset 1');
  expect(requests[1]).toMatchObject({ labels: ['bug', 'area, 中文'], offset: 1 });
  await expect(page.getByRole('article', { name: 'Full text results' })).toContainText('No further cached matches');
  await expect(page.getByRole('article', { name: 'Hybrid requested results' })).toContainText('Bootstrap issue');
  // The other column is full, but its explicit terminal flag forbids a next request.
  await expect(page.getByRole('button', { name: 'Next results', exact: true })).toBeDisabled();
  await page.getByLabel('Title contains (case-sensitive)').fill('Other');
  await expect(page.getByRole('status').filter({ hasText: 'Applied metadata:' })).toHaveCount(0);
});

test('Search Lab distinguishes an exhausted lexical page from the hybrid candidate window', async ({ page }) => {
  await mockAdmin(page);
  const offsets: number[] = [];
  await page.route('**/api/admin/v1/search/compare', async (route) => {
    const { offset } = route.request().postDataJSON(); offsets.push(offset);
    const read = { state: 'matches', scope: 'selected_repository_cache', remote_coverage: 'unknown' };
    const hit = { id: 'ISSUE-3', path: 'issues/3.md', title: 'Cached fixture', kind: 'issue', provenance: 'fixture', snippet: 'Matched text', rank: offset + 1, citations: [], match: { fusion_score: 1 } };
    const run = { requested_mode: 'full_text', effective_mode: 'full_text', rag_state: 'not_requested', results: [hit], coverage: {}, repair: { state: 'not_needed' }, limit: 1, offset, has_more: false, page_scope: 'cached_matches', cache_read: read };
    const full = offset ? { ...run, results: [], cache_read: { ...read, state: 'page_exhausted' } } : run;
    const hybrid = { ...run, requested_mode: 'hybrid', effective_mode: 'hybrid', rag_state: 'partial', page_scope: 'hybrid_candidate_window', has_more: !offset, next_offset: offset ? undefined : 1, coverage: { embedded_chunks: 2, eligible_chunks: 3, missing_chunks: 1, stale_chunks: 0 } };
    await route.fulfill({ json: { api_version: '1', result: { full_text: full, hybrid } } });
  });
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=search&q=needle&limit=1');
  await page.getByRole('button', { name: 'Compare modes' }).click();
  const full = page.getByRole('article', { name: 'Full text results' });
  const hybrid = page.getByRole('article', { name: 'Hybrid requested results' });
  await expect(full).toContainText('No further cached matches');
  await expect(hybrid).toContainText('More results in the hybrid candidate window');
  await expect(hybrid).toContainText('RAG partial');
  await expect(page.getByText('RAG chunk coverage')).toBeVisible();
  await expect(page.getByText('Remote coverage: unknown.', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Next results' }).click();
  await expect(full).toContainText('No results at this offset');
  await expect(hybrid).toContainText('End of the hybrid candidate window');
  await expect(page.getByRole('button', { name: 'Next results' })).toBeDisabled();
  expect(offsets).toEqual([0, 1]);
});

test('Search Lab distinguishes empty local cache, no match, and unknown continuation', async ({ page }) => {
  await mockAdmin(page);
  let state: string | undefined = 'cache_empty';
  await page.route('**/api/admin/v1/search/compare', async (route) => {
    const run = {
      requested_mode: 'full_text', effective_mode: 'full_text', rag_state: 'not_requested', results: [],
      coverage: {}, repair: { state: 'not_needed' }, limit: 8, offset: 0,
      ...(state ? { has_more: false, page_scope: 'cached_matches', cache_read: { state, scope: 'selected_repository_cache', remote_coverage: 'unknown' } } : {})
    };
    await route.fulfill({ json: { api_version: '1', result: { full_text: run, hybrid: run } } });
  });
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=search&q=needle');
  const full = page.getByRole('article', { name: 'Full text results' });
  const compare = page.getByRole('button', { name: 'Compare modes' });
  await compare.click();
  await expect(full).toContainText('Repository cache is empty');
  await expect(page.getByText('Remote coverage: unknown.', { exact: true })).toBeVisible();
  state = 'no_cached_matches';
  await compare.click();
  await expect(full).toContainText('No cached matches');
  state = undefined;
  await compare.click();
  await expect(full).toContainText('The daemon did not report a cache read outcome.');
  await expect(full).toContainText('Continuation unavailable');
  await expect(page.getByRole('button', { name: 'Next results' })).toBeDisabled();
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('Search Lab explains an unavailable capability without submitting a query', async ({ page }) => {
  const view = structuredClone(snapshot);
  view.capabilities = view.capabilities.map((cap) => cap.id === 'admin_search_compare' ? { ...cap, ui_enabled: false } : cap);
  await mockAdmin(page, view);
  const requests: string[] = [];
  page.on('request', (request) => { if (request.url().includes('/search/compare')) requests.push(request.url()); });
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=search&q=needle');
  await expect(page.getByRole('status').filter({ hasText: 'Search comparison is not available' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Compare modes' })).toBeDisabled();
  await page.getByLabel('Experiment query').press('Enter');
  expect(requests).toEqual([]);
});

for (const transition of ['target', 'navigation', 'filters', 'page'] as const) for (const lateFailure of [false, true]) {
  test(`Search Lab fences late ${lateFailure ? 'failure' : 'success'} after ${transition} changes`, async ({ page }) => {
    const view = structuredClone(snapshot);
    const other = structuredClone(view.caches[0].repositories[0]);
    other.repo_id = 'example/other'; other.display_name = 'Other repository';
    view.caches[0].repositories.push(other);
    await mockAdmin(page, view);
    const pending: Array<() => Promise<void>> = [];
    await page.route('**/api/admin/v1/search/compare', async (route) => {
      const body = route.request().postDataJSON(), index = pending.length;
      await new Promise<void>((resolve) => pending.push(async () => {
        if (index === 0 && lateFailure) {
          await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: { code: 'provider_unavailable', message: 'Old search failed' } }) });
        } else {
          const run = { requested_mode: 'full_text', effective_mode: 'full_text', rag_state: 'not_requested', results: [], coverage: {}, repair: { state: 'not_needed' }, filters: { labels: body.labels, scope: index ? 'current_intent' : 'old_intent' }, limit: body.limit, offset: body.offset };
          await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.admin-search-comparison.v1', repo_id: body.repo_id, cache_ref: body.cache_ref, full_text: run, hybrid: run } }) });
        }
        resolve();
      }));
    });
    await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=search');
    await page.getByLabel('Labels (one exact name per line)').fill('bug');
    await page.getByRole('button', { name: 'Compare modes' }).click();
    await expect.poll(() => pending.length).toBe(1);
    if (transition === 'target' || transition === 'navigation') {
      await page.getByRole('button', { name: 'All caches', exact: true }).click();
      await page.getByRole('button', { name: transition === 'target' ? /Other repository/ : /Example repository.*records/ }).click();
      await page.getByRole('tab', { name: 'Search status' }).click();
    } else if (transition === 'filters') {
      await page.getByLabel('Labels (one exact name per line)').fill('mcp');
    } else {
      await page.evaluate(() => {
        const url = new URL(location.href); url.searchParams.set('offset', '1');
        history.pushState(null, '', url); dispatchEvent(new PopStateEvent('popstate'));
      });
      await expect(page).toHaveURL(/offset=1/);
    }
    await page.getByRole('button', { name: 'Compare modes' }).click();
    await expect.poll(() => pending.length).toBe(2);
    const oldResponse = page.waitForResponse('**/api/admin/v1/search/compare');
    await pending[0](); await (await oldResponse).finished();
    // Let the response promise and Svelte DOM update settle without a timed sleep.
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(page.getByRole('status').filter({ hasText: 'Applied metadata:' })).toHaveCount(0);
    await expect(page.getByRole('alert')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Comparing…' })).toBeDisabled();
    await pending[1]();
    await expect(page.getByRole('status').filter({ hasText: 'Applied metadata:' })).toContainText('current_intent');
    await expect(page.getByRole('button', { name: 'Compare modes' })).toBeEnabled();
  });
}

test('Search Lab explains hybrid fallback and applies one bounded repair intent', async ({ page }) => {
  await mockAdmin(page);
  let compareBody: Record<string, unknown> = {};
  await page.route('**/api/admin/v1/search/compare', async (route) => {
    compareBody = route.request().postDataJSON();
    const result = { repo_id: 'example/repo', id: 'ISSUE-77', path: 'issues/77.md', title: 'Hybrid search policy', kind: 'issue', status: 'open', provenance: 'live', snippet: 'Hybrid search falls back explicitly when the provider is down.', line_start: 10, line_end: 12, score: 0.032, rank: 1, match: { lexical_rank: 1, semantic_rank: 2, lexical_score: 4.2, semantic_score: 0.81, exact_match: false, fusion_score: 0.032 }, citations: [{ chunk_id: 'chunk-semantic-evidence', line_start: 10, line_end: 12, snippet: 'Semantic evidence with a current chunk hash.' }] };
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.admin-search-comparison.v1', cache_ref: 'cache-111111112222', repo_id: 'example/repo', query: 'daemon lifecycle', generated_at: new Date().toISOString(), full_text: { requested_mode: 'full_text', effective_mode: 'full_text', rag_state: 'not_requested', coverage: {}, repair: { state: 'not_needed' }, results: [{ ...result, match: { ...result.match, semantic_rank: 0, semantic_score: 0 }, citations: [] }] }, hybrid: { requested_mode: 'hybrid', effective_mode: 'full_text', rag_state: 'unavailable', fallback_reason: 'provider_unavailable', coverage: { eligible_chunks: 20, embedded_chunks: 17, missing_chunks: 2, stale_chunks: 1, failed_chunks: 1, ratio: .85, namespace_id: 'embns-public', content_generation: 9, covered_generation: 8 }, repair: { state: 'needed' }, results: [result] } } }) });
  });
  await page.route('**/api/admin/v1/rag/provider/smoke', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { status: 'unavailable', profile_id: 'easy-rag', provider_id: 'ollama', model: 'qwen3-embedding:0.6b', failure_class: 'unavailable', message: 'The configured embedding provider is unavailable.', handoff: 'gitcode-mcp rag setup --yes' } }) }));
  await page.route('**/api/admin/v1/rag/repair/plan', (route) => route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { schema_version: 'gitcode-mcp.admin-rag-repair-plan.v1', plan_id: 'rag-repair-plan-safe', status: 'ready', cache_ref: 'cache-111111112222', repo_id: 'example/repo', profile: 'easy-rag', max_chunks: 64, provider: { status: 'ready', provider_id: 'ollama', model: 'qwen3-embedding:0.6b' }, namespace_id: 'embns-public', coverage: { eligible_chunks: 20, embedded_chunks: 17, missing_chunks: 2, stale_chunks: 1, failed_chunks: 1 }, effects: [{ id: 'inspect', class: 'inspect', status: 'complete', summary: 'inspect current chunk hashes, namespace, and generation coverage' }, { id: 'enqueue', class: 'job_enqueue', status: 'required', summary: 'enqueue at most 64 missing or stale chunks', confirmation_required: true }, { id: 'embed', class: 'provider_request', status: 'required', summary: 'send only the selected bounded cached-text slice to the configured embedding provider', data_boundary: 'configured_embedding_provider', confirmation_required: true }, { id: 'gitcode', class: 'network_read', status: 'not_performed', summary: 'no GitCode request is performed' }] } }) }));
  const repairKeys: string[] = [];
  await page.route('**/api/admin/v1/rag/repair/apply', async (route) => {
    const body = route.request().postDataJSON(); repairKeys.push(body.idempotency_key);
    expect(body.max_chunks).toBe(64); expect(body).not.toHaveProperty('cache_path');
    if (repairKeys.length === 1) return route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: { message: 'Receipt delivery was interrupted.', remediation: 'Retry this confirmation.' } }) });
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ api_version: '1', result: { outcome: 'created', receipt_id: 'receipt-rag', job_id: 'job-rag', replayed: false } }) });
  });
  await page.goto('/?view=Caches&cache=cache-111111112222&repo=example%2Frepo&tab=search&q=daemon%20lifecycle');
  await page.getByRole('button', { name: 'Compare modes' }).click();
  expect(compareBody.query).toBe('daemon lifecycle'); expect(compareBody).not.toHaveProperty('cache_path');
  await expect(page.getByText('Provider Unavailable').first()).toBeVisible();
  await expect(page.getByText('4.2000 · #1').first()).toBeVisible();
  await expect(page.getByText('0.8100 · #2')).toBeVisible();
  await page.getByText('1 semantic citation').click();
  await expect(page.getByText('Semantic evidence with a current chunk hash.')).toBeVisible();
  await page.getByRole('button', { name: 'Smoke provider' }).click();
  await expect(page.getByText('gitcode-mcp rag setup --yes')).toBeVisible();
  await page.getByLabel('Repair cap').fill('64');
  await page.getByRole('button', { name: 'Plan repair' }).click();
  await expect(page.getByText('enqueue at most 64 missing or stale chunks')).toBeVisible();
  await page.getByLabel('Repair cap').fill('65');
  await expect(page.getByText('enqueue at most 64 missing or stale chunks')).toBeHidden();
  await page.getByLabel('Repair cap').fill('64');
  await page.getByRole('button', { name: 'Plan repair' }).click();
  await page.getByRole('button', { name: 'Confirm bounded repair' }).click();
  await expect(page.getByRole('dialog')).toContainText('Repair at most 64 chunks?');
  await page.getByRole('button', { name: 'Confirm bounded repair' }).last().click();
  await expect(page.getByRole('alert')).toContainText('Retry this confirmation.');
  await page.getByRole('button', { name: 'Confirm bounded repair' }).last().click();
  await expect(page.getByText('Receipt receipt-rag')).toBeVisible();
  expect(repairKeys).toHaveLength(2); expect(repairKeys[1]).toBe(repairKeys[0]);
});

const graphNodes = [
  { id: 'ISSUE-42', kind: 'issue', title: 'Graph root', status: 'open', path: 'issues/42.md', created_at: '2026-10-01T10:00:00Z', updated_at: '2026-12-01T12:00:00Z' },
  { id: 'ISSUE-43', kind: 'issue', title: 'Graph child', status: 'open', path: 'issues/43.md', created_at: '2026-10-10T10:00:00Z', updated_at: '2026-11-20T12:00:00Z' },
  { id: 'PR-7', kind: 'pull_request', title: 'Graph pull request', status: 'open', path: 'pulls/7.md', created_at: '2026-11-05T10:00:00Z', updated_at: '2026-11-20T12:00:00Z' },
  { id: 'ISSUECOMMENT-42-1', kind: 'issue_comment', title: 'Graph reply', status: 'open', path: 'issues/42/comments/1.md', created_at: '2026-11-06T10:00:00Z', updated_at: '2026-11-06T10:00:00Z' },
];
const graphEdges = [
  { source_id: 'ISSUE-43', target_id: 'ISSUE-42', source_kind: 'issue', edge_type: 'mention', origin: 'extracted_text' },
  { source_id: 'ISSUECOMMENT-42-1', target_id: 'ISSUE-42', source_kind: 'issue_comment', edge_type: 'parent', origin: 'stored_link' },
  { source_id: 'ISSUE-42', target_id: 'ISSUE-42', source_kind: 'issue', edge_type: 'mention', origin: 'extracted_text' },
];
const graphCounts = {
  nodes: 4, edges: 3, self_mentions: 1,
  nodes_by_kind: [{ name: 'issue', count: 2 }, { name: 'pull_request', count: 1 }, { name: 'issue_comment', count: 1 }],
  edges_by_type: [{ name: 'mention', count: 2 }, { name: 'parent', count: 1 }],
  edges_by_origin: [{ name: 'extracted_text', count: 2 }, { name: 'stored_link', count: 1 }],
  mention_backfill: 'complete', mention_backfill_scanned: 4, mention_backfill_limited: 0,
};

function graphPayload(state = 'ready') {
  return {
    schema_version: 'gitcode-mcp.source-graph.v1', repo_id: 'example/repo', revision: 'v1.4.4.3.1',
    generated_at: new Date().toISOString(), mode: 'snapshot', state, counts: graphCounts,
    limits: { node_page_default: 500, node_page_max: 2000, edge_page_default: 1000, edge_page_max: 5000, snapshot_node_limit: 10000, snapshot_edge_limit: 25000 },
    ...(state === 'too_large' ? {} : { nodes: graphNodes, edges: graphEdges }),
  };
}

function graphResponse(graph: ReturnType<typeof graphPayload>, body: Record<string, unknown> = graphPayload()) {
  return { api_version: '1', result: { cache_ref: 'cache-111111112222', repo_id: 'example/repo', body, graph } };
}

async function mockGraphLayout(page: Page, delayMs = 0) {
  await page.route('**/api/admin/v1/graph/layout', async (route) => {
    const body = route.request().postDataJSON() as { nodes: Array<{ id: string; x: number; y: number }> };
    if (delayMs > 0) await new Promise((resolve) => setTimeout(resolve, delayMs));
    const columns = Math.ceil(Math.sqrt(body.nodes.length));
    const rows = Math.ceil(body.nodes.length / columns);
    await route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({
        api_version: '1',
        result: {
          layout: {
            algorithm: 'eda', cell: 42, columns, rows, twl_before: 100, twl_after: 90, swaps: 1,
            rounds: 8, crossings_before: 4, crossings_after: 0, crossings_measured: true,
            nodes: body.nodes,
          },
        },
      }),
    });
  });
}

async function graphCanvasDrawnWidth(page: Page): Promise<number> {
  return await page.evaluate(() => {
    const canvas = document.querySelector('canvas.graph-canvas') as HTMLCanvasElement | null;
    const context = canvas?.getContext('2d');
    if (!canvas || !context) return 0;
    const { data, width, height } = context.getImageData(0, 0, canvas.width, canvas.height);
    let minX = canvas.width;
    let maxX = -1;
    for (let y = 0; y < height; y += 2) {
      for (let x = 0; x < width; x += 2) {
        if (data[(y * width + x) * 4 + 3] === 0) continue;
        minX = Math.min(minX, x);
        maxX = Math.max(maxX, x);
      }
    }
    if (maxX < minX) return 0;
    return (maxX - minX + 1) * (canvas.getBoundingClientRect().width / canvas.width);
  });
}

test('graph explorer is a bounded semantic Admin view with keyboard and mouse interactions', async ({ page }) => {
  const graphCalls: Array<Record<string, unknown>> = [];
  await mockAdmin(page);
  await mockGraphLayout(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    const body = route.request().postDataJSON();
    graphCalls.push(body);
    expect(route.request().headers()['x-csrf-token']).toBe('csrf-test');
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graphPayload(), body)) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page).toHaveURL(/tab=graph/);
  await expect(page.getByRole('heading', { name: 'Entity connectivity' })).toBeVisible();
  await expect(page.locator('.graph-stats')).toContainText('Nodes4');
  await expect(page.locator('.graph-stats')).toContainText('Typed edges3');
  await expect(page.locator('.graph-stats')).toContainText('Self-mentions excluded1');
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');
  expect(graphCalls).toEqual([{ cache_ref: 'cache-111111112222', repo_id: 'example/repo', mode: 'snapshot' }]);
  const layoutSelect = page.getByLabel('Overview layout');
  const graphExplorer = page.locator('.graph-explorer');
  await expect(layoutSelect).toHaveValue('force');
  await expect(graphExplorer).toHaveAttribute('data-force-layout-runs', '1');
  await expect(page.locator('.graph-view-controls output')).toHaveCount(0);
  await expect(page.locator('.graph-view-controls')).not.toContainText('Labels in view');
  await page.locator('.graph-scope button').filter({ hasText: 'All' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');
  await expect(graphExplorer).toHaveAttribute('data-force-layout-runs', '1');
  await page.locator('.graph-scope button').filter({ hasText: 'Core' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');
  await expect(graphExplorer).toHaveAttribute('data-force-layout-runs', '1');
  await layoutSelect.selectOption('components');
  await expect(layoutSelect).toHaveValue('components');
  await expect(graphExplorer).toHaveAttribute('data-layout-mode', 'components');
  await layoutSelect.selectOption('clustered');
  await expect(layoutSelect).toHaveValue('clustered');
  await expect(graphExplorer).toHaveAttribute('data-layout-mode', 'clustered');
  await expect(page.locator('.graph-layout-notice')).toContainText('Clustered force (experimental)');
  await expect(page.locator('.graph-layout-notice')).toContainText('communities');
  await layoutSelect.selectOption('force');
  await expect(layoutSelect).toHaveValue('force');
  await expect(graphExplorer).toHaveAttribute('data-force-layout-runs', '1');
  await layoutSelect.selectOption('eda');
  await expect(layoutSelect).toHaveValue('eda');
  await expect(graphExplorer).toHaveAttribute('data-layout-mode', 'eda');
  await expect(page.locator('.graph-layout-notice')).toContainText('EDA-like (experimental)');
  await expect(page.locator('.graph-layout-notice')).toContainText('Go backend');
  await expect(page.locator('.graph-layout-notice')).toContainText('8 placement passes');
  await expect(page.locator('.graph-layout-notice')).toContainText('crossings 4 → 0');
  await layoutSelect.selectOption('force');
  await expect(layoutSelect).toHaveValue('force');
  await expect(graphExplorer).toHaveAttribute('data-force-layout-runs', '1');
  const zoomReadout = page.locator('.graph-zoom-readout');
  const initialZoom = await zoomReadout.textContent();
  await page.getByRole('button', { name: 'Zoom in' }).click();
  await expect.poll(() => zoomReadout.textContent()).not.toBe(initialZoom);

  const search = page.getByLabel('Search by stable ID or title');
  await search.fill('child');
  const searchResult = page.getByRole('region', { name: 'Search results' }).getByRole('button', { name: /Select ISSUE-43, issue, Graph child/ });
  await expect(searchResult).toBeVisible();
  await search.press('Enter');
  await expect(page.locator('.graph-detail h3')).toHaveText('Graph child');
  await expect(page.locator('.graph-detail')).toContainText('outgoing mention · extracted text');
  await page.getByRole('complementary', { name: 'Entity detail' }).getByRole('button', { name: /Select neighbor ISSUE-42/ }).click();
  await expect(page.locator('.graph-detail h3')).toHaveText('Graph root');
  await expect(page.locator('.graph-detail')).toContainText('incoming mention · extracted text');
  await page.getByRole('button', { name: 'Show neighborhood' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('2 nodes · 1 edges visible');
  await page.getByRole('button', { name: 'Exit neighborhood' }).click();
  await page.getByLabel('Node kind').selectOption('issue');
  await expect(page.locator('.graph-overlay-top')).toHaveText('2 nodes · 1 edges visible');
  const detail = page.getByRole('complementary', { name: 'Entity detail' });
  await expect(detail.getByRole('button', { name: /Select neighbor ISSUE-43/ })).toBeVisible();
  await expect(detail.getByRole('button', { name: /Select neighbor ISSUECOMMENT-42-1/ })).toHaveCount(0);
  await page.getByRole('checkbox', { name: /mention/ }).uncheck();
  await expect(page.locator('.graph-overlay-top')).toHaveText('2 nodes · 0 edges visible');
  await page.getByRole('button', { name: 'Reset filters and view' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');

  const canvas = page.locator('canvas.graph-canvas');
  let box = await canvas.boundingBox();
  await page.evaluate(([x, y]) => {
    document.querySelector('canvas.graph-canvas')!.dispatchEvent(new WheelEvent('wheel', {
      deltaY: -500, ctrlKey: true, clientX: x, clientY: y, bubbles: true, cancelable: true,
    }));
  }, [box!.x + 2, box!.y + 2]);
  await expect(canvas).toHaveAttribute('data-labels-shown', '0');
  await page.getByRole('button', { name: 'Fit graph to view' }).click();
  await expect.poll(async () => Number(await canvas.getAttribute('data-labels-shown'))).toBeGreaterThan(0);
  await canvas.scrollIntoViewIfNeeded();
  box = await canvas.boundingBox();
  await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2);
  const beforeWheel = await zoomReadout.textContent();
  await page.mouse.wheel(0, -120);
  await expect.poll(() => zoomReadout.textContent()).not.toBe(beforeWheel);
  const afterWheel = await zoomReadout.textContent();
  await page.keyboard.down('Control');
  await page.mouse.wheel(0, -80);
  await page.keyboard.up('Control');
  await expect.poll(() => zoomReadout.textContent()).not.toBe(afterWheel);
  const beforeGesture = await zoomReadout.textContent();
  await page.evaluate(([x, y]) => {
    const canvas = document.querySelector('canvas.graph-canvas')!;
    const dispatch = (type: string, scale: number) => {
      const event = new Event(type, { bubbles: true, cancelable: true });
      Object.defineProperty(event, 'scale', { value: scale });
      Object.defineProperty(event, 'clientX', { value: x });
      Object.defineProperty(event, 'clientY', { value: y });
      canvas.dispatchEvent(event);
    };
    dispatch('gesturestart', 1);
    dispatch('gesturechange', 1.4);
    dispatch('gestureend', 1.4);
  }, [box!.x + box!.width / 2, box!.y + box!.height / 2]);
  await expect.poll(() => zoomReadout.textContent()).not.toBe(beforeGesture);
  await canvas.focus();
  await canvas.press('ArrowDown');
  await expect(page.locator('.graph-explorer .sr-only')).toContainText('Candidate ISSUE-42');
  await canvas.press('Enter');
  await expect(page.locator('.graph-detail h3')).toHaveText('Graph root');

  await page.getByRole('radio', { name: 'Dark' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.getByRole('button', { name: 'Open maintenance controls' }).click();
  await expect(page).toHaveURL(/view=Maintenance/);
  expect(graphCalls).toHaveLength(1);
});

test('EDA request survives same-view node selection while pending', async ({ page }) => {
  await mockAdmin(page);
  await mockGraphLayout(page, 250);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    const body = route.request().postDataJSON();
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graphPayload(), body)) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');
  await page.getByLabel('Overview layout').selectOption('eda');
  const notice = page.locator('.graph-layout-notice');
  await expect(notice).toContainText('computing the grid legalizer');
  await page.locator('.graph-neighbors .graph-neighbor').first().click();
  await expect(notice).toContainText('Go backend');
  await expect(notice).not.toContainText('computing the grid legalizer');
});

test('comment collapse aggregates comment mentions into weighted edges', async ({ page }) => {
  await mockAdmin(page);
  const comment = { id: 'ISSUECOMMENT-42-2', kind: 'issue_comment', title: 'Graph second reply', status: 'open', path: 'issues/42/comments/2.md', created_at: '2026-11-07T10:00:00Z', updated_at: '2026-11-07T10:00:00Z' };
  const extras = [
    { source_id: 'ISSUECOMMENT-42-1', target_id: 'ISSUE-43', source_kind: 'issue_comment', edge_type: 'mention', origin: 'extracted_text' },
    { source_id: 'ISSUECOMMENT-42-2', target_id: 'ISSUE-42', source_kind: 'issue_comment', edge_type: 'parent', origin: 'stored_link' },
    { source_id: 'ISSUECOMMENT-42-2', target_id: 'ISSUE-43', source_kind: 'issue_comment', edge_type: 'mention', origin: 'extracted_text' },
  ];
  const payload = {
    ...graphPayload(),
    nodes: [...graphNodes, comment],
    edges: [...graphEdges, ...extras],
    counts: {
      ...graphCounts,
      nodes: 5,
      edges: 6,
      nodes_by_kind: [{ name: 'issue', count: 2 }, { name: 'pull_request', count: 1 }, { name: 'issue_comment', count: 2 }],
      edges_by_type: [{ name: 'mention', count: 4 }, { name: 'parent', count: 2 }],
      edges_by_origin: [{ name: 'extracted_text', count: 4 }, { name: 'stored_link', count: 2 }],
    },
  };
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(payload, route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 2 edges visible');
  const collapse = page.getByRole('checkbox', { name: 'Collapse comments into weighted edges' });
  await expect(collapse).toBeChecked();
  await expect(page.locator('#graph-kind option').filter({ hasText: 'issue comment' })).toHaveCount(0);
  await page.getByLabel('Search by stable ID or title').fill('root');
  await page.getByRole('region', { name: 'Search results' }).getByRole('button', { name: /Select ISSUE-42, issue, Graph root/ }).click();
  await expect(page.locator('.graph-detail')).toContainText('collapsed comment ×2');
  await collapse.uncheck();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');
  await page.locator('.graph-scope button').filter({ hasText: 'All' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('5 nodes · 5 edges visible');
  await expect(page.locator('#graph-kind option').filter({ hasText: 'issue comment' })).toHaveCount(1);
  await collapse.check();
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 2 edges visible');
  await expect(page.locator('.graph-detail')).toContainText('collapsed comment ×2');
});

test('EDA-like layout re-runs on filters and enforces its visible-node cap', async ({ page }) => {
  await mockAdmin(page);
  await mockGraphLayout(page);
  const manyNodes = Array.from({ length: 2001 }, (_, index) => ({
    id: index < 300 ? `ISSUE-${index}` : `PR-${index}`,
    kind: index < 300 ? 'issue' : 'pull_request',
    title: `EDA sample ${index}`,
    status: 'open',
    path: `items/${index}.md`,
    created_at: '2026-11-01T00:00:00Z',
    updated_at: '2026-11-01T00:00:00Z',
  }));
  const manyCounts = {
    ...graphCounts,
    nodes: 2001,
    edges: 0,
    self_mentions: 0,
    nodes_by_kind: [{ name: 'issue', count: 300 }, { name: 'pull_request', count: 1701 }],
    edges_by_type: [],
    edges_by_origin: [],
  };
  const manyGraph = { ...graphPayload(), nodes: manyNodes, edges: [], counts: manyCounts };
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(manyGraph, route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page.locator('.graph-overlay-top')).toHaveText('2,001 nodes · 0 edges visible');
  const layoutSelect = page.getByLabel('Overview layout');
  await layoutSelect.selectOption('eda');
  await expect(page.locator('.graph-layout-notice')).toContainText('supports up to 2,000 visible nodes; showing Force instead');
  await page.getByLabel('Node kind').selectOption('issue');
  await expect(page.locator('.graph-overlay-top')).toHaveText('300 nodes · 0 edges visible');
  await expect(page.locator('.graph-layout-notice')).toContainText('EDA-like (experimental)');
  await expect(page.locator('.graph-layout-notice')).toContainText('18×17 grid');
  await page.getByLabel('Node kind').selectOption('');
  await expect(page.locator('.graph-overlay-top')).toHaveText('2,001 nodes · 0 edges visible');
  await expect(page.locator('.graph-layout-notice')).toContainText('supports up to 2,000 visible nodes; showing Force instead');
});

test('graph explorer falls back to bounded node and edge pages when snapshot state is too_large', async ({ page }) => {
  const graphCalls: Array<Record<string, unknown>> = [];
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    graphCalls.push(body);
    let graph = graphPayload('too_large');
    if (body.mode === 'nodes') {
      const second = body.cursor === 'nodes-next';
      graph = { ...graph, mode: 'nodes', nodes: second ? graphNodes.slice(2) : graphNodes.slice(0, 2), ...(second ? {} : { next_cursor: 'nodes-next' }) };
    } else if (body.mode === 'edges') {
      const second = body.cursor === 'edges-next';
      graph = { ...graph, mode: 'edges', edges: second ? graphEdges.slice(2) : graphEdges.slice(0, 2), ...(second ? {} : { next_cursor: 'edges-next' }) };
    }
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graph, body)) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page.getByText('Bounded page fallback')).toBeVisible();
  await expect(page.locator('.graph-explorer')).toContainText('loaded 4 nodes and 3 typed edges in 4 bounded pages');
  await expect(page.locator('.graph-stats')).toContainText('Nodes4');
  expect(graphCalls.map((call) => call.mode)).toEqual(['snapshot', 'nodes', 'nodes', 'edges', 'edges']);
  expect(graphCalls[1]).toMatchObject({ limit: 2000, cursor: '' });
  expect(graphCalls[2]).toMatchObject({ limit: 2000, cursor: 'nodes-next' });
  expect(graphCalls[3]).toMatchObject({ limit: 5000, cursor: '' });
  expect(graphCalls[4]).toMatchObject({ limit: 5000, cursor: 'edges-next' });
});

test('graph explorer keeps a typed graph fetch failure visible and retryable', async ({ page }) => {
  await mockAdmin(page);
  let attempts = 0;
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    attempts += 1;
    await route.fulfill({ status: 403, contentType: 'application/json', body: JSON.stringify({ error: { code: 'capability_policy_denied', message: 'The trusted instance policy denies this operation.' } }) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page.getByRole('alert')).toContainText('Graph observation unavailable');
  await expect(page.getByRole('alert')).toContainText('The trusted instance policy denies this operation.');
  await page.getByRole('button', { name: 'Retry graph read' }).click();
  await expect.poll(() => attempts).toBe(2);
});

test('graph explorer aborts a pending bounded-page walk after leaving the tab', async ({ page }) => {
  const graphCalls: Array<Record<string, unknown>> = [];
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    graphCalls.push(body);
    if (body.mode === 'snapshot') {
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graphPayload('too_large'), body)) });
      return;
    }
    await new Promise((resolve) => setTimeout(resolve, 1000));
    try {
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graphPayload('too_large'), body)) });
    } catch {
      // The page aborted this in-flight page request after leaving the graph tab.
    }
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await expect(page.locator('.graph-state')).toContainText('Continuing by bounded pages');
  await expect.poll(() => graphCalls.map((call) => call.mode)).toEqual(['snapshot', 'nodes']);
  await page.getByRole('tab', { name: 'Activity' }).click();
  await expect(page.getByRole('heading', { name: 'Repository activity' })).toBeVisible();
  await page.waitForTimeout(450);
  expect(graphCalls).toHaveLength(2);
});

test('graph timeline separates lifecycle classes and Hilbert shows the HSLuv creation-time field', async ({ page }) => {
  const graphCalls: Array<Record<string, unknown>> = [];
  const timeNodes = [
    { id: 'ISSUE-100', kind: 'issue', title: 'Open issue', status: 'open', path: 'issues/100.md', created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-20T00:00:00Z' },
    { id: 'ISSUE-101', kind: 'issue', title: 'Closed issue', status: 'closed', path: 'issues/101.md', created_at: '2026-10-02T00:00:00Z', updated_at: '2026-10-03T00:00:00Z' },
    { id: 'PR-9', kind: 'pull_request', title: 'Merged pull request', status: 'merged', path: 'pulls/9.md', created_at: '2026-10-15T00:00:00Z', updated_at: '2026-11-01T00:00:00Z' },
    { id: 'PR-8', kind: 'pull_request', title: 'Closed pull request', status: 'closed', path: 'pulls/8.md', created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-02T00:00:00Z' },
    { id: 'MILESTONE-3', kind: 'milestone', title: 'Open milestone', status: 'open', path: 'milestones/3.md', created_at: '2026-11-15T00:00:00Z', updated_at: '2026-11-16T00:00:00Z' },
    { id: 'ISSUE-102', kind: 'issue', title: 'Later open issue', status: 'open', path: 'issues/102.md', created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-02T00:00:00Z' },
  ];
  const timePayload = {
    ...graphPayload(),
    nodes: timeNodes,
    edges: [],
    counts: {
      ...graphCounts,
      nodes: 6,
      edges: 0,
      self_mentions: 0,
      nodes_by_kind: [{ name: 'issue', count: 3 }, { name: 'pull_request', count: 2 }, { name: 'milestone', count: 1 }],
      edges_by_type: [],
      edges_by_origin: [],
    },
  };
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    graphCalls.push(body);
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(timePayload, body)) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  const layoutSelect = page.getByLabel('Overview layout');
  const explorer = page.locator('.graph-explorer');

  await layoutSelect.selectOption('timeline');
  await expect(explorer).toHaveAttribute('data-layout-mode', 'timeline');
  await expect(explorer).toHaveAttribute('data-time-layout', 'timeline');
  const summary = page.locator('.graph-time-summary');
  await expect(summary).toContainText('Non-terminal 3 · terminal 3 · unknown 0');
  await expect(summary).toContainText('Open 3 · merged 1 · closed 2');
  await expect(summary).toContainText('Oct 1, 2026 to Dec 1, 2026');
  await expect(summary).toContainText('issue closed or pull request merged/closed');
  await expect(page.locator('.graph-layout-notice')).toContainText('Lifecycle timeline');
  const legend = page.locator('.graph-legend');
  await expect(legend).toContainText('issue · circle');
  await expect(legend).toContainText('pull request · diamond');
  await expect(legend).toContainText('milestone · square');
  await expect(legend).toContainText('open 3');
  await expect(legend).toContainText('merged 1');
  await expect(legend).toContainText('closed 2');
  const swatches = await legend.locator('.graph-legend-status').evaluateAll((elements) =>
    elements.map((element) => getComputedStyle(element).backgroundColor));
  expect(new Set(swatches).size).toBe(3);
  await expect(explorer.locator('[style]')).toHaveCount(0);

  await layoutSelect.selectOption('hilbert');
  await expect(explorer).toHaveAttribute('data-layout-mode', 'hilbert');
  await expect(explorer).toHaveAttribute('data-time-layout', 'hilbert');
  await expect(explorer).toHaveAttribute('data-time-field', 'hsluv');
  await expect(explorer).toHaveAttribute('data-hilbert-side', '4');
  const timeLegend = page.locator('.graph-time-legend');
  await expect(timeLegend).toContainText('HSLuv lightness');
  await expect(timeLegend).toContainText('earlier');
  await expect(timeLegend).toContainText('later');
  await expect(timeLegend).toContainText('background alpha 0.16');
  await expect(timeLegend).toContainText('edges 0.28+');
  await expect(page.locator('.graph-layout-notice')).toContainText('Hilbert curve: 6 nodes in created_at order (id tie-break)');
  await expect(page.locator('.graph-layout-notice')).toContainText('4×4 cells');
  const optionLabels = await layoutSelect.locator('option').allTextContents();
  expect(optionLabels.join(' | ')).not.toMatch(/morton/i);
  await page.setViewportSize({ width: 1500, height: 950 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  expect(graphCalls).toHaveLength(1);
});

test('graph time layouts fall back truthfully when an old payload has no creation timestamps', async ({ page }) => {
  const legacyNodes = graphNodes.map((node) => {
    const copy = { ...node } as Record<string, unknown>;
    delete copy.created_at;
    delete copy.updated_at;
    return copy;
  });
  const legacyPayload = { ...graphPayload(), nodes: legacyNodes as unknown as ReturnType<typeof graphPayload>['nodes'] };
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(legacyPayload, route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  const layoutSelect = page.getByLabel('Overview layout');
  const explorer = page.locator('.graph-explorer');

  await layoutSelect.selectOption('timeline');
  await expect(page.locator('.graph-layout-notice')).toContainText('Lifecycle timeline needs a valid created_at for every visible entity; 3 missing or invalid. Showing Force instead.');
  await expect(explorer).toHaveAttribute('data-time-layout', 'none');

  await layoutSelect.selectOption('hilbert');
  await expect(page.locator('.graph-layout-notice')).toContainText('Hilbert curve needs a valid created_at for every visible entity; 3 missing or invalid. Showing Force instead.');
  await expect(explorer).toHaveAttribute('data-time-layout', 'none');
});

test('timeline reserves a node body inside a skewed dense one-day lifecycle lane', async ({ page }) => {
  const manyIssueNodes = Array.from({ length: 1000 }, (_, index) => {
    const created = new Date(Date.UTC(2026, 9, 1, 12, index % 60)).toISOString();
    return {
      id: `ISSUE-${index + 1}`,
      kind: 'issue',
      title: `Timeline lane sample ${index}`,
      status: index === 0 ? 'open' : 'closed',
      path: `issues/${index + 1}.md`,
      created_at: created,
      updated_at: created,
    };
  });
  const skewedPayload = {
    ...graphPayload(),
    nodes: manyIssueNodes,
    edges: [],
    counts: {
      ...graphCounts,
      nodes: 1000,
      edges: 0,
      self_mentions: 0,
      nodes_by_kind: [{ name: 'issue', count: 1000 }],
      edges_by_type: [],
      edges_by_origin: [],
    },
  };
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(skewedPayload, route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await page.getByLabel('Overview layout').selectOption('timeline');
  const explorer = page.locator('.graph-explorer');
  await expect(page.locator('.graph-time-summary')).toContainText('Non-terminal 1 · terminal 999 · unknown 0');
  await expect(explorer).toHaveAttribute('data-time-layout', 'timeline');
  await expect(explorer).toHaveAttribute('data-timeline-nodes-contained', 'true');
});

test('timeline keeps sparse long-range nodes at a perceptible minimum radius', async ({ page }) => {
  const start = Date.UTC(2024, 0, 1, 12);
  const longRangeNodes = Array.from({ length: 100 }, (_, index) => {
    const created = new Date(start + index * 8 * 86_400_000).toISOString();
    return {
      id: `ISSUE-${index + 1}`,
      kind: 'issue',
      title: `Long-range timeline sample ${index}`,
      status: 'open',
      path: `issues/${index + 1}.md`,
      created_at: created,
      updated_at: created,
    };
  });
  const longRangePayload = {
    ...graphPayload(),
    nodes: longRangeNodes,
    edges: [],
    counts: {
      ...graphCounts,
      nodes: 100,
      edges: 0,
      self_mentions: 0,
      nodes_by_kind: [{ name: 'issue', count: 100 }],
      edges_by_type: [],
      edges_by_origin: [],
    },
  };
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(longRangePayload, route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  await page.getByLabel('Overview layout').selectOption('timeline');
  const explorer = page.locator('.graph-explorer');
  await expect(page.locator('.graph-time-summary')).toContainText('Non-terminal 100 · terminal 0 · unknown 0');
  await expect(explorer).toHaveAttribute('data-timeline-nodes-contained', 'true');
  expect(Number(await explorer.getAttribute('data-timeline-min-node-radius'))).toBeGreaterThanOrEqual(1.4);
});

test('edge layers explain hidden comment-sourced parent edges and can reveal them', async ({ page }) => {
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graphPayload(), route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  const explorer = page.locator('.graph-explorer');
  const parentLayer = page.locator('.graph-layer-list label').filter({ hasText: 'parent' });
  const hiddenLayers = page.locator('.graph-hidden-layers');

  await expect(explorer.locator('.graph-layer-count-explainer')).toHaveText('visible / total');
  await expect(parentLayer).toContainText('0 / 1');
  await expect(hiddenLayers).toContainText('No visible edges: parent');
  await expect(hiddenLayers).toContainText('Parent edges in this graph come from comment nodes');
  await expect(page.locator('.graph-overlay-top')).toHaveText('3 nodes · 1 edges visible');

  await hiddenLayers.getByRole('button', { name: 'Show comment sources (All + no collapse)' }).click();
  await expect(page.locator('.graph-scope button').filter({ hasText: 'All' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('checkbox', { name: 'Collapse comments into weighted edges' })).not.toBeChecked();
  await expect(page.locator('.graph-overlay-top')).toHaveText('4 nodes · 2 edges visible');
  await expect(parentLayer).toContainText('1 / 1');
  await expect(hiddenLayers).toHaveCount(0);
});

test('global sidebar collapse persists across reload and navigation', async ({ page }) => {
  await mockAdmin(page);
  await page.goto('/?view=Overview');
  const shell = page.locator('.shell');
  await expect(shell).not.toHaveClass(/nav-collapsed/);
  const expandedWidth = await page.locator('#admin-sidebar').evaluate((element) => element.getBoundingClientRect().width);
  await page.getByRole('button', { name: 'Collapse navigation' }).click();
  await expect(shell).toHaveClass(/nav-collapsed/);
  await expect(page.getByRole('button', { name: 'Expand navigation' })).toHaveAttribute('aria-expanded', 'false');
  await expect.poll(() => page.evaluate(() => localStorage.getItem('gitcode-mcp-admin-nav-collapsed'))).toBe('1');
  const collapsedWidth = await page.locator('#admin-sidebar').evaluate((element) => element.getBoundingClientRect().width);
  expect(collapsedWidth).toBeLessThan(64);
  expect(expandedWidth).toBeGreaterThan(collapsedWidth);

  await page.reload();
  await expect(shell).toHaveClass(/nav-collapsed/);
  await expect(page.getByRole('button', { name: 'Expand navigation' })).toHaveAttribute('aria-expanded', 'false');
  await page.locator('#admin-sidebar nav').getByRole('button', { name: 'Jobs' }).click();
  await expect(page).toHaveURL(/view=Jobs/);
  await expect(shell).toHaveClass(/nav-collapsed/);

  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.getByRole('button', { name: 'Expand navigation' }).click();
  await expect(shell).not.toHaveClass(/nav-collapsed/);
  await expect.poll(() => page.evaluate(() => localStorage.getItem('gitcode-mcp-admin-nav-collapsed'))).toBe('0');
});

test('Focus graph is separate from sidebar collapse and keeps graph state', async ({ page }) => {
  await mockAdmin(page);
  await page.route('**/api/admin/v1/graph/query', async (route) => {
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify(graphResponse(graphPayload(), route.request().postDataJSON())) });
  });
  await page.goto('/?view=Caches');
  await page.getByRole('button', { name: /Example repository/ }).click();
  await page.getByRole('tab', { name: 'Graph' }).click();
  const shell = page.locator('.shell');
  const explorer = page.locator('.graph-explorer');
  const stage = page.locator('.graph-stage');
  await page.getByLabel('Overview layout').selectOption('timeline');
  await expect(explorer).toHaveAttribute('data-time-layout', 'timeline');
  await expect(explorer).toHaveAttribute('data-timeline-nodes-contained', 'true');
  await expect.poll(() => graphCanvasDrawnWidth(page)).toBeGreaterThan(0);
  const normalDrawnWidth = await graphCanvasDrawnWidth(page);
  const normalWidth = (await stage.boundingBox())!.width;

  await page.getByRole('button', { name: 'Collapse navigation' }).click();
  await expect(shell).toHaveClass(/nav-collapsed/);
  await expect(page.locator('.graph-detail')).toBeVisible();
  const collapsedWidth = (await stage.boundingBox())!.width;
  const collapsedHeight = (await stage.boundingBox())!.height;
  expect(collapsedWidth).toBeGreaterThan(normalWidth + 100);
  await expect.poll(() => graphCanvasDrawnWidth(page)).toBeGreaterThan(normalDrawnWidth * 1.25);
  const collapsedDrawnWidth = await graphCanvasDrawnWidth(page);
  const collapsedZoom = await page.locator('.graph-zoom-readout').textContent();

  await page.getByRole('button', { name: 'Focus graph' }).click();
  await expect(shell).toHaveClass(/graph-focus/);
  await expect(shell).toHaveClass(/nav-collapsed/);
  await expect(page.getByRole('button', { name: 'Exit focus' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('.entity-header')).not.toBeVisible();
  await expect(page.getByRole('tablist', { name: 'Repository details' })).not.toBeVisible();
  await expect(page.locator('.graph-detail')).not.toBeVisible();
  await expect(explorer).toHaveAttribute('data-time-layout', 'timeline');
  const focusedWidth = (await stage.boundingBox())!.width;
  const focusedHeight = (await stage.boundingBox())!.height;
  expect(focusedWidth).toBeGreaterThan(collapsedWidth + 100);
  expect(focusedHeight).toBeGreaterThanOrEqual(collapsedHeight);
  await expect.poll(() => graphCanvasDrawnWidth(page)).toBeGreaterThan(collapsedDrawnWidth * 1.25);

  await page.getByRole('button', { name: 'Exit focus' }).click();
  await expect(shell).not.toHaveClass(/graph-focus/);
  await expect(shell).toHaveClass(/nav-collapsed/);
  await expect(page.locator('.graph-detail')).toBeVisible();
  await expect(page.locator('.entity-header')).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('gitcode-mcp-admin-nav-collapsed'))).toBe('1');
  await page.getByRole('button', { name: 'Expand navigation' }).click();
  await expect(shell).not.toHaveClass(/nav-collapsed/);

  await page.keyboard.press('f');
  await expect(shell).toHaveClass(/graph-focus/);
  await page.keyboard.press('f');
  await expect(shell).not.toHaveClass(/graph-focus/);

  const zoomReadout = page.locator('.graph-zoom-readout');
  const initialZoom = await zoomReadout.textContent();
  await page.getByRole('button', { name: 'Zoom in' }).click();
  await page.getByRole('button', { name: 'Zoom in' }).click();
  await expect.poll(() => zoomReadout.textContent()).not.toBe(initialZoom);
  const manualZoom = await zoomReadout.textContent();
  await page.getByRole('button', { name: 'Focus graph' }).click();
  await expect(shell).toHaveClass(/graph-focus/);
  await page.waitForTimeout(250);
  await expect(zoomReadout).toHaveText(manualZoom!);
  await page.getByRole('button', { name: 'Exit focus' }).click();
  await page.waitForTimeout(250);
  await expect(zoomReadout).toHaveText(manualZoom!);
  await page.getByRole('button', { name: 'Collapse navigation' }).click();
  await page.waitForTimeout(250);
  await expect(zoomReadout).toHaveText(manualZoom!);

  await page.getByRole('button', { name: 'Fit graph to view' }).click();
  await expect.poll(() => zoomReadout.textContent()).toBe(collapsedZoom);
  await page.waitForTimeout(100);
  const refittedDrawnWidth = await graphCanvasDrawnWidth(page);
  expect(refittedDrawnWidth).toBeGreaterThan(collapsedDrawnWidth * 0.9);
});
