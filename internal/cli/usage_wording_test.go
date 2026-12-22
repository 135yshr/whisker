package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestTheUsageHeadingCarriesNoEmoji(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	writeUsage(&buf)
	first, _, _ := strings.Cut(buf.String(), "\n")
	if first != "Whisker Language Compiler" {
		t.Errorf("first line is %q", first)
	}
}
