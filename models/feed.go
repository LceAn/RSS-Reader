package models

import "time"

type Feed struct {
	ETag         string            `json:"-"`
	LastModified string            `json:"-"`
	Title        string            `json:"title,omitempty"`
	Link         string            `json:"link"`
	Custom       map[string]string `json:"custom,omitempty"`
	Items        []Item            `json:"items,omitempty"`
}

type Item struct {
	Published   *time.Time `json:"-"`
	Title       string     `json:"title"`
	Link        string     `json:"link"`
	Description string     `json:"description"`
}

// SameDisplay ignores HTTP metadata and fields omitted from the socket.
func (f Feed) SameDisplay(other Feed) bool {
	if f.Title != other.Title || f.Link != other.Link || len(f.Items) != len(other.Items) {
		return false
	}
	for i, item := range f.Items {
		if item.Link != other.Items[i].Link || item.Title != other.Items[i].Title {
			return false
		}
	}
	return true
}
