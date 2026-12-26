package controller

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/swimresults/service-core/security"
)

// A manager may only change events, incidents and settings of the own meetings. All these requests have to be refused
// before the database is used (there is none in this test).
func TestManagersCanOnlyChangeOwnMeetings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	security.InitAuthMiddleware(&security.AuthMiddlewareConfig{
		ServiceKey:     "test-service-key",
		TokenPublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
	})
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub":          "user",
		"exp":          time.Now().Add(time.Hour).Unix(),
		"realm_access": map[string]any{"roles": []string{"manager"}},
		"events":       []string{"OWN26"},
	}).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	previous := router
	t.Cleanup(func() { router = previous })
	router = gin.New()
	router.Use(security.AuthMiddleware())
	eventController()
	incidentController()
	meetingController()

	for _, tt := range []struct{ method, path, body string }{
		{"POST", "/event", `{"meeting":"OTHER26"}`},
		{"PUT", "/event", `{"meeting":"OTHER26"}`},
		{"PUT", "/event", `{}`},
		{"POST", "/event/meet/OTHER26/event/1/certification", `{"certified":true}`},
		{"POST", "/incident", `{"meeting":"OTHER26"}`},
		{"PUT", "/incident", `{"meeting":"OTHER26"}`},
		{"POST", "/incident/meet/OTHER26/change_date", `{}`},
		{"PUT", "/meeting", `{"meet_id":"OTHER26","course":"LCM"}`},
		{"PUT", "/meeting?meeting=OWN26", `{"Meet_id":"OTHER26","course":"LCM"}`},
	} {
		req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s %s: status %d, want 403 (%s)", tt.method, tt.path, tt.body, w.Code, w.Body)
		}
	}
}
