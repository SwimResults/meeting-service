package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/dto"
	"github.com/swimresults/meeting-service/model"
	"github.com/swimresults/meeting-service/service"
	"github.com/swimresults/service-core/security"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func incidentController() {
	router.GET("/incident/:id", getIncident)
	router.GET("/incident/meet/:meeting", getIncidentByMeeting)

	security.Route(router, "DELETE", "/incident/:id", security.PermissionManager, removeIncident)
	security.Route(router, "POST", "/incident", security.PermissionManager, addIncident)
	security.Route(router, "PUT", "/incident", security.PermissionManager, updateIncident)

	security.Route(router, "POST", "/incident/meet/:meet_id/change_date", security.PermissionMeeting, updateIncidentDatesByMeeting)
}

func getIncidentByMeeting(c *gin.Context) {
	meeting := c.Param("meeting")
	if meeting == "" {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given meeting was empty"})
		return
	}
	incidents, err := service.GetIncidentsByMeeting(meeting)
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, incidents)
}

func getIncident(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	incident, err := service.GetIncidentById(id)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, incident)
}

func removeIncident(c *gin.Context) {
	id, convErr := primitive.ObjectIDFromHex(c.Param("id"))
	if convErr != nil {
		c.IndentedJSON(http.StatusBadRequest, gin.H{"message": "given id was not of type ObjectID"})
		return
	}

	stored, err := service.GetIncidentById(id)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if !requireMeetingAccess(c, stored.Meeting) {
		return
	}

	err = service.RemoveIncidentById(id)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusNoContent, "")
}

func addIncident(c *gin.Context) {
	var incident model.Incident
	if err := c.BindJSON(&incident); err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	if !requireMeetingAccess(c, incident.Meeting) {
		return
	}

	r, err := service.AddIncident(incident)
	if err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

func updateIncident(c *gin.Context) {
	var incident model.Incident
	if err := c.BindJSON(&incident); err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	if !requireMeetingAccess(c, incident.Meeting) {
		return
	}

	stored, err := service.GetIncidentById(incident.Identifier)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if !requireMeetingAccess(c, stored.Meeting) {
		return
	}

	r, err := service.UpdateIncident(incident)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, r)
}

func updateIncidentDatesByMeeting(c *gin.Context) {
	meeting := c.Param("meet_id")

	if meeting == "" {
		c.String(http.StatusBadRequest, "no meeting id given")
		return
	}

	var request dto.IncidentDateRequest
	if err := c.BindJSON(&request); err != nil {
		c.IndentedJSON(http.StatusInternalServerError, gin.H{"message": err.Error()})
		return
	}

	info, err := service.UpdateIncidentDateByMeeting(meeting, request.Time, request.UpdateTimeZone)
	if err != nil {
		c.IndentedJSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}

	c.IndentedJSON(http.StatusOK, info)
}
