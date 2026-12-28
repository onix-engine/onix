//go:build !js || onix_no_package_transport

package resource

import (
	"context"
	"errors"
)

func openMissingPackage(_ context.Context, state *packageState, _ bool) (PackageSource, error) {
	if state.info.URL != "" {
		return PackageSource{}, errors.New("resource: no remote package fetcher for " + state.info.File)
	}
	return PackageSource{}, errors.New("resource: missing package data for " + state.info.File)
}
