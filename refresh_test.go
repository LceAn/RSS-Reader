package main

import (
	"rss-reader/models"
	"testing"
)

func TestSocketComparesEveryVisibleField(t *testing.T) {
	a := []models.Feed{{Title: "one", Link: "home", Items: []models.Item{{Title: "pin", Link: "pin"}, {Title: "old", Link: "article"}}}}
	b := []models.Feed{{Title: "one", Link: "home", Items: []models.Item{{Title: "pin", Link: "pin"}, {Title: "new", Link: "article"}}}}
	if feedsAreEqual(a, b) {
		t.Fatal("second title changed")
	}
	b[0].Items[1].Title = "old"
	b[0].Items[1].Description = "not on wire"
	if !feedsAreEqual(a, b) {
		t.Fatal("description is not sent to browser")
	}
	b[0].Title = "changed"
	if feedsAreEqual(a, b) {
		t.Fatal("feed title changed")
	}
}
