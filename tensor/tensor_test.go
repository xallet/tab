package tensor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/webong/ext/pkg/ext-go/engine/plugin"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/guest/author"
	"xallet.app/tab/tensor/tensortest"
)

func TestContractCases(t *testing.T) {
	data, err := os.ReadFile("testdata/v1/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" { // where /models has no drive, so it isn't absolute
		data = bytes.ReplaceAll(data, []byte(`"root": "/models"`), []byte(`"root": "C:/models"`))
	}
	var suite struct {
		Cases []struct {
			Name, Definition string
			Value            json.RawMessage
			Valid            bool
		}
		Envelopes []struct {
			Name, Operation, Kind string
			Envelope              json.RawMessage
			Valid                 bool
		}
	}
	if err := json.Unmarshal(data, &suite); err != nil || len(suite.Cases) == 0 || len(suite.Envelopes) == 0 {
		t.Fatalf("%v, %d cases, %d envelopes", err, len(suite.Cases), len(suite.Envelopes))
	}
	types := map[string]func() interface{ Validate() error }{
		"Tensor":        func() interface{ Validate() error } { return new(Tensor) },
		"InferRequest":  func() interface{ Validate() error } { return new(InferRequest) },
		"InferResponse": func() interface{ Validate() error } { return new(InferResponse) },
	}
	for _, c := range suite.Cases {
		t.Run(c.Definition+"/"+c.Name, func(t *testing.T) {
			value := types[c.Definition]()
			decoder := json.NewDecoder(bytes.NewReader(c.Value))
			decoder.DisallowUnknownFields()
			err := decoder.Decode(value)
			if err == nil {
				err = value.Validate()
			}
			if (err == nil) != c.Valid {
				t.Errorf("valid = %v, error = %v", c.Valid, err)
			}
		})
	}
	for _, c := range suite.Envelopes {
		t.Run(c.Operation+" "+c.Kind+"/"+c.Name, func(t *testing.T) {
			var err error
			if c.Kind == "request" {
				var request RequestEnvelope[json.RawMessage]
				if err = plugin.Decode(c.Envelope, &request); err == nil {
					_, err = request.Open(c.Operation)
				}
			} else {
				var response ResponseEnvelope[json.RawMessage]
				if err = plugin.Decode(c.Envelope, &response); err == nil {
					_, err = response.Open(c.Operation)
				}
			}
			if (err == nil) != c.Valid {
				t.Errorf("opened with %v", err)
			}
		})
	}
}

// fakeRuntime's models return their input. It has no gpu.
type fakeRuntime struct{ loads, open int }

func (f *fakeRuntime) Load(path, device string) (Model, error) {
	if device == "gpu" {
		return nil, ErrDevice
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	f.loads++
	f.open++
	return fakeModel{f}, nil
}

type fakeModel struct{ runtime *fakeRuntime }

func (fakeModel) Infer(inputs []Tensor) ([]Tensor, error) { return inputs, nil }
func (m fakeModel) Close() error                          { m.runtime.open--; return nil }

func TestServerKeepsTheLastModel(t *testing.T) {
	root := t.TempDir()
	fake := &fakeRuntime{}
	server := &server{provider: "fake", runtime: fake}
	infer := func(name, device string) error {
		t.Helper()
		request := InferRequest{Root: root, Reference: "fake/" + name + "@1", Device: device, Inputs: []Tensor{FromFloat32([]int{2}, []float32{1, 2})}}
		response, err := server.infer(t.Context(), request)
		if err == nil && !reflect.DeepEqual(response.Outputs, request.Inputs) {
			t.Errorf("outputs are %+v", response.Outputs)
		}
		return err
	}
	expect := func(loads int) {
		t.Helper()
		if fake.loads != loads || fake.open != 1 {
			t.Fatalf("loaded %d times with %d open, want %d with 1", fake.loads, fake.open, loads)
		}
	}
	install := func(name, content, digestOf string) string {
		t.Helper()
		return tensortest.Install(t, root, "fake", name, []byte(content), []byte(digestOf))
	}
	first := install("first", "one", "one")
	install("second", "two", "two")
	for _, step := range []struct {
		name, device string
		loads        int
	}{{"first", "", 1}, {"first", "", 1}, {"first", "cpu", 2}, {"second", "cpu", 3}, {"second", "cpu", 3}, {"first", "", 4}} {
		if err := infer(step.name, step.device); err != nil {
			t.Fatal(err)
		}
		expect(step.loads)
	}

	// Another file under the same digest is refused, though the first is loaded.
	if err := os.WriteFile(first, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := infer("first", ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("a changed model: %v", err)
		}
	}
	install("first", "other", "other")
	if err := infer("first", ""); err != nil {
		t.Fatal(err)
	}
	expect(5)
	if err := infer("first", "gpu"); !errors.Is(err, ErrDevice) {
		t.Fatalf("a device the runtime doesn't have: %v", err)
	}
	if err := infer("missing", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a model that isn't installed: %v", err)
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "fake", "second", "1", "model.onnx"), first); err != nil {
		t.Skip(err)
	}
	if err := infer("first", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a linked model: %v", err)
	}
}

func TestGuestFailsWithTheContractsCodes(t *testing.T) {
	root := t.TempDir()
	tensortest.Install(t, root, "fake", "model", []byte("one"), []byte("one"))
	registry, err := author.New(plugin.Identity{ID: "fake", Revision: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := register(registry, &server{provider: "fake", runtime: &fakeRuntime{}}); err != nil {
		t.Fatal(err)
	}
	_, options, err := registry.Snapshot(author.Options{Authorize: authorize})
	if err != nil {
		t.Fatal(err)
	}
	for device, want := range map[string]string{"": "", "cpu": "", "gpu": CodeInvalidInput, "abacus": CodeInvalidInput} {
		payload, err := json.Marshal(NewRequest(OperationInfer, "call", InferRequest{
			Root: root, Reference: "fake/model@1", Device: device, Inputs: []Tensor{FromFloat32([]int{1}, []float32{1})},
		}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = options.Handler(context.Background(), plugin.Request{
			Contract: plugin.ContractRef{Name: ContractName, Version: ContractVersion}, Operation: OperationInfer, Surface: "action", Payload: payload,
		})
		var remote *plugin.RemoteError
		if got := ""; errors.As(err, &remote) {
			if got = remote.Code; got != want {
				t.Errorf("device %q failed with %v, want %q", device, err, want)
			}
		} else if err != nil || want != "" {
			t.Errorf("device %q failed with %v, want %q", device, err, want)
		}
	}
}
