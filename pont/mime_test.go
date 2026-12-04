package main

import "testing"

func TestNormaliserMime(t *testing.T) {
	for _, c := range []struct{ mime, nom, veut string }{
		{"image/JPG", "IMG_0001.JPG", "image/jpeg"},
		{"image/jpg", "", "image/jpeg"},
		{"Image/JPEG; name=IMG_0001.JPG", "", "image/jpeg"},
		{"application/octet-stream", "IMG_0001.JPG", "image/jpeg"},
		{"", "IMG_0002.HEIC", "image/heic"},
		{"", "clip.MOV", "video/quicktime"},
		{"application/octet-stream", "notes.pdf", "application/octet-stream"},
		{"image/png", "x.jpg", "image/png"},
		{"text/x-vCard", "carte.vcf", "text/x-vcard"},
	} {
		if r := normaliserMime(c.mime, c.nom); r != c.veut {
			t.Errorf("normaliserMime(%q, %q) = %q, veut %q", c.mime, c.nom, r, c.veut)
		}
	}
}
