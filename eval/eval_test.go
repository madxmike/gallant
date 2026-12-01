package eval

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestBodySuffix(t *testing.T) {
	tests := map[string]string{
		"":                       "",
		"  \n\t ":                "",
		"boom":                   ": boom",
		"a\nb":                   ": a b",
		"  spaced   out  ":       ": spaced out",
		strings.Repeat("x", 300): ": " + strings.Repeat("x", 200) + "...",
	}
	for in, want := range tests {
		if got := BodySuffix(strings.NewReader(in)); got != want {
			t.Errorf("BodySuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRequestCauseUnwrapsURLOnly(t *testing.T) {
	inner := errors.New("connection refused")
	if got := RequestCause(&url.Error{Op: "Post", URL: "http://box", Err: inner}); got != inner {
		t.Errorf("RequestCause(url.Error) = %v, want the wrapped cause", got)
	}
	if got := RequestCause(inner); got != inner {
		t.Errorf("RequestCause(error) = %v, want it unchanged", got)
	}
}
