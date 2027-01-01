// Package tensortest lays out models for the tests of the model runtimes.
package tensortest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// Install puts version 1 of a model into root as ext's store lays it out, for the
// tests of the adapters, and returns the model's path. The manifest has the digest
// of reviewed.
func Install(t interface {
	Helper()
	Fatal(...any)
}, root, provider, name string, model, reviewed []byte) string {
	t.Helper()
	directory := filepath.Join(root, provider, name, "1")
	path := filepath.Join(directory, "model.onnx")
	digest := sha256.Sum256(reviewed)
	manifest, err := json.Marshal(map[string]any{
		"apiVersion": "content.model/v1", "provider": provider, "name": name, "version": "1",
		"artifacts": []map[string]string{{"role": "model", "file": "model.onnx", "sha256": hex.EncodeToString(digest[:])}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, model, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "manifest.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
