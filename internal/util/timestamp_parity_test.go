package util

import (
	"strings"
	"testing"
)

// Rust prints the unexpected char verbatim (`unexpected character '{}'`).
func TestTimestampUnexpectedCharMessage(t *testing.T) {
	_, err := TimestampParse(strings.NewReader("2024-0\t-01"), ParsingModeStrict)
	if err == nil || err.Error() != "unexpected character '\t'" {
		t.Fatalf("error = %v, want the verbatim char", err)
	}
}
