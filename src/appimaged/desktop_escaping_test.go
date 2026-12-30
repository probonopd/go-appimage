package main

import (
	"bytes"
	"testing"
)

func TestFixDesktopFilePreservesPlainValues(t *testing.T) {
	input := []byte("[Desktop Entry]\nName=Demo\nExec=demo %U\n")
	if got := fixDesktopFile(input); !bytes.Equal(got, input) {
		t.Errorf("plain desktop entry changed: %q", got)
	}
}
