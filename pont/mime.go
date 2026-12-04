package main

import (
	"path"
	"strings"
)

// normaliserMime: an attachment's type as the apps expect it. An iPhone's MMS
// can say « image/JPG », « image/jpg » or nothing useful
// (application/octet-stream) for an « IMG_0001.JPG »: without this, the photo
// shows as a file that no app opens (Android matches types case-sensitively).
func normaliserMime(mime, nom string) string {
	m := strings.ToLower(strings.TrimSpace(mime))
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	switch m {
	case "image/jpg", "image/pjpeg":
		return "image/jpeg"
	case "", "application/octet-stream", "binary/octet-stream", "application/binary":
		if t, ok := mimeParExtension[strings.ToLower(strings.TrimPrefix(path.Ext(nom), "."))]; ok {
			return t
		}
	}
	return m
}

var mimeParExtension = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
	"webp": "image/webp", "heic": "image/heic", "heif": "image/heif", "bmp": "image/bmp",
	"mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/quicktime", "3gp": "video/3gpp",
}
