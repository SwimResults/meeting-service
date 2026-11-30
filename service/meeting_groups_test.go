package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/swimresults/service-core/keycloak"
)

// fakeKeycloak serves the endpoints keycloakMeetingGroups uses, for the group tree /manager/events/<meet ids>.
type fakeKeycloak struct {
	groups         map[string]keycloak.Group // by path
	members        map[string][]string       // group id -> users
	failMembership bool
	deleted        []string
}

func newFakeKeycloak(t *testing.T) (*fakeKeycloak, MeetingGroups) {
	f := &fakeKeycloak{
		groups: map[string]keycloak.Group{
			"/manager/events":        {ID: "events", Name: "events", Path: "/manager/events"},
			"/manager/events/IESC25": {ID: "manual", Name: "IESC25", Attributes: map[string][]string{"meeting": {"IESC25"}}},
		},
		members: map[string][]string{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/r/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 300})
	})
	mux.HandleFunc("GET /admin/realms/r/group-by-path/{path...}", func(w http.ResponseWriter, r *http.Request) {
		g, ok := f.groups["/"+r.PathValue("path")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(g)
	})
	mux.HandleFunc("POST /admin/realms/r/groups/events/children", func(w http.ResponseWriter, r *http.Request) {
		var g keycloak.Group
		_ = json.NewDecoder(r.Body).Decode(&g)
		path := "/manager/events/" + g.Name
		if _, ok := f.groups[path]; ok {
			w.WriteHeader(http.StatusConflict)
			return
		}
		g.ID, g.Path = "id-"+g.Name, path
		f.groups[path] = g
		w.Header().Set("Location", "/admin/realms/r/groups/"+g.ID)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("PUT /admin/realms/r/users/{user}/groups/{group}", func(w http.ResponseWriter, r *http.Request) {
		if f.failMembership {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		f.members[r.PathValue("group")] = append(f.members[r.PathValue("group")], r.PathValue("user"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /admin/realms/r/groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		for path, g := range f.groups {
			if g.ID == r.PathValue("id") {
				delete(f.groups, path)
				f.deleted = append(f.deleted, g.ID)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	kc, err := keycloak.NewClient(keycloak.Config{BaseURL: srv.URL, Realm: "r", ClientID: "c", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	return f, NewKeycloakMeetingGroups(kc)
}

func TestKeycloakMeetingGroupsCreate(t *testing.T) {
	f, groups := newFakeKeycloak(t)
	ctx := context.Background()

	id, err := groups.Create(ctx, "NEW26", "user-1")
	if err != nil {
		t.Fatal(err)
	}
	g := f.groups["/manager/events/NEW26"]
	if id != "id-NEW26" || g.Attributes["meeting"][0] != "NEW26" || g.Attributes["sr_created_by"][0] != "user-1" {
		t.Errorf("group = %+v, id = %s", g, id)
	}
	if len(f.members[id]) != 1 || f.members[id][0] != "user-1" {
		t.Errorf("creator not added: %v", f.members)
	}

	if _, err := groups.Create(ctx, "IESC25", "user-1"); !errors.Is(err, ErrMeetIdTaken) {
		t.Errorf("existing group: err = %v", err)
	}
}

func TestKeycloakMeetingGroupsCreateRollsBackOnMembershipFailure(t *testing.T) {
	f, groups := newFakeKeycloak(t)
	f.failMembership = true

	_, err := groups.Create(context.Background(), "NEW26", "user-1")
	if !errors.Is(err, ErrGroups) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := f.groups["/manager/events/NEW26"]; ok {
		t.Errorf("group left behind")
	}
}

func TestKeycloakMeetingGroupsDeleteKeepsManualGroups(t *testing.T) {
	f, groups := newFakeKeycloak(t)
	ctx := context.Background()
	if _, err := groups.Create(ctx, "NEW26", "user-1"); err != nil {
		t.Fatal(err)
	}

	for _, meetId := range []string{"IESC25", "NEW26", "MISSING26"} {
		if err := groups.DeleteIfCreatedByService(ctx, meetId); err != nil {
			t.Errorf("%s: %v", meetId, err)
		}
	}
	if len(f.deleted) != 1 || f.deleted[0] != "id-NEW26" {
		t.Errorf("deleted %v, want only the service-created group", f.deleted)
	}
	if _, ok := f.groups["/manager/events/IESC25"]; !ok {
		t.Errorf("manual group deleted")
	}
}
