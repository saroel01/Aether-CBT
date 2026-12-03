//go:build !embedweb

package webui

import "io/fs"

// DistFS returns nil when built without the "embedweb" build tag, causing the
// server to serve static frontend assets from ./web/build on disk.
func DistFS() fs.FS {
	return nil
}
