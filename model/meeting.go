package model

import (
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type Meeting struct {
	Identifier  primitive.ObjectID `json:"_id,omitempty" bson:"_id,omitempty"`
	DateStart   time.Time          `json:"date_start,omitempty" bson:"date_start,omitempty"`
	DateEnd     time.Time          `json:"date_end,omitempty" bson:"date_end,omitempty"`
	LocationId  primitive.ObjectID `json:"-" bson:"location_id,omitempty"`
	Location    Location           `json:"location,omitempty" bson:"-"`
	Organizer   primitive.ObjectID `json:"organizer_id,omitempty" bson:"organizer_id,omitempty"`
	SeriesId    primitive.ObjectID `json:"-" bson:"series_id,omitempty"`
	Series      MeetingSeries      `json:"series,omitempty" bson:"-"`
	Iteration   int                `json:"iteration,omitempty" bson:"iteration,omitempty"`
	Subtitles   []string           `json:"subtitles,omitempty" bson:"subtitles,omitempty"`
	Warnings    []string           `json:"warnings,omitempty" bson:"warnings,omitempty"`
	Tags        []string           `json:"tags,omitempty" bson:"tags,omitempty"`
	State       string             `json:"state,omitempty" bson:"state,omitempty"`   // options: HIDDEN; ANNOUNCED; PREPARATION; OPENING; RUNNING; BREAK; PAUSE; FINAL; OVER; ARCHIVED;
	Course      Course             `json:"course,omitempty" bson:"course,omitempty"` // LCM or SCM; empty = unknown
	Unpublished bool               `json:"unpublished,omitempty" bson:"unpublished,omitempty"`
	MeetId      string             `json:"meet_id,omitempty" bson:"meet_id,omitempty"`
	Data        MeetingData        `json:"data,omitempty" bson:"data,omitempty"`
	Layout      MeetingLayout      `json:"layout,omitempty" bson:"layout,omitempty"`

	// Review by an admin; see approval.go. Empty means approved (meetings from before the review existed).
	Approval     Approval  `json:"approval,omitempty" bson:"approval,omitempty"`
	ApprovalNote string    `json:"approval_note,omitempty" bson:"approval_note,omitempty"`
	ApprovedBy   string    `json:"approved_by,omitempty" bson:"approved_by,omitempty"` // Keycloak sub
	ApprovedAt   time.Time `json:"approved_at,omitempty" bson:"approved_at,omitempty"`
	CreatedBy    string    `json:"created_by,omitempty" bson:"created_by,omitempty"` // Keycloak sub, set by the server

	AddedAt   time.Time `json:"added_at,omitempty" bson:"added_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty" bson:"updated_at,omitempty"`
}
