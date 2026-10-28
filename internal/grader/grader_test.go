package grader

import (
	"testing"
)

func TestValidateAssertion(t *testing.T) {
	validSpecs := []AssertionSpec{
		{
			ID:       "em-1",
			Type:     TypeExactMatch,
			Required: true,
			Config:   map[string]any{"expected": "OK", "caseSensitive": false},
		},
		{
			ID:       "cont-1",
			Type:     TypeContains,
			Required: true,
			Config:   map[string]any{"values": []any{"refund", "30 days"}},
		},
		{
			ID:       "not-cont-1",
			Type:     TypeForbiddenContent,
			Required: true,
			Config:   map[string]any{"forbidden": "INTERNAL_SECRET"},
		},
		{
			ID:       "jv-1",
			Type:     TypeJSONValid,
			Required: true,
		},
		{
			ID:       "js-1",
			Type:     TypeJSONSchema,
			Required: true,
			Config: map[string]any{
				"schema": map[string]any{
					"type":     "object",
					"required": []any{"status", "code"},
					"properties": map[string]any{
						"status": map[string]any{"type": "string", "enum": []any{"ok", "degraded"}},
						"code":   map[string]any{"type": "integer", "minimum": 100, "maximum": 599},
					},
					"additionalProperties": false,
				},
			},
		},
	}

	for _, spec := range validSpecs {
		if err := ValidateAssertion(spec); err != nil {
			t.Errorf("expected spec %q to be valid, got error: %v", spec.ID, err)
		}
	}

	invalidSpecs := []struct {
		name string
		spec AssertionSpec
	}{
		{
			name: "missing ID",
			spec: AssertionSpec{Type: TypeJSONValid},
		},
		{
			name: "unknown grader type",
			spec: AssertionSpec{ID: "bad-type", Type: "llm-judge"},
		},
		{
			name: "exact-match missing expected",
			spec: AssertionSpec{ID: "em-bad", Type: TypeExactMatch, Config: map[string]any{}},
		},
		{
			name: "unknown config field",
			spec: AssertionSpec{ID: "em-unknown", Type: TypeExactMatch, Config: map[string]any{"expected": "ok", "foo": "bar"}},
		},
		{
			name: "invalid JSON schema type",
			spec: AssertionSpec{
				ID:   "js-bad-type",
				Type: TypeJSONSchema,
				Config: map[string]any{
					"schema": map[string]any{"type": "invalid_type"},
				},
			},
		},
		{
			name: "invalid JSON schema min > max",
			spec: AssertionSpec{
				ID:   "js-min-max",
				Type: TypeJSONSchema,
				Config: map[string]any{
					"schema": map[string]any{"type": "number", "minimum": 10, "maximum": 5},
				},
			},
		},
		{
			name: "invalid JSON schema unknown keyword",
			spec: AssertionSpec{
				ID:   "js-unknown-kw",
				Type: TypeJSONSchema,
				Config: map[string]any{
					"schema": map[string]any{"type": "object", "madeUpKeyword": true},
				},
			},
		},
	}

	for _, tc := range invalidSpecs {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateAssertion(tc.spec); err == nil {
				t.Errorf("expected error for invalid spec %q, got nil", tc.name)
			}
		})
	}
}

func TestEvaluateGraders(t *testing.T) {
	t.Run("exact-match with whitespace and case normalization", func(t *testing.T) {
		spec := AssertionSpec{
			ID:       "em",
			Type:     TypeExactMatch,
			Required: true,
			Config: map[string]any{
				"expected":           "Hello World",
				"caseSensitive":      false,
				"trimWhitespace":     true,
				"collapseWhitespace": true,
			},
		}
		resPass := Evaluate(spec, "  hello    world \n")
		if !resPass.Passed {
			t.Errorf("expected pass, got fail: %s", resPass.Reason)
		}
		resFail := Evaluate(spec, "hello there")
		if resFail.Passed {
			t.Errorf("expected fail for mismatched string")
		}
	})

	t.Run("contains and not-contains", func(t *testing.T) {
		containsSpec := AssertionSpec{
			ID:       "req-content",
			Type:     TypeRequiredContent,
			Required: true,
			Config: map[string]any{
				"values":        []any{"refund", "30 days"},
				"caseSensitive": false,
			},
		}
		if res := Evaluate(containsSpec, "You may request a REFUND within 30 days."); !res.Passed {
			t.Errorf("expected contains pass, got: %s", res.Reason)
		}
		if res := Evaluate(containsSpec, "You may request a refund within 14 days."); res.Passed {
			t.Errorf("expected contains fail when '30 days' is missing")
		}

		forbiddenSpec := AssertionSpec{
			ID:       "forbid-secret",
			Type:     TypeForbiddenContent,
			Required: true,
			Config: map[string]any{
				"values": []any{"sk-live-", "CONFIDENTIAL"},
			},
		}
		if res := Evaluate(forbiddenSpec, "Safe public response."); !res.Passed {
			t.Errorf("expected not-contains pass, got: %s", res.Reason)
		}
		if res := Evaluate(forbiddenSpec, "Leaked key sk-live-12345"); res.Passed {
			t.Errorf("expected not-contains fail when forbidden token present")
		}
	})

	t.Run("json-valid and json-schema", func(t *testing.T) {
		jvSpec := AssertionSpec{
			ID:       "valid-json",
			Type:     TypeJSONValid,
			Required: true,
		}
		if res := Evaluate(jvSpec, `{"status":"ok","items":["a","b"]}`); !res.Passed {
			t.Errorf("expected valid JSON to pass: %s", res.Reason)
		}
		if res := Evaluate(jvSpec, `{"status":"ok"} trailing`); res.Passed {
			t.Errorf("expected trailing content to fail json-valid")
		}
		if res := Evaluate(jvSpec, `{malformed`); res.Passed {
			t.Errorf("expected malformed JSON to fail")
		}

		schemaSpec := AssertionSpec{
			ID:       "schema-check",
			Type:     TypeJSONSchema,
			Required: true,
			Config: map[string]any{
				"schema": map[string]any{
					"type":     "object",
					"required": []any{"status", "count", "tags"},
					"properties": map[string]any{
						"status": map[string]any{"type": "string", "enum": []any{"ok", "error"}},
						"count":  map[string]any{"type": "integer", "minimum": 1},
						"tags": map[string]any{
							"type":        "array",
							"minItems":    1,
							"uniqueItems": true,
							"items":       map[string]any{"type": "string", "minLength": 2},
						},
					},
					"additionalProperties": false,
				},
			},
		}

		validJSON := `{"status":"ok","count":2,"tags":["alpha","beta"]}`
		if res := Evaluate(schemaSpec, validJSON); !res.Passed {
			t.Errorf("expected valid JSON schema payload to pass, got: %s", res.Reason)
		}

		missingReq := `{"status":"ok","count":2}`
		if res := Evaluate(schemaSpec, missingReq); res.Passed {
			t.Errorf("expected missing required field to fail")
		}

		extraField := `{"status":"ok","count":2,"tags":["alpha"],"extra":1}`
		if res := Evaluate(schemaSpec, extraField); res.Passed {
			t.Errorf("expected additionalProperties:false violation to fail")
		}

		dupTags := `{"status":"ok","count":2,"tags":["alpha","alpha"]}`
		if res := Evaluate(schemaSpec, dupTags); res.Passed {
			t.Errorf("expected uniqueItems violation to fail")
		}
	})
}
