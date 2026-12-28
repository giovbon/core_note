package semantic

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ExtractNoteBody exposes the same type-aware text projection used by embeddings.
func ExtractNoteBody(noteType, content string) string {
	return extractNoteBody(noteType, content)
}

// extractNoteBody selects user-authored text, not editor state or binary data.
func extractNoteBody(noteType, content string) string {
	if noteType == "text" || noteType == "code" {
		return strings.TrimSpace(content)
	}

	var data map[string]any
	if json.Unmarshal([]byte(content), &data) != nil || data == nil {
		return ""
	}

	var parts []string
	add := func(value any) {
		if text, ok := value.(string); ok {
			if text = strings.TrimSpace(text); text != "" {
				parts = append(parts, text)
			}
		}
	}

	switch noteType {
	case "mindmap":
		var visit func(any)
		visit = func(value any) {
			node, ok := value.(map[string]any)
			if !ok {
				return
			}
			add(node["topic"])
			if children, ok := node["children"].([]any); ok {
				for _, child := range children {
					visit(child)
				}
			}
		}
		visit(data["nodeData"])

	case "drawing":
		elements, _ := data["elements"].([]any)
		for _, item := range elements {
			element, ok := item.(map[string]any)
			if !ok || element["isDeleted"] == true {
				continue
			}
			if text, ok := element["text"].(string); ok && strings.TrimSpace(text) != "" {
				add(text)
			} else {
				add(element["originalText"])
			}
		}

	case "spreadsheet":
		columns, _ := data["columns"].([]any)
		fields := make([]string, 0, len(columns))
		for _, item := range columns {
			column, ok := item.(map[string]any)
			if !ok {
				continue
			}
			field, _ := column["field"].(string)
			if field == "" {
				continue
			}
			fields = append(fields, field)
			add(column["title"])
		}

		rows, _ := data["rows"].([]any)
		for _, item := range rows {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			for _, field := range fields {
				switch value := row[field].(type) {
				case string:
					add(value)
				case float64:
					parts = append(parts, strconv.FormatFloat(value, 'g', -1, 64))
				case bool:
					parts = append(parts, strconv.FormatBool(value))
				}
			}
		}

	default:
		return ""
	}

	return strings.Join(parts, "\n")
}
