package httpapi

import "testing"

func TestValidateAndProjectDocumentWithYouTubeVideoAndTimestamp(t *testing.T) {
 raw := []byte("{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"Goroutines começam aqui [3:06].\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":186}}]}]}]}")
 document, projection, err := validateAndProjectDocument(raw)
 if err != nil { t.Fatalf("validate YouTube video document: %v", err) }
 if projection != "Goroutines começam aqui [3:06]." { t.Fatalf("projection = %q", projection) }
 if currentDocumentVersion != 5 { t.Fatalf("document version = %d, want 5", currentDocumentVersion) }
 if len(document) == 0 { t.Fatal("validated document is empty") }
}

func TestValidateAndProjectDocumentRejectsInvalidYouTubeBlocksAndTimestamps(t *testing.T) {
 tests := []struct { name, document string }{
  {"invalid block id", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"bad\",\"videoId\":\"dQw4w9WgXcQ\"}}]}"},
  {"invalid YouTube id", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"not-a-video\"}}]}"},
  {"unknown video attribute", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\",\"src\":\"javascript:alert(1)\"}}]}"},
  {"video node in inline position", "{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}}]}]}"},
  {"timestamp before video", "{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":186}}]}]}]}"},
  {"timestamp references another block", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"seconds\":186}}]}]}]}"},
  {"negative timestamp", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":-1}}]}]}]}"},
  {"fractional timestamp", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":3.5}}]}]}]}"},
 }
 for _, test := range tests {
  t.Run(test.name, func(t *testing.T) {
   if _, _, err := validateAndProjectDocument([]byte(test.document)); err == nil { t.Fatal("expected invalid document to be rejected") }
  })
 }
}
