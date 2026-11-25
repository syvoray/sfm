// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/lexical"
	"github.com/syvoray/sfm/server/internal/testutil/qdranttest"
)

func newChunks(t *testing.T) (*qdrant.Client, *index.Writer, string) {
	t.Helper()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)
	tg := testTarget(prefix, 1, 4, "scalar")
	if err := w.CreateCollections(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	return c, w, tg.ChunksCollection
}

func pointPayload(node uuid.UUID, ancestors ...uuid.UUID) map[string]any {
	anc := []string{}
	for _, a := range ancestors {
		anc = append(anc, a.String())
	}
	return map[string]any{"node_id": node.String(), "space_id": uuid.Nil.String(), "ancestors": anc, "trashed": false}
}

func vectorsOf(t *testing.T, c *qdrant.Client, coll string, id uuid.UUID) (dense []float32, lex []uint32, payload map[string]*qdrant.Value) {
	t.Helper()
	got, err := c.Get(context.Background(), &qdrant.GetPoints{CollectionName: coll, Ids: []*qdrant.PointId{qdrant.NewID(id.String())},
		WithPayload: qdrant.NewWithPayload(true), WithVectors: qdrant.NewWithVectors(true)})
	if err != nil || len(got) != 1 {
		t.Fatalf("Get %s: %v (%d points)", id, err, len(got))
	}
	vm := got[0].GetVectors().GetVectors().GetVectors()
	return vm[index.VectorDense].GetDense().GetData(), vm[index.VectorLex].GetSparse().GetIndices(), got[0].GetPayload()
}

func TestUpsertSparseOnlyThenDense(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	p, node := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: p, Lex: lexical.Document("reajuste do aluguel"), Payload: pointPayload(node)},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := c.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: ptr(true),
		Filter: &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewHasVector(index.VectorDense)}}})
	if err != nil || n != 0 {
		t.Fatalf("points with a dense vector = %d, %v; want 0", n, err)
	}
	if err := w.SetDense(ctx, coll, index.VectorDense, map[uuid.UUID][]float32{p: {1, 0, 0, 0}}); err != nil {
		t.Fatal(err)
	}
	dense, lex, payload := vectorsOf(t, c, coll, p)
	if len(dense) != 4 || len(lex) != 2 || payload["node_id"].GetStringValue() != node.String() {
		t.Errorf("after SetDense: dense %v, lex %v, payload %v", dense, lex, payload)
	}
}

func TestPointWithoutAnyVector(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	p := uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{{ID: p, Lex: lexical.Document("o que é"), Payload: pointPayload(uuid.New())}}); err != nil {
		t.Fatalf("a point whose text has no term must still be stored: %v", err)
	}
	if err := w.SetLex(ctx, coll, p, lexical.Document("contrato")); err != nil {
		t.Fatal(err)
	}
	if _, lex, _ := vectorsOf(t, c, coll, p); len(lex) != 1 {
		t.Errorf("lex = %v", lex)
	}
	if err := w.SetLex(ctx, coll, p, lexical.Vector{}); err != nil {
		t.Fatal(err)
	}
	if _, lex, _ := vectorsOf(t, c, coll, p); len(lex) != 0 {
		t.Errorf("an empty lex vector must remove the stored one: %v", lex)
	}
}

func TestPayloadUpdatesKeepVectorsButUpsertReplacesThem(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	p, node := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: p, Dense: []float32{0, 1, 0, 0}, Lex: lexical.Document("aluguel"), Payload: pointPayload(node)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.OverwritePayload(ctx, coll, p, map[string]any{"node_id": node.String(), "name": "novo.pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetPayload(ctx, coll, p, map[string]any{"trashed": true}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetLex(ctx, coll, p, lexical.Document("aluguel reajuste")); err != nil {
		t.Fatal(err)
	}
	dense, lex, payload := vectorsOf(t, c, coll, p)
	if len(dense) != 4 || len(lex) != 2 {
		t.Errorf("payload and lex updates must keep the dense vector: dense %v, lex %v", dense, lex)
	}
	if payload["name"].GetStringValue() != "novo.pdf" || !payload["trashed"].GetBoolValue() || payload["ancestors"] != nil {
		t.Errorf("payload = %v; want overwritten, then merged", payload)
	}
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{{ID: p, Lex: lexical.Document("aluguel"), Payload: pointPayload(node)}}); err != nil {
		t.Fatal(err)
	}
	if dense, _, _ := vectorsOf(t, c, coll, p); len(dense) != 0 {
		t.Errorf("Upsert replaces the vectors, so the index never upserts an existing point: dense %v", dense)
	}
}

func TestSetPayloadByNodes(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	n1, n2 := uuid.New(), uuid.New()
	var pts []index.Point
	for _, n := range []uuid.UUID{n1, n1, n1, n2} {
		pts = append(pts, index.Point{ID: uuid.New(), Lex: lexical.Document("x"), Payload: pointPayload(n)})
	}
	if err := w.Upsert(ctx, coll, index.VectorDense, pts); err != nil {
		t.Fatal(err)
	}
	if err := w.SetPayloadByNodes(ctx, coll, map[uuid.UUID]map[string]any{
		n1: {"trashed": true}, n2: {"path": "/x"},
	}); err != nil {
		t.Fatal(err)
	}
	count := func(f *qdrant.Filter) uint64 {
		n, err := c.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: ptr(true), Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(&qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatchBool("trashed", true)}}); n != 3 {
		t.Errorf("trashed points = %d, want 3", n)
	}
	if n := count(&qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch("node_id", n2.String()), qdrant.NewMatchBool("trashed", false)}}); n != 1 {
		t.Errorf("n2 must keep trashed=false and gain path: %d", n)
	}
}

func TestDeleteNodeRemovesSubtree(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	folder, sub := uuid.New(), uuid.New()
	child, grandchild, other := uuid.New(), uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: uuid.New(), Lex: lexical.Document("a"), Payload: pointPayload(child, folder)},
		{ID: uuid.New(), Lex: lexical.Document("b"), Payload: pointPayload(grandchild, folder, sub)},
		{ID: uuid.New(), Lex: lexical.Document("c"), Payload: pointPayload(other)},
	}); err != nil {
		t.Fatal(err)
	}
	nodes, err := w.DeleteNode(ctx, coll, folder)
	slices.SortFunc(nodes, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	want := []uuid.UUID{child, grandchild}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	if err != nil || !slices.Equal(nodes, want) {
		t.Errorf("DeleteNode = %v, %v; want %v", nodes, err, want)
	}
	if n, _ := c.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: ptr(true)}); n != 1 {
		t.Errorf("points left = %d, want only the other node's", n)
	}
}

func TestDenseReadsStoredVectors(t *testing.T) {
	ctx := context.Background()
	_, w, coll := newChunks(t)
	with, without := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: with, Dense: []float32{0, 0, 1, 0}, Lex: lexical.Document("a"), Payload: pointPayload(uuid.New())},
		{ID: without, Lex: lexical.Document("b"), Payload: pointPayload(uuid.New())},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := w.Dense(ctx, coll, index.VectorDense, []uuid.UUID{with, without, uuid.New()})
	if err != nil || len(got) != 1 || !slices.Equal(got[with], []float32{0, 0, 1, 0}) {
		t.Errorf("Dense = %v, %v", got, err)
	}
}

func TestMissingPoint(t *testing.T) {
	lost := status.Error(codes.NotFound, "Not found: No point with id 1f0c7c1e-0000-7000-8000-000000000001 found")
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"a point Qdrant does not have", lost, true},
		{"wrapped", fmt.Errorf("index: set the payload: %w", lost), true},
		{"a missing collection", status.Error(codes.NotFound, "Not found: Collection `sfm_files` doesn't exist!"), false},
		{"another code", status.Error(codes.InvalidArgument, "No point with id 1 found"), false},
		{"not a gRPC error", errors.New("No point with id 1 found"), false},
		{"no error", nil, false},
	}
	for _, tc := range cases {
		if got := index.MissingPoint(tc.err); got != tc.want {
			t.Errorf("%s: MissingPoint = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestExistingReportsThePointsQdrantHas(t *testing.T) {
	ctx := context.Background()
	_, w, coll := newChunks(t)
	a, b := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{{ID: a, Payload: pointPayload(uuid.New())}}); err != nil {
		t.Fatal(err)
	}
	got, err := w.Existing(ctx, coll, []uuid.UUID{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if !got[a] || got[b] || len(got) != 1 {
		t.Errorf("Existing = %v, want only %s", got, a)
	}
	if got, err := w.Existing(ctx, coll, nil); err != nil || len(got) != 0 {
		t.Errorf("Existing(nil) = %v, %v", got, err)
	}
}
