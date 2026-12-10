package diagnostics

import (
	"context"
	"sync/atomic"
)

type foregroundHTTPKey struct{}
type foregroundHTTPKindKey struct{}

type ForegroundHTTPKind uint8

const (
	ForegroundHTTPList ForegroundHTTPKind = iota + 1
	ForegroundHTTPParentComments
)

// ForegroundHTTPWitness retains fixed-cardinality counters only. It is
// opt-in for one caller's collection sync, never a global traffic counter.
type ForegroundHTTPWitness struct {
	list, parentComments, other atomic.Uint64
}

type ForegroundHTTPCounts struct {
	ListHTTPAttempts           uint64 `json:"list_http_attempts"`
	ParentCommentsHTTPAttempts uint64 `json:"parent_comments_http_attempts"`
	OtherHTTPAttempts          uint64 `json:"other_http_attempts"`
}

func WithForegroundHTTPWitness(ctx context.Context) (context.Context, *ForegroundHTTPWitness) {
	witness := &ForegroundHTTPWitness{}
	return context.WithValue(ctx, foregroundHTTPKey{}, witness), witness
}

func WithForegroundHTTPKind(ctx context.Context, kind ForegroundHTTPKind) context.Context {
	if ctx.Value(foregroundHTTPKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, foregroundHTTPKindKey{}, kind)
}

func recordForegroundHTTPAttempt(ctx context.Context) {
	witness, _ := ctx.Value(foregroundHTTPKey{}).(*ForegroundHTTPWitness)
	if witness == nil {
		return
	}
	switch ctx.Value(foregroundHTTPKindKey{}) {
	case ForegroundHTTPList:
		witness.list.Add(1)
	case ForegroundHTTPParentComments:
		witness.parentComments.Add(1)
	default:
		witness.other.Add(1)
	}
}

func (w *ForegroundHTTPWitness) Counts() ForegroundHTTPCounts {
	return ForegroundHTTPCounts{w.list.Load(), w.parentComments.Load(), w.other.Load()}
}
