package cache

import (
	"context"
	"time"
)

type Store interface {
	AddRepository(context.Context, RepositoryBinding) error
	UpsertRepo(context.Context, RepositoryBinding) error
	GetRepository(context.Context, string) (RepositoryBinding, error)
	GetRepo(context.Context, string) (RepositoryBinding, error)
	ListRepositories(context.Context) ([]RepositoryBinding, error)
	SchemaVersion(context.Context) (int, error)
	UpsertSourceGraph(context.Context, SourceGraph) error
	UpsertRecordGraph(context.Context, RecordGraph) error
	UpsertSyncGraph(context.Context, SyncGraph) error
	UpsertSource(context.Context, Source) error
	GetSource(context.Context, string) (Source, error)
	GetSourceScoped(context.Context, string, string) (Source, error)
	GetSourceBodyWindow(context.Context, string, string, int, int) (Source, error)
	BackfillMentions(context.Context, string, int) (MentionBackfillResult, error)
	ListSources(context.Context, SourceFilter) ([]Source, error)
	SearchSources(context.Context, SearchQuery) ([]SearchResult, error)
	RepairSearchProjection(context.Context, string, bool) error
	ReconcileChildSources(context.Context, string, string, string, []string) error
	UpsertPRReviewComment(context.Context, PRReviewComment) error
	ListPRReviewComments(context.Context, PRReviewCommentFilter) ([]PRReviewComment, error)
	UpsertPRReviewDiscussion(context.Context, PRReviewDiscussion) error
	ListPRReviewDiscussions(context.Context, PRReviewDiscussionFilter) ([]PRReviewDiscussion, error)
	UpsertPRReviewPosition(context.Context, PRReviewPosition) error
	ListPRReviewPositions(context.Context, PRReviewPositionFilter) ([]PRReviewPosition, error)
	GetRecord(context.Context, string, string) (Record, error)
	ListRecords(context.Context, RecordFilter) ([]Record, error)
	SearchRecords(context.Context, SearchQuery) ([]SearchResult, error)
	UpsertIdentity(context.Context, Identity) error
	GetIdentityMap(context.Context, string) ([]Identity, error)
	GetIdentityMapScoped(context.Context, string, string) ([]Identity, error)
	ResolveAlias(context.Context, RemoteAlias) (Identity, error)
	ResolveAliasScoped(context.Context, string, RemoteAlias) (Identity, error)
	ResolveRepoAlias(context.Context, string, RemoteAlias) (Identity, error)
	DiagnoseAlias(context.Context, RemoteAlias) ([]Identity, error)
	UpsertLink(context.Context, Link) error
	ListLinks(context.Context, LinkFilter) ([]Link, error)
	GetBacklinks(context.Context, string) ([]Source, error)
	GetBacklinksScoped(context.Context, string, string) ([]Source, error)
	ListBacklinkSummaries(context.Context, string, string, int, int) ([]Source, error)
	ListIncomingRelationships(context.Context, RelationshipQuery) (RelationshipPage, error)
	GetSourceGraphCounts(context.Context, string) (SourceGraphCounts, error)
	SourceGraphDigest(context.Context, string) (string, error)
	ListSourceGraphNodes(context.Context, SourceGraphNodeFilter) ([]SourceGraphNode, error)
	CountSourceGraphNodes(context.Context, SourceGraphNodeFilter) (int, error)
	ListSourceGraphEdges(context.Context, SourceGraphEdgeFilter) ([]SourceGraphEdge, error)
	CountSourceGraphEdges(context.Context, SourceGraphEdgeFilter) (int, error)
	UpsertChunk(context.Context, Chunk) (Chunk, error)
	GetChunks(context.Context, string) ([]Chunk, error)
	GetChunksScoped(context.Context, string, string) ([]Chunk, error)
	ListChunks(context.Context, ChunkFilter) ([]Chunk, error)
	UpsertEmbeddingNamespace(context.Context, EmbeddingNamespace) (EmbeddingNamespace, error)
	ResolveEmbeddingNamespace(context.Context, EmbeddingNamespaceIdentity) (EmbeddingNamespace, bool, error)
	GetEmbeddingNamespace(context.Context, string, string) (EmbeddingNamespace, error)
	ListEmbeddingNamespaces(context.Context, string) ([]EmbeddingNamespace, error)
	UpsertChunkEmbedding(context.Context, ChunkEmbedding) error
	ListChunkEmbeddings(context.Context, ChunkEmbeddingFilter) ([]ChunkEmbedding, error)
	UpsertRAGIndexRun(context.Context, RAGIndexRun) error
	GetRAGIndexRun(context.Context, string, string) (RAGIndexRun, error)
	ListRAGIndexRuns(context.Context, RAGIndexRunFilter) ([]RAGIndexRun, error)
	GetRepoContentState(context.Context, string) (RepoContentState, error)
	GetRAGCoverageState(context.Context, string, string) (RAGCoverageState, bool, error)
	UpsertRAGCoverageState(context.Context, RAGCoverageState) error
	RecordSyncEvent(context.Context, SyncEvent) error
	GetSyncEventByKey(context.Context, string) (*SyncEvent, error)
	ListCompletedSyncEventsScoped(context.Context, string) ([]SyncEvent, error)
	UpsertSyncFrontier(context.Context, SyncFrontier) error
	GetSyncFrontier(context.Context, string, string, string, string) (SyncFrontier, bool, error)
	UpsertIssueCommentSync(context.Context, IssueCommentSync) error
	GetIssueCommentSync(context.Context, string, string) (IssueCommentSync, bool, error)
	ListIssueCommentSync(context.Context, IssueCommentSyncFilter) ([]IssueCommentSync, error)
	IssueCommentSyncSummary(context.Context, string) (IssueCommentSyncSummary, error)
	UpsertRecordComments(context.Context, string, string, []RecordComment) error
	ReconcileRecordComments(context.Context, string, string, []string) error
	ReplaceRecordComments(context.Context, string, string, []RecordComment) error
	RecordCacheConfirmation(context.Context, CacheConfirmationRecord) error
	GetCacheConfirmationByKey(context.Context, string, string) (*CacheConfirmationRecord, error)
	RecordAuditEvent(context.Context, AuditTrailEntry) error
	GetAuditEventByKey(context.Context, string, string) (*AuditTrailEntry, error)
	GetSyncStatus(context.Context, string) (SyncStatus, error)
	GetSyncStatusScoped(context.Context, string, string) (SyncStatus, error)
	UpsertConflict(context.Context, Conflict) error
	GetConflicts(context.Context, string) ([]Conflict, error)
	RecordCounts(context.Context, string) (RecordCounts, error)
	WALCapable(context.Context) (bool, string, error)
	UpsertSnapshot(context.Context, Snapshot) error
	GetSnapshot(context.Context, string, string) (Snapshot, error)
	ListSnapshotChunks(context.Context, string, string) ([]SnapshotChunk, error)
	IntegrityCheck(context.Context) error
	ResetLive(context.Context, string) error
	AcquireLock(context.Context, string) (*LockHandle, error)
	ReleaseLock(context.Context, *LockHandle) error
	AcquireWriter(context.Context, WriterRequest) (*WriterLease, error)
	ReleaseWriter(context.Context, *WriterLease) error
	Checkpoint(context.Context, string) error
	Close() error
}

type RepositoryScope string

const (
	RepositoryScopeIssues RepositoryScope = "issues"
	RepositoryScopeWiki   RepositoryScope = "wiki"
)

type RepositoryBinding struct {
	RepoID      string
	Owner       string
	Name        string
	APIBaseURL  string
	Scopes      []RepositoryScope
	DisplayName string
	Aliases     []string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Repo = RepositoryBinding

type Provenance string

const (
	ProvenanceRemote     Provenance = "remote"
	ProvenanceProjection Provenance = "projection"
	ProvenanceBridge     Provenance = "bridge"
	ProvenanceFixture    Provenance = "fixture"
	ProvenanceLive       Provenance = "live"
)

type Record struct {
	RepoID         string
	ID             string
	Type           string
	Path           string
	Title          string
	Body           string
	Status         string
	Labels         []string
	ContentHash    string
	Provenance     Provenance
	RemoteType     string
	RemoteID       string
	RemoteRevision string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Aliases        []Identity
	Comments       []RecordComment
}

type RecordComment struct {
	RepoID         string
	RecordID       string
	CommentID      string
	Author         string
	Body           string
	ContentHash    string
	RemoteRevision string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type PRReviewComment struct {
	RepoID           string
	SourceID         string
	PRNumber         int
	CommentID        string
	DiscussionID     string
	ReviewKind       string
	Author           string
	Path             string
	Line             int
	StartLine        int
	EndLine          int
	Position         int
	OriginalPosition int
	Resolved         *bool
	Resolvable       *bool
	ParentID         string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	SourceMissing    bool
}

type PRReviewDiscussion struct {
	RepoID         string
	PRNumber       int
	DiscussionID   string
	Kind           string
	Resolved       *bool
	Resolvable     *bool
	FirstCommentID string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type PRReviewPosition struct {
	RepoID        string
	PRNumber      int
	CommentID     string
	PositionKind  string
	DiscussionID  string
	PositionType  string
	BaseSHA       string
	StartSHA      string
	HeadSHA       string
	OldPath       string
	NewPath       string
	OldLine       int
	NewLine       int
	StartOldLine  int
	StartNewLine  int
	LineCode      string
	StartLineCode string
	PatchsetIID   int
	DiffID        int
	VersionSHA    string
	Side          string
	IsOutdated    *bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type IdentityAlias = Identity

type RemoteRevision struct {
	RepoID         string
	RecordID       string
	RemoteType     string
	RemoteID       string
	RemoteRevision string
	Status         string
	LastFetchedAt  time.Time
}

type SyncFrontier struct {
	RepoID        string
	RemoteType    string
	Ordering      string
	FilterKey     string
	Status        string
	HighUpdatedAt time.Time
	HighRemoteID  string
	HighNumber    int
	StopReason    string
	PagesListed   int
	RecordsListed int
	UpdatedAt     time.Time
}

type CacheIdentity struct {
	UUID      string    `json:"cache_uuid"`
	CreatedAt time.Time `json:"created_at"`
}

type RepoContentState struct {
	RepoID            string    `json:"repo_id"`
	ContentGeneration int64     `json:"content_generation"`
	ContentChangedAt  time.Time `json:"content_changed_at,omitempty"`
	LastProjectionID  string    `json:"last_projection_id,omitempty"`
}

type RAGCoverageState struct {
	RepoID            string    `json:"repo_id"`
	NamespaceID       string    `json:"namespace_id"`
	CoveredGeneration int64     `json:"covered_generation"`
	Status            string    `json:"status"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type MaintenanceFrontier struct {
	RepoID         string    `json:"repo_id"`
	RemoteType     string    `json:"remote_type"`
	Ordering       string    `json:"ordering"`
	FilterKey      string    `json:"filter_key"`
	Lane           string    `json:"lane"`
	Status         string    `json:"status"`
	HighUpdatedAt  time.Time `json:"high_updated_at,omitempty"`
	HighRemoteID   string    `json:"high_remote_id,omitempty"`
	HighNumber     int       `json:"high_number,omitempty"`
	StopReason     string    `json:"stop_reason,omitempty"`
	PagesListed    int       `json:"pages_listed,omitempty"`
	RecordsListed  int       `json:"records_listed,omitempty"`
	Checkpoint     string    `json:"checkpoint,omitempty"`
	LastErrorClass string    `json:"last_error_class,omitempty"`
	LastSuccessAt  time.Time `json:"last_success_at,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// SyncCommitReceipt is the cache-local proof that a private staged batch and
// its frontier were published in the same SQLite transaction. The daemon can
// use it to recover truthfully when the filesystem journal cannot persist the
// post-commit terminal state.
type SyncCommitReceipt struct {
	StageID     string
	Checksum    string
	RepoID      string
	Collection  string
	CommittedAt time.Time
}

type IssueCommentSync struct {
	RepoID         string
	SourceID       string
	IssueNumber    int
	RemoteID       string
	ProviderID     string
	RemoteRevision string
	ExpectedCount  int
	Status         string
	Attempts       int
	LastErrorClass string
	RetryAfter     string
	LastAttemptAt  time.Time
	UpdatedAt      time.Time
}

type IssueCommentSyncFilter struct {
	RepoID   string
	Statuses []string
	Limit    int
}

type IssueCommentSyncSummary struct {
	RepoID   string `json:"repo_id"`
	Pending  int    `json:"pending"`
	Deferred int    `json:"deferred"`
	Complete int    `json:"complete"`
	Total    int    `json:"total"`
}

type AuditTrailEntry struct {
	RepoID          string
	ID              string
	Operation       string
	Command         string
	Mode            string
	RecordID        string
	RemoteType      string
	RemoteID        string
	IdempotencyKey  string
	Status          string
	Message         string
	PayloadHash     string
	RequestMetadata map[string]string
	CreatedAt       time.Time
}

type CacheConfirmationRecord struct {
	RepoID            string
	ID                string
	Command           string
	RecordID          string
	RecordType        string
	RemoteType        string
	RemoteID          string
	IdempotencyKey    string
	Status            string
	SourceFingerprint string
	CreatedAt         time.Time
}

type Snapshot struct {
	RepoID        string
	ID            string
	Format        string
	ContentHash   string
	RecordCount   int
	CreatedAt     time.Time
	SchemaVersion string
	ManifestHash  string
	ChunkSetHash  string
	ChunkCount    int
	ManifestJSON  string
	WarningsJSON  string
	Metadata      map[string]string
	Chunks        []SnapshotChunk
}

type SnapshotChunk struct {
	RepoID              string
	SnapshotID          string
	ChunkID             string
	SourceType          string
	SourceID            string
	RecordID            string
	SourceContentHash   string
	SourceRevisionHash  string
	IndexBuildID        string
	ChunkContentHash    string
	ByteStart           int
	ByteEnd             int
	LineStart           int
	LineEnd             int
	HeadingPathJSON     string
	Ordinal             int
	Text                string
	MetadataJSON        string
	OutboundLinksJSON   string
	ResolvedAliasesJSON string
	Citation            string
	ContentHash         string
}

type RecordCounts struct {
	RepoID          string
	Records         int
	Comments        int
	IdentityAliases int
	SyncEvents      int
	AuditRows       int
	Snapshots       int
	SnapshotChunks  int
	Chunks          int
	RemoteRevisions int
	RAGNamespaces   int
	RAGEmbeddings   int
	RAGIndexRuns    int
}

type SourceKindCount struct {
	Kind  string
	Count int
}

type RecordFilter struct {
	RepoID     string
	Type       string
	Status     string
	Provenance Provenance
	Limit      int
}

type RecordGraph struct {
	Record Record
	// SourceProvenance is provider origin, independent of the record storage
	// role (remote/projection). Empty preserves legacy source projection.
	SourceProvenance    Provenance
	RelatedRecords      []Record
	Comments            []RecordComment
	PRReviewComments    []PRReviewComment
	PRReviewDiscussions []PRReviewDiscussion
	PRReviewPositions   []PRReviewPosition
	Identities          []Identity
	Links               []Link
	ReplaceLinkKinds    []string
	RemoteRevisions     []RemoteRevision
	SyncEvents          []SyncEvent
	AuditTrail          []AuditTrailEntry
	Snapshots           []Snapshot
	CacheConfirmations  []CacheConfirmationRecord
}

type SyncGraph struct {
	RepoID              string
	Provenance          Provenance
	Record              Record
	Comments            []RecordComment
	PRReviewComments    []PRReviewComment
	PRReviewDiscussions []PRReviewDiscussion
	PRReviewPositions   []PRReviewPosition
	Identities          []Identity
	Links               []Link
	Chunks              []Chunk
	ReplaceChunks       bool
	RemoteRevisions     []RemoteRevision
	SyncEvents          []SyncEvent
}

// SyncBatch is the cache-local publication unit for a provider-complete sync
// batch. It intentionally contains no remote response bodies beyond the
// normalized graphs that are already destined for the cache.
type SyncBatch struct {
	Graphs                 []SyncGraph
	Frontier               *SyncFrontier
	MaintenanceFrontier    *MaintenanceFrontier
	Receipt                *SyncCommitReceipt
	IssueCommentSyncs      []IssueCommentSync
	ClearRecordCommentRefs []RecordRef
	ReplaceRecordComments  []RecordCommentsReplacement
	ReconcileChildren      []ChildSourceReconciliation
}

type RecordRef struct {
	RepoID   string
	RecordID string
}

type RecordCommentsReplacement struct {
	RepoID   string
	RecordID string
	Comments []RecordComment
}

type ChildSourceReconciliation struct {
	RepoID        string
	ParentID      string
	Kind          string
	KeepSourceIDs []string
}

type Source struct {
	RepoID      string
	ID          string
	Kind        string
	Path        string
	Title       string
	Body        string
	Status      string
	Labels      []string
	ContentHash string
	Provenance  Provenance
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Aliases     []Identity
}

func (s Source) GetProvenance() string {
	return string(s.Provenance)
}

type SourceFilter struct {
	RepoID        string
	Kind          string
	Status        string
	Labels        []string
	LabelsMatch   string
	TitleContains string
	Provenance    Provenance
	Limit         int
	Offset        int
}

func (f *SourceFilter) SetProvenance(provenance Provenance) {
	f.Provenance = provenance
}

type SearchQuery struct {
	RepoID        string
	Query         string
	Kind          string
	Status        string
	Labels        []string
	LabelsMatch   string
	TitleContains string
	Provenance    Provenance
	Limit         int
	// Source search ranks before limiting; record search has its own ordering.
	RankSourcesByUpdatedAt bool
	ExactSourceID          string
}

func (q *SearchQuery) SetProvenance(provenance Provenance) {
	q.Provenance = provenance
}

type SearchResult struct {
	RepoID     string
	ID         string
	Path       string
	Title      string
	Snippet    string
	Score      float64
	Line       int
	Provenance Provenance
	updatedAt  time.Time
}

type Identity struct {
	RepoID    string
	SourceID  string
	AliasType string
	Alias     string
	Remote    RemoteAlias
}

type RemoteAlias struct {
	Type string
	ID   string
}

type Link struct {
	RepoID   string
	SourceID string
	TargetID string
	Kind     string
	Text     string
}

type LinkFilter struct {
	RepoID   string
	SourceID string
	TargetID string
}

type ChunkFilter struct {
	RepoID     string
	SourceID   string
	RecordID   string
	SnapshotID string
	Policy     string
}

type Chunk struct {
	RepoID            string
	ID                string
	SourceID          string
	RecordID          string
	SnapshotID        string
	ContentHash       string
	ByteStart         int
	ByteEnd           int
	LineStart         int
	LineEnd           int
	HeadingPath       []string
	Text              string
	NormalizedText    string
	InheritedMetadata map[string]string
	OutboundLinks     []string
	ResolvedAliases   map[string]string
	Embedding         []byte
	Policy            string
}

type EmbeddingNamespaceIdentity struct {
	RepoID                string
	ProfileID             string
	ProviderID            string
	ProviderType          string
	ModelID               string
	ModelRevision         string
	Dimensions            int
	DType                 string
	Normalization         string
	DocumentInstructionID string
	QueryInstructionID    string
	ChunkPolicyID         string
	LanguagePolicyID      string
	ConfigHash            string
}

type EmbeddingNamespace struct {
	EmbeddingNamespaceIdentity
	ID        string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type ChunkEmbedding struct {
	RepoID           string
	NamespaceID      string
	ChunkID          string
	SourceID         string
	RecordID         string
	SnapshotID       string
	ChunkContentHash string
	Vector           []byte
	Dimensions       int
	DType            string
	VectorHash       string
	EmbeddedAt       time.Time
}

type ChunkEmbeddingFilter struct {
	RepoID      string
	NamespaceID string
	ChunkID     string
	SourceID    string
	RecordID    string
	SnapshotID  string
}

type RAGIndexRun struct {
	RepoID         string
	ID             string
	NamespaceID    string
	ProfileID      string
	Status         string
	TotalChunks    int
	EmbeddedChunks int
	SkippedChunks  int
	FailedChunks   int
	StartedAt      time.Time
	UpdatedAt      time.Time
	CompletedAt    time.Time
	ErrorClass     string
	Message        string
	Metadata       map[string]string
}

type RAGIndexRunFilter struct {
	RepoID      string
	NamespaceID string
	ProfileID   string
	Status      string
	Limit       int
}

type SyncEvent struct {
	RepoID         string
	ID             string
	SourceID       string
	RemoteType     string
	RemoteID       string
	RemoteRevision string
	Status         string
	IdempotencyKey string
	Message        string
	CreatedAt      time.Time
	StartedAt      time.Time
	CompletedAt    time.Time
	ZeroDelta      bool
}

type SyncEventSummary struct {
	RepoID      string
	ID          string
	RemoteType  string
	Status      string
	CompletedAt time.Time
	ZeroDelta   bool
}

type SyncStatus struct {
	RepoID         string
	SourceID       string
	RemoteType     string
	RemoteID       string
	RemoteRevision string
	Status         string
	LastFetchedAt  time.Time
}

type Conflict struct {
	RepoID        string
	ID            string
	SourceID      string
	Kind          string
	LocalPayload  string
	RemotePayload string
	CreatedAt     time.Time
}

type SourceGraph struct {
	Source              Source
	Comments            []RecordComment
	PRReviewComments    []PRReviewComment
	PRReviewDiscussions []PRReviewDiscussion
	PRReviewPositions   []PRReviewPosition
	Identities          []Identity
	Links               []Link
	Chunks              []Chunk
	ReplaceChunks       bool
	SyncStatus          *SyncStatus
	SyncEvents          []SyncEvent
	Conflicts           []Conflict
}

type PRReviewCommentFilter struct {
	RepoID                  string
	PRNumber                int
	SourceID                string
	CheckSourceAvailability bool
}

type PRReviewDiscussionFilter struct {
	RepoID       string
	PRNumber     int
	DiscussionID string
}

type PRReviewPositionFilter struct {
	RepoID       string
	PRNumber     int
	CommentID    string
	DiscussionID string
}
