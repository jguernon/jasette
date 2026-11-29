//go:build !goolm

package main

// The bridge must be built with the « goolm » tag: mautrix's crypto then
// uses its pure-Go Olm implementation (no cgo, no libolm), on every system
// and on Android. Without it, mautrix links against libolm (cgo, -lolm),
// which Jasette does not ship. Build with:
//
//	go build -tags goolm .        (or ./build.sh)
//
// This deliberate compile error makes a build without the tag fail here,
// with this explanation, rather than at link time.

var _ = la_construction_du_pont_matrix_exige_le_tag_goolm__go_build_tags_goolm
