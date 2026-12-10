package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const modelName = "bge-m3:latest"
const dimensions = 1024

type Embedder struct {
	BaseURL string
	Client  *http.Client
}

func NewEmbedder() Embedder {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("OLLAMA_URL")), "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:11434"
	}
	return Embedder{BaseURL: baseURL, Client: &http.Client{Timeout: 90 * time.Second}}
}

func (e Embedder) request(ctx context.Context, method, path string, payload any, target any) error {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := e.Client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return errors.New("Ollama response exceeds 1 MiB")
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Ollama HTTP %d", response.StatusCode)
	}
	return json.Unmarshal(data, target)
}

func (e Embedder) Digest(ctx context.Context) (string, error) {
	var tags struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := e.request(ctx, http.MethodGet, "/api/tags", nil, &tags); err != nil {
		return "", err
	}
	for _, model := range tags.Models {
		if model.Name == modelName && model.Digest != "" {
			return model.Digest, nil
		}
	}
	return "", fmt.Errorf("install %s with ollama pull bge-m3", modelName)
}

func (e Embedder) Embed(ctx context.Context, text string) ([]float32, error) {
	if strings.TrimSpace(text) == "" || len(text) > 8000 {
		return nil, errors.New("text must contain 1..8000 bytes")
	}
	var result struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	err := e.request(ctx, http.MethodPost, "/api/embed", map[string]any{
		"model": modelName, "input": text, "truncate": false,
	}, &result)
	if err != nil {
		return nil, err
	}
	if len(result.Embeddings) != 1 {
		return nil, errors.New("expected exactly one embedding")
	}
	v := result.Embeddings[0]
	if len(v) != dimensions {
		return nil, fmt.Errorf("expected %d dimensions, got %d", dimensions, len(v))
	}
	if _, err := Compare(v, v); err != nil {
		return nil, err
	}
	return v, nil
}
