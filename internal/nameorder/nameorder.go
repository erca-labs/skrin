// Package nameorder puts file and folder names in the order people expect:
// "Photo 2" before "Photo 10", upper and lower case together, and Å, Ä and Ö
// after Z.
package nameorder

import (
	"bytes"
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Sort sorts items by the name that nameOf returns. Items with the same name
// keep the order they had.
func Sort[T any](items []T, nameOf func(T) string) {
	type keyed struct {
		item T
		name string
		key  []byte
	}

	// A collator isn't safe to share between goroutines, so each sort has its own.
	collator := collate.New(language.Swedish, collate.Numeric)
	var buffer collate.Buffer
	keys := make([]keyed, len(items))
	for i, item := range items {
		name := nameOf(item)
		keys[i] = keyed{item: item, name: name, key: collator.KeyFromString(&buffer, name)}
	}

	slices.SortStableFunc(keys, func(a, b keyed) int {
		if order := bytes.Compare(a.key, b.key); order != 0 {
			return order
		}

		return strings.Compare(a.name, b.name)
	})

	for i := range keys {
		items[i] = keys[i].item
	}
}
