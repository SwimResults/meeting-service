package controller

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/service"
	"github.com/swimresults/service-core/security"
)

// maxSettingsBodySize leaves room for the envelope ({"version": n, "data": ...}) and whitespace around the data.
const maxSettingsBodySize = service.MaxSettingsDataSize + 1<<20

type meetingSettingsWrite struct {
	Version *int            `json:"version"`
	Data    json.RawMessage `json:"data"`
}

func meetingSettingsController() {
	security.Route(router, "GET", "/meeting/meet/:meet_id/settings", security.PermissionMeeting, listMeetingSettings)
	security.Route(router, "GET", "/meeting/meet/:meet_id/settings/:kind", security.PermissionMeeting, getMeetingSettings)
	security.Route(router, "PUT", "/meeting/meet/:meet_id/settings/:kind", security.PermissionMeeting, putMeetingSettings)
	security.Route(router, "DELETE", "/meeting/meet/:meet_id/settings/:kind", security.PermissionMeeting, deleteMeetingSettings)
}

// settingsParams reads meet_id and kind; on invalid values it answers 400 and returns ok = false.
func settingsParams(c *gin.Context, withKind bool) (meeting string, kind string, ok bool) {
	meeting = c.Param("meet_id")
	if meeting == "" {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given meet_id is empty"})
		return "", "", false
	}
	if withKind {
		kind = c.Param("kind")
		if !service.ValidSettingsKind(kind) {
			c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "kind must match ^[a-z0-9-]{1,40}$"})
			return "", "", false
		}
	}
	return meeting, kind, true
}

func respondSettingsError(c *gin.Context, err error) {
	var conflict *service.SettingsConflictError
	switch {
	case errors.As(err, &conflict):
		c.IndentedJSON(http.StatusConflict, gin.H{"message": err.Error(), "current": conflict.Current})
	case errors.Is(err, service.ErrSettingsNotFound):
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrSettingsInvalid):
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
	case errors.Is(err, service.ErrSettingsTooLarge):
		c.IndentedJSON(http.StatusRequestEntityTooLarge, gin.H{"message": err.Error()})
	default:
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
	}
}

func listMeetingSettings(c *gin.Context) {
	meeting, _, ok := settingsParams(c, false)
	if !ok {
		return
	}
	infos, err := service.ListMeetingSettings(c.Request.Context(), meeting)
	if err != nil {
		respondSettingsError(c, err)
		return
	}
	c.IndentedJSON(http.StatusOK, infos)
}

func getMeetingSettings(c *gin.Context) {
	meeting, kind, ok := settingsParams(c, true)
	if !ok {
		return
	}
	s, err := service.GetMeetingSettings(c.Request.Context(), meeting, kind)
	if err != nil {
		respondSettingsError(c, err)
		return
	}
	c.JSON(http.StatusOK, s) // not indented: data may be megabytes
}

// readSettingsWrite parses and validates the PUT body; on errors it answers and returns ok = false.
func readSettingsWrite(c *gin.Context) (version int, data json.RawMessage, ok bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSettingsBodySize)
	body, err := c.GetRawData()
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			respondSettingsError(c, service.ErrSettingsTooLarge)
		} else {
			c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		}
		return 0, nil, false
	}

	var write meetingSettingsWrite
	if err := json.Unmarshal(body, &write); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "body must be {\"version\": <int>, \"data\": {...}}: " + err.Error()})
		return 0, nil, false
	}
	if write.Version == nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "version is required (0 for new settings)"})
		return 0, nil, false
	}
	if *write.Version < 0 {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "version must not be negative"})
		return 0, nil, false
	}
	data, err = service.NormalizeSettingsData(write.Data)
	if err != nil {
		respondSettingsError(c, err)
		return 0, nil, false
	}
	return *write.Version, data, true
}

// settingsAuthor is the user id from the token, or "service" for service-key requests.
func settingsAuthor(c *gin.Context) string {
	if user := security.GetUserID(c); user != "" {
		return user
	}
	if security.IsServiceRequest(c) {
		return "service"
	}
	return ""
}

func putMeetingSettings(c *gin.Context) {
	meeting, kind, ok := settingsParams(c, true)
	if !ok {
		return
	}
	version, data, ok := readSettingsWrite(c)
	if !ok {
		return
	}
	s, err := service.PutMeetingSettings(c.Request.Context(), meeting, kind, version, data, settingsAuthor(c))
	if err != nil {
		respondSettingsError(c, err)
		return
	}
	c.JSON(http.StatusOK, s)
}

func deleteMeetingSettings(c *gin.Context) {
	meeting, kind, ok := settingsParams(c, true)
	if !ok {
		return
	}
	if err := service.DeleteMeetingSettings(c.Request.Context(), meeting, kind); err != nil {
		respondSettingsError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
