package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"gitcode-mcp/internal/cache"
)

type SourceRelationshipsRequest struct {
	RepoID     string `json:"repo_id"`
	TargetID   string `json:"target_id"`
	EdgeType   string `json:"edge_type,omitempty"`
	Origin     string `json:"origin,omitempty"`
	SourceKind string `json:"source_kind,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

type SourceRelationship struct {
	SourceID   string               `json:"source_id"`
	TargetID   string               `json:"target_id"`
	SourceKind string               `json:"source_kind"`
	EdgeType   string               `json:"edge_type"`
	Origin     string               `json:"origin"`
	Evidence   RelationshipEvidence `json:"evidence"`
}

type RelationshipEvidence struct {
	Kind                      string `json:"kind"`
	SourceRevisionFingerprint string `json:"source_revision_fingerprint,omitempty"`
	SourceLimit               string `json:"source_limit,omitempty"`
}

type RelationshipCoverage struct {
	Mentions          cache.MentionReadCoverage `json:"mentions"`
	ProviderRelations string                    `json:"provider_relations"`
}

type SourceRelationshipsResult struct {
	SourcePageContinuation
	RepoID        string               `json:"repo_id"`
	TargetID      string               `json:"target_id"`
	TargetKind    string               `json:"target_kind"`
	EdgeType      string               `json:"edge_type,omitempty"`
	Origin        string               `json:"origin,omitempty"`
	SourceKind    string               `json:"source_kind,omitempty"`
	Limit         int                  `json:"limit"`
	Offset        int                  `json:"offset"`
	Coverage      RelationshipCoverage `json:"coverage"`
	Relationships []SourceRelationship `json:"relationships"`
}

func relationshipFilterToken(value string) bool {
	if value == "" {
		return true
	}
	if len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for i := 1; i < len(value); i++ {
		b := value[i]
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-' || b == '_') {
			return false
		}
	}
	return true
}

func (s *Service) GetSourceRelationships(ctx context.Context, req SourceRelationshipsRequest) (SourceRelationshipsResult, error) {
	if policyErr := s.authorizePolicy("GetSourceRelationships"); policyErr != nil {
		return zeroPolicyValue[SourceRelationshipsResult](), policyErr
	}
	limit, err := SourceQueryPage(req.Limit, req.Offset)
	if err != nil {
		return SourceRelationshipsResult{}, err
	}
	if !relationshipFilterToken(req.EdgeType) {
		return SourceRelationshipsResult{}, ErrInvalidQuery{Field: "edge_type", Message: "provide a lowercase relationship type such as parent or mention"}
	}
	if !relationshipFilterToken(req.SourceKind) {
		return SourceRelationshipsResult{}, ErrInvalidQuery{Field: "source_kind", Message: "provide an exact lowercase cache kind such as pr_comment"}
	}
	switch req.Origin {
	case "", cache.RelationshipStoredLink, cache.RelationshipExtractedText, cache.RelationshipProviderConfirmed:
	default:
		return SourceRelationshipsResult{}, ErrInvalidQuery{Field: "origin", Message: "origin must be stored_link, extracted_text, or provider_confirmed"}
	}
	if strings.TrimSpace(req.TargetID) == "" {
		return SourceRelationshipsResult{}, ErrInvalidQuery{Field: "target_id", Message: "the cached target stable ID is required"}
	}
	repoID, err := s.requireRepo(ctx, req.RepoID, "relationships")
	if err != nil {
		return SourceRelationshipsResult{}, err
	}
	page, err := s.store.ListIncomingRelationships(ctx, cache.RelationshipQuery{
		RepoID: repoID, TargetID: req.TargetID, EdgeType: req.EdgeType, Origin: req.Origin,
		SourceKind: req.SourceKind, Limit: limit + 1, Offset: req.Offset,
	})
	if err != nil {
		return SourceRelationshipsResult{}, normalizeError(err, "source", req.TargetID)
	}
	more := len(page.Edges) > limit
	out := SourceRelationshipsResult{
		SourcePageContinuation: sourcePageContinuation(pageScopeCache, req.Offset, limit, more),
		RepoID:                 repoID, TargetID: req.TargetID, TargetKind: page.TargetKind,
		EdgeType: req.EdgeType, Origin: req.Origin, SourceKind: req.SourceKind, Limit: limit, Offset: req.Offset,
		Coverage:      RelationshipCoverage{Mentions: page.Mentions, ProviderRelations: "not_ingested"},
		Relationships: make([]SourceRelationship, 0, min(len(page.Edges), limit)),
	}
	for _, row := range page.Edges[:min(len(page.Edges), limit)] {
		evidence := RelationshipEvidence{Kind: "persisted_link"}
		if row.Origin == cache.RelationshipExtractedText {
			evidence.Kind = "body_mention"
			if row.SourceRevision != "" {
				// Old or imported caches may contain non-hash revisions.
				// Expose a stable opaque fingerprint, never the raw value.
				evidence.SourceRevisionFingerprint = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(row.SourceRevision)))
			}
			switch row.SourceLimitReason {
			case "body_bytes", "distinct_targets":
				evidence.SourceLimit = row.SourceLimitReason
			}
		}
		out.Relationships = append(out.Relationships, SourceRelationship{
			SourceID: row.SourceID, TargetID: req.TargetID, SourceKind: row.SourceKind,
			EdgeType: row.EdgeType, Origin: row.Origin, Evidence: evidence,
		})
	}
	return out, nil
}

func (r SourceRelationshipsResult) Text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "repo_id=%q target_id=%q target_kind=%q\n", r.RepoID, r.TargetID, r.TargetKind)
	if r.EdgeType != "" || r.Origin != "" || r.SourceKind != "" {
		fmt.Fprintf(&out, "edge_type_filter=%q origin_filter=%q source_kind_filter=%q\n", r.EdgeType, r.Origin, r.SourceKind)
	}
	for _, item := range r.Relationships {
		fmt.Fprintf(&out, "source_id=%q source_kind=%q target_id=%q edge_type=%q origin=%q evidence=%q",
			item.SourceID, item.SourceKind, item.TargetID, item.EdgeType, item.Origin, item.Evidence.Kind)
		if item.Evidence.SourceRevisionFingerprint != "" {
			fmt.Fprintf(&out, " source_revision_fingerprint=%q", item.Evidence.SourceRevisionFingerprint)
		}
		if item.Evidence.SourceLimit != "" {
			fmt.Fprintf(&out, " source_limit=%q", item.Evidence.SourceLimit)
		}
		out.WriteByte('\n')
	}
	if len(r.Relationships) == 0 {
		out.WriteString("No matching cached relationships on this page.\n")
	}
	m := r.Coverage.Mentions
	fmt.Fprintf(&out, "mention_backfill=%s mention_target=%s mention_source_limits_apply=%t provider_relations=%s\n",
		m.BackfillState, m.TargetLocator, m.SourceLimitsApply, r.Coverage.ProviderRelations)
	out.WriteString(r.SourcePageContinuation.Text())
	return out.String()
}
