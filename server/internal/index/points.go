// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/lexical"
)

// Point is one point to write. A nil Dense or an empty Lex leaves that vector out.
type Point struct {
	ID      uuid.UUID
	Dense   []float32
	Lex     lexical.Vector
	Payload map[string]any
}

// Batch sizes of the writes and reads.
const (
	pointBatch  = 128  // points per upsert or vector update
	nodeBatch   = 256  // nodes per batched payload update
	scrollBatch = 1000 // points per page when collecting the nodes of a deletion
	denseBatch  = 64   // dense vectors per read: 1 MiB at 4096 dimensions
)

// Every write waits until Qdrant applied it (wait=true).

// Upsert writes whole points: their vectors and payload replace what the points had. A point
// without any vector (a text without a term, a target without a model) is stored with none.
func (w *Writer) Upsert(ctx context.Context, collection, denseName string, points []Point) error {
	for start := 0; start < len(points); start += pointBatch {
		batch := points[start:min(start+pointBatch, len(points))]
		structs := make([]*qdrant.PointStruct, 0, len(batch))
		for _, p := range batch {
			payload, err := PayloadValues(p.Payload)
			if err != nil {
				return fmt.Errorf("index: point %s: %w", p.ID, err)
			}
			vectors := map[string]*qdrant.Vector{}
			if p.Dense != nil {
				vectors[denseName] = qdrant.NewVectorDense(p.Dense)
			}
			if !p.Lex.Empty() {
				vectors[VectorLex] = qdrant.NewVectorSparse(p.Lex.Indices, p.Lex.Values)
			}
			structs = append(structs, &qdrant.PointStruct{Id: pointID(p.ID), Vectors: qdrant.NewVectorsMap(vectors), Payload: payload})
		}
		if _, err := w.c.Upsert(ctx, &qdrant.UpsertPoints{CollectionName: collection, Wait: qdrant.PtrOf(true), Points: structs}); err != nil {
			return fmt.Errorf("index: upsert %d points into %s: %w", len(structs), collection, err)
		}
	}
	return nil
}

// OverwritePayload replaces the payload of one point and keeps its vectors.
func (w *Writer) OverwritePayload(ctx context.Context, collection string, id uuid.UUID, payload map[string]any) error {
	values, err := PayloadValues(payload)
	if err != nil {
		return fmt.Errorf("index: point %s: %w", id, err)
	}
	if _, err := w.c.OverwritePayload(ctx, &qdrant.SetPayloadPoints{
		CollectionName: collection, Wait: qdrant.PtrOf(true), Payload: values, PointsSelector: qdrant.NewPointsSelector(pointID(id)),
	}); err != nil {
		return fmt.Errorf("index: overwrite the payload of %s in %s: %w", id, collection, err)
	}
	return nil
}

// SetPayload merges fields into the payload of one point.
func (w *Writer) SetPayload(ctx context.Context, collection string, id uuid.UUID, fields map[string]any) error {
	values, err := PayloadValues(fields)
	if err != nil {
		return fmt.Errorf("index: point %s: %w", id, err)
	}
	if _, err := w.c.SetPayload(ctx, &qdrant.SetPayloadPoints{
		CollectionName: collection, Wait: qdrant.PtrOf(true), Payload: values, PointsSelector: qdrant.NewPointsSelector(pointID(id)),
	}); err != nil {
		return fmt.Errorf("index: set the payload of %s in %s: %w", id, collection, err)
	}
	return nil
}

// SetPayloadByNodes merges fields into every point of each node (filter node_id), 256 nodes per request.
func (w *Writer) SetPayloadByNodes(ctx context.Context, collection string, fields map[uuid.UUID]map[string]any) error {
	nodes := make([]uuid.UUID, 0, len(fields))
	for id := range fields {
		nodes = append(nodes, id)
	}
	slices.SortFunc(nodes, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for start := 0; start < len(nodes); start += nodeBatch {
		batch := nodes[start:min(start+nodeBatch, len(nodes))]
		ops := make([]*qdrant.PointsUpdateOperation, 0, len(batch))
		for _, id := range batch {
			values, err := PayloadValues(fields[id])
			if err != nil {
				return fmt.Errorf("index: node %s: %w", id, err)
			}
			ops = append(ops, qdrant.NewPointsUpdateSetPayload(&qdrant.PointsUpdateOperation_SetPayload{
				Payload: values, PointsSelector: qdrant.NewPointsSelectorFilter(nodeFilter(id)),
			}))
		}
		if _, err := w.c.UpdateBatch(ctx, &qdrant.UpdateBatchPoints{CollectionName: collection, Wait: qdrant.PtrOf(true), Operations: ops}); err != nil {
			return fmt.Errorf("index: set the payload of %d nodes in %s: %w", len(batch), collection, err)
		}
	}
	return nil
}

// SetLex replaces the sparse vector of one point; an empty vector removes it.
func (w *Writer) SetLex(ctx context.Context, collection string, id uuid.UUID, lex lexical.Vector) error {
	if lex.Empty() {
		if _, err := w.c.DeleteVectors(ctx, &qdrant.DeletePointVectors{
			CollectionName: collection, Wait: qdrant.PtrOf(true), PointsSelector: qdrant.NewPointsSelector(pointID(id)),
			Vectors: &qdrant.VectorsSelector{Names: []string{VectorLex}},
		}); err != nil {
			return fmt.Errorf("index: remove the sparse vector of %s in %s: %w", id, collection, err)
		}
		return nil
	}
	if _, err := w.c.UpdateVectors(ctx, &qdrant.UpdatePointVectors{
		CollectionName: collection, Wait: qdrant.PtrOf(true), Points: []*qdrant.PointVectors{{
			Id: pointID(id), Vectors: qdrant.NewVectorsMap(map[string]*qdrant.Vector{VectorLex: qdrant.NewVectorSparse(lex.Indices, lex.Values)}),
		}},
	}); err != nil {
		return fmt.Errorf("index: set the sparse vector of %s in %s: %w", id, collection, err)
	}
	return nil
}

// SetDense sets the dense vector of points and keeps everything else.
func (w *Writer) SetDense(ctx context.Context, collection, denseName string, vectors map[uuid.UUID][]float32) error {
	ids := make([]uuid.UUID, 0, len(vectors))
	for id := range vectors {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for start := 0; start < len(ids); start += pointBatch {
		batch := ids[start:min(start+pointBatch, len(ids))]
		points := make([]*qdrant.PointVectors, 0, len(batch))
		for _, id := range batch {
			points = append(points, &qdrant.PointVectors{
				Id: pointID(id), Vectors: qdrant.NewVectorsMap(map[string]*qdrant.Vector{denseName: qdrant.NewVectorDense(vectors[id])}),
			})
		}
		if _, err := w.c.UpdateVectors(ctx, &qdrant.UpdatePointVectors{CollectionName: collection, Wait: qdrant.PtrOf(true), Points: points}); err != nil {
			return fmt.Errorf("index: set %d dense vectors in %s: %w", len(points), collection, err)
		}
	}
	return nil
}

// Delete removes points by id.
func (w *Writer) Delete(ctx context.Context, collection string, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	pids := make([]*qdrant.PointId, len(ids))
	for i, id := range ids {
		pids[i] = pointID(id)
	}
	if _, err := w.c.Delete(ctx, &qdrant.DeletePoints{CollectionName: collection, Wait: qdrant.PtrOf(true), Points: qdrant.NewPointsSelectorIDs(pids)}); err != nil {
		return fmt.Errorf("index: delete %d points from %s: %w", len(ids), collection, err)
	}
	return nil
}

// DeleteNode removes the points of a node and of every node below it (node_id or ancestors) and
// returns the node ids those points belonged to.
func (w *Writer) DeleteNode(ctx context.Context, collection string, nodeID uuid.UUID) ([]uuid.UUID, error) {
	filter := &qdrant.Filter{Should: []*qdrant.Condition{
		qdrant.NewMatch("node_id", nodeID.String()), qdrant.NewMatch("ancestors", nodeID.String()),
	}}
	seen := map[uuid.UUID]bool{}
	var nodes []uuid.UUID
	var offset *qdrant.PointId
	for {
		points, next, err := w.c.ScrollAndOffset(ctx, &qdrant.ScrollPoints{
			CollectionName: collection, Filter: filter, Offset: offset, Limit: qdrant.PtrOf(uint32(scrollBatch)),
			WithPayload: qdrant.NewWithPayloadInclude("node_id"),
		})
		if err != nil {
			return nil, fmt.Errorf("index: points of node %s in %s: %w", nodeID, collection, err)
		}
		for _, p := range points {
			id, err := uuid.Parse(p.GetPayload()["node_id"].GetStringValue())
			if err == nil && !seen[id] {
				seen[id] = true
				nodes = append(nodes, id)
			}
		}
		if next == nil || len(points) == 0 {
			break
		}
		offset = next
	}
	if _, err := w.c.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: collection, Wait: qdrant.PtrOf(true), Points: qdrant.NewPointsSelectorFilter(filter),
	}); err != nil {
		return nil, fmt.Errorf("index: delete the points of node %s from %s: %w", nodeID, collection, err)
	}
	return nodes, nil
}

// Dense reads stored dense vectors, 64 per request so that no answer nears gRPC's message limit;
// points without one are absent from the map.
func (w *Writer) Dense(ctx context.Context, collection, denseName string, ids []uuid.UUID) (map[uuid.UUID][]float32, error) {
	out := map[uuid.UUID][]float32{}
	for start := 0; start < len(ids); start += denseBatch {
		batch := ids[start:min(start+denseBatch, len(ids))]
		pids := make([]*qdrant.PointId, len(batch))
		for i, id := range batch {
			pids[i] = pointID(id)
		}
		points, err := w.c.Get(ctx, &qdrant.GetPoints{CollectionName: collection, Ids: pids, WithVectors: qdrant.NewWithVectorsInclude(denseName)})
		if err != nil {
			return nil, fmt.Errorf("index: read %d dense vectors from %s: %w", len(batch), collection, err)
		}
		for _, p := range points {
			id, err := uuid.Parse(p.GetId().GetUuid())
			if err != nil {
				continue
			}
			if data := p.GetVectors().GetVectors().GetVectors()[denseName].GetDense().GetData(); len(data) > 0 {
				out[id] = data
			}
		}
	}
	return out, nil
}

// Existing reports which of the ids have a point in the collection, 1000 ids per request.
func (w *Writer) Existing(ctx context.Context, collection string, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	for start := 0; start < len(ids); start += scrollBatch {
		batch := ids[start:min(start+scrollBatch, len(ids))]
		pids := make([]*qdrant.PointId, len(batch))
		for i, id := range batch {
			pids[i] = pointID(id)
		}
		points, err := w.c.Get(ctx, &qdrant.GetPoints{CollectionName: collection, Ids: pids})
		if err != nil {
			return nil, fmt.Errorf("index: read %d points of %s: %w", len(batch), collection, err)
		}
		for _, p := range points {
			if id, err := uuid.Parse(p.GetId().GetUuid()); err == nil {
				out[id] = true
			}
		}
	}
	return out, nil
}

// MissingPoint reports Qdrant's answer to an update by id of a point it does not have (NotFound,
// "No point with id ... found"), as opposed to a missing collection, which is NotFound too.
func MissingPoint(err error) bool {
	st, ok := status.FromError(err) // a gRPC status, wrapped or not
	return ok && st.Code() == codes.NotFound && strings.Contains(st.Message(), "No point with id")
}

func pointID(id uuid.UUID) *qdrant.PointId { return qdrant.NewID(id.String()) }

// nodeFilter selects the points of one node.
func nodeFilter(id uuid.UUID) *qdrant.Filter {
	return &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch("node_id", id.String())}}
}
