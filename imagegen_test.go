package main

import (
	"bytes"
	"mime/multipart"
	"testing"
)

func TestReferenceUpload(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	data := []byte("\xff\xd8\xff\xe0")
	if err := writeReference(w, data, 1); err != nil {
		t.Fatal(err)
	}
	w.Close()
	p, err := multipart.NewReader(&buf, w.Boundary()).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if p.FormName() != "images" || p.FileName() != "ref-1.jpg" || p.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal(p.Header)
	}
	if referenceType([]byte("fake.jpg")) != "" {
		t.Fatal("accepted non-image")
	}
}
