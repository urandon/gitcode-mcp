import { describe, expect, it } from 'vitest';
import { cliHandoff, humanize, isSnapshotStale, jobNextAction, laneSummary, maxSearchOffset, relativeAge, searchComparisonNext, searchPage, statusTone, type SearchRun } from './admin';

describe('admin presentation helpers', () => {
  it('uses reported continuation instead of filling or counting a page', () => {
    const full: SearchRun = { requested_mode: 'full_text', effective_mode: 'full_text', rag_state: 'not_requested', coverage: { eligible_chunks: 0, embedded_chunks: 0, missing_chunks: 0, stale_chunks: 0, failed_chunks: 0, ratio: 0 }, repair: { state: 'not_needed' }, results: [], has_more: false, offset: 5, limit: 3, page_scope: 'cached_matches' };
    const hybrid = { ...full, effective_mode: 'hybrid', has_more: true, next_offset: 11, page_scope: 'hybrid_candidate_window' };
    const comparison = { schema_version: 'v1', cache_ref: 'cache-a', repo_id: 'owner/repo', query: 'example', full_text: full, hybrid, generated_at: '' };
    expect(searchPage(full)).toEqual({ label: 'No further cached matches' });
    expect(searchPage(hybrid)).toEqual({ label: 'More results in the hybrid candidate window', next: 11 });
    expect(searchComparisonNext(comparison)).toBe(11);
    expect(searchComparisonNext({ ...comparison, full_text: { ...full, has_more: true, next_offset: 8 } })).toBeUndefined();
    expect(searchPage({ ...hybrid, next_offset: 5 }).label).toBe('Continuation unavailable');
    expect(searchPage({ ...hybrid, next_offset: maxSearchOffset + 1 }).label).toBe('Comparison offset limit reached');
    expect(searchPage({ ...full, has_more: undefined }).label).toBe('Continuation unavailable');
  });

  it('keeps bounded tail language explicitly partial', () => {
    expect(laneSummary('tail', { state: 'partial', status: 'backfilling', stop_reason: 'max_pages' })).toBe('Partial · stopped by Max Pages');
    expect(laneSummary('tail', { state: 'partial', status: 'bounded', stop_reason: 'max_list_pages' })).toBe('Partial · stopped by Max List Pages');
    expect(laneSummary('tail', { state: 'current', status: 'complete' })).toContain('end-of-collection');
  });

  it('maps status and staleness without relying on color', () => {
    expect(statusTone('degraded')).toBe('warn');
    expect(statusTone('partial/retrying')).toBe('warn');
    expect(statusTone('cancelling')).toBe('warn');
    expect(statusTone('cache_schema_blocked')).toBe('bad');
    expect(statusTone('passed')).toBe('good');
    expect(statusTone('credential_missing')).toBe('warn');
    expect(statusTone('provider_unavailable')).toBe('warn');
    expect(humanize('retry_scheduled')).toBe('Retry Scheduled');
    expect(humanize('partial/retrying')).toBe('Partial / Retrying');
    expect(isSnapshotStale('2026-08-25T10:00:00Z', Date.parse('2026-08-25T10:06:00Z'))).toBe(true);
  });

  it('renders deterministic relative age without discarding exact timestamps', () => {
    const now = Date.parse('2030-01-02T02:04:05Z');
    expect(relativeAge('2030-01-02T01:04:05Z', now)).toBe('1 hour ago');
    expect(relativeAge('2030-01-01T02:04:05Z', now)).toBe('1 day ago');
    expect(relativeAge('2030-01-02T02:34:05Z', now)).toBe('in 30 minutes');
    expect(relativeAge('invalid', now)).toBe('not recorded');
  });

  it('derives a typed list action without treating active backoff as retryable', () => {
    const now = Date.parse('2030-01-02T02:04:05Z');
    const failed = { status: 'failed', failure_class: 'provider_unavailable', failure_collection: 'wiki', retryable: true };
    expect(jobNextAction(failed, now)).toBe('Review Wiki and retry');
    expect(jobNextAction({ ...failed, retryable: false, retry_after: '2030-01-02T03:04:05Z' }, now)).toBe('Wait for scheduled retry in 1 hour');
    expect(jobNextAction({ ...failed, retryable: false, inspect_command: 'gitcode-mcp service job job-1 --format json' }, now)).toBe('Inspect retained failure');
  });

  it('builds only fixed public-safe CLI handoffs', () => {
    expect(cliHandoff({ id: 'd', severity: 'warning', entity_type: 'cache', entity_id: 'cache-a', failure_class: 'cache_busy', message: 'busy', retryable: true, current: true })).toBe('gitcode-mcp service doctor');
    expect(cliHandoff({ id: 'm', severity: 'warning', entity_type: 'maintenance', entity_id: 'reg-a', failure_class: 'sync_failed', message: 'failed', retryable: true, current: true })).toBe('gitcode-mcp service maintenance --format json');
  });
});
