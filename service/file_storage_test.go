package service

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swimresults/meeting-service/model"
)

const testFileId = "65a1b2c3d4e5f60718293a4b"

func useTempFilesDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := SetFilesDir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetFilesDir("") })
	return dir
}

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		"Protokoll.pdf":                    "Protokoll.pdf",
		"Ausschreibung Frühjahr 2026.PDF":  "Ausschreibung-Fruehjahr-2026.pdf",
		"../../etc/passwd.txt":             "passwd.txt",
		`C:\Users\a\Meldeliste (neu).xlsx`: "Meldeliste-neu.xlsx",
		"Größe & Maß.docx":                 "Groesse-Mass.docx",
		"...pdf":                           "file.pdf", // filepath.Ext gives ".pdf", the stem ".." is trimmed
		".pdf":                             "file.pdf",
		"Ергебнисы.pdf":                    "file.pdf",
		"a  b__c.lef":                      "a-b__c.lef",
		strings.Repeat("x", 150) + ".zip":  strings.Repeat("x", 100) + ".zip",
	}
	for in, want := range cases {
		if got := SanitizeFileName(in); got != want {
			t.Errorf("SanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUploadExtension(t *testing.T) {
	for _, name := range []string{"a.pdf", "a.PDF", "b.dsv7", "c.lef", "d.lxf", "e.zip", "f.xlsx", "g.jpeg"} {
		if _, ok := UploadExtension(name); !ok {
			t.Errorf("%s should be allowed", name)
		}
	}
	for _, name := range []string{"a.php", "a.phtml", "a.html", "a.htm", "a.svg", "a.js", "a.exe", "noext", "a.pdf.php"} {
		if _, ok := UploadExtension(name); ok {
			t.Errorf("%s should be rejected", name)
		}
	}
}

func TestValidMeetId(t *testing.T) {
	for _, id := range []string{"IMS25", "BMSWS24", "test-meet_1"} {
		if !ValidMeetId(id) {
			t.Errorf("%q should be valid", id)
		}
	}
	for _, id := range []string{"", "..", ".", "a/b", `a\b`, "a b", strings.Repeat("a", 65)} {
		if ValidMeetId(id) {
			t.Errorf("%q should be invalid", id)
		}
	}
}

func TestStoreUploadDisabled(t *testing.T) {
	_ = SetFilesDir("")
	if _, _, err := storeUpload("IMS25", testFileId, "a.pdf", strings.NewReader("%PDF")); !errors.Is(err, ErrUploadsDisabled) {
		t.Fatalf("err = %v, want ErrUploadsDisabled", err)
	}
}

func TestStoreUploadWritesReadableFile(t *testing.T) {
	dir := useTempFilesDir(t)

	path, ext, err := storeUpload("IMS25", testFileId, "Mein Protokoll.PDF", strings.NewReader("%PDF-1.7 content"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "/IMS25/uploads/" + testFileId + "/Mein-Protokoll.pdf"; path != want || ext != "pdf" {
		t.Fatalf("path, ext = %q, %q; want %q, pdf", path, ext, want)
	}
	if !IsUploadPath("IMS25", testFileId, path) || IsUploadPath("IMS25", "65a1b2c3d4e5f60718293a4c", path) {
		t.Error("IsUploadPath mismatch")
	}

	full := filepath.Join(dir, filepath.FromSlash(path))
	info, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644 (the DownloadPage must read it)", info.Mode().Perm())
	}
	if b, _ := os.ReadFile(full); string(b) != "%PDF-1.7 content" {
		t.Errorf("content = %q", b)
	}
	entries, _ := os.ReadDir(filepath.Dir(full))
	if len(entries) != 1 {
		t.Errorf("upload dir has %d entries, want 1 (temp file left?)", len(entries))
	}
}

func TestStoreUploadRejects(t *testing.T) {
	useTempFilesDir(t)
	cases := []struct {
		name    string
		meet    string
		id      string
		file    string
		content io.Reader
		want    error
	}{
		{"html disguised as pdf", "IMS25", testFileId, "a.pdf", strings.NewReader("<!DOCTYPE html><script>alert(1)</script>"), ErrFileType},
		{"php", "IMS25", testFileId, "a.php", strings.NewReader("<?php echo 1;"), ErrFileType},
		{"bad meet id", "../x", testFileId, "a.pdf", strings.NewReader("%PDF"), ErrFileInvalid},
		{"bad file id", "IMS25", "../../x", "a.pdf", strings.NewReader("%PDF"), ErrFileInvalid},
		{"too large", "IMS25", testFileId, "a.pdf", io.LimitReader(zeroReader{}, MaxUploadSize+1), ErrFileTooLarge},
	}
	for _, tc := range cases {
		if _, _, err := storeUpload(tc.meet, tc.id, tc.file, tc.content); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestStoreUploadAcceptsLenexXml(t *testing.T) {
	useTempFilesDir(t)
	if _, _, err := storeUpload("IMS25", testFileId, "meet.lef", strings.NewReader(`<?xml version="1.0"?><LENEX version="3.0"></LENEX>`)); err != nil {
		t.Fatal(err)
	}
}

func TestStoreUploadExactlyMaxSize(t *testing.T) {
	useTempFilesDir(t)
	if _, _, err := storeUpload("IMS25", testFileId, "big.zip", io.LimitReader(zeroReader{}, MaxUploadSize)); err != nil {
		t.Fatal(err)
	}
}

func TestPruneUploads(t *testing.T) {
	dir := useTempFilesDir(t)
	first, _, err := storeUpload("IMS25", testFileId, "v1.pdf", bytes.NewReader([]byte("%PDF 1")))
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := storeUpload("IMS25", testFileId, "v2.pdf", bytes.NewReader([]byte("%PDF 2")))
	if err != nil {
		t.Fatal(err)
	}

	if err = pruneUploads("IMS25", testFileId, second); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, filepath.FromSlash(first))); !os.IsNotExist(err) {
		t.Error("old version should be removed")
	}
	if _, err = os.Stat(filepath.Join(dir, filepath.FromSlash(second))); err != nil {
		t.Error("kept version is gone")
	}

	if err = pruneUploads("IMS25", testFileId, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "IMS25", "uploads", testFileId)); !os.IsNotExist(err) {
		t.Error("upload dir should be removed when nothing is kept")
	}
	// nothing there any more: still fine
	if err = pruneUploads("IMS25", testFileId, ""); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeFileInput(t *testing.T) {
	ok := []struct {
		in   model.StorageFile
		want model.StorageFile
	}{
		{model.StorageFile{Name: " MEETING_INFO ", Path: "IMS25/a.pdf", Extension: ".PDF"},
			model.StorageFile{Name: "MEETING_INFO", Path: "/IMS25/a.pdf", Extension: "pdf"}},
		{model.StorageFile{Name: "Hallenplan", Url: "https://example.org/plan.pdf"},
			model.StorageFile{Name: "Hallenplan", Url: "https://example.org/plan.pdf"}},
	}
	for _, tc := range ok {
		got, err := NormalizeFileInput(tc.in)
		if err != nil {
			t.Errorf("%+v: %v", tc.in, err)
			continue
		}
		if got.Name != tc.want.Name || got.Path != tc.want.Path || got.Url != tc.want.Url || got.Extension != tc.want.Extension {
			t.Errorf("got %+v, want %+v", got, tc.want)
		}
	}

	bad := []model.StorageFile{
		{Name: ""},
		{Name: "   "},
		{Name: strings.Repeat("a", 121)},
		{Name: "a", Path: "/IMS25/../secret.pdf"},
		{Name: "a", Url: "javascript:alert(1)"},
		{Name: "a", Url: "ftp://example.org/a"},
		{Name: "a", Url: "https://"},
		{Name: "a", Extension: "p d f"},
	}
	for _, in := range bad {
		if _, err := NormalizeFileInput(in); !errors.Is(err, ErrFileInvalid) {
			t.Errorf("%+v: err = %v, want ErrFileInvalid", in, err)
		}
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}
