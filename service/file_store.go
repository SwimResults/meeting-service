package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Uploaded files are stored by the DownloadPage, the only service with the files volume, so meeting-service stays
// stateless and can run on any host. meeting-service checks permissions, type, size and content, then sends the file
// to the DownloadPage's internal store (service key), which writes
//
//	<files volume>/uploads/<meet_id>/<file id>/<sanitized name>      → path "/uploads/<meet_id>/<file id>/<name>"
//
// and serves it at https://download.swimresults.de<path> like any other file. One directory per file record keeps
// names readable and unique, and replacing or deleting an upload never touches files from SFTP or imports.

// MaxUploadSize matches the gateway's body limit (50 MB).
const MaxUploadSize = 50 << 20

var (
	ErrUploadsDisabled = errors.New("file uploads are disabled (SR_MEETING_DOWNLOAD_URL is not set)")
	ErrFileType        = errors.New("file type not allowed")
	ErrFileTooLarge    = fmt.Errorf("file is larger than %d MB", MaxUploadSize>>20)
	ErrFileNotFound    = errors.New("no file with this id in this meeting")
	ErrFileInvalid     = errors.New("invalid file")
	ErrFileStore       = errors.New("file store failed")
)

// allowedUploadExtensions: documents, timing data, images and archives organisers publish. Nothing a browser or the
// DownloadPage's Apache would run or render as a page (html, svg, php, js, …). The DownloadPage checks the same list.
var allowedUploadExtensions = map[string]bool{
	"pdf": true, "txt": true, "csv": true,
	"doc": true, "docx": true, "odt": true, "rtf": true,
	"xls": true, "xlsx": true, "ods": true,
	"ppt": true, "pptx": true, "odp": true,
	"dsv6": true, "dsv7": true, "dsv8": true, "dsv8z": true, "lef": true, "lxf": true,
	"zip": true,
	"jpg": true, "jpeg": true, "png": true, "webp": true, "gif": true,
}

var (
	meetIdPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	fileIdPattern    = regexp.MustCompile(`^[0-9a-f]{24}$`)
	unsafeNameChars  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	nameTransliterer = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")
)

// FileStore keeps uploaded files. Paths are public paths like "/uploads/<meet_id>/<file id>/<name>".
type FileStore interface {
	// Put stores size bytes from content at path, replacing a file with the same name.
	Put(path string, size int64, content io.Reader) error
	// Prune deletes everything in dir ("/uploads/<meet_id>/<file id>") except the file named keep (may be empty).
	Prune(dir string, keep string) error
}

var fileStore FileStore

// SetFileStore enables uploads; nil disables them (the upload route answers 503, everything else works).
func SetFileStore(store FileStore) {
	fileStore = store
}

func UploadsEnabled() bool {
	return fileStore != nil
}

// ValidMeetId: meet ids become a directory name, so only plain characters are accepted.
func ValidMeetId(meetId string) bool {
	return meetIdPattern.MatchString(meetId)
}

func validFileId(fileId string) bool {
	return fileIdPattern.MatchString(fileId)
}

// UploadExtension returns the lower-case extension of name if uploads of that type are allowed.
func UploadExtension(name string) (string, bool) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	return ext, allowedUploadExtensions[ext]
}

// SanitizeFileName turns an uploaded file name into one that works unencoded in a URL path on every client
// (iOS builds URLs from the path without encoding): only letters, digits, '.', '_' and '-'; umlauts are
// transliterated, everything else becomes '-'.
func SanitizeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	ext := strings.ToLower(filepath.Ext(name))
	stem := strings.TrimSuffix(name, filepath.Ext(name))

	stem = unsafeNameChars.ReplaceAllString(nameTransliterer.Replace(stem), "-")
	stem = strings.Trim(stem, "-._")
	if len(stem) > 100 {
		stem = strings.Trim(stem[:100], "-._")
	}
	if stem == "" {
		stem = "file"
	}
	return stem + unsafeNameChars.ReplaceAllString(ext, "")
}

// uploadDir is the public path of a file record's upload directory, e.g. "/uploads/IMS25/<id>".
func uploadDir(meetId string, fileId string) string {
	return "/uploads/" + meetId + "/" + fileId
}

// IsUploadPath reports whether path points into the upload directory of that file record.
func IsUploadPath(meetId string, fileId string, path string) bool {
	return strings.HasPrefix(path, uploadDir(meetId, fileId)+"/")
}

// storeUpload checks the file and stores it for the record. Returns its public path and extension. Older uploads
// of the record stay until pruneUploads, so a failed database update can't lose the previous version.
func storeUpload(meetId string, fileId string, originalName string, size int64, content io.Reader) (path string, ext string, err error) {
	if !UploadsEnabled() {
		return "", "", ErrUploadsDisabled
	}
	if !ValidMeetId(meetId) || !validFileId(fileId) || size < 0 {
		return "", "", ErrFileInvalid
	}
	ext, ok := UploadExtension(originalName)
	if !ok {
		return "", "", ErrFileType
	}
	if size > MaxUploadSize {
		return "", "", ErrFileTooLarge
	}

	// The DownloadPage serves files with their sniffed content type (and downloads HTML instead of showing it);
	// an HTML page renamed to .pdf is rejected here already.
	head := make([]byte, min(512, size))
	if _, err = io.ReadFull(content, head); err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrFileInvalid, err)
	}
	if strings.HasPrefix(http.DetectContentType(head), "text/html") {
		return "", "", ErrFileType
	}

	path = uploadDir(meetId, fileId) + "/" + SanitizeFileName(originalName)
	if err = fileStore.Put(path, size, io.MultiReader(bytes.NewReader(head), content)); err != nil {
		return "", "", err
	}
	return path, ext, nil
}

// pruneUploads removes the record's uploads except keep (a public path; empty or another path: remove all).
func pruneUploads(meetId string, fileId string, keep string) error {
	if !UploadsEnabled() || !ValidMeetId(meetId) || !validFileId(fileId) {
		return nil
	}
	keepName := ""
	if IsUploadPath(meetId, fileId, keep) {
		keepName = strings.TrimPrefix(keep, uploadDir(meetId, fileId)+"/")
	}
	return fileStore.Prune(uploadDir(meetId, fileId), keepName)
}

// DownloadPageStore stores files through the DownloadPage's internal store (`_internal/files.php`).
type DownloadPageStore struct {
	baseUrl    string // with trailing slash, e.g. http://sr_web_productive_download/
	serviceKey string
	client     *http.Client
}

func NewDownloadPageStore(baseUrl string, serviceKey string) *DownloadPageStore {
	if !strings.HasSuffix(baseUrl, "/") {
		baseUrl += "/"
	}
	return &DownloadPageStore{baseUrl: baseUrl, serviceKey: serviceKey, client: &http.Client{Timeout: 5 * time.Minute}}
}

func (s *DownloadPageStore) Put(path string, size int64, content io.Reader) error {
	req, err := http.NewRequest(http.MethodPut, s.baseUrl+"_internal/files.php?path="+url.QueryEscape(path), content)
	if err != nil {
		return err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	return s.do(req, http.StatusCreated)
}

func (s *DownloadPageStore) Prune(dir string, keep string) error {
	query := url.Values{"dir": {dir}}
	if keep != "" {
		query.Set("keep", keep)
	}
	req, err := http.NewRequest(http.MethodDelete, s.baseUrl+"_internal/files.php?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	return s.do(req, http.StatusNoContent)
}

func (s *DownloadPageStore) do(req *http.Request, want int) error {
	req.Header.Set("X-Swimresults-Service", s.serviceKey)
	req.Header.Set("User-Agent", "SwimResults meeting-service")
	res, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrFileStore, err)
	}
	defer res.Body.Close()
	if res.StatusCode == want {
		return nil
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
	switch res.StatusCode {
	case http.StatusRequestEntityTooLarge:
		return ErrFileTooLarge
	case http.StatusUnsupportedMediaType:
		return ErrFileType
	default:
		return fmt.Errorf("%w: download page answered %d %s", ErrFileStore, res.StatusCode, body.Message)
	}
}
