// Package graphlayout contains bounded, deterministic graph-placement helpers
// that are too expensive for the browser. It has no cache or provider access.
package graphlayout

import (
	"context"
	"errors"
	"math"
)

const (
	DefaultEDACell   = 42.0
	MaxEDANodes      = 20000
	MaxEDAEdges      = 60000
	MaxEDAWeight     = 1000000
	MaxEDACell       = 1000
	MaxCoordinateAbs = 1000000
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
	Algorithm string  `json:"algorithm"`
	Cell      float64 `json:"cell"`
	Columns   int     `json:"columns"`
	Rows      int     `json:"rows"`
	TWLBefore float64 `json:"twl_before"`
	TWLAfter  float64 `json:"twl_after"`
	Swaps     int     `json:"swaps"`
	Nodes     []Node  `json:"nodes"`
}

type flowEdge struct {
	to       int
	reverse  int
	capacity int
	cost     float64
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

func minCostAssignment(ctx context.Context, nodes []Node, columns, rows, candidateLimit int) ([]int, bool, error) {
	count := len(nodes)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	cellCount := columns * rows
	source := 0
	nodeOffset := 1
	cellOffset := nodeOffset + count
	sink := cellOffset + cellCount
	vertexCount := sink + 1
	graph := make([][]flowEdge, vertexCount)
	addEdge := func(from, to, capacity int, cost float64) {
		graph[from] = append(graph[from], flowEdge{to: to, reverse: len(graph[to]), capacity: capacity, cost: cost})
		graph[to] = append(graph[to], flowEdge{to: from, reverse: len(graph[from]) - 1, capacity: 0, cost: -cost})
	}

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
	for i, node := range nodes {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
		}
		addEdge(source, nodeOffset+i, 1, 0)
		idealX, idealY := 0.0, 0.0
		if columns > 1 {
			idealX = (node.X - minX) / spanX * float64(columns-1)
		}
		if rows > 1 {
			idealY = (node.Y - minY) / spanY * float64(rows-1)
		}
		for _, option := range nearestCells(idealX, idealY, columns, rows, candidateLimit) {
			addEdge(nodeOffset+i, cellOffset+option.cell, 1, option.cost)
		}
	}
	for cell := 0; cell < cellCount; cell++ {
		addEdge(cellOffset+cell, sink, 1, 0)
	}

	potentials := make([]float64, vertexCount)
	distance := make([]float64, vertexCount)
	previousVertex := make([]int, vertexCount)
	previousEdge := make([]int, vertexCount)
	type heapItem struct {
		distance float64
		vertex   int
	}
	items := make([]heapItem, 0, vertexCount)
	pushItem := func(item heapItem) {
		items = append(items, item)
		index := len(items) - 1
		for index > 0 {
			parent := (index - 1) >> 1
			if items[parent].distance <= item.distance {
				break
			}
			items[index] = items[parent]
			index = parent
		}
		items[index] = item
	}
	popItem := func() heapItem {
		first := items[0]
		last := items[len(items)-1]
		items = items[:len(items)-1]
		if len(items) > 0 {
			index := 0
			for {
				left := index*2 + 1
				if left >= len(items) {
					break
				}
				right := left + 1
				child := left
				if right < len(items) && items[right].distance < items[left].distance {
					child = right
				}
				if items[child].distance >= last.distance {
					break
				}
				items[index] = items[child]
				index = child
			}
			items[index] = last
		}
		return first
	}
	flow := 0
	for flow < count {
		if flow%32 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
		}
		for i := range distance {
			distance[i] = math.Inf(1)
			previousVertex[i] = -1
		}
		distance[source] = 0
		items = items[:0]
		pushItem(heapItem{distance: 0, vertex: source})
		for len(items) > 0 {
			current := popItem()
			if current.distance != distance[current.vertex] {
				continue
			}
			for edgeIndex := range graph[current.vertex] {
				edge := &graph[current.vertex][edgeIndex]
				if edge.capacity == 0 {
					continue
				}
				nextDistance := current.distance + edge.cost + potentials[current.vertex] - potentials[edge.to]
				if nextDistance < distance[edge.to]-1e-12 {
					distance[edge.to] = nextDistance
					previousVertex[edge.to] = current.vertex
					previousEdge[edge.to] = edgeIndex
					pushItem(heapItem{distance: nextDistance, vertex: edge.to})
				}
			}
		}
		if math.IsInf(distance[sink], 1) {
			return nil, false, nil
		}
		for vertex := range potentials {
			if !math.IsInf(distance[vertex], 1) {
				potentials[vertex] += distance[vertex]
			}
		}
		vertex := sink
		for vertex != source {
			from := previousVertex[vertex]
			if from < 0 {
				return nil, false, nil
			}
			edge := &graph[from][previousEdge[vertex]]
			edge.capacity--
			graph[vertex][edge.reverse].capacity++
			vertex = from
		}
		flow++
	}

	assignment := make([]int, count)
	for i := range assignment {
		assignment[i] = -1
	}
	for i := 0; i < count; i++ {
		for _, edge := range graph[nodeOffset+i] {
			if edge.to < cellOffset || edge.to >= cellOffset+cellCount {
				continue
			}
			if edge.capacity == 0 {
				assignment[i] = edge.to - cellOffset
				break
			}
		}
		if assignment[i] < 0 {
			return nil, false, nil
		}
	}
	return assignment, true, nil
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
	attempts := count * 90
	if attempts < 2000 {
		attempts = 2000
	}
	if attempts > 160000 {
		attempts = 160000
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
	if math.IsNaN(before) || math.IsInf(before, 0) {
		return Result{}, ErrInvalidInput
	}
	columns := int(math.Ceil(math.Sqrt(float64(len(arrangement)))))
	if columns < 1 {
		columns = 1
	}
	rows := (len(arrangement) + columns - 1) / columns
	candidateLimit := columns * rows
	if candidateLimit > 24 {
		candidateLimit = 24
	}
	var assignment []int
	assigned := false
	for attempt := 0; attempt < 4 && !assigned; attempt++ {
		var err error
		assignment, assigned, err = minCostAssignment(ctx, arrangement, columns, rows, candidateLimit)
		if err != nil {
			return Result{}, err
		}
		candidateLimit *= 2
		if candidateLimit > columns*rows {
			candidateLimit = columns * rows
		}
	}
	if !assigned {
		return Result{}, errors.New("graphlayout: no complete grid assignment")
	}
	for i := range arrangement {
		cellIndex := assignment[i]
		arrangement[i].X = (float64(cellIndex%columns) - float64(columns-1)/2) * cell
		arrangement[i].Y = (float64(cellIndex/columns) - float64(rows-1)/2) * cell
	}
	swaps, err := refineWirelength(ctx, arrangement, edges)
	if err != nil {
		return Result{}, err
	}
	after := weightedTWL(arrangement, edges)
	if math.IsNaN(after) || math.IsInf(after, 0) {
		return Result{}, ErrInvalidInput
	}
	for _, node := range arrangement {
		if math.IsNaN(node.X) || math.IsInf(node.X, 0) || math.IsNaN(node.Y) || math.IsInf(node.Y, 0) {
			return Result{}, ErrInvalidInput
		}
	}
	return Result{
		Algorithm: "eda",
		Cell:      cell,
		Columns:   columns,
		Rows:      rows,
		TWLBefore: before,
		TWLAfter:  after,
		Swaps:     swaps,
		Nodes:     arrangement,
	}, nil
}
