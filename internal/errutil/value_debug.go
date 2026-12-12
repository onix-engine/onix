//go:build !onix_release

package errutil

import "fmt"

// Value describes an application-supplied ID or a recovered panic.
func Value(value any) string { return fmt.Sprint(value) }
