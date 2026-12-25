package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/dto"
	"github.com/swimresults/meeting-service/model"
	"github.com/swimresults/meeting-service/service"
	"github.com/swimresults/service-core/security"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

func meetingController() {
	router.GET("/meeting", getMeetings)
	router.GET("/meeting/:id", getMeeting)
	router.GET("/meeting/meet/:meet_id", getMeetingByMeetId)
	router.GET("/meeting/between/:date_start/:date_end", getMeetingWithDateBetween)
	security.Route(router, "GET", "/meeting/manage", security.PermissionManager, getManageableMeetings)

	security.Route(router, "DELETE", "/meeting/:id", security.PermissionManager, removeMeeting)
	security.Route(router, "POST", "/meeting", security.PermissionManager, addMeeting)
	security.Route(router, "POST", "/meeting/iteration/:id", security.PermissionManager, addMeetingIteration)
	security.Route(router, "PUT", "/meeting", security.PermissionMeeting, updateMeeting)
	security.Route(router, "PUT", "/meeting/approval/:id", security.PermissionAdmin, setMeetingApproval)
}

// respondManagementError maps the errors of the management flows to status codes.
func respondManagementError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := err.Error()
	switch {
	case errors.Is(err, service.ErrInvalidMeeting):
		status = http.StatusBadRequest
	case errors.Is(err, service.ErrMeetingNotFound):
		status = http.StatusNotFound
	case errors.Is(err, service.ErrMeetIdTaken), mongo.IsDuplicateKeyError(err):
		status = http.StatusConflict
		if !errors.Is(err, service.ErrMeetIdTaken) {
			message = service.ErrMeetIdTaken.Error()
		}
	case errors.Is(err, service.ErrGroupsUnavailable):
		status = http.StatusServiceUnavailable
	case errors.Is(err, service.ErrGroups):
		fmt.Printf("%s %s: %v\n", c.Request.Method, c.FullPath(), err)
		status = http.StatusBadGateway
		message = service.ErrGroups.Error() // details only in the log
	}
	c.IndentedJSON(status, gin.H{"message": message})
}

func getMeetings(c *gin.Context) {
	search := c.Query("search")

	var meetings []model.Meeting
	var err error

	if search != "" {
		meetings, err = service.GetMeetingsBySearch(search)
	} else {
		meetings, err = service.GetMeetings()
	}

	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, approvedOnly(meetings))
}

func getManageableMeetings(c *gin.Context) {
	claims := security.GetKeycloakClaims(c)
	if claims == nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "a user token is required"})
		return
	}

	meetings, err := service.GetMeetings()
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, manageable(meetings, claims))
}

func getMeeting(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	meeting, err := service.GetMeetingById(id)
	if err != nil || !callerSeesMeeting(c, meeting) {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": "no entry with given id found"})
		return
	}

	c.IndentedJSON(http.StatusOK, meeting)
}

func getMeetingByMeetId(c *gin.Context) {
	id := c.Param("meet_id")
	if id == "" {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given meet_id is empty"})
		return
	}

	meeting, err := service.GetMeetingByMeetId(id)
	if err != nil || !callerSeesMeeting(c, meeting) {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": "no entry with given meet_id found"})
		return
	}

	c.IndentedJSON(http.StatusOK, meeting)
}

func getMeetingWithDateBetween(c *gin.Context) {
	c.String(http.StatusNotImplemented, "not implemented")
}

func removeMeeting(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	meeting, err := service.GetMeetingDocument(id)
	if err != nil {
		respondManagementError(c, err)
		return
	}
	if !canDeleteMeeting(meeting, security.IsServiceRequest(c), security.GetKeycloakClaims(c)) {
		c.IndentedJSON(http.StatusForbidden, gin.H{"message": "only admins can delete approved meetings; managers can delete their own meetings while under review"})
		return
	}

	if err := service.DeleteMeeting(c.Request.Context(), meeting); err != nil {
		respondManagementError(c, err)
		return
	}

	c.IndentedJSON(http.StatusNoContent, "")
}

func addMeeting(c *gin.Context) {
	body, err := c.GetRawData()
	if err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	var meeting model.Meeting
	if err := json.Unmarshal(body, &meeting); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	r, err := service.CreateMeeting(c.Request.Context(), meeting, givenIteration(body), security.GetUserID(c))
	if err != nil {
		respondManagementError(c, err)
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

// givenIteration returns the body's `iteration` if the field is present (also 0 = no iteration), else nil: the service
// then numbers the meeting after the series' highest iteration.
func givenIteration(body []byte) *int {
	var probe struct {
		Iteration *int `json:"iteration"`
	}
	if json.Unmarshal(body, &probe) != nil {
		return nil
	}
	return probe.Iteration
}

func addMeetingIteration(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	var request dto.MeetingIterationRequest
	if err := c.BindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	source, err := service.GetMeetingDocument(id)
	if err != nil || !canSeeMeeting(source, false, security.GetKeycloakClaims(c)) {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": "source meeting not found"})
		return
	}

	r, err := service.CreateIteration(c.Request.Context(), source, request, security.GetUserID(c))
	if err != nil {
		respondManagementError(c, err)
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

func updateMeeting(c *gin.Context) {
	var meeting model.Meeting
	if err := c.BindJSON(&meeting); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	if !meeting.Course.IsValid() {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "course must be LCM or SCM"})
		return
	}

	if !requireMeetingAccess(c, meeting.MeetId) {
		return
	}

	r, err := service.UpdateMeeting(meeting)
	if err != nil {
		respondManagementError(c, err)
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

func setMeetingApproval(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	var request dto.MeetingApprovalRequest
	if err := c.BindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	r, err := service.SetApproval(id, request, security.GetUserID(c))
	if err != nil {
		respondManagementError(c, err)
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}
