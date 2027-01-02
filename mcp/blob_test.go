package mcp_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
)

const blobPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func TestMCPBlobResource(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte(`---
type: Note
title: "Note"
keywords:
  - note
---

# Note
`), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(blobPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	executor := operations.New("test", engine.Options{})
	result := executor.Execute(context.Background(), contractv1.OperationRequest{
		Op:         contractv1.OpIngest,
		Path:       root,
		DB:         db,
		Strict:     true,
		Assets:     true,
		AssetTypes: []string{"image/png"},
	})
	if _, ok := result.(contractv1.SuccessEnvelope); !ok {
		t.Fatalf("ingest failed: %+v", result)
	}

	server, err := mcp.New(executor, mcp.Options{Bundle: root, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	content, err := server.ReadResource(context.Background(), "kumonosu://blob/photo.png")
	if err != nil {
		t.Fatal(err)
	}
	if content.MimeType != "image/png" {
		t.Fatalf("mime type = %q", content.MimeType)
	}
	got, err := base64.StdEncoding.DecodeString(content.Blob)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatal("blob resource bytes did not round-trip")
	}
}

func TestMCPBlobResourceCodecFailures(t *testing.T) {
	root := t.TempDir()
	data, err := base64.StdEncoding.DecodeString(blobPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	executor := operations.New("test", engine.Options{})
	result := executor.Execute(context.Background(), contractv1.OperationRequest{
		Op:         contractv1.OpIngest,
		Path:       root,
		DB:         db,
		Strict:     true,
		Assets:     true,
		AssetTypes: []string{"image/png"},
	})
	if _, ok := result.(contractv1.SuccessEnvelope); !ok {
		t.Fatalf("ingest failed: %+v", result)
	}
	server, err := mcp.New(executor, mcp.Options{Bundle: root, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	for _, test := range []struct {
		name   string
		update string
		want   contractv1.ErrorCode
	}{
		{"missing codec", "body_codec = 'lz4'", contractv1.ErrCodecUnavailable},
		{"corrupt body", "body_compressed = x'00', body_codec = 'zstd'", contractv1.ErrBodyDecode},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := raw.Exec("UPDATE documents SET " + test.update + " WHERE id = 'photo.png'"); err != nil {
				t.Fatal(err)
			}
			_, err := server.ReadResource(context.Background(), "kumonosu://blob/photo.png")
			if err == nil {
				t.Fatal("expected blob resource failure")
			}
			var mcpErr *mcp.Error
			if !errors.As(err, &mcpErr) || mcpErr.Code != test.want {
				t.Fatalf("error = %+v, want code %s", err, test.want)
			}
		})
	}
}
