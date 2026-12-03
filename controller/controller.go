package controller

import (
	"fmt"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/swimresults/meeting-service/service"
	"github.com/swimresults/service-core/keycloak"
	"github.com/swimresults/service-core/security"
	ginprometheus "github.com/zsais/go-gin-prometheus"
)

var router = gin.Default()

func Run() {

	port := os.Getenv("SR_MEETING_PORT")

	if port == "" {
		fmt.Println("no application port given! Please set SR_MEETING_PORT.")
		return
	}

	// Initialize authorization middleware
	security.InitAuthMiddleware(&security.AuthMiddlewareConfig{
		ServiceKey:    os.Getenv("SR_SERVICE_KEY"),
		ExcludedPaths: []string{"/actuator"},
	})

	configureMeetingGroups()

	p := ginprometheus.NewWithConfig(ginprometheus.Config{
		Subsystem: "gin",
	})
	p.Use(router)

	router.Use(security.AuthMiddleware())

	meetingController()
	meetingSeriesController()
	locationController()
	styleController()
	eventController()
	fileController()
	ageGroupController()
	incidentController()
	meetingSettingsController()

	router.GET("/actuator", actuator)

	err := router.Run(":" + port)
	if err != nil {
		fmt.Println("Unable to start application on port " + port)
		return
	}
}

// configureMeetingGroups enables meeting creation when SR_KEYCLOAK_{URL,REALM,CLIENT_ID,CLIENT_SECRET}
// are set. Without them the service runs as before and the creation routes answer 503.
func configureMeetingGroups() {
	cfg, err := keycloak.ConfigFromEnv("SR_KEYCLOAK")
	if err == nil {
		var kc *keycloak.Client
		if kc, err = keycloak.NewClient(cfg); err == nil {
			service.SetMeetingGroups(service.NewKeycloakMeetingGroups(kc))
			fmt.Println("meeting creation enabled (Keycloak " + cfg.BaseURL + ", realm " + cfg.Realm + ")")
			return
		}
	}
	fmt.Printf("meeting creation disabled: %v\n", err)
}

func actuator(c *gin.Context) {

	state := "OPERATIONAL"

	if !service.PingDatabase() {
		state = "DATABASE_DISCONNECTED"
	}
	c.String(http.StatusOK, state)
}
