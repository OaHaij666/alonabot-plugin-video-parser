package bytelimit

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestCopyLimitDoesNotWriteExtraBytes(t *testing.T) {
	var output bytes.Buffer
	if err := Copy(&output, strings.NewReader("abcd"), 3); !errors.Is(err, ErrTooLarge) || output.String() != "abc" {
		t.Fatalf("oversized copy wrote %q, returned %v", output.String(), err)
	}
	if err := Copy(io.Discard, strings.NewReader("abc"), 3); err != nil {
		t.Fatalf("exact limit copy failed: %v", err)
	}
}
