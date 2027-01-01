package semantic

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// HasMeaningfulContent reports whether a note has body text or descriptive
// local labels. Titles alone are not enough to create a useful vector.
func HasMeaningfulContent(noteType, content string, attributes ...[]NoteAttribute) bool {
	if noteBody(noteType, content) != "" {
		return true
	}
	if len(attributes) == 0 {
		return false
	}
	for _, attribute := range attributes[0] {
		if strings.TrimSpace(attribute.Name) != "" || strings.TrimSpace(attribute.Value) != "" {
			return true
		}
	}
	return false
}

func noteBody(noteType, content string) string {
	return extractNoteBody(noteType, content)
}

// TextForEmbedding builds the embedding input for an unsaved note so ad-hoc
// suggestions use the same compact title/metadata/lead layout as indexed notes.
func TextForEmbedding(title, noteType, content string, attributes []NoteAttribute) string {
	return embeddingText(noteSnapshot{Title: title, Type: noteType, Content: content, Attributes: attributes})
}

func embeddingText(note noteSnapshot) string {
	var builder strings.Builder
	builder.WriteString(strings.TrimSpace(note.Title))

	// Keep labels useful without letting large metadata sets or long pages
	// dominate the model's averaged token representation.
	var metadata strings.Builder
	for _, attribute := range note.Attributes {
		name := strings.TrimSpace(attribute.Name)
		value := strings.TrimSpace(attribute.Value)
		if name == "" && value == "" {
			continue
		}
		if metadata.Len() > 0 {
			metadata.WriteString("\n")
		}
		metadata.WriteString("- ")
		metadata.WriteString(name)
		if value != "" {
			metadata.WriteString(": ")
			metadata.WriteString(value)
		}
	}
	if metadata.Len() > 0 {
		if builder.Len() > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString(truncateUTF8(metadata.String(), maxEmbeddingMetadataBytes))
	}

	if body := compactEmbeddingBody(noteBody(note.Type, note.Content)); body != "" {
		if builder.Len() > 0 {
			builder.WriteString("\n\n")
		}
		builder.WriteString(body)
	}
	return truncateUTF8(builder.String(), maxInputBytes)
}

var (
	captureFrontmatterPattern     = regexp.MustCompile("(?s)^\\x{feff}?\\s*---\\r?\\n.*?\\r?\\n---[ \\t]*(?:\\r?\\n|$)")
	markdownImagePattern          = regexp.MustCompile("!\\[[^\\]]*\\](?:\\([^)]*\\)|\\[[^\\]]*\\])")
	markdownLinkPattern           = regexp.MustCompile("\\[([^\\]]+)\\]\\([^)]*\\)")
	markdownReferenceLinkPattern  = regexp.MustCompile("\\[([^\\]]+)\\]\\[[^\\]]*\\]")
	markdownLinkDefinitionPattern = regexp.MustCompile("(?m)^\\s{0,3}\\[[^\\]]+\\]:\\s*\\S+.*$")
	markdownAutolinkPattern       = regexp.MustCompile("(?i)<(?:https?://|mailto:)[^>]+>")
	rawURLPattern                 = regexp.MustCompile("(?i)\\b(?:https?://|www\\.)[^\\s<>()\\[\\]{}]+|\\b(?:[a-z0-9-]+\\.)*(?:youtube\\.com|youtu\\.be|jw\\.org)(?:/[^\\s<>()\\[\\]{}]*)?")
	captionLinePattern            = regexp.MustCompile("(?im)^.*\\b(?:foto|imagem|crédito|legenda)\\s*:.*$")
	sourceLinePattern             = regexp.MustCompile("(?im)^\\s*(?:fonte|origem|url)\\s*:\\s*\\S+\\s*$")
	markdownRulePattern           = regexp.MustCompile("(?m)^\\s{0,3}(?:(?:\\*\\s*){3,}|(?:-\\s*){3,}|(?:_\\s*){3,})\\s*$")
	markdownPrefixPattern         = regexp.MustCompile("^\\s{0,3}(?:#{1,6}\\s+|>\\s*|[-*+]\\s+|\\d+[.)]\\s+)")
	emptyMarkdownWrapperPattern   = regexp.MustCompile("(?:\\[\\]|\\(\\))")
	markdownTableSeparatorCell    = regexp.MustCompile("^:?-{3,}:?$")
	capturedInterfaceNoisePattern = regexp.MustCompile("(?i)^\\s*(?:adicionar|compartilhar|compartilhe|copiar(?:\\s+link)?|imprimir|voltar ao topo|leia também|veja também|mais notícias|siga-nos|inscreva-se|assine(?:\\s+já)?|cadastre-se|entrar|login|publicidade|anúncio|anuncios?|conteúdo patrocinado|aceitar cookies|configurar cookies|rejeitar cookies|salvar preferências|menu|home|início|página inicial)\\s*[.!?…]*\\s*$")
)

// compactEmbeddingBody removes capture noise and Markdown syntax before selecting
// the lead. Model2Vec averages every token, so URLs, navigation and page chrome
// must not consume the small body budget or pull the vector away from the topic.
func compactEmbeddingBody(body string) string {
	body = captureFrontmatterPattern.ReplaceAllString(body, "")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")

	lines := strings.Split(body, "\n")
	cleaned := make([]string, 0, len(lines))
	for index := 0; index < len(lines); index++ {
		line := strings.TrimSpace(lines[index])
		if line == "" || markdownRulePattern.MatchString(line) ||
			captionLinePattern.MatchString(line) || sourceLinePattern.MatchString(line) ||
			markdownLinkDefinitionPattern.MatchString(line) {
			continue
		}

		// Convert a Markdown table into labeled values. This keeps the useful
		// relationship between each column and value without embedding pipes
		// or the separator row as if they were content.
		if headers, ok := splitMarkdownTableRow(line); ok &&
			index+1 < len(lines) && isMarkdownTableSeparator(lines[index+1]) {
			for column := range headers {
				headers[column] = cleanEmbeddingLine(headers[column])
			}
			index += 2
			rowCount := 0
			for index < len(lines) {
				rowLine := strings.TrimSpace(lines[index])
				if rowLine == "" {
					index++
					break
				}
				cells, isRow := splitMarkdownTableRow(rowLine)
				if !isRow || isMarkdownTableSeparator(rowLine) {
					break
				}
				for column := range cells {
					cells[column] = cleanEmbeddingLine(cells[column])
				}
				if row := formatEmbeddingTableRow(headers, cells); row != "" {
					cleaned = append(cleaned, row)
					rowCount++
				}
				index++
			}
			if rowCount == 0 {
				header := strings.Join(nonEmptyStrings(headers), " ")
				if header != "" {
					cleaned = append(cleaned, header)
				}
			}
			index-- // The outer loop advances to the first line after the table.
			continue
		}

		line = cleanEmbeddingLine(line)
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}

	body = strings.Join(cleaned, " ")
	body = strings.Join(strings.Fields(body), " ")
	return truncateUTF8(body, maxEmbeddingBodyBytes)
}

// cleanEmbeddingLine removes formatting and destinations while retaining the
// readable label of Markdown links, including links that occupy a whole line.
func cleanEmbeddingLine(line string) string {
	line = markdownImagePattern.ReplaceAllString(line, " ")
	line = markdownLinkDefinitionPattern.ReplaceAllString(line, " ")
	line = markdownReferenceLinkPattern.ReplaceAllString(line, "$1")
	line = markdownLinkPattern.ReplaceAllString(line, "$1")
	line = markdownAutolinkPattern.ReplaceAllString(line, " ")
	line = rawURLPattern.ReplaceAllString(line, " ")
	line = markdownPrefixPattern.ReplaceAllString(line, "")
	line = strings.NewReplacer(
		"**", "", "__", "", "~~", "", "\x60", "",
	).Replace(line)
	line = emptyMarkdownWrapperPattern.ReplaceAllString(line, " ")
	line = strings.ReplaceAll(line, "|", " ")
	line = strings.Join(strings.Fields(line), " ")
	if capturedInterfaceNoisePattern.MatchString(line) {
		return ""
	}
	return strings.TrimSpace(line)
}

func splitMarkdownTableRow(line string) ([]string, bool) {
	line = strings.TrimSpace(line)
	if !strings.Contains(line, "|") {
		return nil, false
	}
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	cells := strings.Split(line, "|")
	if len(cells) < 2 {
		return nil, false
	}
	for index := range cells {
		cells[index] = strings.TrimSpace(strings.ReplaceAll(cells[index], "\\|", "|"))
	}
	return cells, true
}

func isMarkdownTableSeparator(line string) bool {
	cells, ok := splitMarkdownTableRow(line)
	if !ok {
		return false
	}
	for _, cell := range cells {
		if !markdownTableSeparatorCell.MatchString(strings.TrimSpace(cell)) {
			return false
		}
	}
	return true
}

func formatEmbeddingTableRow(headers, cells []string) string {
	values := make([]string, 0, len(cells))
	for index, cell := range cells {
		if cell == "" {
			continue
		}
		if index < len(headers) && headers[index] != "" {
			values = append(values, headers[index]+": "+cell)
		} else {
			values = append(values, cell)
		}
	}
	return strings.Join(values, "; ")
}

func nonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
