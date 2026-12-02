package artifact

import "time"

// MiniSearchOptions are passed to new MiniSearch(...) in the browser.
type MiniSearchOptions struct {
	IDField     string   `json:"idField"`
	Fields      []string `json:"fields"`
	StoreFields []string `json:"storeFields"`
}

// DefaultMiniSearch is the contract default.
func DefaultMiniSearch() *MiniSearchOptions {
	return &MiniSearchOptions{
		IDField:     "id",
		Fields:      []string{"text_norm"},
		StoreFields: []string{"video_id", "start_s", "end_s", "text", "lang"},
	}
}

// IndexVideo is one video in search-index.json.
type IndexVideo struct {
	VideoID     string  `json:"video_id"`
	Title       string  `json:"title"`
	DurationS   float64 `json:"duration_s"`
	Licence     string  `json:"licence"`
	Attribution string  `json:"attribution"`
	ManifestURL *string `json:"manifest_url"`
	PosterURL   *string `json:"poster_url"`
}

// Document kinds.
const (
	DocSegment = "segment"
	DocChunk   = "chunk"
)

// IndexDocument is one searchable document.
type IndexDocument struct {
	ID       string  `json:"id"`
	VideoID  string  `json:"video_id"`
	Kind     string  `json:"kind"`
	StartS   float64 `json:"start_s"`
	EndS     float64 `json:"end_s"`
	Text     string  `json:"text"`
	TextNorm string  `json:"text_norm"`
	Lang     string  `json:"lang"`
}

// IndexVectors describes vectors.bin.
type IndexVectors struct {
	Model      string   `json:"model"`
	Dim        int      `json:"dim"`
	DType      string   `json:"dtype"`
	ByteOrder  string   `json:"byte_order"`
	Normalized bool     `json:"normalized"`
	File       string   `json:"file"`
	DocIDs     []string `json:"doc_ids"`
}

// SearchIndex is search-index.json.
type SearchIndex struct {
	SchemaVersion string             `json:"schema_version"`
	GeneratedAt   time.Time          `json:"generated_at"`
	MiniSearch    *MiniSearchOptions `json:"minisearch,omitempty"`
	Videos        []IndexVideo       `json:"videos"`
	Documents     []IndexDocument    `json:"documents"`
	Vectors       *IndexVectors      `json:"vectors,omitempty"`
}
