package cache

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMentionParserUsesOnlyConservativeBareReferences(t *testing.T) {
	body := strings.Join([]string{
		"#42, !42. (#0042) «#8» !9; \\#5 \\\\#10",
		"owner/repo#11 owner/repo!12 words#13 #14_more #15.3 owner/repo:#29",
		"https://example.invalid/#16 <https://example.invalid/#17> https://example.invalid/(#18)",
		"[not bare #19 here](https://example.invalid/path) [link](path/#20) [#21]",
		"inline `#22` and `` ` !23 `` or !24",
		"> ~~~markdown",
		"> !25",
		"> ~~~",
		"- ````text",
		"  #26",
		"  ```",
		"  #27",
		"  ````",
		"#28 and #0 and #9223372036854775808",
	}, "\n")
	mentions, reason := extractMentions(body, int64(len(body)))
	want := []mentionLocator{{"issue", 42}, {"pull_request", 42}, {"issue", 8}, {"pull_request", 9}, {"issue", 10}, {"pull_request", 24}, {"issue", 28}}
	if reason != "" || !reflect.DeepEqual(mentions, want) {
		t.Fatalf("mentions=%+v limit=%q want=%+v", mentions, reason, want)
	}
}

func TestMentionParserLimitsDoNotEmitCutTokens(t *testing.T) {
	body := "#77\n\n" + strings.Repeat("x", mentionBodyLimit-7) + " #123444"
	got, reason := extractMentions(body, int64(len(body)))
	if reason != "body_bytes" || !reflect.DeepEqual(got, []mentionLocator{{"issue", 77}}) {
		t.Fatalf("body cap: %v %q", got, reason)
	}
	var many strings.Builder
	for i := 1; i <= mentionEdgeLimit+1; i++ {
		fmt.Fprintf(&many, "#%d #%d ", i, i)
	}
	got, reason = extractMentions(many.String(), int64(many.Len()))
	if reason != "distinct_targets" || len(got) != mentionEdgeLimit || got[len(got)-1].number != mentionEdgeLimit {
		t.Fatalf("edge cap: %d %q", len(got), reason)
	}
}

func TestMentionMarkdownContainersAndMultilineLinks(t *testing.T) {
	for _, tt := range []struct {
		name, body string
	}{
		{"quote-fence-ends-with-quote", "> ~~~\n> #31\n\n~~~\n#32\n~~~\n\nBare #33"},
		{"nested-list-fence", "- - ~~~\n    #31\n    ~~~\n\nBare #33"},
		{"tab-list-fence", "-\t~~~\n\t#31\n\t~~~\n\nBare #33"},
		{"multiline-link-destination", "[label](\n#31\n)\n\nBare #33"},
		{"multiline-link-label", "[label\n#31 hidden](https://example.invalid)\n\nBare #33"},
		{"indented-code", "    #31\n\nBare #33"},
		{"multiline-html-comment", "before <!-- comment\n#31\n--> and bare #33"},
		{"inline-html-code", "before <code>#31</code> and bare #33"},
		{"nested-html-code", "before <code><code>x</code> #31 still code</code> and bare #33"},
		{"source-offset-boundaries", "owner/repo**#31** https://example.invalid/(#32) and bare #33"},
		{"url-crosses-underscore-node", "https://example.invalid/_(#31)_ and bare #33"},
		{"url-crosses-emphasis-node", "https://example.invalid/*(#31)* and bare #33"},
		{"wrapped-url-prefix", "*https://example.invalid/(#31)* and bare #33"},
		{"url-does-not-consume-bracket", "[text https://[::1]/(#31)] and bare #33"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, reason := extractMentions(tt.body, int64(len(tt.body)))
			if reason != "" || !reflect.DeepEqual(got, []mentionLocator{{"issue", 33}}) {
				t.Fatalf("mentions=%+v reason=%q", got, reason)
			}
		})
	}
	openLink := "Bare #33\n\n[label\n#31 hidden\n" + strings.Repeat("x", mentionBodyLimit) + "](https://example.invalid)"
	if got, reason := extractMentions(openLink, int64(len(openLink))); reason != "body_bytes" || !reflect.DeepEqual(got, []mentionLocator{{"issue", 33}}) {
		t.Fatalf("clipped Markdown link: mentions=%+v reason=%q", got, reason)
	}
}

type cachedMention struct {
	kind, revision, target, reason string
	number                         int64
}

func readMentions(t *testing.T, s *SQLiteStore, repo, source string) []cachedMention {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), `SELECT target_kind,target_number,source_revision,coalesce(target_id,''),limit_reason
		FROM resolved_source_mentions WHERE repo_id=? AND source_id=? ORDER BY target_kind,target_number`, repo, source)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []cachedMention
	for rows.Next() {
		var m cachedMention
		if err := rows.Scan(&m.kind, &m.number, &m.revision, &m.target, &m.reason); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMentionProjectionFollowsWritesAndTypedScopedAliases(t *testing.T) {
	ctx := context.Background()
	s, err := NewInMemorySQLiteStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, repo := range []string{"fixture-a", "fixture-b"} {
		if err := s.AddRepository(ctx, RepositoryBinding{RepoID: repo, Owner: "example", Name: repo}); err != nil {
			t.Fatal(err)
		}
	}
	const repo = "fixture-a"
	addSource := func(repo, kind, id, body, revision string, identities ...Identity) {
		t.Helper()
		if err := s.UpsertSourceGraph(ctx, SourceGraph{Source: Source{RepoID: repo, ID: id, Kind: kind, Path: id + ".md", Body: body, ContentHash: revision}, Identities: identities}); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"issue", "issue_comment", "pull_request", "pr_comment"} {
		addSource(repo, kind, "source-"+kind, "#42 !42 #42", "r1")
		if got := readMentions(t, s, repo, "source-"+kind); len(got) != 2 || got[0].target != "" || got[1].target != "" {
			t.Fatalf("initial locators for %s: %+v", kind, got)
		}
	}
	addSource(repo, "wiki", "source-wiki", "#42 !42", "r1")
	if got := readMentions(t, s, repo, "source-wiki"); len(got) != 0 {
		t.Fatalf("wiki is out of scope: %+v", got)
	}
	addSource("fixture-b", "issue", "OTHER-42", "", "t1", Identity{AliasType: "issue", Alias: "42"})
	addSource(repo, "wiki", "WRONG-42", "", "t1", Identity{AliasType: "issue", Alias: "42"})
	if got := readMentions(t, s, repo, "source-issue"); got[0].target != "" {
		t.Fatalf("different repo or wrong kind resolved: %+v", got)
	}
	addSource(repo, "issue", "LEGACY-42", "", "t1", Identity{AliasType: "issues", Alias: "42"})
	addSource(repo, "pull_request", "PR-42", "", "t1", Identity{AliasType: "pull_request", Alias: "42"})
	if got := readMentions(t, s, repo, "source-issue"); got[0].target != "LEGACY-42" || got[1].target != "PR-42" || got[1].revision != "r1" {
		t.Fatalf("late target aliases: %+v", got)
	}
	addSource(repo, "issue", "ISSUE-DUPLICATE", "", "t1", Identity{AliasType: "issue", Alias: "42"})
	if got := readMentions(t, s, repo, "source-issue"); got[0].target != "" {
		t.Fatalf("conflicting issue aliases must stay unresolved: %+v", got)
	}
	if err := s.UpsertLink(ctx, Link{RepoID: repo, SourceID: "source-issue_comment", TargetID: "LEGACY-42", Kind: "parent"}); err != nil {
		t.Fatal(err)
	}
	const comment = "source-issue_comment"
	// Provider-confirmed edits use RecordGraph publication; verify projection
	// is replaced without removing structural links.
	for _, body := range []string{"!42 #98", "#98 !42 #98"} {
		if err := s.UpsertRecordGraph(ctx, RecordGraph{Record: Record{RepoID: repo, ID: comment, Type: "issue_comment", Path: comment + ".md", Body: body, ContentHash: "r2"}}); err != nil {
			t.Fatal(err)
		}
		want := []cachedMention{{kind: "issue", number: 98, revision: "r2"}, {kind: "pull_request", number: 42, revision: "r2", target: "PR-42"}}
		if got := readMentions(t, s, repo, comment); !reflect.DeepEqual(got, want) {
			t.Fatalf("replacement/replay lost row grain: %+v", got)
		}
	}
	if err := s.ReconcileChildSources(ctx, repo, "LEGACY-42", "issue_comment", nil); err != nil {
		t.Fatal(err)
	}
	if got := readMentions(t, s, repo, comment); len(got) != 0 {
		t.Fatalf("child delete left mentions: %+v", got)
	}
	addSource(repo, "wiki", "source-pr_comment", "!42", "r3")
	if got := readMentions(t, s, repo, "source-pr_comment"); len(got) != 0 {
		t.Fatalf("kind change left mentions: %+v", got)
	}
	plan, err := s.db.QueryContext(ctx, `EXPLAIN QUERY PLAN SELECT source_id,target_id FROM resolved_source_mentions
		WHERE repo_id=? AND target_kind=? AND target_number=? ORDER BY source_id LIMIT 20`, repo, "issue", 42)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	indexed := false
	for plan.Next() {
		var id, parent, reserved int
		var detail string
		if err := plan.Scan(&id, &parent, &reserved, &detail); err != nil {
			t.Fatal(err)
		}
		indexed = indexed || strings.Contains(detail, "idx_source_mentions_target")
	}
	if err := plan.Err(); err != nil || !indexed {
		t.Fatalf("target predicates must use the reverse index: indexed=%t err=%v", indexed, err)
	}
}

func TestMentionMigrationAndBackfillResumeAfterRollback(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cache.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	ftsAvailable := detectFTS5(ctx, db)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := execTx(ctx, tx, `CREATE TABLE schema_version (version INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 21 {
			break
		}
		if err := m.apply(ctx, tx, ftsAvailable); err != nil {
			t.Fatalf("seed v%d: %v", m.version, err)
		}
	}
	if err := execTx(ctx, tx, `INSERT INTO schema_version VALUES (21)`); err != nil {
		t.Fatal(err)
	}
	const repo = "fixture"
	if err := execTx(ctx, tx, `INSERT INTO repos(repo_id, owner, name, api_base_url, scopes, display_name, created_at, updated_at)
		VALUES (?, 'example', 'fixture', 'https://example.invalid', 'issues', 'Fixture', '', '')`, repo); err != nil {
		t.Fatal(err)
	}
	const count = 900
	for i := 1; i <= count; i++ {
		id := fmt.Sprintf("ISSUE-%03d", i)
		body := fmt.Sprintf("#%d", i)
		if i == 3 {
			body = "#3\n\n" + strings.Repeat("x", mentionBodyLimit)
		}
		if err := execTx(ctx, tx, `INSERT INTO sources(repo_id,id,kind,path,title,body,status,labels,content_hash,created_at,updated_at)
			VALUES (?,?,'issue',?,'',?,'open','[]','','','')`, repo, id, id+".md", body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	migration, err := MigrateCacheWithConfirm(ctx, path, false, Confirmation{Confirmed: true})
	if err != nil || migration.FromVersion != 21 || migration.ToVersion != CurrentSchemaVersion() {
		t.Fatalf("actual v21 migration: %+v %v", migration, err)
	}
	s, err := NewSQLiteStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s != nil {
			_ = s.Close()
		}
	})
	if got := readMentions(t, s, repo, "ISSUE-001"); len(got) != 0 {
		t.Fatal("schema migration eagerly parsed the old corpus")
	}
	first, err := s.BackfillMentions(ctx, repo, 1)
	if err != nil || first.Complete || first.Scanned != 1 || first.Processed != 1 || first.ScannedTotal != 1 {
		t.Fatalf("first bounded slice: %+v %v", first, err)
	}
	// A failure after a preceding source was projected must roll back both
	// the preceding projection and the durable frontier.
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER mention_fixture_abort BEFORE INSERT ON source_mentions
		WHEN NEW.target_number=3 BEGIN SELECT RAISE(FAIL,'fixture rejection'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BackfillMentions(ctx, repo, 2); err == nil {
		t.Fatal("fixture should cause the slice to fail")
	}
	if got := readMentions(t, s, repo, "ISSUE-002"); len(got) != 0 {
		t.Fatal("failed slice published a partial projection")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = NewSQLiteStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DROP TRIGGER mention_fixture_abort`); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertSource(ctx, Source{RepoID: repo, ID: "ISSUE-000", Kind: "issue", Path: "new.md", Body: "!99", ContentHash: "new"}); err != nil {
		t.Fatal(err)
	}
	if got := readMentions(t, s, repo, "ISSUE-000"); len(got) != 1 || got[0].number != 99 {
		t.Fatal("new write behind the frontier was lost")
	}
	second, err := s.BackfillMentions(ctx, repo, 2)
	if err != nil || second.ScannedTotal != 3 || second.Processed != 2 || second.Limited != 1 || second.LimitedTotal != 1 {
		t.Fatalf("resumed slice: %+v %v", second, err)
	}
	if got := readMentions(t, s, repo, "ISSUE-003"); len(got) != 1 || got[0].reason != "body_bytes" {
		t.Fatalf("long source coverage must remain explicit: %+v", got)
	}
	for result := second; !result.Complete; {
		result, err = s.BackfillMentions(ctx, repo, MaxMentionBackfillLimit)
		if err != nil || result.Scanned > MaxMentionBackfillLimit || result.Scanned == 0 {
			t.Fatalf("bounded backfill slice: %+v %v", result, err)
		}
	}
	done, err := s.BackfillMentions(ctx, repo, 1)
	if err != nil || !done.Complete || done.Scanned != 0 || done.ScannedTotal != count || done.LimitedTotal != 1 {
		t.Fatalf("terminal reread must not advance or repeat: %+v %v", done, err)
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM sources WHERE repo_id=? AND id='ISSUE-003'`, repo); err != nil {
		t.Fatal(err)
	}
	var projection, edges int
	if err := conn.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM source_mention_projection WHERE repo_id=? AND source_id='ISSUE-003'),
		(SELECT count(*) FROM source_mentions WHERE repo_id=? AND source_id='ISSUE-003')`, repo, repo).Scan(&projection, &edges); err != nil || projection+edges != 0 {
		t.Fatalf("delete without FK enforcement left projection=%d edges=%d err=%v", projection, edges, err)
	}
}
