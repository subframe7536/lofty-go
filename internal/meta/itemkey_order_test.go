package meta

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// ItemKeyVariants must follow the declaration order of Rust's ItemKey
// (the `KEYS => [...]` list in lofty-rs/lofty/src/tag/item.rs).
func TestItemKeyVariantOrderMatchesRust(t *testing.T) {
	b, err := os.ReadFile("../../lofty-rs/lofty/src/tag/item.rs")
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	body = body[strings.LastIndex(body, "KEYS => ["):]
	body = body[:strings.Index(body, "\n\t]")]
	re := regexp.MustCompile(`(?m)^\s*(?:@\w+\s+)?([A-Z]\w+),`)
	var want []string
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		want = append(want, m[1])
	}
	got := ItemKeyVariants()
	if len(got) != len(want) {
		t.Fatalf("variant count = %d, want %d", len(got), len(want))
	}
	for i, k := range got {
		if k.String() != want[i] {
			t.Fatalf("variant[%d] = %s, want %s", i, k, want[i])
		}
	}
}
