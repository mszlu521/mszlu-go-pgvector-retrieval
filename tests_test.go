package main

import (
	"context"
	"math"
	"testing"
)

func TestDocumentRequiresExplicitOwnerAndVersion(t *testing.T) {
	d := Document{ID: "refund", Version: 1, Owner: "public", Visibility: "public", Chunks: []string{"refund policy"}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Visibility = "private"
	if err := d.Validate(); err == nil {
		t.Fatal("private document with public owner must fail")
	}
}

func TestEmbeddingRejectsInvalidTextAndBadDimensions(t *testing.T) {
	if _, err := (Embedder{}).Embed(context.Background(), " "); err == nil {
		t.Fatal("empty text accepted")
	}
	if _, err := Compare([]float32{1}, []float32{float32(math.NaN())}); err == nil {
		t.Fatal("NaN accepted")
	}
}

func TestMetricSortingAndZeroCosine(t *testing.T) {
	q, b, c := []float32{1, 0}, []float32{0, 2}, []float32{10, 0}
	mb, err := Compare(q, b)
	if err != nil {
		t.Fatal(err)
	}
	mc, err := Compare(q, c)
	if err != nil {
		t.Fatal(err)
	}
	if !(mb.L2 < mc.L2 && mc.CosineDistance < mb.CosineDistance && mc.InnerProduct > mb.InnerProduct) {
		t.Fatalf("unexpected order: B=%+v C=%+v", mb, mc)
	}
	if _, err = Compare(q, []float32{0, 0}); err == nil {
		t.Fatal("zero cosine vector accepted")
	}
}

func TestDatasetIsComplete(t *testing.T) {
	d, err := loadDataset("data/support.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Documents) != 4 || len(d.Queries) != 5 {
		t.Fatalf("got %d documents and %d queries", len(d.Documents), len(d.Queries))
	}
}
