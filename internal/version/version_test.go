package version

import "testing"

func TestParseReadsOnlyReleases(t *testing.T) {
	for tag, want := range map[string]string{"v0.3.8": "0.3.8", "0.3.8": "0.3.8", "v10.20.30": "10.20.30"} {
		if got, ok := Parse(tag); !ok || got.String() != want {
			t.Errorf("Parse(%q) = %v, %v", tag, got, ok)
		}
	}
	for _, tag := range []string{"", "development", "ci", "v1.2", "v1.0.0-beta", "mac-v0.3.9", "v1.2.3.4", "v0.03.9", "v1.2.3\n", "c2d6d993f0f1b2a4c5d6e7f8091a2b3c4d5e6f70"} {
		if got, ok := Parse(tag); ok {
			t.Errorf("Parse(%q) = %v, want no release", tag, got)
		}
	}
}

func TestNewerThanComparesNumbers(t *testing.T) {
	inOrder := []string{"v0.3.8", "v0.3.9", "v0.3.10", "v0.4.0", "v1.0.0"}
	for i := range inOrder {
		for j := range inOrder {
			a, _ := Parse(inOrder[i])
			b, _ := Parse(inOrder[j])
			if got := a.NewerThan(b); got != (i > j) {
				t.Errorf("%s newer than %s = %v", a, b, got)
			}
		}
	}
}

func TestLabel(t *testing.T) {
	before := Current
	t.Cleanup(func() { Current = before })
	for current, want := range map[string]string{
		"v0.3.8": "0.3.8",
		"c2d6d993f0f1b2a4c5d6e7f8091a2b3c4d5e6f70": "c2d6d993f0",
		"development": "development",
	} {
		Current = current
		if got := Label(); got != want {
			t.Errorf("Label() of %q = %q, want %q", current, got, want)
		}
	}
}
