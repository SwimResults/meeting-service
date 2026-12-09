package service

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/swimresults/meeting-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// File management for a meeting's organisers (routes /file/meet/:meet_id/...). Every function checks that the
// record belongs to the given meeting, so a manager of one meeting can't touch another meeting's files.

var extensionPattern = regexp.MustCompile(`^[a-z0-9]{0,10}$`)

// NormalizeFileInput validates and cleans the fields an organiser may edit. It returns ErrFileInvalid (wrapped,
// with the reason) on bad input.
func NormalizeFileInput(file model.StorageFile) (model.StorageFile, error) {
	file.Name = strings.TrimSpace(file.Name)
	if file.Name == "" || len(file.Name) > 120 {
		return file, fmt.Errorf("%w: name must have 1 to 120 characters", ErrFileInvalid)
	}

	file.Path = strings.TrimSpace(file.Path)
	if file.Path != "" {
		if file.Path[0] != '/' {
			file.Path = "/" + file.Path
		}
		if strings.Contains(file.Path, "..") || strings.Contains(file.Path, "\\") {
			return file, fmt.Errorf("%w: path must not contain '..' or '\\'", ErrFileInvalid)
		}
	}

	file.Url = strings.TrimSpace(file.Url)
	if file.Url != "" {
		u, err := url.Parse(file.Url)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return file, fmt.Errorf("%w: url must be an http(s) address", ErrFileInvalid)
		}
	}

	file.Extension = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(file.Extension), "."))
	if !extensionPattern.MatchString(file.Extension) {
		return file, fmt.Errorf("%w: extension must be up to 10 letters or digits", ErrFileInvalid)
	}
	return file, nil
}

// GetFilesByMeeting returns all files of a meeting, also those not in the public file list.
func GetFilesByMeeting(meeting string) ([]model.StorageFile, error) {
	files, err := getFilesByBsonDocument(bson.D{{"meeting", meeting}})
	if files == nil && err == nil {
		files = []model.StorageFile{}
	}
	return files, err
}

func getFileOfMeeting(meeting string, id primitive.ObjectID) (model.StorageFile, error) {
	files, err := getFilesByBsonDocument(bson.D{{"_id", id}, {"meeting", meeting}})
	if err != nil {
		return model.StorageFile{}, err
	}
	if len(files) == 0 {
		return model.StorageFile{}, ErrFileNotFound
	}
	return files[0], nil
}

// AddFileToMeeting creates a file record. Id, meeting and the download counter are set by the service.
func AddFileToMeeting(meeting string, input model.StorageFile) (model.StorageFile, error) {
	file, err := NormalizeFileInput(input)
	if err != nil {
		return model.StorageFile{}, err
	}
	file.Identifier = primitive.NilObjectID
	file.Meeting = meeting
	file.Downloads = 0
	return AddFile(file)
}

// UpdateFileOfMeeting changes the editable fields (name, path, url, extension, list flags, ordering). Meeting,
// download counter and creation time stay as stored. If the path moves away from an uploaded file, the upload is
// deleted.
func UpdateFileOfMeeting(meeting string, id primitive.ObjectID, input model.StorageFile) (model.StorageFile, error) {
	stored, err := getFileOfMeeting(meeting, id)
	if err != nil {
		return model.StorageFile{}, err
	}
	file, err := NormalizeFileInput(input)
	if err != nil {
		return model.StorageFile{}, err
	}

	if err = setFileFields(id, file); err != nil {
		return model.StorageFile{}, err
	}
	if IsUploadPath(meeting, id.Hex(), stored.Path) && stored.Path != file.Path {
		if err = pruneUploads(meeting, id.Hex(), file.Path); err != nil {
			fmt.Printf("could not remove old upload of file %s: %v\n", id.Hex(), err)
		}
	}
	return GetFileById(id)
}

// RemoveFileOfMeeting deletes the record and, if it has one, its uploaded file.
func RemoveFileOfMeeting(meeting string, id primitive.ObjectID) error {
	if _, err := getFileOfMeeting(meeting, id); err != nil {
		return err
	}
	if err := RemoveFileById(id); err != nil {
		return err
	}
	if err := pruneUploads(meeting, id.Hex(), ""); err != nil {
		fmt.Printf("could not remove upload of deleted file %s: %v\n", id.Hex(), err)
	}
	return nil
}

// StoreFileContent saves an uploaded file for the record and points the record at it: path, extension and
// existing = true; an external url is cleared, because the apps prefer it over the path. The previous upload of
// this record is removed afterwards.
func StoreFileContent(meeting string, id primitive.ObjectID, originalName string, content io.Reader) (model.StorageFile, error) {
	stored, err := getFileOfMeeting(meeting, id)
	if err != nil {
		return model.StorageFile{}, err
	}

	path, ext, err := storeUpload(meeting, id.Hex(), originalName, content)
	if err != nil {
		return model.StorageFile{}, err
	}

	previousPath := stored.Path
	stored.Path = path
	stored.Extension = ext
	stored.Url = ""
	stored.Existing = true
	if err = setFileFields(id, stored); err != nil {
		// keep the previous version; the new file is unreferenced, so remove it unless it replaced the old one
		if path != previousPath {
			_ = pruneUploads(meeting, id.Hex(), previousPath)
		}
		return model.StorageFile{}, err
	}
	if err = pruneUploads(meeting, id.Hex(), path); err != nil {
		fmt.Printf("could not remove old upload of file %s: %v\n", id.Hex(), err)
	}
	return GetFileById(id)
}

// setFileFields writes the editable fields with $set, so a concurrent download count increment isn't lost.
func setFileFields(id primitive.ObjectID, file model.StorageFile) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	r, err := fileCollection.UpdateOne(ctx, bson.D{{"_id", id}}, bson.D{{"$set", bson.D{
		{"name", file.Name},
		{"path", file.Path},
		{"url", file.Url},
		{"extension", file.Extension},
		{"in_file_list", file.InFileList},
		{"hidden", file.Hidden},
		{"existing", file.Existing},
		{"ordering", file.Ordering},
		{"updated_at", time.Now()},
	}}})
	if err != nil {
		return err
	}
	if r.MatchedCount == 0 {
		return ErrFileNotFound
	}
	return nil
}
