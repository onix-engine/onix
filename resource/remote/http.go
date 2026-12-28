// Package remote supplies the optional HTTP transport for native resource packages.
package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
)

// Fetch opens an HTTP(S) response. The resource manager closes the stream
// and verifies its length and digest before publishing the cache file.
func Fetch(ctx context.Context, address string, size int64) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, errors.New("resource: download: " + response.Status)
	}
	if response.ContentLength >= 0 && response.ContentLength != size {
		response.Body.Close()
		return nil, errors.New("resource: invalid download size")
	}
	return response.Body, nil
}
