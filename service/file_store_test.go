package service

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/swimresults/meeting-service/model"
)

const testFileId = "65a1b2c3d4e5f60718293a4b"

// memoryStore records what the service sends to the file store.
type memoryStore struct {
	mu     sync.Mutex
	files  map[string]string
	prunes []string
	fail   error
}

func (m *memoryStore) Put(path string, size int64, content io.Reader) error {
	if m.fail != nil {
		return m.fail
	}
	b, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	if int64(len(b)) != size {
		return errors.New("size mismatch")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[path] = string(b)
	return nil
}

func (m *memoryStore) Prune(dir string, keep string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prunes = append(m.prunes, dir+"|"+keep)
	for p := range m.files {
		if strings.HasPrefix(p, dir+"/") && p != dir+"/"+keep {
			delete(m.files, p)
		}
	}
	return nil
}

func useMemoryStore(t *testing.T) *memoryStore {
	t.Helper()
	store := &memoryStore{files: map[string]string{}}
	SetFileStore(store)
	t.Cleanup(func() { SetFileStore(nil) })
	return store
}

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		"Protokoll.pdf":                    "Protokoll.pdf",
		"Ausschreibung Frühjahr 2026.PDF":  "Ausschreibung-Fruehjahr-2026.pdf",
		"../../etc/passwd.txt":             "passwd.txt",
		`C:\Users\a\Meldeliste (neu).xlsx`: "Meldeliste-neu.xlsx",
		"Größe & Maß.docx":                 "Groesse-Mass.docx",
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
	SetFileStore(nil)
	if _, _, err := storeUpload("IMS25", testFileId, "a.pdf", 4, strings.NewReader("%PDF")); !errors.Is(err, ErrUploadsDisabled) {
		t.Fatalf("err = %v, want ErrUploadsDisabled", err)
	}
}

func TestStoreUpload(t *testing.T) {
	store := useMemoryStore(t)
	content := "%PDF-1.7 " + strings.Repeat("x", 1000)
	path, ext, err := storeUpload("IMS25", testFileId, "Mein Protokoll.PDF", int64(len(content)), strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if want := "/uploads/IMS25/" + testFileId + "/Mein-Protokoll.pdf"; path != want || ext != "pdf" {
		t.Fatalf("path, ext = %q, %q; want %q, pdf", path, ext, want)
	}
	if store.files[path] != content {
		t.Error("stored content differs (sniffed head lost?)")
	}
	if !IsUploadPath("IMS25", testFileId, path) || IsUploadPath("IMS25", "65a1b2c3d4e5f60718293a4c", path) || IsUploadPath("IMS2", testFileId, path) {
		t.Error("IsUploadPath mismatch")
	}

	// tiny file: shorter than the sniffed head
	if _, _, err = storeUpload("IMS25", testFileId, "a.txt", 2, strings.NewReader("ok")); err != nil {
		t.Fatal(err)
	}
}

func TestStoreUploadRejects(t *testing.T) {
	useMemoryStore(t)
	html := "<!DOCTYPE html><script>alert(1)</script>"
	cases := []struct {
		name    string
		meet    string
		id      string
		file    string
		size    int64
		content string
		want    error
	}{
		{"html disguised as pdf", "IMS25", testFileId, "a.pdf", int64(len(html)), html, ErrFileType},
		{"php", "IMS25", testFileId, "a.php", 5, "<?php", ErrFileType},
		{"bad meet id", "../x", testFileId, "a.pdf", 4, "%PDF", ErrFileInvalid},
		{"bad file id", "IMS25", "../../x", "a.pdf", 4, "%PDF", ErrFileInvalid},
		{"too large", "IMS25", testFileId, "a.pdf", MaxUploadSize + 1, "%PDF", ErrFileTooLarge},
		{"shorter than announced", "IMS25", testFileId, "a.pdf", 100, "%PDF", ErrFileInvalid},
	}
	for _, tc := range cases {
		if _, _, err := storeUpload(tc.meet, tc.id, tc.file, tc.size, strings.NewReader(tc.content)); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestPruneUploads(t *testing.T) {
	store := useMemoryStore(t)
	keep := "/uploads/IMS25/" + testFileId + "/v2.pdf"
	if err := pruneUploads("IMS25", testFileId, keep); err != nil {
		t.Fatal(err)
	}
	if err := pruneUploads("IMS25", testFileId, "/IMS25/sftp.pdf"); err != nil { // not an upload: remove all
		t.Fatal(err)
	}
	if err := pruneUploads("../x", testFileId, ""); err != nil { // invalid: nothing sent
		t.Fatal(err)
	}
	want := []string{"/uploads/IMS25/" + testFileId + "|v2.pdf", "/uploads/IMS25/" + testFileId + "|"}
	if strings.Join(store.prunes, ",") != strings.Join(want, ",") {
		t.Errorf("prunes = %v, want %v", store.prunes, want)
	}
}

// fakeDownloadPage follows the contract of the DownloadPage's _internal/files.php.
func fakeDownloadPage(t *testing.T) (*httptest.Server, map[string]string) {
	files := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_internal/files.php" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Swimresults-Service") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodPut:
			if r.ContentLength < 0 {
				w.WriteHeader(http.StatusLengthRequired)
				return
			}
			path := r.URL.Query().Get("path")
			if strings.HasSuffix(path, ".pdf") && strings.Contains(path, "reject") {
				w.WriteHeader(http.StatusUnsupportedMediaType)
				_, _ = w.Write([]byte(`{"message":"file type not allowed"}`))
				return
			}
			b, _ := io.ReadAll(r.Body)
			if strconv.Itoa(len(b)) != r.Header.Get("Content-Length") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			files[path] = string(b)
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			dir, keep := r.URL.Query().Get("dir"), r.URL.Query().Get("keep")
			for p := range files {
				if strings.HasPrefix(p, dir+"/") && p != dir+"/"+keep {
					delete(files, p)
				}
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, files
}

func TestDownloadPageStore(t *testing.T) {
	srv, files := fakeDownloadPage(t)
	store := NewDownloadPageStore(srv.URL, "key") // without trailing slash on purpose
	dir := "/uploads/IMS25/" + testFileId

	if err := store.Put(dir+"/Protokoll gesamt.pdf", 4, strings.NewReader("%PDF")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(dir+"/v2.pdf", 5, strings.NewReader("%PDF2")); err != nil {
		t.Fatal(err)
	}
	if files[dir+"/Protokoll gesamt.pdf"] != "%PDF" { // query escaping round-trips
		t.Errorf("files = %v", files)
	}
	if err := store.Prune(dir, "v2.pdf"); err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[dir+"/v2.pdf"] != "%PDF2" {
		t.Errorf("after prune: %v", files)
	}

	if err := store.Put(dir+"/reject.pdf", 4, strings.NewReader("%PDF")); !errors.Is(err, ErrFileType) {
		t.Errorf("415: err = %v, want ErrFileType", err)
	}
	if err := NewDownloadPageStore(srv.URL+"/", "wrong").Put(dir+"/a.pdf", 1, strings.NewReader("x")); !errors.Is(err, ErrFileStore) {
		t.Errorf("401: err = %v, want ErrFileStore", err)
	}
	if err := NewDownloadPageStore("http://127.0.0.1:1/", "key").Prune(dir, ""); !errors.Is(err, ErrFileStore) {
		t.Errorf("unreachable: err = %v, want ErrFileStore", err)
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
