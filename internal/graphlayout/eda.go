// Package graphlayout contains bounded, deterministic graph-placement helpers
// that are too expensive for the browser. It has no cache or provider access.
package graphlayout

import (
	"context"
	"errors"
	"math"

	ap "github.com/ryanjoneil/ap"
	"github.com/ryanjoneil/ap/lsap"
)

const (
	DefaultEDACell        = 42.0
	MaxEDANodes           = 20000
	MaxEDAEdges           = 60000
	MaxEDAWeight          = 1000000
	MaxEDACell            = 1000
	MaxCoordinateAbs      = 1000000
	edaRefinementRounds   = 8
	maxCrossingCheckEdges = 12000
)

var ErrInvalidInput = errors.New("graphlayout: invalid EDA input")

type Node struct {
	ID string  `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
}

type Edge struct {
	SourceID string `json:"source_id"`
	TargetID string `json:"target_id"`
	Weight   int    `json:"weight,omitempty"`
}

type Result struct {
	Algorithm         string  `json:"algorithm"`
	Cell              float64 `json:"cell"`
	Columns           int     `json:"columns"`
	Rows              int     `json:"rows"`
	TWLBefore         float64 `json:"twl_before"`
	TWLAfter          float64 `json:"twl_after"`
	Swaps             int     `json:"swaps"`
	Rounds            int     `json:"rounds,omitempty"`
	CrossingsBefore   int     `json:"crossings_before"`
	CrossingsAfter    int     `json:"crossings_after"`
	CrossingsMeasured bool    `json:"crossings_measured"`
	Nodes             []Node  `json:"nodes"`
}

type candidate struct {
	cell int
	cost float64
}

func weightedTWL(nodes []Node, edges []Edge) float64 {
	index := make(map[string]int, len(nodes))
	for i := range nodes {
		index[nodes[i].ID] = i
	}
	var total float64
	for _, edge := range edges {
		if edge.SourceID == edge.TargetID {
			continue
		}
		source, sourceOK := index[edge.SourceID]
		target, targetOK := index[edge.TargetID]
		if !sourceOK || !targetOK {
			continue
		}
		weight := edge.Weight
		if weight < 1 {
			weight = 1
		}
		total += float64(weight) * math.Hypot(nodes[source].X-nodes[target].X, nodes[source].Y-nodes[target].Y)
	}
	return total
}

// countEdgeCrossings counts proper intersections between straight visible
// edges. It is intentionally bounded to small/medium graphs because the
// pairwise check is quadratic in the edge count.
func countEdgeCrossings(nodes []Node, edges []Edge) (int, bool) {
	if len(edges) > maxCrossingCheckEdges {
		return 0, false
	}
	index := make(map[string]int, len(nodes))
	for i := range nodes {
		index[nodes[i].ID] = i
	}
	type segment struct{ source, target int }
	segments := make([]segment, 0, len(edges))
	for _, edge := range edges {
		if edge.SourceID == edge.TargetID {
			continue
		}
		source, sourceOK := index[edge.SourceID]
		target, targetOK := index[edge.TargetID]
		if !sourceOK || !targetOK {
			continue
		}
		segments = append(segments, segment{source: source, target: target})
	}
	orientation := func(a, b, c int) float64 {
		return (nodes[b].X-nodes[a].X)*(nodes[c].Y-nodes[a].Y) - (nodes[b].Y-nodes[a].Y)*(nodes[c].X-nodes[a].X)
	}
	count := 0
	for i := 0; i < len(segments); i++ {
		left := segments[i]
		for j := i + 1; j < len(segments); j++ {
			right := segments[j]
			if left.source == right.source || left.source == right.target || left.target == right.source || left.target == right.target {
				continue
			}
			o1 := orientation(left.source, left.target, right.source)
			o2 := orientation(left.source, left.target, right.target)
			o3 := orientation(right.source, right.target, left.source)
			o4 := orientation(right.source, right.target, left.target)
			if ((o1 > 0 && o2 < 0) || (o1 < 0 && o2 > 0)) && ((o3 > 0 && o4 < 0) || (o3 < 0 && o4 > 0)) {
				count++
			}
		}
	}
	return count, true
}

func nearestCells(idealX, idealY float64, columns, rows, limit int) []candidate {
	candidates := make([]candidate, 0, limit)
	candidateLess := func(left, right candidate) bool {
		if left.cost != right.cost {
			return left.cost < right.cost
		}
		return left.cell < right.cell
	}
	for row := 0; row < rows; row++ {
		for column := 0; column < columns; column++ {
			cost := (float64(column)-idealX)*(float64(column)-idealX) + (float64(row)-idealY)*(float64(row)-idealY)
			item := candidate{cell: row*columns + column, cost: cost}
			if len(candidates) < limit {
				candidates = append(candidates, item)
				index := len(candidates) - 1
				for index > 0 && candidateLess(item, candidates[index-1]) {
					candidates[index] = candidates[index-1]
					index--
				}
				candidates[index] = item
			} else if candidateLess(item, candidates[len(candidates)-1]) {
				index := len(candidates) - 1
				for index > 0 && candidateLess(item, candidates[index-1]) {
					candidates[index] = candidates[index-1]
					index--
				}
				candidates[index] = item
			}
		}
	}
	return candidates
}

// minCostAssignmentFast expresses the same nearest-grid assignment as a
// sparse LSAP and delegates it to the vendored Hungarian solver. The library
// requires a square problem, so unused cells become zero-cost dummy rows.
func minCostAssignmentFast(ctx context.Context, nodes []Node, columns, rows, candidateLimit int) ([]int, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	count := len(nodes)
	cellCount := columns * rows
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, node := range nodes {
		minX, maxX = math.Min(minX, node.X), math.Max(maxX, node.X)
		minY, maxY = math.Min(minY, node.Y), math.Max(maxY, node.Y)
	}
	spanX, spanY := maxX-minX, maxY-minY
	if spanX == 0 {
		spanX = 1
	}
	if spanY == 0 {
		spanY = 1
	}
	edges := make([]ap.Edge[int64], 0, count*candidateLimit+(cellCount-count)*cellCount)
	for i, node := range nodes {
		idealX, idealY := 0.0, 0.0
		if columns > 1 {
			idealX = (node.X - minX) / spanX * float64(columns-1)
		}
		if rows > 1 {
			idealY = (node.Y - minY) / spanY * float64(rows-1)
		}
		for _, option := range nearestCells(idealX, idealY, columns, rows, candidateLimit) {
			edges = append(edges, ap.Edge[int64]{U: i, V: option.cell, Cost: int64(math.Round(option.cost * 1e6))})
		}
	}
	for row := count; row < cellCount; row++ {
		for column := 0; column < cellCount; column++ {
			edges = append(edges, ap.Edge[int64]{U: row, V: column, Cost: 0})
		}
	}
	solver, err := lsap.NewSparse[int64](cellCount, edges)
	if err != nil {
		return nil, false, err
	}
	permutation, err := solver.Assign()
	if errors.Is(err, ap.ErrInfeasible) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	assignment := make([]int, count)
	for i := 0; i < count; i++ {
		if permutation[i] < 0 || permutation[i] >= cellCount {
			return nil, false, errors.New("graphlayout: sparse LSAP returned an out-of-range column")
		}
		assignment[i] = permutation[i]
	}
	return assignment, true, nil
}

func assignGridCells(ctx context.Context, nodes []Node, columns, rows int) ([]int, error) {
	candidateLimit := columns * rows
	if candidateLimit > 24 {
		candidateLimit = 24
	}
	for attempt := 0; attempt < 8; attempt++ {
		assignment, assigned, err := minCostAssignmentFast(ctx, nodes, columns, rows, candidateLimit)
		if err != nil {
			return nil, err
		}
		if assigned {
			return assignment, nil
		}
		candidateLimit *= 2
		if candidateLimit > columns*rows {
			candidateLimit = columns * rows
		}
	}
	return nil, errors.New("graphlayout: no complete grid assignment")
}

func applyGridAssignment(nodes []Node, assignment []int, columns, rows int, cell float64) {
	for i := range nodes {
		cellIndex := assignment[i]
		nodes[i].X = (float64(cellIndex%columns) - float64(columns-1)/2) * cell
		nodes[i].Y = (float64(cellIndex/columns) - float64(rows-1)/2) * cell
	}
}

// neighborhoodTargets is one quadratic-placement iteration: every connected
// node moves toward the weighted centroid of its neighbours, with a quarter of
// its current cell coordinate retained to keep the placement stable.
func neighborhoodTargets(nodes []Node, edges []Edge) []Node {
	targets := append([]Node(nil), nodes...)
	index := make(map[string]int, len(nodes))
	for i := range nodes {
		index[nodes[i].ID] = i
	}
	sumX := make([]float64, len(nodes))
	sumY := make([]float64, len(nodes))
	sumWeight := make([]float64, len(nodes))
	for _, edge := range edges {
		if edge.SourceID == edge.TargetID {
			continue
		}
		source, sourceOK := index[edge.SourceID]
		target, targetOK := index[edge.TargetID]
		if !sourceOK || !targetOK {
			continue
		}
		weight := float64(edge.Weight)
		if weight < 1 {
			weight = 1
		}
		sumX[source] += weight * nodes[target].X
		sumY[source] += weight * nodes[target].Y
		sumWeight[source] += weight
		sumX[target] += weight * nodes[source].X
		sumY[target] += weight * nodes[source].Y
		sumWeight[target] += weight
	}
	for i := range nodes {
		if sumWeight[i] == 0 {
			continue
		}
		targets[i].X = 0.25*nodes[i].X + 0.75*sumX[i]/sumWeight[i]
		targets[i].Y = 0.25*nodes[i].Y + 0.75*sumY[i]/sumWeight[i]
	}
	return targets
}

func refineWirelength(ctx context.Context, nodes []Node, edges []Edge) (int, error) {
	count := len(nodes)
	index := make(map[string]int, count)
	for i := range nodes {
		index[nodes[i].ID] = i
	}
	type neighbor struct {
		index  int
		weight float64
	}
	neighbors := make([][]neighbor, count)
	for _, edge := range edges {
		if edge.SourceID == edge.TargetID {
			continue
		}
		source, sourceOK := index[edge.SourceID]
		target, targetOK := index[edge.TargetID]
		if !sourceOK || !targetOK {
			continue
		}
		weight := edge.Weight
		if weight < 1 {
			weight = 1
		}
		neighbors[source] = append(neighbors[source], neighbor{index: target, weight: float64(weight)})
		neighbors[target] = append(neighbors[target], neighbor{index: source, weight: float64(weight)})
	}
	localCost := func(position int) float64 {
		node := nodes[position]
		var cost float64
		for _, other := range neighbors[position] {
			cost += other.weight * math.Hypot(node.X-nodes[other.index].X, node.Y-nodes[other.index].Y)
		}
		return cost
	}
	state := uint32(0x9e3779b1)
	random := func() float64 {
		state = state*1664525 + 1013904223
		return float64(state) / 4294967296
	}
	attempts := count * 350
	if attempts < 2000 {
		attempts = 2000
	}
	if attempts > 600000 {
		attempts = 600000
	}
	swaps := 0
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return swaps, err
			}
		}
		left := int(random() * float64(count))
		right := int(random() * float64(count))
		if left == right {
			continue
		}
		before := localCost(left) + localCost(right)
		nodes[left].X, nodes[right].X = nodes[right].X, nodes[left].X
		nodes[left].Y, nodes[right].Y = nodes[right].Y, nodes[left].Y
		after := localCost(left) + localCost(right)
		if after < before-1e-9 {
			swaps++
		} else {
			nodes[left].X, nodes[right].X = nodes[right].X, nodes[left].X
			nodes[left].Y, nodes[right].Y = nodes[right].Y, nodes[left].Y
		}
	}
	return swaps, nil
}

// SolveEDA legalizes a continuous placement onto a deterministic grid using a
// min-cost-flow assignment, then makes deterministic local swaps to reduce
// weighted total wirelength. It returns ErrInvalidInput for malformed or
// over-limit inputs and a non-nil error when no complete assignment exists.
func SolveEDA(nodes []Node, edges []Edge, cell float64) (Result, error) {
	return SolveEDAContext(context.Background(), nodes, edges, cell)
}

// SolveEDAContext is SolveEDA with cooperative cancellation for a daemon
// request. The solver periodically checks ctx during candidate construction,
// flow augmentation, and local swaps.
func SolveEDAContext(ctx context.Context, nodes []Node, edges []Edge, cell float64) (Result, error) {
	if len(nodes) > MaxEDANodes || len(edges) > MaxEDAEdges {
		return Result{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if math.IsNaN(cell) || math.IsInf(cell, 0) || cell < 0 || cell > MaxEDACell {
		return Result{}, ErrInvalidInput
	}
	if len(nodes) == 0 {
		return Result{Algorithm: "eda", Cell: cell, Nodes: []Node{}}, nil
	}
	if cell == 0 {
		cell = DefaultEDACell
	}
	seen := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if node.ID == "" || math.IsNaN(node.X) || math.IsInf(node.X, 0) || math.IsNaN(node.Y) || math.IsInf(node.Y, 0) {
			return Result{}, ErrInvalidInput
		}
		if math.Abs(node.X) > MaxCoordinateAbs || math.Abs(node.Y) > MaxCoordinateAbs {
			return Result{}, ErrInvalidInput
		}
		if _, exists := seen[node.ID]; exists {
			return Result{}, ErrInvalidInput
		}
		seen[node.ID] = struct{}{}
	}
	for _, edge := range edges {
		if edge.SourceID == "" || edge.TargetID == "" || edge.Weight < 0 || edge.Weight > MaxEDAWeight {
			return Result{}, ErrInvalidInput
		}
	}
	arrangement := append([]Node(nil), nodes...)
	before := weightedTWL(arrangement, edges)
	crossingsBefore, crossingsOK := countEdgeCrossings(arrangement, edges)
	if math.IsNaN(before) || math.IsInf(before, 0) {
		return Result{}, ErrInvalidInput
	}
	columns := int(math.Ceil(math.Sqrt(float64(len(arrangement)))))
	if columns < 1 {
		columns = 1
	}
	rows := (len(arrangement) + columns - 1) / columns
	working := append([]Node(nil), arrangement...)
	best := append([]Node(nil), arrangement...)
	bestTWL := math.Inf(1)
	bestSwaps := 0
	rounds := 0
	for round := 0; round < edaRefinementRounds; round++ {
		if round > 0 {
			working = neighborhoodTargets(working, edges)
		}
		assignment, err := assignGridCells(ctx, working, columns, rows)
		if err != nil {
			return Result{}, err
		}
		applyGridAssignment(working, assignment, columns, rows, cell)
		swaps, err := refineWirelength(ctx, working, edges)
		if err != nil {
			return Result{}, err
		}
		roundTWL := weightedTWL(working, edges)
		rounds++
		if roundTWL < bestTWL {
			bestTWL = roundTWL
			bestSwaps = swaps
			best = append(best[:0], working...)
		}
	}
	arrangement = best
	swaps := bestSwaps
	after := weightedTWL(arrangement, edges)
	crossingsAfter := 0
	if crossingsOK {
		crossingsAfter, _ = countEdgeCrossings(arrangement, edges)
	}
	if math.IsNaN(after) || math.IsInf(after, 0) {
		return Result{}, ErrInvalidInput
	}
	for _, node := range arrangement {
		if math.IsNaN(node.X) || math.IsInf(node.X, 0) || math.IsNaN(node.Y) || math.IsInf(node.Y, 0) {
			return Result{}, ErrInvalidInput
		}
	}
	return Result{
		Algorithm:         "eda",
		Cell:              cell,
		Columns:           columns,
		Rows:              rows,
		TWLBefore:         before,
		TWLAfter:          after,
		Swaps:             swaps,
		Rounds:            rounds,
		CrossingsBefore:   crossingsBefore,
		CrossingsAfter:    crossingsAfter,
		CrossingsMeasured: crossingsOK,
		Nodes:             arrangement,
	}, nil
}
