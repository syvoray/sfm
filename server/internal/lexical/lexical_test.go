// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package lexical_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/lexical"
)

func TestTokenize(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"IMG_2034-final.v2.pdf", []string{"img", "2034", "final", "v2", "pdf"}},
		{"IMG2034.JPG", []string{"img2034", "img", "2034", "jpg"}},
		{"contratoAluguel", []string{"contratoaluguel", "contrato", "aluguel"}},
		{"HTMLParser", []string{"htmlparser", "html", "parser"}},
		{"2023-11-22 Relatório Fiscal.PDF", []string{"2023", "11", "22", "relatorio", "fiscal", "pdf"}},
		{"Onde falo do reajuste do aluguel em 2023?", []string{"falo", "reajuste", "aluguel", "2023"}},
		{"the quick brown fox is not in the box", []string{"quick", "brown", "fox", "box"}},
		{"Cláusula 5ª — Do reajuste…", []string{"clausula", "5a", "reajuste"}},
		{"ﬁnal ﬂuxo", []string{"final", "fluxo"}},
		{"São João / AÇÃO", []string{"joao", "acao"}},
		{strings.Repeat("x", 64) + " " + strings.Repeat("y", 65) + " ok", []string{strings.Repeat("x", 64), "ok"}},
	}
	for _, tc := range cases {
		if got := lexical.Tokenize(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Tokenize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{"", "o que é", "  -- // ..  "} {
		if got := lexical.Tokenize(in); len(got) != 0 {
			t.Errorf("Tokenize(%q) = %q, want no terms", in, got)
		}
	}
}

func TestFold(t *testing.T) {
	if got := lexical.Fold("Relatório AÇÃO Ñandú"); got != "relatorio acao nandu" {
		t.Errorf("Fold = %q", got)
	}
}

func TestTermIndexIsFNV1a32(t *testing.T) {
	for term, want := range map[string]uint32{"img": 2229740804, "aluguel": 4234011758, "reajuste": 768270968} {
		if got := lexical.TermIndex(term); got != want {
			t.Errorf("TermIndex(%q) = %d, want %d", term, got, want)
		}
	}
}

func TestDocumentSaturatesTermFrequency(t *testing.T) {
	got := lexical.Document("Aluguel ALUGUEL aluguél reajuste")
	want := lexical.Vector{Indices: []uint32{768270968, 4234011758}, Values: []float32{1, 1.5714285}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Document = %+v, want %+v", got, want)
	}
	if v := lexical.Document(strings.Repeat("aluguel ", 1000)); v.Values[0] >= lexical.K1+1 {
		t.Errorf("weight %v is not below K1+1", v.Values[0])
	}
}

func TestQueryWeighsEachTermOnce(t *testing.T) {
	got := lexical.Query("aluguel aluguel reajuste do")
	want := lexical.Vector{Indices: []uint32{768270968, 4234011758}, Values: []float32{1, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Query = %+v, want %+v", got, want)
	}
}

func TestEmptyVector(t *testing.T) {
	for _, s := range []string{"", "o que é", "the of and", "??? !!!"} {
		if v := lexical.Document(s); !v.Empty() || len(v.Values) != 0 {
			t.Errorf("Document(%q) = %+v, want empty", s, v)
		}
		if v := lexical.Query(s); !v.Empty() {
			t.Errorf("Query(%q) = %+v, want empty", s, v)
		}
	}
	if lexical.Document("pdf").Empty() {
		t.Error("a vector with a term must not be empty")
	}
}
