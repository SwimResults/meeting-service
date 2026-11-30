package controller

import (
	"testing"

	"github.com/swimresults/meeting-service/model"
	"github.com/swimresults/service-core/security"
)

func claimsWith(roles []string, events ...string) *security.KeycloakClaims {
	c := &security.KeycloakClaims{Events: events}
	c.RealmAccess.Roles = roles
	return c
}

func TestMeetingAccess(t *testing.T) {
	admin := claimsWith([]string{"admin"})
	own := claimsWith([]string{"manager"}, "NEW26")
	other := claimsWith([]string{"manager"}, "IESC25")
	noRole := claimsWith(nil, "NEW26")

	approved := model.Meeting{MeetId: "OLD25"}
	legacy := model.Meeting{MeetId: "OLD24", Approval: ""}
	pending := model.Meeting{MeetId: "NEW26", Approval: model.ApprovalPending}
	rejected := model.Meeting{MeetId: "NEW26", Approval: model.ApprovalRejected}
	ownApproved := model.Meeting{MeetId: "NEW26", Approval: model.ApprovalApproved}

	see := []struct {
		name    string
		meeting model.Meeting
		service bool
		claims  *security.KeycloakClaims
		want    bool
	}{
		{"approved, anonymous", approved, false, nil, true},
		{"legacy without approval, anonymous", legacy, false, nil, true},
		{"pending, anonymous", pending, false, nil, false},
		{"pending, other manager", pending, false, other, false},
		{"pending, events claim without manager role", pending, false, noRole, false},
		{"pending, own manager", pending, false, own, true},
		{"pending, admin", pending, false, admin, true},
		{"pending, service key", pending, true, nil, true},
	}
	for _, tc := range see {
		if got := canSeeMeeting(tc.meeting, tc.service, tc.claims); got != tc.want {
			t.Errorf("canSee %s = %v, want %v", tc.name, got, tc.want)
		}
	}

	del := []struct {
		name    string
		meeting model.Meeting
		service bool
		claims  *security.KeycloakClaims
		want    bool
	}{
		{"pending, own manager", pending, false, own, true},
		{"rejected, own manager", rejected, false, own, true},
		{"approved, own manager", ownApproved, false, own, false},
		{"pending, other manager", pending, false, other, false},
		{"approved, admin", approved, false, admin, true},
		{"approved, service key", approved, true, nil, true},
		{"pending, no claims", pending, false, nil, false},
	}
	for _, tc := range del {
		if got := canDeleteMeeting(tc.meeting, tc.service, tc.claims); got != tc.want {
			t.Errorf("canDelete %s = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMeetingListFilters(t *testing.T) {
	meetings := []model.Meeting{
		{MeetId: "OLD24"},
		{MeetId: "OLD25", Approval: model.ApprovalApproved},
		{MeetId: "NEW26", Approval: model.ApprovalPending},
		{MeetId: "BAD26", Approval: model.ApprovalRejected},
	}

	public := approvedOnly(meetings)
	if len(public) != 2 || public[0].MeetId != "OLD24" || public[1].MeetId != "OLD25" {
		t.Errorf("approvedOnly = %v", public)
	}
	if approvedOnly(nil) == nil {
		t.Errorf("approvedOnly(nil) should be an empty list")
	}

	if got := manageable(meetings, claimsWith([]string{"admin"})); len(got) != 4 {
		t.Errorf("admin manages %d meetings, want 4", len(got))
	}
	got := manageable(meetings, claimsWith([]string{"manager"}, "NEW26", "OLD25"))
	if len(got) != 2 || got[0].MeetId != "OLD25" || got[1].MeetId != "NEW26" {
		t.Errorf("manager manages %v", got)
	}
}
