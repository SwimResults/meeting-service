package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Uploaded file contents live in the shared files volume, the same directory the DownloadPage serves
// (download.swimresults.de/<path>) and import-service writes to:
//
//	<filesDir>/<meet_id>/uploads/<file id>/<sanitized name>.<ext>
//
// One directory per file record keeps names readable (the browser shows them) and unique, and lets the service
// replace or delete an upload without touching anything it didn't write itself (SFTP uploads, imports).

// MaxUploadSize matches the gateway's body limit (50 MB).
const MaxUploadSize = 50 << 20

var (
	ErrUploadsDisabled = errors.New("file uploads are disabled (SR_MEETING_FILES_DIR is not set)")
	ErrFileType        = errors.New("file type not allowed")
	ErrFileTooLarge    = fmt.Errorf("file is larger than %d MB", MaxUploadSize>>20)
	ErrFileNotFound    = errors.New("no file with this id in this meeting")
	ErrFileInvalid     = errors.New("invalid file")
)

// allowedUploadExtensions: documents, timing data, images and archives organisers publish. Nothing a browser or the
// DownloadPage's Apache would run or render as a page (html, svg, php, js, …).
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
	unsafeNameChars  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	nameTransliterer = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")
)

var filesDir string

// SetFilesDir enables uploads into dir (the files volume). An empty dir disables them.
func SetFilesDir(dir string) error {
	if dir == "" {
		filesDir = ""
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	filesDir = dir
	return nil
}

func UploadsEnabled() bool {
	return filesDir != ""
}

// ValidMeetId: meet ids become a directory name, so only plain characters are accepted.
func ValidMeetId(meetId string) bool {
	return meetIdPattern.MatchString(meetId)
}

// UploadExtension returns the lower-case extension of name if uploads of that type are allowed.
func UploadExtension(name string) (string, bool) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	return ext, allowedUploadExtensions[ext]
}

// SanitizeFileName turns an uploaded file name into one that works unencoded in a URL path on every client:
// only letters, digits, '.', '_' and '-'; umlauts are transliterated, everything else becomes '-'.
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

// uploadDirPath is the public path prefix of a file record's upload directory, e.g. "/IMS25/uploads/<id>/".
func uploadDirPath(meetId string, fileId string) string {
	return "/" + meetId + "/uploads/" + fileId + "/"
}

// IsUploadPath reports whether path points into the upload directory of that file record.
func IsUploadPath(meetId string, fileId string, path string) bool {
	return strings.HasPrefix(path, uploadDirPath(meetId, fileId))
}

// storeUpload writes the content into the record's upload directory and returns its public path (relative to the
// files volume, with a leading slash, as stored in StorageFile.Path) and its extension. Older files in that directory
// stay until pruneUploads is called, so a failed database update can't lose the previous version.
func storeUpload(meetId string, fileId string, originalName string, content io.Reader) (path string, ext string, err error) {
	if !UploadsEnabled() {
		return "", "", ErrUploadsDisabled
	}
	if !ValidMeetId(meetId) || !validFileId(fileId) {
		return "", "", ErrFileInvalid
	}
	ext, ok := UploadExtension(originalName)
	if !ok {
		return "", "", ErrFileType
	}

	// The DownloadPage serves files with their sniffed content type, so an HTML page renamed to .pdf would
	// open as a page on download.swimresults.de. Reject it here (the DownloadPage also refuses to render it).
	head := make([]byte, 512)
	n, err := io.ReadFull(content, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", "", err
	}
	head = head[:n]
	if strings.HasPrefix(http.DetectContentType(head), "text/html") {
		return "", "", ErrFileType
	}

	dir := filepath.Join(filesDir, meetId, "uploads", fileId)
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	name := SanitizeFileName(originalName)

	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename

	written, err := io.Copy(tmp, io.MultiReader(bytes.NewReader(head), io.LimitReader(content, MaxUploadSize+1-int64(n))))
	if err == nil && written > MaxUploadSize {
		err = ErrFileTooLarge
	}
	if err == nil {
		err = tmp.Chmod(0o644) // CreateTemp creates 0600; the DownloadPage's Apache user must read it
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", "", err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return "", "", err
	}
	return uploadDirPath(meetId, fileId) + name, ext, nil
}

// pruneUploads removes everything in the record's upload directory except keep (a public path, may be empty).
func pruneUploads(meetId string, fileId string, keep string) error {
	if !UploadsEnabled() || !ValidMeetId(meetId) || !validFileId(fileId) {
		return nil
	}
	dir := filepath.Join(filesDir, meetId, "uploads", fileId)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	remaining := 0
	for _, e := range entries {
		if uploadDirPath(meetId, fileId)+e.Name() == keep {
			remaining++
			continue
		}
		if err = os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	if remaining == 0 {
		return os.Remove(dir)
	}
	return nil
}

var fileIdPattern = regexp.MustCompile(`^[0-9a-f]{24}$`)

func validFileId(fileId string) bool {
	return fileIdPattern.MatchString(fileId)
}
