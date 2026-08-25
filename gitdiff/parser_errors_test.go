package gitdiff

import (
	"io"
	"strings"
	"testing"
	"time"
)

// A hunk header whose old-line count is 2^64-1. parseRange fails on it, which
// is the report behind gitleaks#1338.
const malformedHunkPatch = `diff --git a/a.txt b/a.txt
index 1111111..2222222 100644
--- a/a.txt
+++ b/a.txt
@@ -231,18446744073709551615 +231,1 @@
+secret = "AKIAIOSFODNN7EXAMPLE"
`

const wellFormedPatch = `diff --git a/a.txt b/a.txt
index 1111111..2222222 100644
--- a/a.txt
+++ b/a.txt
@@ -1,0 +1,1 @@
+hello = "world"
`

// collect drains both channels and returns the files seen and the final error.
func collect(t *testing.T, patch string) ([]*File, error) {
	t.Helper()

	files, errs := ParseWithErrors(strings.NewReader(patch))
	var seen []*File
	for f := range files {
		seen = append(seen, f)
	}
	select {
	case err := <-errs:
		return seen, err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the error channel; it must close when parsing ends")
		return nil, nil
	}
}

// TestParseWithErrorsSurfacesAMalformedHunkHeader is the whole point: without
// it the channel closes exactly as it would at the end of a good patch, and a
// caller reports success over the part it managed to read.
func TestParseWithErrorsSurfacesAMalformedHunkHeader(t *testing.T) {
	_, err := collect(t, malformedHunkPatch)

	if err == nil {
		t.Fatal("a patch that could not be parsed reported no error; truncation is indistinguishable from a clean end")
	}
}

// TestParseWithErrorsReportsNoErrorForAGoodPatch is the pairing. A signal that
// fires on everything is not a signal, and here it would make every ordinary
// patch look truncated.
func TestParseWithErrorsReportsNoErrorForAGoodPatch(t *testing.T) {
	files, err := collect(t, wellFormedPatch)

	if err != nil {
		t.Fatalf("well-formed patch reported an error: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
}

func TestParseWithErrorsOnEmptyInput(t *testing.T) {
	files, err := collect(t, "")

	if err != nil {
		t.Fatalf("empty input reported an error: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("expected no files, got %d", len(files))
	}
}

// TestParseWithErrorsClosesTheErrorChannel keeps the contract usable: a caller
// that reads the error channel after draining files must not block when the
// patch was fine.
func TestParseWithErrorsClosesTheErrorChannel(t *testing.T) {
	files, errs := ParseWithErrors(strings.NewReader(wellFormedPatch))
	for range files {
	}

	select {
	case _, open := <-errs:
		if open {
			// A value is fine; draining again must then see it closed.
			if _, stillOpen := <-errs; stillOpen {
				t.Fatal("error channel yielded more than one value")
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("error channel neither yielded nor closed")
	}
}

// TestParseKeepsItsOldContract guards the compatibility half: Parse must still
// return files and no error, and must not leave the parse goroutine blocked
// sending an error nobody reads.
func TestParseKeepsItsOldContract(t *testing.T) {
	for name, patch := range map[string]string{
		"well-formed": wellFormedPatch,
		"malformed":   malformedHunkPatch,
	} {
		t.Run(name, func(t *testing.T) {
			files, err := Parse(strings.NewReader(patch))
			if err != nil {
				t.Fatalf("Parse returned an immediate error: %v", err)
			}
			done := make(chan struct{})
			go func() {
				for range files {
				}
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Parse's file channel never closed; the parse goroutine is stuck")
			}
		})
	}
}

func TestParseWithErrorsPropagatesAReadFailure(t *testing.T) {
	_, errs := ParseWithErrors(failingReader{})

	select {
	case err := <-errs:
		if err == nil {
			t.Fatal("a failing reader produced no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a read failure to surface")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
