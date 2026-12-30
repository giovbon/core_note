package semantic

import (
	"strings"
	"testing"
)

func TestCompactEmbeddingBodyRemovesBareURLsAndCaptureNoise(t *testing.T) {
	body := strings.Join([]string{
		"Compartilhar",
		"Adicionar",
		"Foto: Agência/Divulgação",
		"Fonte: https://example.com/article?utm_source=capture",
		"https://www.youtube.com/watch?v=abc123&si=tracking",
		"youtube.com/watch?v=def456&feature=share",
		"https://youtu.be/ghi789?t=30",
		"jw.org/pt/biblioteca/livros/tema/?wtlocale=PT&srcid=share",
		"Texto principal sobre o tema, com informações que devem permanecer no embedding.",
	}, "\n")

	got := compactEmbeddingBody(body)
	for _, forbidden := range []string{
		"https://", "youtube.com", "youtu.be", "jw.org", "utm_source",
		"feature=share", "wtlocale", "Foto:", "Fonte:", "Compartilhar", "Adicionar",
	} {
		if strings.Contains(strings.ToLower(got), strings.ToLower(forbidden)) {
			t.Errorf("cleaned body contains capture noise %q: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, "Texto principal sobre o tema") {
		t.Fatalf("useful note content was lost: %q", got)
	}
}

func TestCompactEmbeddingBodyPreservesReadableMarkdownLinkText(t *testing.T) {
	body := strings.Join([]string{
		"[Manual oficial](https://www.jw.org/pt/assuntos/?srcid=share&wtlocale=PT)",
		"[Assista à explicação](https://www.youtube.com/watch?v=abc123&si=tracking)",
		"Consulte também o [estudo completo](https://example.com/estudo?utm_campaign=embed).",
		"[Adicionar](https://example.com/action)",
	}, "\n")

	got := compactEmbeddingBody(body)
	for _, want := range []string{"Manual oficial", "Assista à explicação", "estudo completo"} {
		if !strings.Contains(got, want) {
			t.Errorf("cleaned body lost readable link text %q: %q", want, got)
		}
	}
	if strings.Contains(got, "Adicionar") {
		t.Fatalf("navigation/action label should be treated as capture noise: %q", got)
	}
	for _, forbidden := range []string{"https://", "youtube.com", "jw.org", "utm_campaign", "wtlocale", "si=tracking"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("cleaned body retained URL detail %q: %q", forbidden, got)
		}
	}
}

func TestCompactEmbeddingBodyConvertsMarkdownTablesToReadableText(t *testing.T) {
	body := strings.Join([]string{
		"Resumo",
		"",
		"| Recurso | Descrição |",
		"| :--- | ---: |",
		"| Busca semântica | Localiza notas por significado |",
		"| Embeddings | Representação vetorial do conteúdo |",
		"",
		"---",
		"Conclusão útil.",
	}, "\n")

	got := compactEmbeddingBody(body)
	for _, want := range []string{
		"Recurso: Busca semântica",
		"Descrição: Localiza notas por significado",
		"Recurso: Embeddings",
		"Descrição: Representação vetorial do conteúdo",
		"Conclusão útil.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("cleaned table text is missing %q: %q", want, got)
		}
	}
	for _, forbidden := range []string{"|", "---", ":---", "---:"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("Markdown table syntax remains in embedding text (%q): %q", forbidden, got)
		}
	}
}

func TestCompactEmbeddingBodyFiltersCaptureNoiseBeforeSelectingLead(t *testing.T) {
	noise := strings.Repeat("Fonte: https://example.com/article?utm_source=capture\n[Adicionar](https://example.com/action)\n", 30)
	lead := "A nota começa com o conteúdo realmente importante. " + strings.Repeat("Detalhes úteis sobre o assunto. ", 30)
	got := compactEmbeddingBody(noise + lead)
	if !strings.HasPrefix(got, "A nota começa com o conteúdo realmente importante.") {
		t.Fatalf("capture noise consumed the lead excerpt: %q", got)
	}
	if len(got) > maxEmbeddingBodyBytes {
		t.Fatalf("cleaned body has %d bytes, limit is %d", len(got), maxEmbeddingBodyBytes)
	}
}
