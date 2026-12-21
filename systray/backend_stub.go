//go:build (!linux && !windows && !darwin) || android || openharmony || ios || onix_drm || (!cgo && (windows || darwin))

package systray

import "image"

type backend struct{}

func (*backend) open(string, image.Image, bool) error { return ErrUnavailable }
func (*backend) setIcon(image.Image, bool) error      { return ErrUnavailable }
func (*backend) setMenu(*menu, []Item) error          { return ErrUnavailable }
func (*backend) close()                               {}
func (*backend) wake()                                {}
func (*backend) setWindow(interface{ Wake() })        {}
func (*backend) next(bool) int32                      { return -1 }
