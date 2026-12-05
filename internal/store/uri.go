package store

import (
	"net/url"
	"path/filepath"
	"strings"
)

// docs/implementation-rules/internal-store.md#database-uri
func FileURI(path string, query url.Values) string {
	return fileURI(path, filepath.VolumeName(path), query)
}

// docs/implementation-rules/internal-store.md#database-uri
func fileURI(path, volume string, query url.Values) string {
	if len(volume) == 2 && volume[1] == ':' {
		path = "/" + path
	}
	u := &url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: query.Encode()}
	if strings.HasPrefix(path, "//") {
		u.OmitHost = false
	}

	return u.String()
}
