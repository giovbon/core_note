package httpapi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func writeMarkdownExport(dir string, data portableExport) ([]archiveSource, error) {
	notePaths := make(map[string]string, len(data.Notes))
	next := 0
	for _, note := range data.Notes {
		if note.IsDeleted {
			continue
		}
		next++
		notePaths[note.ID] = fmt.Sprintf("note-%06d.md", next)
	}

	entries := make([]archiveSource, 0, len(notePaths))
	for _, note := range data.Notes {
		if note.IsDeleted {
			continue
		}
		fileName := notePaths[note.ID]
		archiveName := filepath.ToSlash(filepath.Join("notes", fileName))
		var body strings.Builder
		title := strings.NewReplacer("\n", " ", "\r", " ").Replace(note.Title)
		if note.Type != "code" && len(note.Document) > 0 {
			var document map[string]any
			if json.Unmarshal(note.Document, &document) == nil && document != nil {
				if children, ok := document["content"].([]any); ok && len(children) > 0 {
					if first, ok := children[0].(map[string]any); ok && first["type"] == "codeBlock" {
						attrs, _ := first["attrs"].(map[string]any)
						nodes, _ := first["content"].([]any)
						if attrs["language"] == "yaml" && len(nodes) == 1 {
							if textNode, ok := nodes[0].(map[string]any); ok {
								if raw, ok := textNode["text"].(string); ok {
									trimmed := strings.TrimSpace(raw)
									if strings.HasPrefix(trimmed, "---") && strings.HasSuffix(trimmed, "---") {
										body.WriteString(trimmed)
										body.WriteString("\n\n")
										document["content"] = children[1:]
										updated, marshalErr := json.Marshal(document)
										if marshalErr == nil {
											note.Document = updated
										}
									}
								}
							}
						}
					}
				}
			}
		}
		fmt.Fprintf(&body, "# %s\n\n", title)

		if note.Type == "code" {
			fence := strings.Repeat("\x60", 3)
			for strings.Contains(note.Content, fence) {
				fence += "\x60"
			}
			fmt.Fprintf(&body, "%s\n%s\n%s\n", fence, note.Content, fence)
		} else {
			var document map[string]any
			if len(note.Document) > 0 && json.Unmarshal(note.Document, &document) == nil && document != nil {
				body.WriteString(markdownNodeWithContext(document, data.Attachments, notePaths))
			} else {
				body.WriteString(note.Content)
			}
		}
		body.WriteString("\n")

		for _, attachment := range data.Attachments {
			if attachment.NoteID != note.ID || attachment.IsInline || len(attachment.BlobSHA256) != 64 {
				continue
			}
			label := escapeMarkdownText(strings.NewReplacer("\n", " ", "\r", " ").Replace(attachment.FileName))
			destination := fmt.Sprintf("../blobs/%s/%s", attachment.BlobSHA256[:2], attachment.BlobSHA256)
			fmt.Fprintf(&body, "\n[%s](<%s>)\n", label, destination)
		}

		source := filepath.Join(dir, fileName)
		if err := os.WriteFile(source, []byte(body.String()), 0o600); err != nil {
			return nil, err
		}
		entry, err := describeArchiveFile(source, archiveName)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func markdownNode(node map[string]any, attachments []portableAttachment) string {
	return markdownNodeWithContext(node, attachments, nil)
}

func markdownNodeWithContext(node map[string]any, attachments []portableAttachment, notePaths map[string]string) string {
	kind, _ := node["type"].(string)
	attrs, _ := node["attrs"].(map[string]any)

	switch kind {
	case "text", "hardBreak", "image":
		return markdownInlineNode(node, attachments, notePaths)
	case "doc":
		return markdownBlockChildren(node, attachments, notePaths)
	case "youtubeVideo":
		videoID, _ := attrs["videoId"].(string)
		if !youtubeVideoIDPattern.MatchString(videoID) {
			return ""
		}
		return fmt.Sprintf("[Vídeo do YouTube](<https://www.youtube.com/watch?v=%s>)\n\n", videoID)
	case "paragraph":
		return markdownInlineChildren(node["content"], attachments, notePaths) + "\n\n"
	case "heading":
		level := 1
		if value, ok := attrs["level"].(float64); ok && value >= 1 && value <= 6 {
			level = int(value)
		}
		return strings.Repeat("#", level) + " " + markdownInlineChildren(node["content"], attachments, notePaths) + "\n\n"
	case "bulletList", "orderedList":
		return markdownList(node, attachments, notePaths, 0) + "\n"
	case "table":
		return markdownTable(node, attachments, notePaths)
	case "blockquote":
		text := strings.TrimSpace(markdownBlockChildren(node, attachments, notePaths))
		if text == "" {
			return ""
		}
		return "> " + strings.ReplaceAll(text, "\n", "\n> ") + "\n\n"
	case "codeBlock":
		code := strings.TrimRight(markdownInlineChildren(node["content"], attachments, notePaths), "\n")
		fence := strings.Repeat("\x60", 3)
		for strings.Contains(code, fence) {
			fence += "\x60"
		}
		language, _ := attrs["language"].(string)
		return fence + language + "\n" + code + "\n" + fence + "\n\n"
	case "horizontalRule":
		return "---\n\n"
	default:
		return markdownBlockChildren(node, attachments, notePaths)
	}
}

func markdownBlockChildren(node map[string]any, attachments []portableAttachment, notePaths map[string]string) string {
	children, _ := node["content"].([]any)
	var builder strings.Builder
	for _, raw := range children {
		child, ok := raw.(map[string]any)
		if ok {
			builder.WriteString(markdownNodeWithContext(child, attachments, notePaths))
		}
	}
	return builder.String()
}

func markdownInlineChildren(raw any, attachments []portableAttachment, notePaths map[string]string) string {
	children, _ := raw.([]any)
	var builder strings.Builder
	for _, rawChild := range children {
		child, ok := rawChild.(map[string]any)
		if ok {
			builder.WriteString(markdownInlineNode(child, attachments, notePaths))
		}
	}
	return builder.String()
}

func markdownInlineNode(node map[string]any, attachments []portableAttachment, notePaths map[string]string) string {
	kind, _ := node["type"].(string)
	attrs, _ := node["attrs"].(map[string]any)
	switch kind {
	case "text":
		value, _ := node["text"].(string)
		value = escapeMarkdownText(value)
		var externalURL, internalPath string
		if marks, ok := node["marks"].([]any); ok {
			for _, raw := range marks {
				mark, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				markType, _ := mark["type"].(string)
				markAttrs, _ := mark["attrs"].(map[string]any)
				switch markType {
				case "bold":
					value = "**" + value + "**"
				case "italic":
					value = "*" + value + "*"
				case "strike":
					value = "~~" + value + "~~"
				case "code":
					value = "\x60" + strings.ReplaceAll(value, "\x60", "\\\x60") + "\x60"
				case "link":
					externalURL, _ = markAttrs["href"].(string)
				case "internalLink":
					noteID, _ := markAttrs["noteId"].(string)
					internalPath = notePaths[noteID]
				}
			}
		}
		if externalURL != "" {
			return "[" + value + "](<" + escapeMarkdownDestination(externalURL) + ">)"
		}
		if internalPath != "" {
			return "[" + value + "](<" + escapeMarkdownDestination(internalPath) + ">)"
		}
		return value
	case "hardBreak":
		return "  \n"
	case "image":
		id, _ := attrs["attachmentId"].(string)
		for _, attachment := range attachments {
			if attachment.ID != id || len(attachment.BlobSHA256) != 64 {
				continue
			}
			alt, _ := attrs["alt"].(string)
			if strings.TrimSpace(alt) == "" {
				alt = attachment.FileName
			}
			alt = escapeMarkdownText(alt)
			destination := fmt.Sprintf("../blobs/%s/%s", attachment.BlobSHA256[:2], attachment.BlobSHA256)
			return fmt.Sprintf("![%s](<%s>)", alt, destination)
		}
		return ""
	default:
		return markdownInlineChildren(node["content"], attachments, notePaths)
	}
}

func markdownList(node map[string]any, attachments []portableAttachment, notePaths map[string]string, depth int) string {
	kind, _ := node["type"].(string)
	ordered := kind == "orderedList"
	start := 1
	if attrs, ok := node["attrs"].(map[string]any); ok {
		if value, ok := attrs["start"].(float64); ok && value >= 1 {
			start = int(value)
		}
	}
	children, _ := node["content"].([]any)
	var builder strings.Builder
	itemIndex := 0
	for _, raw := range children {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		itemType, _ := item["type"].(string)
		if itemType != "listItem" {
			continue
		}
		marker := "- "
		if ordered {
			marker = fmt.Sprintf("%d. ", start+itemIndex)
		}
		itemIndex++
		indent := strings.Repeat("  ", depth)
		firstLine := true
		itemChildren, _ := item["content"].([]any)
		for _, childRaw := range itemChildren {
			child, ok := childRaw.(map[string]any)
			if !ok {
				continue
			}
			childType, _ := child["type"].(string)
			if childType == "bulletList" || childType == "orderedList" {
				builder.WriteString(markdownList(child, attachments, notePaths, depth+1))
				continue
			}
			line := strings.TrimSpace(markdownInlineNode(child, attachments, notePaths))
			if line == "" {
				continue
			}
			prefix := marker
			if !firstLine {
				prefix = strings.Repeat(" ", len(marker))
			}
			builder.WriteString(indent + prefix + line + "\n")
			firstLine = false
		}
		if firstLine {
			builder.WriteString(indent + marker + "\n")
		}
	}
	return builder.String()
}

func markdownTable(node map[string]any, attachments []portableAttachment, notePaths map[string]string) string {
	rows, _ := node["content"].([]any)
	if len(rows) == 0 {
		return ""
	}
	var builder strings.Builder
	for rowIndex, rawRow := range rows {
		row, ok := rawRow.(map[string]any)
		if !ok {
			continue
		}
		cells, _ := row["content"].([]any)
		values := make([]string, 0, len(cells))
		for _, rawCell := range cells {
			cell, ok := rawCell.(map[string]any)
			if !ok {
				continue
			}
			value := strings.TrimSpace(markdownInlineChildren(cell["content"], attachments, notePaths))
			value = strings.ReplaceAll(value, "\n", " ")
			value = strings.ReplaceAll(value, "|", "\\|")
			values = append(values, value)
		}
		builder.WriteString("| " + strings.Join(values, " | ") + " |\n")
		if rowIndex == 0 {
			separators := make([]string, len(values))
			for index := range separators {
				separators[index] = "---"
			}
			builder.WriteString("| " + strings.Join(separators, " | ") + " |\n")
		}
	}
	builder.WriteString("\n")
	return builder.String()
}

func escapeMarkdownText(value string) string {
	return strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(value)
}

func escapeMarkdownDestination(value string) string {
	return strings.NewReplacer(" ", "%20", "<", "%3C", ">", "%3E", "\r", "", "\n", "").Replace(value)
}
