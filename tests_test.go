package main

import (
	"context"
	"math"
	"os"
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

func TestEmbedderUsesLoopbackByDefaultAndHonorsExplicitURL(t *testing.T) {
	previous, existed := os.LookupEnv("OLLAMA_URL")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("OLLAMA_URL", previous)
		} else {
			_ = os.Unsetenv("OLLAMA_URL")
		}
	})
	_ = os.Unsetenv("OLLAMA_URL")
	if got := NewEmbedder().BaseURL; got != "http://127.0.0.1:11434" {
		t.Fatalf("default URL = %q", got)
	}
	_ = os.Setenv("OLLAMA_URL", " http://host.docker.internal:11434/ ")
	if got := NewEmbedder().BaseURL; got != "http://host.docker.internal:11434" {
		t.Fatalf("configured URL = %q", got)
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

func TestRunRejectsMissingPrincipalBeforeModelOrDatabase(t *testing.T) {
	err := run("search", "", "", "", "refund policy", "exact", 3)
	if err == nil || err.Error() != "-principal is required; access is never inferred from a browser" {
		t.Fatalf("expected principal preflight error, got %v", err)
	}
}

func TestRunRejectsUnknownCommandBeforeModelOrDatabase(t *testing.T) {
	err := run("not-a-command", "", "", "", "", "", 0)
	if err == nil || err.Error() != `unknown command "not-a-command"` {
		t.Fatalf("expected unknown command error, got %v", err)
	}
}
