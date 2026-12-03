package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/service"
)

// The cases below are rejected before the database is touched, so no MongoDB is needed.
func TestMeetingSettingsValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/meeting/meet/:meet_id/settings/:kind", getMeetingSettings)
	r.PUT("/meeting/meet/:meet_id/settings/:kind", putMeetingSettings)
	r.DELETE("/meeting/meet/:meet_id/settings/:kind", deleteMeetingSettings)

	big := `{"version":0,"data":{"image":"` + strings.Repeat("a", service.MaxSettingsDataSize) + `"}}`
	huge := `{"version":0,"data":{"image":"` + strings.Repeat("a", maxSettingsBodySize) + `"}}`

	cases := []struct {
		name   string
		method string
		kind   string
		body   string
		want   int
	}{
		{"get, bad kind", "GET", "Display", "", http.StatusBadRequest},
		{"delete, bad kind", "DELETE", "a_b", "", http.StatusBadRequest},
		{"put, bad kind", "PUT", strings.Repeat("a", 41), `{"version":0,"data":{}}`, http.StatusBadRequest},
		{"put, no json", "PUT", "display", `nope`, http.StatusBadRequest},
		{"put, no version", "PUT", "display", `{"data":{}}`, http.StatusBadRequest},
		{"put, negative version", "PUT", "display", `{"version":-1,"data":{}}`, http.StatusBadRequest},
		{"put, no data", "PUT", "display", `{"version":0}`, http.StatusBadRequest},
		{"put, null data", "PUT", "display", `{"version":0,"data":null}`, http.StatusBadRequest},
		{"put, array data", "PUT", "display", `{"version":0,"data":[1]}`, http.StatusBadRequest},
		{"put, string data", "PUT", "display", `{"version":0,"data":"{}"}`, http.StatusBadRequest},
		{"put, data too large", "PUT", "display", big, http.StatusRequestEntityTooLarge},
		{"put, body too large", "PUT", "display", huge, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, "/meeting/meet/NEW26/settings/"+tc.kind, strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s: status %d, want %d (%s)", tc.name, w.Code, tc.want, truncate(w.Body.String()))
		}
	}
}

func truncate(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
