package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/swimresults/service-core/keycloak"
)

// MeetingGroupsParentPath is the Keycloak group whose subgroups grant access to one meeting each. The `manager`
// client scope maps the names of a user's groups into the token `events` claim, so a subgroup's name is the
// meet_id. Subgroups inherit the realm role `manager` from `/manager`.
const MeetingGroupsParentPath = "/manager/events"

const (
	groupAttrMeeting   = "meeting"       // same attribute the manually created groups carry
	groupAttrCreatedBy = "sr_created_by" // marks groups created by this service (only those are deleted)
)

type keycloakMeetingGroups struct {
	kc *keycloak.Client
}

// NewKeycloakMeetingGroups returns MeetingGroups backed by the Keycloak admin API.
func NewKeycloakMeetingGroups(kc *keycloak.Client) MeetingGroups {
	return keycloakMeetingGroups{kc: kc}
}

func (g keycloakMeetingGroups) Create(ctx context.Context, meetId string, creator string) (string, error) {
	parent, err := g.kc.GroupByPath(ctx, MeetingGroupsParentPath)
	if err != nil {
		return "", fmt.Errorf("%w: parent group %s: %v", ErrGroups, MeetingGroupsParentPath, err)
	}

	group, err := g.kc.CreateChildGroup(ctx, parent.ID, meetId, map[string][]string{
		groupAttrMeeting:   {meetId},
		groupAttrCreatedBy: {creator},
	})
	if errors.Is(err, keycloak.ErrConflict) {
		return "", fmt.Errorf("%w: Keycloak group %s/%s exists", ErrMeetIdTaken, MeetingGroupsParentPath, meetId)
	}
	if err != nil {
		return "", fmt.Errorf("%w: create group: %v", ErrGroups, err)
	}

	if err := g.kc.AddUserToGroup(ctx, creator, group.ID); err != nil {
		if delErr := g.kc.DeleteGroup(context.WithoutCancel(ctx), group.ID); delErr != nil {
			fmt.Printf("Keycloak group %s for %s could not be removed after a failed membership: %v\n", group.ID, meetId, delErr)
		}
		return "", fmt.Errorf("%w: add creator to group: %v", ErrGroups, err)
	}
	return group.ID, nil
}

func (g keycloakMeetingGroups) Delete(ctx context.Context, groupID string) error {
	err := g.kc.DeleteGroup(ctx, groupID)
	if errors.Is(err, keycloak.ErrNotFound) {
		return nil
	}
	return err
}

func (g keycloakMeetingGroups) DeleteIfCreatedByService(ctx context.Context, meetId string) error {
	group, err := g.kc.GroupByPath(ctx, MeetingGroupsParentPath+"/"+meetId)
	if errors.Is(err, keycloak.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(group.Attributes[groupAttrCreatedBy]) == 0 {
		return nil // created by hand; an admin decides
	}
	return g.Delete(ctx, group.ID)
}
