package httpapi

import (
    "encoding/json"
    "fmt"
    "os"
    "path/filepath"
    "strings"
)

// Export one file per note. IDs avoid collisions and unsafe title-derived paths.
// Attachments are stored in the archive's content-addressed blobs directory.
func writeMarkdownExport(dir string, data portableExport) ([]archiveSource, error) {
    entries := make([]archiveSource, 0, len(data.Notes))
    for i, note := range data.Notes {
        if note.IsDeleted { continue }
        name := fmt.Sprintf("notes/note-%06d.md", i+1)
        var body strings.Builder
        title := strings.ReplaceAll(strings.ReplaceAll(note.Title, "\n", " "), "\r", " ")
        fmt.Fprintf(&body, "# %s\n\n", title)
        if note.Type == "code" {
            fence := "```"
            for strings.Contains(note.Content, fence) { fence += "`" }
            fmt.Fprintf(&body, "%s\n%s\n%s\n", fence, note.Content, fence)
        } else {
            var doc map[string]any
            if len(note.Document) > 0 && json.Unmarshal(note.Document, &doc) == nil && doc != nil {
                if children, ok := doc["content"].([]any); ok && len(children) > 0 {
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
                                        doc["content"] = children[1:]
                                    }
                                }
                            }
                        }
                    }
                }
                body.WriteString(markdownNode(doc, data.Attachments))
            } else {
                body.WriteString(note.Content)
            }
        }
        body.WriteString("\n")
        for _, attachment := range data.Attachments {
            if attachment.NoteID != note.ID { continue }
            label := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "\n", " ", "\r", " ").Replace(attachment.FileName)
            fmt.Fprintf(&body, "\n[%s](../blobs/%s/%s)\n", label, attachment.BlobSHA256[:2], attachment.BlobSHA256)
        }
        source := filepath.Join(dir, fmt.Sprintf("note-%06d.md", i+1))
        if err := os.WriteFile(source, []byte(body.String()), 0600); err != nil { return nil, err }
        entry, err := describeArchiveFile(source, name)
        if err != nil { return nil, err }
        entries = append(entries, entry)
    }
    return entries, nil
}

func markdownNode(node map[string]any, attachments []portableAttachment) string {
    typ, _ := node["type"].(string)
    if typ == "text" {
        text, _ := node["text"].(string)
        if marks, ok := node["marks"].([]any); ok {
            for _, raw := range marks {
                mark, ok := raw.(map[string]any); if !ok { continue }
                kind, _ := mark["type"].(string)
                switch kind {
                case "bold": text = "**" + text + "**"
                case "italic": text = "*" + text + "*"
                case "strike": text = "~~" + text + "~~"
                case "code": text = "`" + text + "`"
                case "link":
                    attrs, _ := mark["attrs"].(map[string]any)
                    href, _ := attrs["href"].(string)
                    if href != "" { text = "[" + text + "](" + href + ")" }
                }
            }
        }
        return text
    }
    attrs, _ := node["attrs"].(map[string]any)
    if typ == "image" {
        id, _ := attrs["attachmentId"].(string)
        for _, a := range attachments {
            if a.ID == id && len(a.BlobSHA256) >= 2 {
                return fmt.Sprintf("![%s](../blobs/%s/%s)", strings.ReplaceAll(a.FileName, "]", ""), a.BlobSHA256[:2], a.BlobSHA256)
            }
        }
        return ""
    }
    if typ == "hardBreak" { return "  \n" }
    var b strings.Builder
    if children, ok := node["content"].([]any); ok {
        for _, raw := range children {
            if child, ok := raw.(map[string]any); ok { b.WriteString(markdownNode(child, attachments)) }
        }
    }
    text := b.String()
    switch typ {
    case "paragraph": return text + "\n\n"
    case "heading":
        level := 1
        if n, ok := attrs["level"].(float64); ok && n >= 1 && n <= 6 { level = int(n) }
        return strings.Repeat("#", level) + " " + text + "\n\n"
    case "listItem": return "- " + strings.TrimSpace(text) + "\n"
    case "bulletList", "orderedList": return text + "\n"
    case "blockquote": return "> " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n> ") + "\n\n"
    case "codeBlock": return "```\n" + text + "\n```\n\n"
    case "horizontalRule": return "---\n\n"
    default: return text
    }
}
