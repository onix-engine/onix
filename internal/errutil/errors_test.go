package errutil

import (
	"errors"
	"testing"
)

func TestDiagnosticChain(t *testing.T) {
	cause := errors.New("invalid resource")
	detail := WithDetail(cause, ": missing index")
	err := Wrap("load: ", detail)
	if !errors.Is(err, cause) || errors.Unwrap(err) != detail {
		t.Fatalf("lost error chain: %v", err)
	}
	if got := err.Error(); got != "load: invalid resource: missing index" {
		t.Fatalf("unexpected message: %q", got)
	}
}

func TestDiagnosticValues(t *testing.T) {
	type id uint64
	if got := Value(id(1<<64 - 1)); got != "18446744073709551615" {
		t.Fatalf("named ID: %q", got)
	}
	if got := Hex(0xab, 8); got != "000000ab" {
		t.Fatalf("padded hex: %q", got)
	}
	if got := Quoted("name: ", "a\nb").Error(); got != "name: \"a\\nb\"" {
		t.Fatalf("quoted name: %q", got)
	}
}
