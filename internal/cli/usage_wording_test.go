package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestTheUsageHeadingCarriesNoEmoji(t *testing.T) {
	var buf bytes.Buffer
	saved := errOut
	errOut = &buf
	defer func() { errOut = saved }()
	printUsage()
	first, _, _ := strings.Cut(buf.String(), "\n")
	if first != "Whisker Language Compiler" {
		t.Errorf("first line is %q", first)
	}
}
