package dto

import (
	"time"

	"github.com/swimresults/meeting-service/model"
)

// MeetingIterationRequest is the body of POST /meeting/iteration/:id.
type MeetingIterationRequest struct {
	MeetId    string    `json:"meet_id"`
	DateStart time.Time `json:"date_start"`
	DateEnd   time.Time `json:"date_end"`
}

// MeetingApprovalRequest is the body of PUT /meeting/approval/:id.
type MeetingApprovalRequest struct {
	Approval model.Approval `json:"approval"`
	Note     string         `json:"note,omitempty"`
}
