package filing

import (
	"context"
	"time"
)

// Document is what the rules look at and what they may change. A zero Correspondent or
// DocumentType means the document has none.
type Document struct {
	ID            int
	FileName      string // original file name
	Content       string // OCR text
	Title         string
	Created       time.Time // a day, at midnight UTC
	Added         time.Time // a day, at midnight UTC
	Correspondent int
	DocumentType  int
	Tags          []int
}

type Object struct {
	ID   int
	Name string
}

type Tag struct {
	ID     int
	Name   string
	Parent int // 0 for a top-level tag
	Inbox  bool
}

// Catalog lists what documents can refer to.
type Catalog struct {
	Correspondents []Object
	DocumentTypes  []Object
	Tags           []Tag
}

// Update is everything that filing a document writes.
type Update struct {
	Created       time.Time
	Correspondent int
	DocumentType  int
	Title         string
	Tags          []int
}

type Store interface {
	Catalog(ctx context.Context) (Catalog, error)
	// Documents returns all the documents in the inbox, or all those outside it.
	Documents(ctx context.Context, inbox bool) ([]Document, error)
	Update(ctx context.Context, id int, u Update) error
}
