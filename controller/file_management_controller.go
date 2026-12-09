package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/model"
	"github.com/swimresults/meeting-service/service"
	"github.com/swimresults/service-core/security"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// maxFileJsonBodySize: file records are small; the limit only guards against nonsense.
const maxFileJsonBodySize = 64 << 10

// fileManagementController: the meeting's organisers (and admins) manage its file list. Unlike the older
// /file routes (permission manager, any meeting), these check the meeting and that the file belongs to it.
func fileManagementController() {
	security.Route(router, "GET", "/file/meet/:meet_id", security.PermissionMeeting, getFilesOfMeeting)
	security.Route(router, "POST", "/file/meet/:meet_id", security.PermissionMeeting, addFileToMeeting)
	security.Route(router, "PUT", "/file/meet/:meet_id/:id", security.PermissionMeeting, updateFileOfMeeting)
	security.Route(router, "DELETE", "/file/meet/:meet_id/:id", security.PermissionMeeting, removeFileOfMeeting)
	security.Route(router, "POST", "/file/meet/:meet_id/:id/upload", security.PermissionMeeting, uploadFileContent)
}

// fileParams reads meet_id and, if withId, the file id; on invalid values it answers 400 and returns ok = false.
func fileParams(c *gin.Context, withId bool) (meeting string, id primitive.ObjectID, ok bool) {
	meeting = c.Param("meet_id")
	if !service.ValidMeetId(meeting) {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given meet_id is invalid"})
		return "", id, false
	}
	if withId {
		var err error
		if id, err = primitive.ObjectIDFromHex(c.Param("id")); err != nil {
			c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
			return "", id, false
		}
	}
	return meeting, id, true
}

func respondFileError(c *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, service.ErrFileNotFound):
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrFileInvalid):
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrFileType):
		c.IndentedJSON(http.StatusUnsupportedMediaType, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrFileTooLarge), errors.As(err, &tooLarge):
		c.IndentedJSON(http.StatusRequestEntityTooLarge, gin.H{"message": service.ErrFileTooLarge.Error()})
	case errors.Is(err, service.ErrUploadsDisabled):
		c.IndentedJSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
	default:
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
	}
}

func bindFileInput(c *gin.Context) (model.StorageFile, bool) {
	var file model.StorageFile
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxFileJsonBodySize)
	if err := c.ShouldBindJSON(&file); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return file, false
	}
	return file, true
}

func getFilesOfMeeting(c *gin.Context) {
	meeting, _, ok := fileParams(c, false)
	if !ok {
		return
	}
	files, err := service.GetFilesByMeeting(meeting)
	if err != nil {
		respondFileError(c, err)
		return
	}
	c.IndentedJSON(http.StatusOK, files)
}

func addFileToMeeting(c *gin.Context) {
	meeting, _, ok := fileParams(c, false)
	if !ok {
		return
	}
	input, ok := bindFileInput(c)
	if !ok {
		return
	}
	file, err := service.AddFileToMeeting(meeting, input)
	if err != nil {
		respondFileError(c, err)
		return
	}
	c.IndentedJSON(http.StatusOK, file)
}

func updateFileOfMeeting(c *gin.Context) {
	meeting, id, ok := fileParams(c, true)
	if !ok {
		return
	}
	input, ok := bindFileInput(c)
	if !ok {
		return
	}
	file, err := service.UpdateFileOfMeeting(meeting, id, input)
	if err != nil {
		respondFileError(c, err)
		return
	}
	c.IndentedJSON(http.StatusOK, file)
}

func removeFileOfMeeting(c *gin.Context) {
	meeting, id, ok := fileParams(c, true)
	if !ok {
		return
	}
	if err := service.RemoveFileOfMeeting(meeting, id); err != nil {
		respondFileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// uploadFileContent: multipart/form-data with the field "file". The record must exist (create it first).
func uploadFileContent(c *gin.Context) {
	meeting, id, ok := fileParams(c, true)
	if !ok {
		return
	}
	if !service.UploadsEnabled() {
		respondFileError(c, service.ErrUploadsDisabled)
		return
	}
	// room for the multipart envelope around the file
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxUploadSize+1<<20)

	header, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			respondFileError(c, err)
			return
		}
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "multipart field 'file' is missing: " + err.Error()})
		return
	}
	if header.Size > service.MaxUploadSize {
		respondFileError(c, service.ErrFileTooLarge)
		return
	}
	if _, allowed := service.UploadExtension(header.Filename); !allowed {
		respondFileError(c, service.ErrFileType)
		return
	}

	content, err := header.Open()
	if err != nil {
		respondFileError(c, err)
		return
	}
	defer content.Close()

	file, err := service.StoreFileContent(meeting, id, header.Filename, content)
	if err != nil {
		respondFileError(c, err)
		return
	}
	c.IndentedJSON(http.StatusOK, file)
}
