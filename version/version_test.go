package version

import "testing"

func TestString(t *testing.T) {
	// A test binary is not stamped with a tag, but String must still
	// return something to print.
	if String() == "" {
		t.Error("String() is empty")
	}
}
