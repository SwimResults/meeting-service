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
	configureFileUploads()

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
	fileManagementController()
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

// configureFileUploads enables uploads into the files volume when SR_MEETING_FILES_DIR is set (the directory the
// DownloadPage serves). Without it the upload route answers 503; the file list itself works as before.
func configureFileUploads() {
	dir := os.Getenv("SR_MEETING_FILES_DIR")
	if err := service.SetFilesDir(dir); err != nil {
		fmt.Printf("file uploads disabled: %v\n", err)
		return
	}
	if dir == "" {
		fmt.Println("file uploads disabled: SR_MEETING_FILES_DIR is not set")
		return
	}
	fmt.Println("file uploads enabled (" + dir + ")")
}

func actuator(c *gin.Context) {

	state := "OPERATIONAL"

	if !service.PingDatabase() {
		state = "DATABASE_DISCONNECTED"
	}
	c.String(http.StatusOK, state)
}
