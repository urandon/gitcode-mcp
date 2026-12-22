package graphlayout

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestSolveEDAReassignsCornerExampleToGrid(t *testing.T) {
	nodes := []Node{{ID: "a", X: 0, Y: 0}, {ID: "b", X: 10, Y: 0}, {ID: "c", X: 0, Y: 10}, {ID: "d", X: 10, Y: 10}}
	result, err := SolveEDA(nodes, nil, 42)
	if err != nil {
		t.Fatal(err)
	}
	if result.Columns != 2 || result.Rows != 2 || result.Cell != 42 {
		t.Fatalf("unexpected grid: %+v", result)
	}
	want := []Node{{ID: "a", X: -21, Y: -21}, {ID: "b", X: 21, Y: -21}, {ID: "c", X: -21, Y: 21}, {ID: "d", X: 21, Y: 21}}
	if !reflect.DeepEqual(result.Nodes, want) {
		t.Fatalf("corner assignment mismatch: %+v", result.Nodes)
	}
}

func TestSolveEDADeterministicForCoincidentPath(t *testing.T) {
	makeNodes := func() []Node {
		nodes := make([]Node, 9)
		for i := range nodes {
			nodes[i] = Node{ID: string(rune('a' + i))}
		}
		return nodes
	}
	edges := make([]Edge, 8)
	for i := range edges {
		edges[i] = Edge{SourceID: string(rune('a' + i)), TargetID: string(rune('a' + i + 1))}
	}
	first, err := SolveEDA(makeNodes(), edges, DefaultEDACell)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SolveEDA(makeNodes(), edges, DefaultEDACell)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("SolveEDA is not deterministic: %+v != %+v", first, second)
	}
	seen := make(map[[2]float64]struct{})
	for _, node := range first.Nodes {
		position := [2]float64{node.X, node.Y}
		if _, exists := seen[position]; exists {
			t.Fatalf("duplicate cell: %+v", position)
		}
		seen[position] = struct{}{}
	}
}

func TestSolveEDARejectsMalformedInputs(t *testing.T) {
	if _, err := SolveEDA([]Node{{ID: "", X: 0, Y: 0}}, nil, DefaultEDACell); err != ErrInvalidInput {
		t.Fatalf("empty id: %v", err)
	}
	if _, err := SolveEDA([]Node{{ID: "a", X: math.NaN()}}, nil, DefaultEDACell); err != ErrInvalidInput {
		t.Fatalf("NaN coordinate: %v", err)
	}
	if _, err := SolveEDA([]Node{{ID: "a", X: 0, Y: 0}, {ID: "a", X: 1, Y: 1}}, nil, DefaultEDACell); err != ErrInvalidInput {
		t.Fatalf("duplicate id: %v", err)
	}
	if _, err := SolveEDA([]Node{{ID: "a", X: 0, Y: 0}}, nil, 1e308); err != ErrInvalidInput {
		t.Fatalf("unsafe cell: %v", err)
	}
	if _, err := SolveEDA([]Node{{ID: "a", X: 1e308, Y: 0}}, nil, DefaultEDACell); err != ErrInvalidInput {
		t.Fatalf("unsafe coordinate: %v", err)
	}
	if _, err := SolveEDA([]Node{{ID: "a", X: 0, Y: 0}}, []Edge{{SourceID: "a", TargetID: "a", Weight: -1}}, DefaultEDACell); err != ErrInvalidInput {
		t.Fatalf("negative weight: %v", err)
	}
	if _, err := SolveEDA(make([]Node, MaxEDANodes+1), nil, DefaultEDACell); err != ErrInvalidInput {
		t.Fatalf("over-limit node count: %v", err)
	}
}

func TestSolveEDAContextHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := SolveEDAContext(ctx, []Node{{ID: "a", X: 0, Y: 0}}, nil, DefaultEDACell)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: %v", err)
	}
}

func BenchmarkSolveEDA1410(b *testing.B) {
	nodes := make([]Node, 1410)
	for i := range nodes {
		angle := float64(i) * 2.399963
		radius := math.Sqrt(float64(i)) * 30
		nodes[i] = Node{ID: string(rune('a'+i%26)) + "-" + string(rune('a'+(i/26)%26)) + "-" + string(rune('a'+(i/676)%26)), X: math.Cos(angle) * radius, Y: math.Sin(angle) * radius}
	}
	edges := make([]Edge, 2662)
	for i := range edges {
		edges[i] = Edge{SourceID: nodes[i%len(nodes)].ID, TargetID: nodes[(i*197+43)%len(nodes)].ID, Weight: 1}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copyNodes := append([]Node(nil), nodes...)
		if _, err := SolveEDA(copyNodes, edges, DefaultEDACell); err != nil {
			b.Fatal(err)
		}
	}
}
