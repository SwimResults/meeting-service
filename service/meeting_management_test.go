package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/swimresults/meeting-service/dto"
	"github.com/swimresults/meeting-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type fakeStore struct {
	meetings  map[primitive.ObjectID]model.Meeting
	series    map[primitive.ObjectID]bool
	insertErr error
	inserted  []model.Meeting
	replaced  []model.Meeting
	removed   []primitive.ObjectID
}

func newFakeStore() *fakeStore {
	return &fakeStore{meetings: map[primitive.ObjectID]model.Meeting{}, series: map[primitive.ObjectID]bool{}}
}

func (s *fakeStore) document(id primitive.ObjectID) (model.Meeting, bool, error) {
	m, ok := s.meetings[id]
	return m, ok, nil
}
func (s *fakeStore) existsMeetId(meetId string) (bool, error) {
	for _, m := range s.meetings {
		if m.MeetId == meetId {
			return true, nil
		}
	}
	return false, nil
}
func (s *fakeStore) seriesExists(id primitive.ObjectID) (bool, error) { return s.series[id], nil }
func (s *fakeStore) maxIteration(seriesId primitive.ObjectID) (int, error) {
	max := 0
	for _, m := range s.meetings {
		if m.SeriesId == seriesId && m.Iteration > max {
			max = m.Iteration
		}
	}
	return max, nil
}
func (s *fakeStore) insert(m model.Meeting) (model.Meeting, error) {
	if s.insertErr != nil {
		return model.Meeting{}, s.insertErr
	}
	m.Identifier = primitive.NewObjectID()
	m.SeriesId = m.Series.Identifier
	s.meetings[m.Identifier] = m
	s.inserted = append(s.inserted, m)
	return m, nil
}
func (s *fakeStore) replace(m model.Meeting) (model.Meeting, error) {
	s.meetings[m.Identifier] = m
	s.replaced = append(s.replaced, m)
	return m, nil
}
func (s *fakeStore) remove(id primitive.ObjectID) error {
	delete(s.meetings, id)
	s.removed = append(s.removed, id)
	return nil
}

type fakeGroups struct {
	createErr      error
	created        map[string]string // meetId -> creator
	deleted        []string
	serviceDeletes []string
}

func (g *fakeGroups) Create(_ context.Context, meetId string, creator string) (string, error) {
	if g.createErr != nil {
		return "", g.createErr
	}
	if g.created == nil {
		g.created = map[string]string{}
	}
	g.created[meetId] = creator
	return "group-" + meetId, nil
}
func (g *fakeGroups) Delete(_ context.Context, groupID string) error {
	g.deleted = append(g.deleted, groupID)
	return nil
}
func (g *fakeGroups) DeleteIfCreatedByService(_ context.Context, meetId string) error {
	g.serviceDeletes = append(g.serviceDeletes, meetId)
	return nil
}

func setup(t *testing.T) (*fakeStore, *fakeGroups, primitive.ObjectID) {
	t.Helper()
	s, g := newFakeStore(), &fakeGroups{}
	previousStore, previousGroups := store, meetingGroups
	store, meetingGroups = s, g
	t.Cleanup(func() { store, meetingGroups = previousStore, previousGroups })

	series := primitive.NewObjectID()
	s.series[series] = true
	s.meetings[primitive.NewObjectID()] = model.Meeting{MeetId: "IESC24", SeriesId: series, Iteration: 7}
	s.meetings[primitive.NewObjectID()] = model.Meeting{MeetId: "IESC25", SeriesId: series, Iteration: 8}
	return s, g, series
}

func newMeeting(series primitive.ObjectID, meetId string) model.Meeting {
	start := time.Date(2026, 6, 13, 9, 0, 0, 0, time.UTC)
	return model.Meeting{
		MeetId:    meetId,
		Series:    model.MeetingSeries{Identifier: series},
		DateStart: start,
		DateEnd:   start.Add(24 * time.Hour),
	}
}

func TestCreateMeeting(t *testing.T) {
	s, g, series := setup(t)

	m := newMeeting(series, "IESC26")
	m.Approval = model.ApprovalApproved // must be ignored
	m.ApprovedBy = "someone"
	m.CreatedBy = "someone"

	created, err := CreateMeeting(context.Background(), m, nil, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if created.Approval != model.ApprovalPending || created.ApprovedBy != "" || created.CreatedBy != "user-1" {
		t.Errorf("review fields not reset: %+v", created)
	}
	if created.Iteration != 9 {
		t.Errorf("iteration = %d, want 9 (series max + 1)", created.Iteration)
	}
	if g.created["IESC26"] != "user-1" {
		t.Errorf("group not created for the creator: %v", g.created)
	}
	if len(s.inserted) != 1 {
		t.Errorf("inserted %d meetings", len(s.inserted))
	}
}

func intPtr(v int) *int { return &v }

func TestCreateMeetingIteration(t *testing.T) {
	cases := []struct {
		name      string
		bodyValue int // meeting.Iteration from the body; only used when given is nil
		given     *int
		want      int
	}{
		{"absent: series max + 1", 0, nil, 9},
		{"absent ignores a stray body value", 3, nil, 9},
		{"given", 0, intPtr(3), 3},
		{"given 0: no iteration", 5, intPtr(0), 0},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, series := setup(t) // series has iterations 7 and 8
			m := newMeeting(series, fmt.Sprintf("IT%d", i+100))
			m.Iteration = tc.bodyValue
			created, err := CreateMeeting(context.Background(), m, tc.given, "u")
			if err != nil || created.Iteration != tc.want {
				t.Fatalf("iteration = %d, err = %v, want %d", created.Iteration, err, tc.want)
			}
		})
	}

	_, _, series := setup(t)
	_, err := CreateMeeting(context.Background(), newMeeting(series, "NEG26"), intPtr(-1), "u")
	if !errors.Is(err, ErrInvalidMeeting) {
		t.Errorf("negative iteration: err = %v", err)
	}
}

func TestCreateMeetingInUnnumberedSeriesHasNoIteration(t *testing.T) {
	s, _, _ := setup(t)
	fresh := primitive.NewObjectID()
	s.series[fresh] = true
	created, err := CreateMeeting(context.Background(), newMeeting(fresh, "NEW26"), nil, "u")
	if err != nil || created.Iteration != 0 {
		t.Fatalf("iteration = %d, err = %v, want 0 (series without numbers)", created.Iteration, err)
	}
}

func TestCreateIterationNumbering(t *testing.T) {
	_, _, series := setup(t)
	source := newMeeting(series, "IESC25")
	source.SeriesId = series
	source.Iteration = 8
	start := time.Date(2027, 6, 12, 9, 0, 0, 0, time.UTC)

	auto, err := CreateIteration(context.Background(), source, dto.MeetingIterationRequest{MeetId: "IESC27", DateStart: start, DateEnd: start}, "u")
	if err != nil || auto.Iteration != 9 {
		t.Fatalf("auto: iteration = %d, err = %v", auto.Iteration, err)
	}
	none, err := CreateIteration(context.Background(), source, dto.MeetingIterationRequest{MeetId: "IESC28", DateStart: start, DateEnd: start, Iteration: intPtr(0)}, "u")
	if err != nil || none.Iteration != 0 {
		t.Fatalf("none: iteration = %d, err = %v", none.Iteration, err)
	}
}

func TestCreateMeetingRejects(t *testing.T) {
	_, _, series := setup(t)
	unknownSeries := newMeeting(primitive.NewObjectID(), "NEW26")
	badDates := newMeeting(series, "NEW26")
	badDates.DateEnd = badDates.DateStart.Add(-time.Hour)
	badCourse := newMeeting(series, "NEW26")
	badCourse.Course = "XYZ"

	cases := map[string]struct {
		meeting model.Meeting
		creator string
		want    error
	}{
		"no creator":       {newMeeting(series, "NEW26"), "", ErrInvalidMeeting},
		"lowercase id":     {newMeeting(series, "new26"), "u", ErrInvalidMeeting},
		"id too short":     {newMeeting(series, "AB"), "u", ErrInvalidMeeting},
		"id with slash":    {newMeeting(series, "A/B26"), "u", ErrInvalidMeeting},
		"no series":        {newMeeting(primitive.NilObjectID, "NEW26"), "u", ErrInvalidMeeting},
		"unknown series":   {unknownSeries, "u", ErrInvalidMeeting},
		"no dates":         {model.Meeting{MeetId: "NEW26", Series: model.MeetingSeries{Identifier: series}}, "u", ErrInvalidMeeting},
		"end before start": {badDates, "u", ErrInvalidMeeting},
		"invalid course":   {badCourse, "u", ErrInvalidMeeting},
		"meet_id taken":    {newMeeting(series, "IESC25"), "u", ErrMeetIdTaken},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, g := store.(*fakeStore), meetingGroups.(*fakeGroups)
			before := len(s.inserted)
			_, err := CreateMeeting(context.Background(), tc.meeting, nil, tc.creator)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(g.created) != 0 || len(s.inserted) != before {
				t.Errorf("nothing may be created: groups %v, inserted %d", g.created, len(s.inserted)-before)
			}
		})
	}
}

func TestCreateMeetingWithoutKeycloak(t *testing.T) {
	s, _, series := setup(t)
	meetingGroups = nil
	_, err := CreateMeeting(context.Background(), newMeeting(series, "NEW26"), nil, "u")
	if !errors.Is(err, ErrGroupsUnavailable) || len(s.inserted) != 0 {
		t.Fatalf("err = %v, inserted = %d", err, len(s.inserted))
	}
}

func TestCreateMeetingGroupFailureStoresNothing(t *testing.T) {
	s, g, series := setup(t)
	g.createErr = ErrMeetIdTaken
	_, err := CreateMeeting(context.Background(), newMeeting(series, "NEW26"), nil, "u")
	if !errors.Is(err, ErrMeetIdTaken) || len(s.inserted) != 0 {
		t.Fatalf("err = %v, inserted = %d", err, len(s.inserted))
	}
}

func TestCreateMeetingRollsBackGroup(t *testing.T) {
	s, g, series := setup(t)
	s.insertErr = errors.New("mongo down")
	_, err := CreateMeeting(context.Background(), newMeeting(series, "NEW26"), nil, "u")
	if err == nil {
		t.Fatal("expected error")
	}
	if len(g.deleted) != 1 || g.deleted[0] != "group-NEW26" {
		t.Errorf("group not rolled back: %v", g.deleted)
	}
}

func TestBuildIteration(t *testing.T) {
	series, location, organizer := primitive.NewObjectID(), primitive.NewObjectID(), primitive.NewObjectID()
	source := model.Meeting{
		Identifier: primitive.NewObjectID(),
		MeetId:     "IESC25",
		SeriesId:   series,
		LocationId: location,
		Organizer:  organizer,
		Iteration:  8,
		Course:     model.Course("SCM"),
		Subtitles:  []string{"Erzgebirge"},
		Tags:       []string{"youth"},
		Warnings:   []string{"Parking closed"},
		State:      "OVER",
		Approval:   model.ApprovalApproved,
		CreatedBy:  "old",
		Data: model.MeetingData{
			WebsiteUrl:              "https://example.org",
			PushNotificationChannel: "channel-25",
			Sponsors:                []model.Sponsor{{}},
		},
		Layout: model.MeetingLayout{LogoUrl: "logo.png"},
	}
	start := time.Date(2026, 6, 13, 9, 0, 0, 0, time.UTC)
	req := dto.MeetingIterationRequest{MeetId: "IESC26", DateStart: start, DateEnd: start.Add(48 * time.Hour)}

	m := BuildIteration(source, req)

	if m.MeetId != "IESC26" || !m.DateStart.Equal(req.DateStart) || !m.DateEnd.Equal(req.DateEnd) {
		t.Errorf("request fields not applied: %+v", m)
	}
	if m.Series.Identifier != series || m.Location.Identifier != location || m.Organizer != organizer {
		t.Errorf("series/location/organizer not copied")
	}
	if m.Course != source.Course || m.Subtitles[0] != "Erzgebirge" || m.Tags[0] != "youth" || m.Layout.LogoUrl != "logo.png" || m.Data.WebsiteUrl != "https://example.org" {
		t.Errorf("meeting data not copied: %+v", m)
	}
	if m.Data.PushNotificationChannel != "" {
		t.Errorf("push channel copied")
	}
	if len(m.Warnings) != 0 || m.State != "ANNOUNCED" || m.Iteration != 0 || m.Approval != "" || m.CreatedBy != "" || !m.Identifier.IsZero() {
		t.Errorf("per-meeting fields copied: %+v", m)
	}

	m.Subtitles[0] = "changed"
	m.Data.Sponsors[0].Name = "changed"
	if source.Subtitles[0] != "Erzgebirge" || source.Data.Sponsors[0].Name != "" {
		t.Errorf("iteration shares slices with the source")
	}
}

func TestCreateIterationNeedsSeries(t *testing.T) {
	setup(t)
	_, err := CreateIteration(context.Background(), model.Meeting{MeetId: "OLD25"}, dto.MeetingIterationRequest{MeetId: "NEW26"}, "u")
	if !errors.Is(err, ErrInvalidMeeting) {
		t.Fatalf("err = %v", err)
	}
}

func TestApplyUpdateRejectsNegativeIteration(t *testing.T) {
	stored := model.Meeting{MeetId: "BGF26", Iteration: 4}
	if _, err := ApplyUpdate(stored, model.Meeting{MeetId: "BGF26", Iteration: -2}); !errors.Is(err, ErrInvalidMeeting) {
		t.Errorf("err = %v", err)
	}
	updated, err := ApplyUpdate(stored, model.Meeting{MeetId: "BGF26"})
	if err != nil || updated.Iteration != 0 {
		t.Errorf("clearing the iteration: %d, %v", updated.Iteration, err)
	}
}

func TestApplyUpdate(t *testing.T) {
	series := primitive.NewObjectID()
	added := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	stored := model.Meeting{
		Identifier: primitive.NewObjectID(), MeetId: "IESC26", SeriesId: series,
		Approval: model.ApprovalPending, CreatedBy: "creator", AddedAt: added,
	}

	incoming := stored
	incoming.SeriesId = primitive.NilObjectID // not in JSON
	incoming.Approval = model.ApprovalApproved
	incoming.CreatedBy = "attacker"
	incoming.AddedAt = time.Time{}
	incoming.Subtitles = []string{"new"}

	m, err := ApplyUpdate(stored, incoming)
	if err != nil {
		t.Fatal(err)
	}
	if m.Approval != model.ApprovalPending || m.CreatedBy != "creator" || !m.AddedAt.Equal(added) || m.SeriesId != series {
		t.Errorf("stored fields not kept: %+v", m)
	}
	if m.Subtitles[0] != "new" {
		t.Errorf("update not applied")
	}

	incoming.MeetId = "OTHER26"
	if _, err := ApplyUpdate(stored, incoming); !errors.Is(err, ErrInvalidMeeting) {
		t.Errorf("meet_id change: err = %v", err)
	}

	stored.Approval = model.ApprovalRejected
	incoming.MeetId = "IESC26"
	m, _ = ApplyUpdate(stored, incoming)
	if m.Approval != model.ApprovalPending {
		t.Errorf("rejected meeting not resubmitted: %s", m.Approval)
	}
}

func TestSetApproval(t *testing.T) {
	s, _, series := setup(t)
	created, err := CreateMeeting(context.Background(), newMeeting(series, "NEW26"), nil, "u")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := SetApproval(created.Identifier, dto.MeetingApprovalRequest{Approval: model.ApprovalPending}, "admin"); !errors.Is(err, ErrInvalidMeeting) {
		t.Errorf("PENDING is no decision: err = %v", err)
	}
	if _, err := SetApproval(primitive.NewObjectID(), dto.MeetingApprovalRequest{Approval: model.ApprovalApproved}, "admin"); !errors.Is(err, ErrMeetingNotFound) {
		t.Errorf("unknown id: err = %v", err)
	}

	m, err := SetApproval(created.Identifier, dto.MeetingApprovalRequest{Approval: model.ApprovalRejected, Note: "dates?"}, "admin-1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Approval != model.ApprovalRejected || m.ApprovalNote != "dates?" || m.ApprovedBy != "admin-1" || m.ApprovedAt.IsZero() {
		t.Errorf("decision not stored: %+v", m)
	}
	if m.SeriesId != series || m.CreatedBy != "u" {
		t.Errorf("document fields lost: %+v", m)
	}
	if len(s.replaced) != 1 {
		t.Errorf("replaced %d", len(s.replaced))
	}
}

func TestDeleteMeeting(t *testing.T) {
	s, g, series := setup(t)
	created, _ := CreateMeeting(context.Background(), newMeeting(series, "NEW26"), nil, "u")

	if err := DeleteMeeting(context.Background(), created); err != nil {
		t.Fatal(err)
	}
	if len(s.removed) != 1 || len(g.serviceDeletes) != 1 || g.serviceDeletes[0] != "NEW26" {
		t.Errorf("removed %v, group deletes %v", s.removed, g.serviceDeletes)
	}

	meetingGroups = nil
	if err := DeleteMeeting(context.Background(), model.Meeting{Identifier: primitive.NewObjectID(), MeetId: "X26"}); err != nil {
		t.Errorf("delete without Keycloak: %v", err)
	}
}
