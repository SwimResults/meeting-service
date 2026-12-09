package controller

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/service"
)

// Registering all file routes must not make gin panic (wildcard conflicts between /file/:id and /file/meet/...).
func TestFileRoutesRegister(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("route registration panicked: %v", r)
		}
	}()
	saved := router
	router = gin.New()
	defer func() { router = saved }()
	fileController()

	var writes []string
	for _, r := range router.Routes() {
		if r.Method != "GET" && !strings.HasPrefix(r.Path, "/file/meet/") && r.Path != "/file/increment" {
			writes = append(writes, r.Method+" "+r.Path)
		}
	}
	if len(writes) > 0 {
		t.Errorf("unexpected write routes outside /file/meet/: %v", writes)
	}
}

type nopStore struct{}

func (nopStore) Put(string, int64, io.Reader) error { return nil }
func (nopStore) Prune(string, string) error         { return nil }

func multipartBody(t *testing.T, field string, name string, content string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	part, err := w.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(content))
	_ = w.Close()
	return body, w.FormDataContentType()
}

// All cases are rejected before the database is touched, so no MongoDB is needed.
func TestFileManagementValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/file/meet/:meet_id", getFilesOfMeeting)
	r.POST("/file/meet/:meet_id", addFileToMeeting)
	r.PUT("/file/meet/:meet_id/:id", updateFileOfMeeting)
	r.DELETE("/file/meet/:meet_id/:id", removeFileOfMeeting)
	r.POST("/file/meet/:meet_id/:id/upload", uploadFileContent)

	const id = "65a1b2c3d4e5f60718293a4b"
	json := "application/json"

	pdf, pdfType := multipartBody(t, "file", "a.pdf", "%PDF-1.7")
	php, phpType := multipartBody(t, "file", "a.php", "<?php echo 1;")
	wrongField, wrongFieldType := multipartBody(t, "upload", "a.pdf", "%PDF-1.7")

	cases := []struct {
		name        string
		uploadsOn   bool
		method      string
		path        string
		contentType string
		body        *bytes.Buffer
		want        int
	}{
		{"list, bad meet id", false, "GET", "/file/meet/a.b", "", nil, http.StatusBadRequest},
		{"create, no json", false, "POST", "/file/meet/IMS25", json, bytes.NewBufferString("nope"), http.StatusBadRequest},
		{"create, no name", false, "POST", "/file/meet/IMS25", json, bytes.NewBufferString(`{"path":"/IMS25/a.pdf"}`), http.StatusBadRequest},
		{"create, js url", false, "POST", "/file/meet/IMS25", json, bytes.NewBufferString(`{"name":"x","url":"javascript:alert(1)"}`), http.StatusBadRequest},
		{"create, body too large", false, "POST", "/file/meet/IMS25", json, bytes.NewBufferString(`{"name":"` + strings.Repeat("a", maxFileJsonBodySize) + `"}`), http.StatusBadRequest},
		{"update, bad id", false, "PUT", "/file/meet/IMS25/nope", json, bytes.NewBufferString(`{"name":"x"}`), http.StatusBadRequest},
		{"delete, bad id", false, "DELETE", "/file/meet/IMS25/nope", "", nil, http.StatusBadRequest},
		{"upload, disabled", false, "POST", "/file/meet/IMS25/" + id + "/upload", pdfType, pdf, http.StatusServiceUnavailable},
		{"upload, bad id", true, "POST", "/file/meet/IMS25/nope/upload", pdfType, pdf, http.StatusBadRequest},
		{"upload, php", true, "POST", "/file/meet/IMS25/" + id + "/upload", phpType, php, http.StatusUnsupportedMediaType},
		{"upload, wrong field", true, "POST", "/file/meet/IMS25/" + id + "/upload", wrongFieldType, wrongField, http.StatusBadRequest},
		{"upload, not multipart", true, "POST", "/file/meet/IMS25/" + id + "/upload", json, bytes.NewBufferString(`{}`), http.StatusBadRequest},
	}
	for _, tc := range cases {
		if tc.uploadsOn {
			service.SetFileStore(nopStore{})
		} else {
			service.SetFileStore(nil)
		}
		body := tc.body
		if body == nil {
			body = &bytes.Buffer{}
		}
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(body.Bytes()))
		if tc.contentType != "" {
			req.Header.Set("Content-Type", tc.contentType)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s: status %d, want %d (%s)", tc.name, w.Code, tc.want, truncate(w.Body.String()))
		}
	}
	service.SetFileStore(nil)
}
