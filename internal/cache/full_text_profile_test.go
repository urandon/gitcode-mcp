package cache

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const profileRepo = "example-owner/example-repo"
const profileOtherRepo = "example-owner/other-repo"

// Test-only seed for reproducible full-text profiles. Bulk insertion isolates
// search costs from product ingest timings and writes only the test database.
func seedFullTextProfileCorpus(t testing.TB, ctx context.Context, store *SQLiteStore, size int) {
	t.Helper()
	for _, repo := range []string{profileRepo, profileOtherRepo} {
		if err := store.AddRepository(ctx, RepositoryBinding{RepoID: repo, Owner: "example-owner", Name: strings.SplitN(repo, "/", 2)[1]}); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 0; i < size; i++ {
		repo := profileRepo
		if i%4 == 0 {
			repo = profileOtherRepo
		}
		body := strings.Repeat("ordinary synthetic searchable issue payload for benchmark. ", 32)
		if i%113 == 1 {
			body += " rareprobe target"
		}
		id := fmt.Sprintf("ISSUE-%05d", i)
		path := "issues/" + id + ".md"
		const title = "Synthetic issue"
		const now = "2020-01-01T00:00:00Z"
		if err := execTx(ctx, tx, `INSERT INTO sources(repo_id,id,kind,path,title,body,status,labels,content_hash,provenance,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, repo, id, "issue", path, title, body, "open", "[]", "digest", "fixture", now, now); err != nil {
			t.Fatal(err)
		}
		if err := execTx(ctx, tx, `INSERT INTO fts_index(repo_id,source_id,path,title,body) VALUES (?,?,?,?,?)`, repo, id, path, title, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestFullTextProjectionExplicitRepair(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.db")
	store := openFullTextTest(t, ctx, path, false)
	if !store.useFTS {
		t.Skip("bundled SQLite FTS5 unavailable")
	}
	seedFullTextProfileCorpus(t, ctx, store, 120)
	scoped := SearchQuery{RepoID: profileRepo, Kind: "issue", Status: "open", Query: "rareprobe target", Limit: 5}
	baseline, err := store.SearchSources(ctx, scoped)
	if err != nil || len(baseline) != 2 {
		t.Fatalf("warm results=%d err=%v", len(baseline), err)
	}
	// A store without FTS must invalidate the affected repository even if it
	// updates an existing source ID, whose legacy projection is still present.
	fallback := openFullTextTest(t, ctx, path, true)
	revised := Source{RepoID: profileRepo, ID: "ISSUE-00001", Kind: "issue", Path: "issues/ISSUE-00001.md", Title: "changed", Body: "different payload", Status: "open", ContentHash: "revised"}
	if err := fallback.UpsertSource(ctx, revised); err != nil {
		t.Fatal(err)
	}
	fallbackQuery := scoped
	fallbackQuery.Query = "different payload"
	if got, err := fallback.SearchSources(ctx, fallbackQuery); err != nil || len(got) != 1 {
		t.Fatalf("no-FTS fallback results=%d err=%v", len(got), err)
	}
	readOnly, err := NewSQLiteReadOnlyStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	for _, reader := range []*SQLiteStore{readOnly, store} {
		for i := 0; i < 2; i++ {
			got, err := reader.SearchSources(ctx, scoped)
			var incomplete ErrFTSProjectionIncomplete
			if len(got) != 0 || !errors.As(err, &incomplete) {
				t.Fatalf("dirty search returned results=%d err=%v", len(got), err)
			}
		}
		other := scoped
		other.RepoID, other.Query = profileOtherRepo, "ordinary"
		if got, err := reader.SearchSources(ctx, other); err != nil || len(got) != other.Limit {
			t.Fatalf("dirty repo affected a different repo: results=%d err=%v", len(got), err)
		}
	}
	// Refuse a rebuild inside a read-only database and preserve the dirty bit.
	if err := readOnly.RepairSearchProjection(ctx, profileRepo, false); err == nil {
		t.Fatal("repair on read-only store unexpectedly succeeded")
	}
	var incomplete ErrFTSProjectionIncomplete
	if _, err := store.SearchSources(ctx, scoped); !errors.As(err, &incomplete) {
		t.Fatalf("failed repair cleared the fence: %v", err)
	}
	if err := repairFullTextTest(ctx, store, profileRepo); err != nil {
		t.Fatal(err)
	}
	got, err := readOnly.SearchSources(ctx, scoped)
	if err != nil || !reflect.DeepEqual(got, baseline[1:]) {
		t.Fatalf("repair did not restore matching/ranking with the old token removed: results=%d err=%v", len(got), err)
	}
	if got, err := readOnly.SearchSources(ctx, fallbackQuery); err != nil || len(got) != 1 || got[0].ID != revised.ID {
		t.Fatalf("repair did not make revised body searchable: results=%d err=%v", len(got), err)
	}
}

func TestFullTextReadinessMigrationDoesNotRepair(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.db")
	store := openFullTextTest(t, ctx, path, false)
	if !store.useFTS {
		t.Skip("bundled SQLite FTS5 unavailable")
	}
	seedFullTextProfileCorpus(t, ctx, store, 120)
	for _, query := range []string{
		`DELETE FROM fts_index WHERE source_id = 'ISSUE-00001'`,
		`DROP TABLE fts_projection_dirty`,
		`UPDATE schema_version SET version = 22`,
	} {
		if _, err := store.db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	q := SearchQuery{RepoID: profileRepo, Kind: "issue", Query: "rareprobe target", Limit: 5}
	legacy, err := NewSQLiteReadOnlyStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var incomplete ErrFTSProjectionIncomplete
	if _, err := legacy.SearchSources(ctx, q); !errors.As(err, &incomplete) {
		t.Fatalf("legacy missing projection: %v", err)
	}
	other := q
	other.RepoID, other.Query = profileOtherRepo, "ordinary"
	if got, err := legacy.SearchSources(ctx, other); err != nil || len(got) != other.Limit {
		t.Fatalf("legacy complete projection unavailable: results=%d err=%v", len(got), err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrateCache(ctx, path, false); err != nil {
		t.Fatal(err)
	}
	store = openFullTextTest(t, ctx, path, false)
	if !store.trackFTSReadiness {
		t.Fatal("migration did not enable tracked readiness")
	}
	if _, err := store.SearchSources(ctx, q); !errors.As(err, &incomplete) {
		t.Fatalf("migration silently repaired missing projection or missed the gap: %v", err)
	}
	if got, err := store.SearchSources(ctx, other); err != nil || len(got) != other.Limit {
		t.Fatalf("migrated complete projection unavailable: results=%d err=%v", len(got), err)
	}
	if err := repairFullTextTest(ctx, store, profileRepo); err != nil {
		t.Fatal(err)
	}
	if got, err := store.SearchSources(ctx, q); err != nil || len(got) != 2 {
		t.Fatalf("migrated explicit repair: results=%d err=%v", len(got), err)
	}
}

func TestScopedFTSReadinessUsesOnlyIndexedRepoKey(t *testing.T) {
	ctx := context.Background()
	store := openFullTextTest(t, ctx, ":memory:", false)
	rows, err := store.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+scopedFTSDirtyQuery, profileRepo)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var indexed bool
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, "fts_index") || strings.Contains(detail, "sources") {
			t.Fatalf("warm readiness touched corpus: %s", detail)
		}
		indexed = indexed || strings.Contains(detail, "SEARCH fts_projection_dirty")
	}
	if err := rows.Err(); err != nil || !indexed {
		t.Fatalf("no indexed readiness probe: indexed=%v err=%v", indexed, err)
	}
}

func openFullTextTest(t testing.TB, ctx context.Context, path string, fallback bool) *SQLiteStore {
	t.Helper()
	store, err := newSQLiteStore(ctx, path, fallback)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func repairFullTextTest(ctx context.Context, store *SQLiteStore, repoID string) error {
	lease, err := store.AcquireWriter(ctx, WriterRequest{RepoID: repoID, Operation: "index"})
	if err != nil {
		return err
	}
	defer store.ReleaseWriter(ctx, lease)
	return store.RepairSearchProjection(ctx, repoID, false)
}

// Use -benchtime=3x; the deliberately retained old readiness query is slow.
func BenchmarkFullTextProjectionStages(b *testing.B) {
	ctx := context.Background()
	path := filepath.Join(b.TempDir(), "cache.db")
	seed := openFullTextTest(b, ctx, path, false)
	if !seed.useFTS {
		b.Skip("bundled SQLite FTS5 unavailable")
	}
	seedFullTextProfileCorpus(b, ctx, seed, 6000)
	if err := seed.Close(); err != nil {
		b.Fatal(err)
	}
	store := openFullTextTest(b, ctx, path, false)
	b.Run("baseline_readiness", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Exact pre-#234 query, which correlates an FTS scan over UNINDEXED keys.
			var missing int
			err := store.db.QueryRowContext(ctx, `SELECT count(*) FROM sources s
WHERE (? = '' OR s.repo_id = ?)
AND NOT EXISTS (SELECT 1 FROM fts_index f WHERE f.repo_id = s.repo_id AND f.source_id = s.id)`, profileRepo, profileRepo).Scan(&missing)
			if err != nil || missing != 0 {
				b.Fatalf("complete baseline fixture: missing=%d err=%v", missing, err)
			}
		}
	})
	b.Run("indexed_readiness", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			tx, err := store.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				b.Fatal(err)
			}
			dirty, err := ftsProjectionDirty(ctx, tx, profileRepo, true)
			_ = tx.Rollback()
			if err != nil || dirty {
				b.Fatalf("complete fixture: dirty=%v err=%v", dirty, err)
			}
		}
	})
	for _, needle := range []string{"rareprobe", "ordinary"} {
		b.Run("first_search_after_reopen_"+needle, func(b *testing.B) {
			q := SearchQuery{RepoID: profileRepo, Kind: "issue", Query: needle, Limit: 5}
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				reader, err := NewSQLiteReadOnlyStore(ctx, path)
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				got, err := reader.SearchSources(ctx, q)
				b.StopTimer()
				_ = reader.Close()
				if err != nil || len(got) != 5 {
					b.Fatalf("first search on reopened connection: results=%d err=%v", len(got), err)
				}
			}
		})
		b.Run("select_and_rank_"+needle, func(b *testing.B) {
			var candidates, bodyBytes int64
			var scoring time.Duration
			q := SearchQuery{RepoID: profileRepo, Kind: "issue", Query: needle, Limit: 5}
			statement, args := ftsSearchStatement(q, needle)
			for i := 0; i < b.N; i++ {
				rows, err := store.db.QueryContext(ctx, statement, args...)
				if err != nil {
					b.Fatal(err)
				}
				for rows.Next() {
					var repo, id, path, title, body, provenance, updated string
					if err := rows.Scan(&repo, &id, &path, &title, &body, &provenance, &updated); err != nil {
						rows.Close()
						b.Fatal(err)
					}
					candidates++
					bodyBytes += int64(len(body))
					start := time.Now()
					_ = searchScore(title, body, needle)
					_ = snippet(title+"\n"+body, needle)
					_ = lineFor(body, needle)
					scoring += time.Since(start)
				}
				err = rows.Err()
				rows.Close()
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(candidates)/float64(b.N), "candidate_rows/op")
			b.ReportMetric(float64(bodyBytes)/float64(b.N), "body_bytes/op")
			b.ReportMetric(float64(scoring.Nanoseconds())/float64(b.N), "score_ns/op")
		})
		b.Run("warm_search_"+needle, func(b *testing.B) {
			q := SearchQuery{RepoID: profileRepo, Kind: "issue", Query: needle, Limit: 5}
			for i := 0; i < b.N; i++ {
				if got, err := store.SearchSources(ctx, q); err != nil || len(got) != 5 {
					b.Fatalf("bounded search: results=%d err=%v", len(got), err)
				}
			}
		})
	}
	b.Run("incomplete_read_and_explicit_repair", func(b *testing.B) {
		q := SearchQuery{RepoID: profileRepo, Kind: "issue", Query: "rareprobe", Limit: 5}
		var rejectTotal time.Duration
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			if _, err := store.db.ExecContext(ctx, "DELETE FROM fts_index WHERE source_id IN ('ISSUE-00001','ISSUE-00002','ISSUE-00003')"); err != nil {
				b.Fatal(err)
			}
			if _, err := store.db.ExecContext(ctx, "INSERT INTO fts_projection_dirty(repo_id) VALUES (?)", profileRepo); err != nil {
				b.Fatal(err)
			}
			start := time.Now()
			var incomplete ErrFTSProjectionIncomplete
			if _, err := store.SearchSources(ctx, q); !errors.As(err, &incomplete) {
				b.Fatalf("incomplete projection: %v", err)
			}
			rejectTotal += time.Since(start)
			b.StartTimer()
			if err := repairFullTextTest(ctx, store, profileRepo); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(rejectTotal.Nanoseconds())/float64(b.N), "incomplete_read_ns/op")
	})
}
