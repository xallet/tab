package inference

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/webong/ext/pkg/ext-go/engine/plugin"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/validate/jsonschema"
)

var definitions = map[string]reflect.Type{
	"ProviderInfo":          reflect.TypeFor[ProviderInfo](),
	"Health":                reflect.TypeFor[Health](),
	"ModelInfo":             reflect.TypeFor[ModelInfo](),
	"ModelList":             reflect.TypeFor[ModelList](),
	"MediaReference":        reflect.TypeFor[MediaReference](),
	"Part":                  reflect.TypeFor[Part](),
	"ToolDefinition":        reflect.TypeFor[ToolDefinition](),
	"ToolCall":              reflect.TypeFor[ToolCall](),
	"Message":               reflect.TypeFor[Message](),
	"TokenUsage":            reflect.TypeFor[TokenUsage](),
	"Limits":                reflect.TypeFor[Limits](),
	"GenerationRequest":     reflect.TypeFor[GenerationRequest](),
	"GenerationResponse":    reflect.TypeFor[GenerationResponse](),
	"GenerationEvent":       reflect.TypeFor[GenerationEvent](),
	"EmbeddingRequest":      reflect.TypeFor[EmbeddingRequest](),
	"EmbeddingResponse":     reflect.TypeFor[EmbeddingResponse](),
	"TranscriptionRequest":  reflect.TypeFor[TranscriptionRequest](),
	"TranscriptionResponse": reflect.TypeFor[TranscriptionResponse](),
	"SpeechRequest":         reflect.TypeFor[SpeechRequest](),
	"StreamHandle":          reflect.TypeFor[StreamHandle](),
	"StreamOpen":            reflect.TypeFor[StreamOpen](),
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func contractSchemas(t *testing.T) map[string]*jsonschema.Schema {
	t.Helper()
	var document struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	readJSON(t, "testdata/v1/schema.json", &document)
	schemas := map[string]*jsonschema.Schema{}
	for name, bound := range definitions {
		var definition struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(document.Defs[name], &definition); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var want, got []string
		for property := range definition.Properties {
			want = append(want, property)
		}
		for i := range bound.NumField() {
			tag, _, _ := strings.Cut(bound.Field(i).Tag.Get("json"), ",")
			got = append(got, tag)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s has the fields %v, %s has %v", name, want, bound, got)
		}
		wrapped, err := json.Marshal(map[string]any{"$ref": "#/$defs/" + name, "$defs": document.Defs})
		if err != nil {
			t.Fatal(err)
		}
		if schemas[name], err = jsonschema.Compile(wrapped); err != nil {
			t.Fatalf("schema %s: %v", name, err)
		}
	}
	return schemas
}

func TestContractCases(t *testing.T) {
	schemas := contractSchemas(t)
	var suite struct {
		Cases []struct {
			Name, Definition string
			Value            json.RawMessage
			Valid            bool
		}
	}
	readJSON(t, "testdata/v1/cases.json", &suite)
	if len(suite.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range suite.Cases {
		bound := definitions[c.Definition]
		if bound == nil {
			continue
		}
		t.Run(c.Definition+"/"+c.Name, func(t *testing.T) {
			value := reflect.New(bound)
			decoder := json.NewDecoder(bytes.NewReader(c.Value))
			decoder.DisallowUnknownFields()
			err := decoder.Decode(value.Interface())
			rules, checked := value.Interface().(interface{ Validate() error })
			if err == nil && checked {
				err = rules.Validate()
			}
			if !c.Valid {
				if err == nil && checked {
					t.Error("accepted")
				}
				return
			}
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			encoded, err := json.Marshal(value.Interface())
			if err != nil {
				t.Fatal(err)
			}
			if err := schemas[c.Definition].Validate(encoded); err != nil {
				t.Errorf("encoded as %s: %v", encoded, err)
			}
		})
	}
}

func TestEnvelopes(t *testing.T) {
	schemas := contractSchemas(t)
	var contract struct {
		Operations []struct{ Name, Verb, Request, Result string }
	}
	readJSON(t, "testdata/v1/contract.json", &contract)
	definition := map[string]string{}
	for _, operation := range contract.Operations {
		if Verb(operation.Name) != operation.Verb {
			t.Errorf("%s is %q, want %q", operation.Name, Verb(operation.Name), operation.Verb)
		}
		definition[operation.Name+" request"], definition[operation.Name+" response"] = operation.Request, operation.Result
	}
	var suite struct {
		Envelopes []struct {
			Name, Operation, Kind string
			Envelope              json.RawMessage
			Valid                 bool
		}
	}
	readJSON(t, "testdata/v1/cases.json", &suite)
	if len(suite.Envelopes) == 0 {
		t.Fatal("no envelopes")
	}
	for _, c := range suite.Envelopes {
		t.Run(c.Operation+" "+c.Kind+"/"+c.Name, func(t *testing.T) {
			var data json.RawMessage
			var err error
			if c.Kind == "request" {
				var request RequestEnvelope[json.RawMessage]
				if err = plugin.Decode(c.Envelope, &request); err == nil {
					data, err = request.Open(c.Operation)
				}
			} else {
				var response ResponseEnvelope[json.RawMessage]
				if err = plugin.Decode(c.Envelope, &response); err == nil {
					data, err = response.Open(c.Operation)
				}
			}
			if (err == nil) != c.Valid {
				t.Fatalf("opened with %v", err)
			}
			if schema := schemas[definition[c.Operation+" "+c.Kind]]; c.Valid && schema != nil {
				if err := schema.Validate(data); err != nil {
					t.Errorf("data: %v", err)
				}
			}
		})
	}
}
