package nameorder

import (
	"slices"
	"testing"
)

func TestSort(t *testing.T) {
	tests := map[string][]string{
		"numbers count as numbers":     {"Photo 1.jpg", "Photo 2.jpg", "Photo 10.jpg", "Photo 100.jpg"},
		"numbers in the middle":        {"2024-2 Trip", "2024-10 Trip", "2025-1 Trip"},
		"long numbers":                 {"IMG_20240101120000001", "IMG_20240101120000002", "IMG_20240101120000010"},
		"leading zeros":                {"Scan 001", "Scan 2", "Scan 010", "Scan 11"},
		"Swedish letters come after Z": {"Anna", "Zebra", "Åre", "Äpple", "Öland"},
		"case doesn't matter":          {"apple", "Banana", "cherry", "Date"},
		"accents stay by their letter": {"cafe", "café", "cafeteria"},
		"v before w":                   {"Vera", "Vik", "Wera"},
		"a name before a longer one":   {"Notes", "Notes 2", "Notes old"},
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			got := slices.Clone(want)
			slices.Reverse(got)
			Sort(got, func(s string) string { return s })
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestSortKeepsEqualNamesInOrder(t *testing.T) {
	type file struct{ name, path string }
	files := []file{{"b", "1/b"}, {"a", "1/a"}, {"a", "2/a"}, {"a", "3/a"}}
	Sort(files, func(f file) string { return f.name })

	want := []file{{"a", "1/a"}, {"a", "2/a"}, {"a", "3/a"}, {"b", "1/b"}}
	if !slices.Equal(files, want) {
		t.Errorf("got %v, want %v", files, want)
	}
}
