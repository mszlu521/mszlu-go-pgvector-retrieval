package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"
)

type Dataset struct {
	Name      string     `json:"name"`
	Documents []Document `json:"documents"`
	Queries   []struct {
		ID                 string   `json:"id"`
		Principal          string   `json:"principal"`
		Text               string   `json:"text"`
		Expected           []string `json:"expected"`
		ExpectedNoEvidence bool     `json:"expectedNoEvidence"`
	} `json:"queries"`
}

func loadDataset(path string) (Dataset, error) {
	var data Dataset
	file, err := os.Open(path)
	if err != nil {
		return data, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&data); err != nil {
		return data, err
	}
	if data.Name == "" || len(data.Documents) == 0 || len(data.Queries) == 0 {
		return data, errors.New("dataset requires name, documents and queries")
	}
	for _, doc := range data.Documents {
		if err = doc.Validate(); err != nil {
			return data, fmt.Errorf("document %s: %w", doc.ID, err)
		}
	}
	for _, q := range data.Queries {
		if q.ID == "" || q.Principal == "" || q.Text == "" || (len(q.Expected) == 0 && !q.ExpectedNoEvidence) {
			return data, errors.New("each query requires an id, principal, text and a labeled target or explicit no-evidence label")
		}
	}
	return data, nil
}

func vectorsFor(ctx context.Context, embedder Embedder, chunks []string) ([][]float32, error) {
	result := make([][]float32, 0, len(chunks))
	for _, chunk := range chunks {
		v, err := embedder.Embed(ctx, chunk)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, nil
}

func main() {
	command := flag.String("command", "", "init, import, search, withdraw, indexes, evaluate")
	dataPath := flag.String("data", "data/support.json", "course dataset path")
	documentID := flag.String("document", "", "document id")
	principal := flag.String("principal", "", "explicit search principal")
	question := flag.String("question", "", "search question")
	mode := flag.String("mode", "exact", "exact or ann")
	k := flag.Int("k", 3, "maximum result count")
	flag.Parse()
	if err := run(*command, *dataPath, *documentID, *principal, *question, *mode, *k); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(command, path, documentID, principal, question, mode string, k int) error {
	switch command {
	case "init", "import", "search", "evaluate", "withdraw", "indexes":
	default:
		return fmt.Errorf("unknown command %q", strings.TrimSpace(command))
	}
	if command == "search" {
		if question == "" {
			return errors.New("-question is required")
		}
		if principal == "" {
			return errors.New("-principal is required; access is never inferred from a browser")
		}
	}
	if command == "withdraw" && strings.TrimSpace(documentID) == "" {
		return errors.New("-document is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	embedder := NewEmbedder()
	digest := ""
	if command == "import" || command == "search" || command == "evaluate" {
		var err error
		digest, err = embedder.Digest(ctx)
		if err != nil {
			return err
		}
	}
	pool, err := Open(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	switch command {
	case "init":
		if _, err = pool.Exec(ctx, "SELECT 1"); err == nil {
			fmt.Println("PostgreSQL ready; migrations and pgvector access can be checked separately")
		}
		return err
	case "import":
		data, loadErr := loadDataset(path)
		if loadErr != nil {
			return loadErr
		}
		found := false
		for _, doc := range data.Documents {
			if doc.ID != documentID && documentID != "" {
				continue
			}
			found = true
			vectors, vectorErr := vectorsFor(ctx, embedder, doc.Chunks)
			if vectorErr != nil {
				return vectorErr
			}
			if replaceErr := Replace(ctx, pool, doc, digest, vectors); replaceErr != nil {
				return replaceErr
			}
			fmt.Printf("stored %s v%d chunks=%d model=%s\n", doc.ID, doc.Version, len(doc.Chunks), modelName)
		}
		if !found {
			return fmt.Errorf("document %q not found in dataset", documentID)
		}
		return nil
	case "search":
		vector, embedErr := embedder.Embed(ctx, question)
		if embedErr != nil {
			return embedErr
		}
		hits, elapsed, searchErr := Search(ctx, pool, principal, digest, vector, k, mode)
		if searchErr != nil {
			return searchErr
		}
		for i, h := range hits {
			fmt.Printf("%d\t%.4f\t%s\t%s\n", i+1, h.Distance, h.Document, h.Body)
		}
		fmt.Printf("mode=%s hits=%d elapsed=%s\n", mode, len(hits), elapsed.Round(time.Millisecond))
		return nil
	case "evaluate":
		data, loadErr := loadDataset(path)
		if loadErr != nil {
			return loadErr
		}
		var relevant, found, reciprocal float64
		var noEvidence, noEvidenceReturned int
		latencies := make([]time.Duration, 0, len(data.Queries))
		for _, q := range data.Queries {
			v, embedErr := embedder.Embed(ctx, q.Text)
			if embedErr != nil {
				return embedErr
			}
			hits, elapsed, searchErr := Search(ctx, pool, q.Principal, digest, v, k, mode)
			if searchErr != nil {
				return searchErr
			}
			latencies = append(latencies, elapsed)
			if q.ExpectedNoEvidence {
				noEvidence++
				if len(hits) > 0 {
					noEvidenceReturned++
				}
				continue
			}
			expected := map[string]bool{}
			for _, id := range q.Expected {
				expected[id] = true
			}
			relevant += float64(len(expected))
			seen := map[string]bool{}
			queryMRR := 0.0
			for rank, hit := range hits {
				if expected[hit.Document] && !seen[hit.Document] {
					found++
					seen[hit.Document] = true
					if queryMRR == 0 {
						queryMRR = 1 / float64(rank+1)
					}
				}
			}
			reciprocal += queryMRR
		}
		recall := 0.0
		if relevant > 0 {
			recall = found / relevant
		}
		mrr := reciprocal / float64(len(data.Queries)-noEvidence)
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		percentile := func(p float64) time.Duration {
			if len(latencies) == 0 {
				return 0
			}
			index := int(math.Ceil(p*float64(len(latencies)))) - 1
			if index < 0 {
				index = 0
			}
			return latencies[index]
		}
		fmt.Printf("dataset=%s model=%s k=%d mode=%s labeled=%d relevant=%g found=%g recall_at_k=%.4f mrr=%.4f no_evidence=%d false_returns=%d sql_p50=%s sql_p95=%s\n", data.Name, digest, k, mode, len(data.Queries)-noEvidence, relevant, found, recall, mrr, noEvidence, noEvidenceReturned, percentile(0.50).Round(time.Microsecond), percentile(0.95).Round(time.Microsecond))
		return nil
	case "withdraw":
		if err = Withdraw(ctx, pool, documentID); err == nil {
			fmt.Printf("withdrew %s\n", documentID)
		}
		return err
	case "indexes":
		_, err = pool.Exec(ctx, "CREATE INDEX IF NOT EXISTS knowledge_chunks_hnsw_cosine_idx ON knowledge_chunks USING hnsw (embedding vector_cosine_ops) WITH (m=16, ef_construction=64)")
		if err == nil {
			_, err = pool.Exec(ctx, "CREATE INDEX IF NOT EXISTS knowledge_chunks_ivfflat_cosine_idx ON knowledge_chunks USING ivfflat (embedding vector_cosine_ops) WITH (lists=10)")
		}
		if err == nil {
			fmt.Println("created HNSW and IVFFlat cosine indexes; inspect EXPLAIN before comparing plans")
		}
		return err
	default:
		panic("command validation must reject unknown commands")
	}
}
