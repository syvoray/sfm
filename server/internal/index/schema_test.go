// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"reflect"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/testutil/qdranttest"
)

func testTarget(prefix string, gen int64, dim int, quantization string) index.Target {
	m := index.Model{ID: uuid.New(), Family: "fake-embed", Dimension: dim, FormatVersion: "1"}
	if dim == 0 {
		m = index.Model{}
	}
	fp := index.Fingerprint(m)
	files, chunks := index.CollectionNames(prefix, fp, gen)
	return index.Target{ID: uuid.Must(uuid.NewV7()), Generation: gen, State: index.StateActive, Fingerprint: fp,
		Model: m, Quantization: quantization, FilesCollection: files, ChunksCollection: chunks}
}

func TestFingerprint(t *testing.T) {
	m := index.Model{ID: uuid.New(), Family: "qwen3-embedding-8b", Dimension: 4096, FormatVersion: "1"}
	fp := index.Fingerprint(m)
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(fp) {
		t.Fatalf("fingerprint %q", fp)
	}
	moved := m
	moved.ID = uuid.New()
	if index.Fingerprint(moved) != fp {
		t.Error("the same model on another runtime must keep the fingerprint")
	}
	for name, change := range map[string]func(*index.Model){
		"family":    func(m *index.Model) { m.Family = "other-embed" },
		"dimension": func(m *index.Model) { m.Dimension = 1024 },
		"format":    func(m *index.Model) { m.FormatVersion = "2" },
	} {
		c := m
		change(&c)
		if index.Fingerprint(c) == fp {
			t.Errorf("changing the %s must change the fingerprint", name)
		}
	}
	if index.Fingerprint(index.Model{}) == fp {
		t.Error("a sparse-only target has its own fingerprint")
	}
}

func TestCollectionNamesAndAliases(t *testing.T) {
	f, c := index.CollectionNames("sfm", "0123456789abcdef0123", 7)
	if f != "sfm_files_0123456789ab_g7" || c != "sfm_chunks_0123456789ab_g7" {
		t.Errorf("names = %q, %q", f, c)
	}
	if af, ac := index.Aliases("sfm"); af != "sfm_files" || ac != "sfm_chunks" {
		t.Errorf("aliases = %q, %q", af, ac)
	}
}

func TestTargetDimensionAndReduce(t *testing.T) {
	m := ai.EmbedModel{Dimension: 4096}
	for configured, want := range map[int]int{0: 4096, 1024: 1024, 8192: 4096} {
		if got := index.TargetDimension(m, configured); got != want {
			t.Errorf("TargetDimension(4096, %d) = %d, want %d", configured, got, want)
		}
	}
	if got := index.Reduce([]float32{3, 4, 12}, 2); !reflect.DeepEqual(got, []float32{0.6, 0.8}) {
		t.Errorf("Reduce = %v, want [0.6 0.8]", got)
	}
	if got := index.Reduce([]float32{1, 0}, 2); !reflect.DeepEqual(got, []float32{1, 0}) {
		t.Errorf("Reduce of a vector already at size = %v", got)
	}
}

func TestCreateCollectionsWithModel(t *testing.T) {
	ctx := context.Background()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)
	tg := testTarget(prefix, 1, 8, "scalar")
	for i := 0; i < 2; i++ { // the second call finds the collections and leaves them alone
		if err := w.CreateCollections(ctx, tg); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	for coll, dense := range map[string]string{tg.FilesCollection: index.VectorCard, tg.ChunksCollection: index.VectorDense} {
		info, err := c.GetCollectionInfo(ctx, coll)
		if err != nil {
			t.Fatal(err)
		}
		p := info.GetConfig().GetParams()
		v := p.GetVectorsConfig().GetParamsMap().GetMap()[dense]
		if v.GetSize() != 8 || v.GetDistance() != qdrant.Distance_Cosine || !v.GetOnDisk() {
			t.Errorf("%s: dense vector %q = %v", coll, dense, v)
		}
		if lex := p.GetSparseVectorsConfig().GetMap()[index.VectorLex]; lex.GetModifier() != qdrant.Modifier_Idf {
			t.Errorf("%s: lex = %v, want the IDF modifier", coll, lex)
		}
		if !p.GetOnDiskPayload() {
			t.Errorf("%s: payload must be on disk", coll)
		}
		if s := info.GetConfig().GetQuantizationConfig().GetScalar(); s.GetType() != qdrant.QuantizationType_Int8 || !s.GetAlwaysRam() {
			t.Errorf("%s: quantization = %v", coll, info.GetConfig().GetQuantizationConfig())
		}
		schema := info.GetPayloadSchema()
		if sp := schema["space_id"]; sp.GetDataType() != qdrant.PayloadSchemaType_Uuid || !sp.GetParams().GetUuidIndexParams().GetIsTenant() {
			t.Errorf("%s: space_id index = %v, want a tenant UUID index", coll, sp)
		}
		want := index.ChunksIndexes
		if coll == tg.FilesCollection {
			want = index.FilesIndexes
		}
		for field := range want {
			if schema[field] == nil {
				t.Errorf("%s: no payload index on %s", coll, field)
			}
		}
	}
}

func TestCreateCollectionsSparseOnlyAndQuantization(t *testing.T) {
	ctx := context.Background()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)

	sparse := testTarget(prefix, 1, 0, "scalar")
	if err := w.CreateCollections(ctx, sparse); err != nil {
		t.Fatal(err)
	}
	info, _ := c.GetCollectionInfo(ctx, sparse.ChunksCollection)
	if m := info.GetConfig().GetParams().GetVectorsConfig().GetParamsMap().GetMap(); len(m) != 0 {
		t.Errorf("a sparse-only target has no dense vector: %v", m)
	}
	if info.GetConfig().GetParams().GetSparseVectorsConfig().GetMap()[index.VectorLex] == nil {
		t.Error("a sparse-only target still has lex")
	}

	binary := testTarget(prefix, 2, 8, "binary")
	none := testTarget(prefix, 3, 8, "none")
	for _, tg := range []index.Target{binary, none} {
		if err := w.CreateCollections(ctx, tg); err != nil {
			t.Fatal(err)
		}
	}
	if info, _ := c.GetCollectionInfo(ctx, binary.ChunksCollection); info.GetConfig().GetQuantizationConfig().GetBinary() == nil {
		t.Errorf("binary quantization = %v", info.GetConfig().GetQuantizationConfig())
	}
	if info, _ := c.GetCollectionInfo(ctx, none.ChunksCollection); info.GetConfig().GetQuantizationConfig() != nil {
		t.Errorf("no quantization expected, got %v", info.GetConfig().GetQuantizationConfig())
	}
}

func TestPointAliasesSwitchesBothAtOnce(t *testing.T) {
	ctx := context.Background()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)
	a, b := testTarget(prefix, 1, 8, "scalar"), testTarget(prefix, 2, 8, "scalar")
	for _, tg := range []index.Target{a, b} {
		if err := w.CreateCollections(ctx, tg); err != nil {
			t.Fatal(err)
		}
	}
	aliasesOf := func() map[string]string {
		all, err := c.ListAliases(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, al := range all {
			m[al.GetAliasName()] = al.GetCollectionName()
		}
		return m
	}
	files, chunks := index.Aliases(prefix)
	for _, tg := range []index.Target{a, b} {
		if err := w.PointAliases(ctx, prefix, tg); err != nil {
			t.Fatal(err)
		}
		if got := aliasesOf(); got[files] != tg.FilesCollection || got[chunks] != tg.ChunksCollection {
			t.Errorf("after pointing at generation %d: %v", tg.Generation, got)
		}
	}
	for i := 0; i < 2; i++ {
		if err := w.DropCollections(ctx, a); err != nil {
			t.Fatalf("drop %d: %v", i+1, err)
		}
	}
	if ok, _ := c.CollectionExists(ctx, a.ChunksCollection); ok {
		t.Error("the dropped collection still exists")
	}
}
