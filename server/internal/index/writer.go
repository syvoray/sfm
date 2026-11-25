// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"fmt"
	"slices"

	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Writer is the only code that writes to Qdrant.
type Writer struct{ c *qdrant.Client }

// NewWriter writes through c.
func NewWriter(c *qdrant.Client) *Writer { return &Writer{c: c} }

// CreateCollections creates both collections of t, unless they exist: the named dense vector
// (cosine, original on disk) when t has a model, the sparse "lex" vector with the IDF modifier,
// quantization per t.Quantization kept in RAM, payload on disk, and the payload indexes with
// space_id as tenant. A creation stopped halfway completes on the next call: the indexes missing
// from the payload schema are created then.
func (w *Writer) CreateCollections(ctx context.Context, t Target) error {
	for _, c := range []struct {
		name, dense string
		indexes     map[string]qdrant.FieldType
	}{{t.FilesCollection, VectorCard, FilesIndexes}, {t.ChunksCollection, VectorDense, ChunksIndexes}} {
		if err := w.createCollection(ctx, t, c.name, c.dense); err != nil {
			return err
		}
		if err := w.createIndexes(ctx, c.name, c.indexes); err != nil {
			return err
		}
	}
	return nil
}

func (w *Writer) createCollection(ctx context.Context, t Target, name, dense string) error {
	exists, err := w.c.CollectionExists(ctx, name)
	if err != nil {
		return fmt.Errorf("index: check collection %s: %w", name, err)
	}
	if exists {
		return nil
	}
	req := &qdrant.CreateCollection{
		CollectionName: name,
		SparseVectorsConfig: qdrant.NewSparseVectorsConfig(map[string]*qdrant.SparseVectorParams{
			VectorLex: {Modifier: qdrant.Modifier_Idf.Enum()},
		}),
		OnDiskPayload: qdrant.PtrOf(true),
	}
	if t.HasModel() {
		req.VectorsConfig = qdrant.NewVectorsConfigMap(map[string]*qdrant.VectorParams{
			dense: {Size: uint64(t.Model.Dimension), Distance: qdrant.Distance_Cosine, OnDisk: qdrant.PtrOf(true)},
		})
	}
	switch t.Quantization {
	case "scalar":
		req.QuantizationConfig = qdrant.NewQuantizationScalar(&qdrant.ScalarQuantization{
			Type: qdrant.QuantizationType_Int8, Quantile: qdrant.PtrOf(float32(0.99)), AlwaysRam: qdrant.PtrOf(true),
		})
	case "binary":
		req.QuantizationConfig = qdrant.NewQuantizationBinary(&qdrant.BinaryQuantization{AlwaysRam: qdrant.PtrOf(true)})
	}
	if err := w.c.CreateCollection(ctx, req); err != nil {
		return fmt.Errorf("index: create collection %s: %w", name, err)
	}
	return nil
}

func (w *Writer) createIndexes(ctx context.Context, name string, indexes map[string]qdrant.FieldType) error {
	info, err := w.c.GetCollectionInfo(ctx, name)
	if err != nil {
		return fmt.Errorf("index: read collection %s: %w", name, err)
	}
	schema := info.GetPayloadSchema()
	fields := make([]string, 0, len(indexes))
	for f := range indexes {
		fields = append(fields, f)
	}
	slices.Sort(fields)
	for _, field := range fields {
		if schema[field] != nil {
			continue
		}
		req := &qdrant.CreateFieldIndexCollection{
			CollectionName: name, Wait: qdrant.PtrOf(true), FieldName: field, FieldType: qdrant.PtrOf(indexes[field]),
		}
		if field == "space_id" {
			req.FieldIndexParams = qdrant.NewPayloadIndexParamsUUID(&qdrant.UuidIndexParams{IsTenant: qdrant.PtrOf(true)})
		}
		if _, err := w.c.CreateFieldIndex(ctx, req); err != nil {
			return fmt.Errorf("index: index %s of %s: %w", field, name, err)
		}
	}
	return nil
}

// DropCollections deletes both collections of t; a missing one is not an error.
func (w *Writer) DropCollections(ctx context.Context, t Target) error {
	for _, name := range []string{t.FilesCollection, t.ChunksCollection} {
		if err := w.c.DeleteCollection(ctx, name); err != nil && status.Code(err) != codes.NotFound {
			return fmt.Errorf("index: drop collection %s: %w", name, err)
		}
	}
	return nil
}

// PointAliases points both aliases of prefix at t's collections in one atomic operation.
func (w *Writer) PointAliases(ctx context.Context, prefix string, t Target) error {
	existing, err := w.c.ListAliases(ctx)
	if err != nil {
		return fmt.Errorf("index: list aliases: %w", err)
	}
	has := map[string]bool{}
	for _, a := range existing {
		has[a.GetAliasName()] = true
	}
	files, chunks := Aliases(prefix)
	var ops []*qdrant.AliasOperations
	for _, a := range []struct{ alias, collection string }{{files, t.FilesCollection}, {chunks, t.ChunksCollection}} {
		if has[a.alias] {
			ops = append(ops, qdrant.NewAliasDelete(a.alias))
		}
		ops = append(ops, qdrant.NewAliasCreate(a.alias, a.collection))
	}
	if err := w.c.UpdateAliases(ctx, ops); err != nil {
		return fmt.Errorf("index: point the aliases at generation %d: %w", t.Generation, err)
	}
	return nil
}
