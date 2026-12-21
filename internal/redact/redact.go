// Package redact copies values into JSON-safe data, replacing fields that match redaction paths.
package redact

import (
	"encoding/base64"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"
)

const (
	redactedValue = "[REDACTED]"
	circularValue = "[Circular]"
	maxValueDepth = 20
)

type visitKey struct {
	kind reflect.Kind
	ptr  uintptr
}

// Sanitize copies value into JSON-safe data and redacts matching field names or paths.
func Sanitize(value any, patterns []string) any {
	state := sanitizer{patterns: patterns, ancestors: make(map[visitKey]bool)}
	return state.value(reflect.ValueOf(value), nil, 0)
}

// Data converts value into an independent object. A value that is not an object is stored
// under the "value" key. A nil value returns nil.
func Data(value any, patterns []string) map[string]any {
	if value == nil {
		return nil
	}
	sanitized := Sanitize(value, patterns)
	if result, ok := sanitized.(map[string]any); ok {
		return result
	}
	return map[string]any{"value": sanitized}
}

// Error captures the name, message, stack, causes and exported fields of err.
func Error(err error, patterns []string) map[string]any {
	if isNilError(err) {
		return nil
	}
	state := sanitizer{patterns: patterns, ancestors: make(map[visitKey]bool)}
	return state.errorValue(err, []string{"error"}, 0)
}

type sanitizer struct {
	patterns  []string
	ancestors map[visitKey]bool
}

func (s *sanitizer) value(value reflect.Value, path []string, depth int) any {
	if !value.IsValid() {
		return nil
	}
	if depth >= maxValueDepth {
		return "[MaxDepth]"
	}

	for value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if value.CanInterface() {
		if value.Type() == reflect.TypeOf(time.Time{}) {
			return value.Interface().(time.Time).Format(time.RFC3339Nano)
		}
		if err, ok := value.Interface().(error); ok {
			if isNilError(err) {
				return nil
			}
			return s.errorValue(err, path, depth)
		}
	}

	switch value.Kind() {
	case reflect.Bool:
		return value.Bool()
	case reflect.String:
		return value.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return value.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return value.Uint()
	case reflect.Float32, reflect.Float64:
		number := value.Float()
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return fmt.Sprint(number)
		}
		return number
	case reflect.Pointer:
		if value.IsNil() {
			return nil
		}
		key := visitKey{kind: value.Kind(), ptr: value.Pointer()}
		return s.withAncestor(key, func() any { return s.value(value.Elem(), path, depth+1) })
	case reflect.Map:
		if value.IsNil() {
			return nil
		}
		key := visitKey{kind: value.Kind(), ptr: uintptr(value.UnsafePointer())}
		return s.withAncestor(key, func() any { return s.mapping(value, path, depth) })
	case reflect.Slice:
		if value.IsNil() {
			return nil
		}
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return encodeBytes(value)
		}
		key := visitKey{kind: value.Kind(), ptr: value.Pointer()}
		return s.withAncestor(key, func() any { return s.sequence(value, path, depth) })
	case reflect.Array:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return encodeBytes(value)
		}
		return s.sequence(value, path, depth)
	case reflect.Struct:
		return s.structure(value, path, depth)
	case reflect.Func:
		return "[Function]"
	case reflect.Chan, reflect.UnsafePointer:
		return fmt.Sprintf("[%s]", value.Kind())
	case reflect.Complex64, reflect.Complex128:
		return fmt.Sprint(value.Complex())
	default:
		if value.CanInterface() {
			return fmt.Sprint(value.Interface())
		}
		return fmt.Sprintf("[%s]", value.Kind())
	}
}

func (s *sanitizer) mapping(value reflect.Value, path []string, depth int) map[string]any {
	result := make(map[string]any, value.Len())
	iterator := value.MapRange()
	for iterator.Next() {
		field := fmt.Sprint(iterator.Key().Interface())
		if s.matches(path, field) {
			result[field] = redactedValue
		} else {
			result[field] = s.value(iterator.Value(), appendPath(path, field), depth+1)
		}
	}
	return result
}

// structure reads exported fields, named by their JSON tag when present.
func (s *sanitizer) structure(value reflect.Value, path []string, depth int) map[string]any {
	result := make(map[string]any)
	typeOfValue := value.Type()
	for index := 0; index < value.NumField(); index++ {
		fieldType := typeOfValue.Field(index)
		if fieldType.PkgPath != "" {
			continue
		}
		name := fieldType.Name
		if tag := fieldType.Tag.Get("json"); tag != "" {
			tagName := strings.Split(tag, ",")[0]
			if tagName == "-" {
				continue
			}
			if tagName != "" {
				name = tagName
			}
		}
		field := value.Field(index)
		if s.matches(path, name) {
			result[name] = redactedValue
		} else if field.CanInterface() {
			result[name] = s.value(field, appendPath(path, name), depth+1)
		}
	}
	return result
}

func (s *sanitizer) sequence(value reflect.Value, path []string, depth int) []any {
	result := make([]any, value.Len())
	for index := 0; index < value.Len(); index++ {
		key := fmt.Sprint(index)
		if s.matches(path, key) {
			result[index] = redactedValue
		} else {
			result[index] = s.value(value.Index(index), appendPath(path, key), depth+1)
		}
	}
	return result
}

// encodeBytes returns a byte slice or array as standard base64.
func encodeBytes(value reflect.Value) string {
	bytes := make([]byte, value.Len())
	for index := range bytes {
		bytes[index] = byte(value.Index(index).Uint())
	}
	return base64.StdEncoding.EncodeToString(bytes)
}

// withAncestor runs visit with key marked as an ancestor, returning [Circular] on a cycle.
func (s *sanitizer) withAncestor(key visitKey, visit func() any) any {
	if key.ptr == 0 {
		return visit()
	}
	if s.ancestors[key] {
		return circularValue
	}
	s.ancestors[key] = true
	result := visit()
	delete(s.ancestors, key)
	return result
}

// matches reports whether key under path matches a pattern. A one-part pattern matches the key
// name anywhere. A dotted pattern matches the end of the path, "*" matches any one part, and a
// leading "context", "data" or "error" part is ignored.
func (s *sanitizer) matches(path []string, key string) bool {
	full := appendPath(path, strings.ToLower(key))
	for _, pattern := range s.patterns {
		parts := strings.Split(strings.ToLower(strings.TrimSpace(pattern)), ".")
		if len(parts) > 1 && (parts[0] == "context" || parts[0] == "data" || parts[0] == "error") {
			parts = parts[1:]
		}
		if len(parts) == 1 {
			if parts[0] == full[len(full)-1] {
				return true
			}
			continue
		}
		if len(parts) > len(full) {
			continue
		}
		suffix := full[len(full)-len(parts):]
		matched := true
		for index, part := range parts {
			if part != "*" && part != suffix[index] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func appendPath(path []string, value string) []string {
	result := make([]string, len(path)+1)
	copy(result, path)
	result[len(path)] = strings.ToLower(value)
	return result
}
