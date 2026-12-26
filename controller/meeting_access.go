package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/model"
	"github.com/swimresults/service-core/security"
)

// canSeeMeeting: approved meetings are public; others only for service-key callers, admins and the
// meeting's managers.
func canSeeMeeting(meeting model.Meeting, isService bool, claims *security.KeycloakClaims) bool {
	return meeting.IsApproved() || isService || security.CanAccessMeeting(claims, meeting.MeetId)
}

// canDeleteMeeting: admins and service-key callers always; the meeting's managers only while it is under review.
func canDeleteMeeting(meeting model.Meeting, isService bool, claims *security.KeycloakClaims) bool {
	if isService || security.IsAdmin(claims) {
		return true
	}
	return meeting.IsUnderReview() && security.CanAccessMeeting(claims, meeting.MeetId)
}

// approvedOnly keeps the meetings that may appear in public lists.
func approvedOnly(meetings []model.Meeting) []model.Meeting {
	result := make([]model.Meeting, 0, len(meetings))
	for _, m := range meetings {
		if m.IsApproved() {
			result = append(result, m)
		}
	}
	return result
}

// manageable keeps the meetings the caller may manage: all for admins, else those in the events claim.
func manageable(meetings []model.Meeting, claims *security.KeycloakClaims) []model.Meeting {
	result := make([]model.Meeting, 0)
	for _, m := range meetings {
		if security.CanAccessMeeting(claims, m.MeetId) {
			result = append(result, m)
		}
	}
	return result
}

// callerSeesMeeting applies canSeeMeeting to the current request. An invalid token counts as anonymous, so public
// lookups keep working with an expired token.
func callerSeesMeeting(c *gin.Context, meeting model.Meeting) bool {
	if meeting.IsApproved() {
		return true
	}
	claims, _ := security.OptionalClaims(c)
	return canSeeMeeting(meeting, security.IsServiceRequest(c), claims)
}

// requireMeetingAccess is for routes that only know the meeting after reading the body or the stored document. Service
// requests, admins and managers of the meeting pass; everybody else gets a 403 and false.
func requireMeetingAccess(c *gin.Context, meetId string) bool {
	claims := security.GetKeycloakClaims(c)
	if security.IsServiceRequest(c) || security.IsAdmin(claims) || security.CanAccessMeeting(claims, meetId) {
		return true
	}
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "insufficient permissions for this meeting"})
	return false
}
