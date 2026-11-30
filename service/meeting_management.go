package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/swimresults/meeting-service/dto"
	"github.com/swimresults/meeting-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// Errors of the meeting management flows. Controllers map them to status codes.
var (
	ErrInvalidMeeting    = errors.New("invalid meeting")                         // 400
	ErrMeetingNotFound   = errors.New("meeting not found")                       // 404
	ErrMeetIdTaken       = errors.New("meet_id is already used")                 // 409
	ErrGroupsUnavailable = errors.New("keycloak admin access is not configured") // 503
	ErrGroups            = errors.New("keycloak request failed")                 // 502
)

// MeetingGroups manages the per-meeting Keycloak groups that grant managers access to one meeting.
type MeetingGroups interface {
	// Create creates the group for meetId and adds the creator. ErrMeetIdTaken if the group exists.
	Create(ctx context.Context, meetId string, creator string) (groupID string, err error)
	// Delete deletes a group by id (rollback of Create).
	Delete(ctx context.Context, groupID string) error
	// DeleteIfCreatedByService deletes the group of meetId if this service created it; other groups are kept.
	DeleteIfCreatedByService(ctx context.Context, meetId string) error
}

// meetingGroups is nil when Keycloak admin access isn't configured; creation then answers ErrGroupsUnavailable.
var meetingGroups MeetingGroups

// SetMeetingGroups configures the Keycloak group management (nil disables meeting creation).
func SetMeetingGroups(g MeetingGroups) {
	meetingGroups = g
}

// meetingStore is the persistence the management flows need; mongoMeetingStore in production.
type meetingStore interface {
	document(id primitive.ObjectID) (model.Meeting, bool, error) // stored document, without series/location lookups
	existsMeetId(meetId string) (bool, error)
	seriesExists(id primitive.ObjectID) (bool, error)
	maxIteration(seriesId primitive.ObjectID) (int, error)
	insert(meeting model.Meeting) (model.Meeting, error)
	replace(meeting model.Meeting) (model.Meeting, error)
	remove(id primitive.ObjectID) error
}

var store meetingStore = mongoMeetingStore{}

// GetMeetingDocument returns the stored meeting without filling series or location (ErrMeetingNotFound if absent).
func GetMeetingDocument(id primitive.ObjectID) (model.Meeting, error) {
	meeting, found, err := store.document(id)
	if err != nil {
		return model.Meeting{}, err
	}
	if !found {
		return model.Meeting{}, ErrMeetingNotFound
	}
	return meeting, nil
}

// CreateMeeting creates a meeting for review: validates it, creates the Keycloak group with the creator, then
// stores the meeting as PENDING. If storing fails, the group is deleted again.
// iteration: nil = the series' highest iteration + 1, or none if the series has no numbered meetings; otherwise the
// given value (0 = no iteration), replacing meeting.Iteration.
func CreateMeeting(ctx context.Context, meeting model.Meeting, iteration *int, creator string) (model.Meeting, error) {
	if creator == "" {
		return model.Meeting{}, fmt.Errorf("%w: a user token is required to create a meeting", ErrInvalidMeeting)
	}
	if meetingGroups == nil {
		return model.Meeting{}, ErrGroupsUnavailable
	}
	if iteration != nil {
		meeting.Iteration = *iteration
	}
	if err := validateNewMeeting(meeting); err != nil {
		return model.Meeting{}, err
	}

	exists, err := store.seriesExists(meeting.Series.Identifier)
	if err != nil {
		return model.Meeting{}, err
	}
	if !exists {
		return model.Meeting{}, fmt.Errorf("%w: series %s doesn't exist", ErrInvalidMeeting, meeting.Series.Identifier.Hex())
	}

	taken, err := store.existsMeetId(meeting.MeetId)
	if err != nil {
		return model.Meeting{}, err
	}
	if taken {
		return model.Meeting{}, fmt.Errorf("%w: %s", ErrMeetIdTaken, meeting.MeetId)
	}

	if iteration == nil {
		max, err := store.maxIteration(meeting.Series.Identifier)
		if err != nil {
			return model.Meeting{}, err
		}
		meeting.Iteration = 0
		if max > 0 {
			meeting.Iteration = max + 1
		}
	}

	meeting.Identifier = primitive.NilObjectID
	meeting.Approval = model.ApprovalPending
	meeting.ApprovalNote = ""
	meeting.ApprovedBy = ""
	meeting.ApprovedAt = time.Time{}
	meeting.CreatedBy = creator

	groupID, err := meetingGroups.Create(ctx, meeting.MeetId, creator)
	if err != nil {
		return model.Meeting{}, err
	}

	created, err := store.insert(meeting)
	if err != nil {
		if delErr := meetingGroups.Delete(context.WithoutCancel(ctx), groupID); delErr != nil {
			fmt.Printf("meeting %s: insert failed and Keycloak group %s could not be removed: %v\n", meeting.MeetId, groupID, delErr)
		}
		return model.Meeting{}, err
	}
	return created, nil
}

// CreateIteration creates the next meeting of the source meeting's series from a copy of the source document.
// The caller must have checked that the source is visible to the creator.
func CreateIteration(ctx context.Context, source model.Meeting, req dto.MeetingIterationRequest, creator string) (model.Meeting, error) {
	if source.SeriesId.IsZero() {
		return model.Meeting{}, fmt.Errorf("%w: source meeting has no series", ErrInvalidMeeting)
	}
	return CreateMeeting(ctx, BuildIteration(source, req), req.Iteration, creator)
}

// BuildIteration copies the meeting document of source for a new iteration: no events, age groups, files or
// incidents (they live in other collections), no warnings, no review data, a new push channel.
func BuildIteration(source model.Meeting, req dto.MeetingIterationRequest) model.Meeting {
	data := source.Data
	data.PushNotificationChannel = "" // per meeting (iOS Live Activities); a copy would mix two meetings
	data.Sponsors = slices.Clone(source.Data.Sponsors)

	return model.Meeting{
		MeetId:    req.MeetId,
		DateStart: req.DateStart,
		DateEnd:   req.DateEnd,
		Series:    model.MeetingSeries{Identifier: source.SeriesId},
		Location:  model.Location{Identifier: source.LocationId},
		Organizer: source.Organizer,
		Course:    source.Course,
		Subtitles: slices.Clone(source.Subtitles),
		Tags:      slices.Clone(source.Tags),
		State:     "ANNOUNCED",
		Data:      data,
		Layout:    source.Layout,
		// Iteration: set by CreateMeeting from req.Iteration.
	}
}

// UpdateMeeting replaces a meeting. meet_id can't change; review data, creator and added_at are kept from the
// stored document. A rejected meeting goes back to PENDING.
func UpdateMeeting(meeting model.Meeting) (model.Meeting, error) {
	stored, err := GetMeetingDocument(meeting.Identifier)
	if err != nil {
		return model.Meeting{}, err
	}
	updated, err := ApplyUpdate(stored, meeting)
	if err != nil {
		return model.Meeting{}, err
	}
	return store.replace(updated)
}

// ApplyUpdate merges an incoming full meeting with the stored one (see UpdateMeeting).
func ApplyUpdate(stored model.Meeting, incoming model.Meeting) (model.Meeting, error) {
	if incoming.MeetId != stored.MeetId {
		return model.Meeting{}, fmt.Errorf("%w: meet_id can't be changed", ErrInvalidMeeting)
	}
	if incoming.Iteration < 0 {
		return model.Meeting{}, fmt.Errorf("%w: iteration can't be negative", ErrInvalidMeeting)
	}
	incoming.Approval = stored.Approval
	incoming.ApprovalNote = stored.ApprovalNote
	incoming.ApprovedBy = stored.ApprovedBy
	incoming.ApprovedAt = stored.ApprovedAt
	incoming.CreatedBy = stored.CreatedBy
	incoming.AddedAt = stored.AddedAt
	if incoming.Series.Identifier.IsZero() {
		incoming.SeriesId = stored.SeriesId // series_id isn't part of the JSON; keep it unless series._id is sent
	}
	if stored.Approval == model.ApprovalRejected {
		incoming.Approval = model.ApprovalPending
	}
	return incoming, nil
}

// SetApproval records an admin's decision.
func SetApproval(id primitive.ObjectID, req dto.MeetingApprovalRequest, admin string) (model.Meeting, error) {
	if !req.Approval.IsDecision() {
		return model.Meeting{}, fmt.Errorf("%w: approval must be APPROVED or REJECTED", ErrInvalidMeeting)
	}
	stored, err := GetMeetingDocument(id)
	if err != nil {
		return model.Meeting{}, err
	}
	stored.Approval = req.Approval
	stored.ApprovalNote = req.Note
	stored.ApprovedBy = admin
	stored.ApprovedAt = time.Now()
	return store.replace(stored)
}

// DeleteMeeting deletes the meeting and the Keycloak group this service created for it (other groups are kept).
// A failing group cleanup is logged; the meeting is deleted anyway.
func DeleteMeeting(ctx context.Context, meeting model.Meeting) error {
	if err := store.remove(meeting.Identifier); err != nil {
		return err
	}
	if meetingGroups == nil || meeting.MeetId == "" {
		return nil
	}
	if err := meetingGroups.DeleteIfCreatedByService(ctx, meeting.MeetId); err != nil {
		fmt.Printf("meeting %s deleted, but its Keycloak group could not be removed: %v\n", meeting.MeetId, err)
	}
	return nil
}

func validateNewMeeting(meeting model.Meeting) error {
	switch {
	case !model.IsValidMeetId(meeting.MeetId):
		return fmt.Errorf("%w: meet_id must be 3-12 characters A-Z and 0-9", ErrInvalidMeeting)
	case meeting.Series.Identifier.IsZero():
		return fmt.Errorf("%w: series._id is required", ErrInvalidMeeting)
	case meeting.DateStart.IsZero() || meeting.DateEnd.IsZero():
		return fmt.Errorf("%w: date_start and date_end are required", ErrInvalidMeeting)
	case meeting.DateEnd.Before(meeting.DateStart):
		return fmt.Errorf("%w: date_end is before date_start", ErrInvalidMeeting)
	case !meeting.Course.IsValid():
		return fmt.Errorf("%w: course must be LCM or SCM", ErrInvalidMeeting)
	case meeting.Iteration < 0:
		return fmt.Errorf("%w: iteration can't be negative", ErrInvalidMeeting)
	}
	return nil
}
