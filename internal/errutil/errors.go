// Package errutil constructs runtime diagnostics without a format interpreter.
package errutil

import (
	"errors"
	"strconv"
	"strings"
)

func Int(prefix string, value int) error {
	return errors.New(prefix + strconv.Itoa(value))
}

func Quoted(prefix, value string) error {
	return errors.New(prefix + strconv.Quote(value))
}

func String(prefix, value string) error {
	return errors.New(prefix + value)
}

// Hex formats a zero-padded lowercase hexadecimal value.
func Hex(value uint64, width int) string {
	digits := strconv.FormatUint(value, 16)
	if len(digits) >= width {
		return digits
	}
	return strings.Repeat("0", width-len(digits)) + digits
}

type wrapped struct {
	cause   error
	message string
}

func (e *wrapped) Error() string { return e.message }
func (e *wrapped) Unwrap() error { return e.cause }

// Wrap prepends context to a cause, retaining its error chain.
func Wrap(prefix string, cause error) error {
	return &wrapped{cause: cause, message: prefix + cause.Error()}
}

// WithDetail appends diagnostic text to a sentinel error.
func WithDetail(cause error, suffix string) error {
	return &wrapped{cause: cause, message: cause.Error() + suffix}
}
