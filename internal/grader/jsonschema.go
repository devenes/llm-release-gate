package grader

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// SupportedJSONSchemaTypes defines the valid JSON Schema primitive/structural types.
var supportedJSONSchemaTypes = map[string]bool{
	"object":  true,
	"array":   true,
	"string":  true,
	"number":  true,
	"integer": true,
	"boolean": true,
	"null":    true,
}

var supportedJSONSchemaKeywords = map[string]bool{
	"$schema":              true,
	"$id":                  true,
	"title":                true,
	"description":          true,
	"type":                 true,
	"required":             true,
	"properties":           true,
	"additionalProperties": true,
	"enum":                 true,
	"const":                true,
	"minLength":            true,
	"maxLength":            true,
	"pattern":              true,
	"minimum":              true,
	"maximum":              true,
	"exclusiveMinimum":     true,
	"exclusiveMaximum":     true,
	"items":                true,
	"minItems":             true,
	"maxItems":             true,
	"uniqueItems":          true,
	"allOf":                true,
	"anyOf":                true,
	"oneOf":                true,
}

// ValidateSchemaDefinition checks that a raw JSON Schema map is structurally valid
// before any evaluation is executed.
func ValidateSchemaDefinition(schema map[string]any) error {
	if len(schema) == 0 {
		return fmt.Errorf("schema definition cannot be empty")
	}
	return validateSchemaNode(schema, "$")
}

func validateSchemaNode(node map[string]any, path string) error {
	if len(node) == 0 {
		return fmt.Errorf("%s: schema node cannot be empty", path)
	}

	for k := range node {
		if !supportedJSONSchemaKeywords[k] {
			return fmt.Errorf("%s: unsupported or unknown JSON Schema keyword %q", path, k)
		}
	}

	if rawType, ok := node["type"]; ok {
		typeStr, ok := rawType.(string)
		if !ok || !supportedJSONSchemaTypes[typeStr] {
			return fmt.Errorf("%s.type: invalid JSON Schema type %v", path, rawType)
		}
	}

	if rawReq, ok := node["required"]; ok {
		reqSlice, err := toStringSlice(rawReq)
		if err != nil {
			return fmt.Errorf("%s.required: must be an array of non-empty strings: %w", path, err)
		}
		seen := make(map[string]bool, len(reqSlice))
		for _, r := range reqSlice {
			if strings.TrimSpace(r) == "" {
				return fmt.Errorf("%s.required: required property name cannot be empty", path)
			}
			if seen[r] {
				return fmt.Errorf("%s.required: duplicate required property %q", path, r)
			}
			seen[r] = true
		}
	}

	if rawProps, ok := node["properties"]; ok {
		propsMap, ok := toStringMap(rawProps)
		if !ok {
			return fmt.Errorf("%s.properties: must be an object mapping property names to schema objects", path)
		}
		for propName, propVal := range propsMap {
			subMap, ok := toStringMap(propVal)
			if !ok {
				return fmt.Errorf("%s.properties.%s: property schema must be an object", path, propName)
			}
			if err := validateSchemaNode(subMap, path+".properties."+propName); err != nil {
				return err
			}
		}
	}

	if rawAddProps, ok := node["additionalProperties"]; ok {
		switch v := rawAddProps.(type) {
		case bool:
			// valid
		default:
			subMap, ok := toStringMap(v)
			if !ok {
				return fmt.Errorf("%s.additionalProperties: must be a boolean or a schema object", path)
			}
			if err := validateSchemaNode(subMap, path+".additionalProperties"); err != nil {
				return err
			}
		}
	}

	if rawEnum, ok := node["enum"]; ok {
		enumSlice, ok := toAnySlice(rawEnum)
		if !ok || len(enumSlice) == 0 {
			return fmt.Errorf("%s.enum: must be a non-empty array", path)
		}
	}

	var minLenVal *int
	if rawMinLen, ok := node["minLength"]; ok {
		v, err := toNonNegativeInt(rawMinLen)
		if err != nil {
			return fmt.Errorf("%s.minLength: %w", path, err)
		}
		minLenVal = &v
	}
	if rawMaxLen, ok := node["maxLength"]; ok {
		v, err := toNonNegativeInt(rawMaxLen)
		if err != nil {
			return fmt.Errorf("%s.maxLength: %w", path, err)
		}
		if minLenVal != nil && v < *minLenVal {
			return fmt.Errorf("%s: maxLength (%d) cannot be less than minLength (%d)", path, v, *minLenVal)
		}
	}

	if rawPattern, ok := node["pattern"]; ok {
		pat, ok := rawPattern.(string)
		if !ok || pat == "" {
			return fmt.Errorf("%s.pattern: must be a non-empty string regular expression", path)
		}
		if _, err := regexp.Compile(pat); err != nil {
			return fmt.Errorf("%s.pattern: invalid regular expression %q: %w", path, pat, err)
		}
	}

	var minNum *float64
	if rawMin, ok := node["minimum"]; ok {
		v, err := toFloat64(rawMin)
		if err != nil {
			return fmt.Errorf("%s.minimum: %w", path, err)
		}
		minNum = &v
	}
	if rawMax, ok := node["maximum"]; ok {
		v, err := toFloat64(rawMax)
		if err != nil {
			return fmt.Errorf("%s.maximum: %w", path, err)
		}
		if minNum != nil && v < *minNum {
			return fmt.Errorf("%s: maximum (%v) cannot be less than minimum (%v)", path, v, *minNum)
		}
	}
	if rawExMin, ok := node["exclusiveMinimum"]; ok {
		if _, err := toFloat64(rawExMin); err != nil {
			return fmt.Errorf("%s.exclusiveMinimum: %w", path, err)
		}
	}
	if rawExMax, ok := node["exclusiveMaximum"]; ok {
		if _, err := toFloat64(rawExMax); err != nil {
			return fmt.Errorf("%s.exclusiveMaximum: %w", path, err)
		}
	}

	if rawItems, ok := node["items"]; ok {
		subMap, ok := toStringMap(rawItems)
		if !ok {
			return fmt.Errorf("%s.items: must be a schema object", path)
		}
		if err := validateSchemaNode(subMap, path+".items"); err != nil {
			return err
		}
	}

	var minItemsVal *int
	if rawMinItems, ok := node["minItems"]; ok {
		v, err := toNonNegativeInt(rawMinItems)
		if err != nil {
			return fmt.Errorf("%s.minItems: %w", path, err)
		}
		minItemsVal = &v
	}
	if rawMaxItems, ok := node["maxItems"]; ok {
		v, err := toNonNegativeInt(rawMaxItems)
		if err != nil {
			return fmt.Errorf("%s.maxItems: %w", path, err)
		}
		if minItemsVal != nil && v < *minItemsVal {
			return fmt.Errorf("%s: maxItems (%d) cannot be less than minItems (%d)", path, v, *minItemsVal)
		}
	}
	if rawUnique, ok := node["uniqueItems"]; ok {
		if _, ok := rawUnique.(bool); !ok {
			return fmt.Errorf("%s.uniqueItems: must be a boolean", path)
		}
	}

	for _, comb := range []string{"allOf", "anyOf", "oneOf"} {
		if rawComb, ok := node[comb]; ok {
			slice, ok := toAnySlice(rawComb)
			if !ok || len(slice) == 0 {
				return fmt.Errorf("%s.%s: must be a non-empty array of schema objects", path, comb)
			}
			for idx, item := range slice {
				subMap, ok := toStringMap(item)
				if !ok {
					return fmt.Errorf("%s.%s[%d]: must be a schema object", path, comb, idx)
				}
				if err := validateSchemaNode(subMap, fmt.Sprintf("%s.%s[%d]", path, comb, idx)); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// ValidateValueAgainstSchema validates a decoded JSON value against a validated JSON Schema node.
func ValidateValueAgainstSchema(val any, schema map[string]any) error {
	return validateValueNode(val, schema, "$")
}

func validateValueNode(val any, schema map[string]any, path string) error {
	if rawType, ok := schema["type"]; ok {
		expectedType, _ := rawType.(string)
		if !matchesJSONType(val, expectedType) {
			return fmt.Errorf("%s: expected type %s, got %s", path, expectedType, describeJSONType(val))
		}
	}

	if rawConst, ok := schema["const"]; ok {
		if !jsonDeepEqual(val, rawConst) {
			return fmt.Errorf("%s: value does not match expected const %v", path, rawConst)
		}
	}

	if rawEnum, ok := schema["enum"]; ok {
		enumSlice, _ := toAnySlice(rawEnum)
		matched := false
		for _, candidate := range enumSlice {
			if jsonDeepEqual(val, candidate) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: value %v is not in allowed enum %v", path, val, enumSlice)
		}
	}

	// String constraints
	if strVal, ok := val.(string); ok {
		runeCount := len([]rune(strVal))
		if rawMinLen, ok := schema["minLength"]; ok {
			minLen, _ := toNonNegativeInt(rawMinLen)
			if runeCount < minLen {
				return fmt.Errorf("%s: string length %d is less than minLength %d", path, runeCount, minLen)
			}
		}
		if rawMaxLen, ok := schema["maxLength"]; ok {
			maxLen, _ := toNonNegativeInt(rawMaxLen)
			if runeCount > maxLen {
				return fmt.Errorf("%s: string length %d exceeds maxLength %d", path, runeCount, maxLen)
			}
		}
		if rawPattern, ok := schema["pattern"]; ok {
			pat, _ := rawPattern.(string)
			re, err := regexp.Compile(pat)
			if err != nil || !re.MatchString(strVal) {
				return fmt.Errorf("%s: string does not match pattern %q", path, pat)
			}
		}
	}

	// Numeric constraints
	if numVal, ok := val.(float64); ok {
		if rawMin, ok := schema["minimum"]; ok {
			minV, _ := toFloat64(rawMin)
			if numVal < minV {
				return fmt.Errorf("%s: number %v is less than minimum %v", path, numVal, minV)
			}
		}
		if rawMax, ok := schema["maximum"]; ok {
			maxV, _ := toFloat64(rawMax)
			if numVal > maxV {
				return fmt.Errorf("%s: number %v exceeds maximum %v", path, numVal, maxV)
			}
		}
		if rawExMin, ok := schema["exclusiveMinimum"]; ok {
			exMin, _ := toFloat64(rawExMin)
			if numVal <= exMin {
				return fmt.Errorf("%s: number %v must be greater than exclusiveMinimum %v", path, numVal, exMin)
			}
		}
		if rawExMax, ok := schema["exclusiveMaximum"]; ok {
			exMax, _ := toFloat64(rawExMax)
			if numVal >= exMax {
				return fmt.Errorf("%s: number %v must be less than exclusiveMaximum %v", path, numVal, exMax)
			}
		}
	}

	// Array constraints
	if arrVal, ok := val.([]any); ok {
		if rawMinItems, ok := schema["minItems"]; ok {
			minItems, _ := toNonNegativeInt(rawMinItems)
			if len(arrVal) < minItems {
				return fmt.Errorf("%s: array length %d is less than minItems %d", path, len(arrVal), minItems)
			}
		}
		if rawMaxItems, ok := schema["maxItems"]; ok {
			maxItems, _ := toNonNegativeInt(rawMaxItems)
			if len(arrVal) > maxItems {
				return fmt.Errorf("%s: array length %d exceeds maxItems %d", path, len(arrVal), maxItems)
			}
		}
		if rawUnique, ok := schema["uniqueItems"]; ok {
			if unique, _ := rawUnique.(bool); unique {
				for i := 0; i < len(arrVal); i++ {
					for j := i + 1; j < len(arrVal); j++ {
						if jsonDeepEqual(arrVal[i], arrVal[j]) {
							return fmt.Errorf("%s: duplicate array items at indices %d and %d", path, i, j)
						}
					}
				}
			}
		}
		if rawItems, ok := schema["items"]; ok {
			itemSchema, _ := toStringMap(rawItems)
			for idx, elem := range arrVal {
				if err := validateValueNode(elem, itemSchema, fmt.Sprintf("%s[%d]", path, idx)); err != nil {
					return err
				}
			}
		}
	}

	// Object constraints
	if objVal, ok := val.(map[string]any); ok {
		if rawReq, ok := schema["required"]; ok {
			reqSlice, _ := toStringSlice(rawReq)
			for _, reqKey := range reqSlice {
				if _, exists := objVal[reqKey]; !exists {
					return fmt.Errorf("%s: missing required property %q", path, reqKey)
				}
			}
		}

		propsMap := map[string]any{}
		if rawProps, ok := schema["properties"]; ok {
			if pm, ok := toStringMap(rawProps); ok {
				propsMap = pm
			}
		}

		// Sort keys for deterministic error messages
		keys := make([]string, 0, len(objVal))
		for k := range objVal {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			propVal := objVal[k]
			if propSchemaRaw, defined := propsMap[k]; defined {
				propSchema, _ := toStringMap(propSchemaRaw)
				if err := validateValueNode(propVal, propSchema, path+"."+k); err != nil {
					return err
				}
				continue
			}

			if rawAddProps, hasAddProps := schema["additionalProperties"]; hasAddProps {
				switch ap := rawAddProps.(type) {
				case bool:
					if !ap {
						return fmt.Errorf("%s: additional property %q is not allowed", path, k)
					}
				default:
					if addSchema, ok := toStringMap(ap); ok {
						if err := validateValueNode(propVal, addSchema, path+"."+k); err != nil {
							return err
						}
					}
				}
			}
		}
	}

	// Combinators
	if rawAllOf, ok := schema["allOf"]; ok {
		slice, _ := toAnySlice(rawAllOf)
		for idx, item := range slice {
			subSchema, _ := toStringMap(item)
			if err := validateValueNode(val, subSchema, fmt.Sprintf("%s(allOf[%d])", path, idx)); err != nil {
				return err
			}
		}
	}
	if rawAnyOf, ok := schema["anyOf"]; ok {
		slice, _ := toAnySlice(rawAnyOf)
		matched := false
		for _, item := range slice {
			subSchema, _ := toStringMap(item)
			if validateValueNode(val, subSchema, path) == nil {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: value did not match any schema in anyOf", path)
		}
	}
	if rawOneOf, ok := schema["oneOf"]; ok {
		slice, _ := toAnySlice(rawOneOf)
		matchCount := 0
		for _, item := range slice {
			subSchema, _ := toStringMap(item)
			if validateValueNode(val, subSchema, path) == nil {
				matchCount++
			}
		}
		if matchCount != 1 {
			return fmt.Errorf("%s: expected value to match exactly 1 schema in oneOf, matched %d", path, matchCount)
		}
	}

	return nil
}

func matchesJSONType(val any, expected string) bool {
	switch expected {
	case "null":
		return val == nil
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "string":
		_, ok := val.(string)
		return ok
	case "number":
		f, ok := val.(float64)
		return ok && !math.IsNaN(f) && !math.IsInf(f, 0)
	case "integer":
		f, ok := val.(float64)
		return ok && math.Trunc(f) == f && !math.IsNaN(f) && !math.IsInf(f, 0)
	case "array":
		_, ok := val.([]any)
		return ok
	case "object":
		_, ok := val.(map[string]any)
		return ok
	default:
		return false
	}
}

func describeJSONType(val any) string {
	if val == nil {
		return "null"
	}
	switch v := val.(type) {
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if math.Trunc(v) == v {
			return "integer/number"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", val)
	}
}

func jsonDeepEqual(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	var normA, normB any
	if err := json.Unmarshal(ab, &normA); err != nil {
		return false
	}
	if err := json.Unmarshal(bb, &normB); err != nil {
		return false
	}
	return reflect.DeepEqual(normA, normB)
}

func toStringMap(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case map[any]any:
		out := make(map[string]any, len(m))
		for k, val := range m {
			ks, ok := k.(string)
			if !ok {
				return nil, false
			}
			out[ks] = val
		}
		return out, true
	default:
		return nil, false
	}
}

func toAnySlice(v any) ([]any, bool) {
	switch s := v.(type) {
	case []any:
		return s, true
	case []string:
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out, true
	default:
		return nil, false
	}
}

func toStringSlice(v any) ([]string, error) {
	switch s := v.(type) {
	case []string:
		return s, nil
	case []any:
		out := make([]string, len(s))
		for i, item := range s {
			str, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("element %d is not a string", i)
			}
			out[i] = str
		}
		return out, nil
	default:
		return nil, fmt.Errorf("expected array of strings, got %T", v)
	}
}

func toNonNegativeInt(v any) (int, error) {
	f, err := toFloat64(v)
	if err != nil {
		return 0, err
	}
	if math.Trunc(f) != f || f < 0 {
		return 0, fmt.Errorf("expected non-negative integer, got %v", v)
	}
	return int(f), nil
}

func toFloat64(v any) (float64, error) {
	switch n := v.(type) {
	case float64:
		return n, nil
	case float32:
		return float64(n), nil
	case int:
		return float64(n), nil
	case int64:
		return float64(n), nil
	case json.Number:
		return n.Float64()
	default:
		return 0, fmt.Errorf("expected number, got %T", v)
	}
}
