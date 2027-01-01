package tensor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/webong/ext/pkg/ext-go/engine/plugin"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/guest/author"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/transport/jsonline"
)

// Runtime is a product that runs .onnx models.
type Runtime interface {
	// Load loads a model for one of the contract's devices, or for the runtime's
	// default if device is empty. It fails with ErrDevice rather than use another one.
	Load(path, device string) (Model, error)
}

// Model is a loaded model. Its calls never overlap.
type Model interface {
	Infer(inputs []Tensor) ([]Tensor, error)
	Close() error
}

// Serve runs the adapter as an ext.intelligence.tensor/v1 guest over stdio until the
// host closes it. Its ID is the provider of the models it runs.
func Serve(ctx context.Context, id, version string, runtime Runtime) error {
	revision, err := executableDigest()
	if err != nil {
		return err
	}
	registry, err := author.New(plugin.Identity{ID: id, Revision: revision, Version: version})
	if err != nil {
		return err
	}
	server := &server{provider: id, runtime: runtime}
	defer server.unload()
	if err := register(registry, server); err != nil {
		return err
	}
	guest, err := registry.Guest(author.Options{Authorize: authorize})
	if err != nil {
		return err
	}
	return jsonline.ServeStdio(ctx, guest)
}

// authorize admits the host that started this process: it holds the pipe, and
// it decides which of its own callers may use the adapter.
func authorize(ctx context.Context, _ plugin.Request) error { return ctx.Err() }

func executableDigest() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return fileDigest(path)
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func register(registry *author.Registry, server *server) error {
	method := author.Method[RequestEnvelope[InferRequest], ResponseEnvelope[InferResponse]]{
		Contract:  plugin.ContractRef{Name: ContractName, Version: ContractVersion},
		Operation: plugin.Operation{Name: OperationInfer, Surface: "action"},
		ValidateInput: func(request RequestEnvelope[InferRequest]) error {
			_, err := request.Open(OperationInfer)
			return err
		},
	}
	return author.Register(registry, method, func(ctx context.Context, _ plugin.Request, request RequestEnvelope[InferRequest]) (ResponseEnvelope[InferResponse], error) {
		response, err := server.infer(ctx, *request.Data)
		return NewResponse(OperationInfer, response), wireError(err)
	})
}

func wireError(err error) error {
	if err == nil {
		return nil
	}
	code := CodeOperationFailed
	if errors.Is(err, ErrInvalid) || errors.Is(err, ErrDevice) {
		code = CodeInvalidInput
	}
	message := err.Error()
	return &plugin.RemoteError{Code: code, Message: strings.ToValidUTF8(message[:min(len(message), 1024)], "")}
}

// server keeps the last model it used loaded.
type server struct {
	provider string
	runtime  Runtime

	mu    sync.Mutex
	model Model
	key   string // the model's device, and what its files looked like when they were checked
}

func (s *server) unload() {
	if s.model != nil {
		_ = s.model.Close()
		s.model, s.key = nil, ""
	}
}

func (s *server) infer(ctx context.Context, request InferRequest) (InferResponse, error) {
	if err := request.Validate(); err != nil {
		return InferResponse{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return InferResponse{}, err
	}
	installed, err := s.resolve(request.Root, request.Reference)
	if err != nil {
		return InferResponse{}, err
	}
	if key := request.Device + "\n" + installed.stamp; s.model == nil || s.key != key {
		s.unload()
		if err := installed.verify(); err != nil {
			return InferResponse{}, err
		}
		if s.model, err = s.runtime.Load(installed.path, request.Device); err != nil {
			s.model = nil
			return InferResponse{}, err
		}
		s.key = key
	}
	outputs, err := s.model.Infer(request.Inputs)
	if err != nil {
		return InferResponse{}, err
	}
	response := InferResponse{Outputs: outputs}
	if err := response.Validate(); err != nil {
		return InferResponse{}, fmt.Errorf("the model's output: %w", err)
	}
	return response, nil
}

type installedModel struct {
	path    string            // the .onnx file
	stamp   string            // changes when the manifest or a file does
	digests map[string]string // by path
}

// resolve reads the manifest of a model in ext's store layout. It follows no links.
func (s *server) resolve(root, value string) (installedModel, error) {
	reference, err := parseReference(value)
	if err != nil {
		return installedModel{}, err
	}
	if reference.provider != s.provider {
		return installedModel{}, fmt.Errorf("%w: this provider runs the models of %q", ErrInvalid, s.provider)
	}
	directory := root
	for _, next := range []string{"", reference.provider, reference.name, reference.version} {
		directory = filepath.Join(directory, next)
		if info, err := os.Lstat(directory); err != nil || !info.IsDir() {
			return installedModel{}, fmt.Errorf("%w: the model is not installed", ErrInvalid)
		}
	}
	var manifest struct {
		APIVersion string `json:"apiVersion"`
		Provider   string `json:"provider"`
		Name       string `json:"name"`
		Version    string `json:"version"`
		Artifacts  []struct {
			Role   string `json:"role"`
			File   string `json:"file"`
			SHA256 string `json:"sha256"`
		} `json:"artifacts"`
	}
	path := filepath.Join(directory, "manifest.json")
	stamp, size, err := stampOf(path)
	if err != nil || size > 64<<10 {
		return installedModel{}, fmt.Errorf("%w: the model has no usable manifest", ErrInvalid)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return installedModel{}, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.APIVersion != "content.model/v1" ||
		(reference != struct{ provider, name, version string }{manifest.Provider, manifest.Name, manifest.Version}) {
		return installedModel{}, fmt.Errorf("%w: the manifest is not this model's", ErrInvalid)
	}
	model := installedModel{stamp: stamp + "\n" + string(data), digests: map[string]string{}}
	for _, artifact := range manifest.Artifacts {
		if !part.MatchString(artifact.File) {
			return installedModel{}, fmt.Errorf("%w: a model file's name is not allowed", ErrInvalid)
		}
		path := filepath.Join(directory, artifact.File)
		stamp, _, err := stampOf(path)
		if err != nil {
			return installedModel{}, fmt.Errorf("%w: a model file is missing", ErrInvalid)
		}
		model.stamp += "\n" + stamp
		model.digests[path] = artifact.SHA256
		if artifact.Role == "model" {
			if model.path != "" || filepath.Ext(path) != ".onnx" {
				return installedModel{}, fmt.Errorf("%w: expected one .onnx model", ErrInvalid)
			}
			model.path = path
		}
	}
	if model.path == "" {
		return installedModel{}, fmt.Errorf("%w: expected one .onnx model", ErrInvalid)
	}
	return model, nil
}

func (m installedModel) verify() error {
	for path, want := range m.digests {
		if got, err := fileDigest(path); err != nil {
			return err
		} else if got != want {
			return fmt.Errorf("%w: a model file is not the one that was installed", ErrInvalid)
		}
	}
	return nil
}

func stampOf(path string) (string, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s is not a file", filepath.Base(path))
	}
	return fmt.Sprintf("%s %d %d", path, info.Size(), info.ModTime().UnixNano()), info.Size(), nil
}
