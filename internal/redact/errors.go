package redact

import (
	"errors"
	"reflect"
	"strings"
	"unicode"
)

func (s *sanitizer) errorValue(err error, path []string, depth int) map[string]any {
	if isNilError(err) {
		return nil
	}
	if depth >= maxValueDepth {
		return map[string]any{"name": errorName(err), "message": "[MaxDepth]"}
	}
	value := reflect.ValueOf(err)
	if value.Kind() == reflect.Pointer && !value.IsNil() {
		key := visitKey{kind: value.Kind(), ptr: value.Pointer()}
		if s.ancestors[key] {
			return map[string]any{"name": errorName(err), "message": circularValue}
		}
		s.ancestors[key] = true
		defer delete(s.ancestors, key)
	}
	result := map[string]any{
		"name":    errorName(err),
		"message": err.Error(),
	}
	if s.matches(path, "message") {
		result["message"] = redactedValue
	}
	if stack, ok := err.(interface{ StackTrace() string }); ok {
		stackText := stack.StackTrace()
		if s.matches(path, "message") {
			stackText = redactStackHeader(stackText, errorName(err), err.Error())
		}
		result["stack"] = stackText
	}
	if cause := errors.Unwrap(err); cause != nil {
		if s.matches(path, "cause") {
			result["cause"] = redactedValue
		} else {
			result["cause"] = s.errorValue(cause, appendPath(path, "cause"), depth+1)
		}
	}
	if causes, ok := err.(interface{ Unwrap() []error }); ok {
		if items := causes.Unwrap(); len(items) > 0 {
			serialized := make([]any, 0, len(items))
			for _, cause := range items {
				serialized = append(serialized, s.errorValue(cause, appendPath(path, "cause"), depth+1))
			}
			result["causes"] = serialized
		}
	}
	for name, field := range errorFields(err) {
		if strings.EqualFold(name, "name") || strings.EqualFold(name, "message") ||
			strings.EqualFold(name, "stack") || strings.EqualFold(name, "cause") {
			continue
		}
		if s.matches(path, name) {
			result[name] = redactedValue
		} else {
			result[name] = s.value(reflect.ValueOf(field), appendPath(path, name), depth+1)
		}
	}
	return result
}

// redactStackHeader removes the message from a stack, including every line of a multi-line message.
func redactStackHeader(stack, name, message string) string {
	if stack == "" {
		return stack
	}
	header := name + ": " + redactedValue
	for _, prefix := range []string{name + ": " + message, message} {
		if message != "" && strings.HasPrefix(stack, prefix) {
			return header + stack[len(prefix):]
		}
	}
	// Unknown layout: keep only indented frame lines so no message text survives.
	lines := []string{header}
	for _, line := range strings.Split(stack, "\n") {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// isNilError reports whether err is nil or a typed nil pointer, map, slice, func or channel.
func isNilError(err error) bool {
	if err == nil {
		return true
	}
	value := reflect.ValueOf(err)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// errorName returns the type name of err, or "Error" for errors.New and fmt.Errorf values.
func errorName(err error) string {
	typeName := reflect.TypeOf(err).String()
	typeName = strings.TrimPrefix(typeName, "*")
	if separator := strings.LastIndex(typeName, "."); separator >= 0 {
		typeName = typeName[separator+1:]
	}
	if strings.Contains(typeName, "errorString") || strings.Contains(typeName, "wrapError") {
		return "Error"
	}
	return typeName
}

// errorFields returns the exported struct fields of err.
func errorFields(err error) map[string]any {
	value := reflect.ValueOf(err)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return nil
	}
	fields := make(map[string]any)
	for index := 0; index < value.NumField(); index++ {
		fieldType := value.Type().Field(index)
		if fieldType.PkgPath != "" || !unicode.IsUpper(rune(fieldType.Name[0])) {
			continue
		}
		if field := value.Field(index); field.CanInterface() {
			fields[fieldType.Name] = field.Interface()
		}
	}
	return fields
}
