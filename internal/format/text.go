package format

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// appendMetadata appends "key=value" pairs of values sorted by key.
func appendMetadata(parts []string, values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		parts = append(parts, safeText(key)+"="+displayValue(values[key]))
	}
	return parts
}

// displayValue renders strings with collapsed whitespace and other values as JSON.
func displayValue(value any) string {
	if text, ok := value.(string); ok {
		return strings.Join(strings.Fields(safeText(text)), " ")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return safeText(fmt.Sprint(value))
	}
	return safeText(string(data))
}

// safeText escapes control and line separator characters so a value cannot break the line.
func safeText(text string) string {
	var result strings.Builder
	for _, character := range text {
		switch character {
		case '\n':
			result.WriteString(`\n`)
		case '\r':
			result.WriteString(`\r`)
		case '\t':
			result.WriteString(`\t`)
		default:
			if character < 0x20 || (character >= 0x7f && character <= 0x9f) || character == 0x2028 || character == 0x2029 {
				if character <= 0xffff {
					fmt.Fprintf(&result, `\u%04x`, character)
				} else {
					result.WriteString(strconv.QuoteRune(character))
				}
			} else {
				result.WriteRune(character)
			}
		}
	}
	return result.String()
}

// headerSafe escapes brackets as well, for values inside the bracketed line header.
func headerSafe(text string) string {
	return strings.NewReplacer("[", `\[`, "]", `\]`).Replace(safeText(text))
}
