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
	// count per route, not per requested address: otherwise the list grows with every id
	p.ReqCntURLLabelMappingFn = func(c *gin.Context) string { return c.FullPath() }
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

// configureFileUploads enables uploads when SR_MEETING_DOWNLOAD_URL (the DownloadPage, reached over the internal
// network, e.g. http://sr_web_productive_download/) and SR_SERVICE_KEY are set. The DownloadPage stores the files;
// this service needs no volume. Without them the upload route answers 503; the file list itself works as before.
func configureFileUploads() {
	downloadUrl := os.Getenv("SR_MEETING_DOWNLOAD_URL")
	serviceKey := os.Getenv("SR_SERVICE_KEY")
	if downloadUrl == "" || serviceKey == "" {
		fmt.Println("file uploads disabled: SR_MEETING_DOWNLOAD_URL or SR_SERVICE_KEY is not set")
		return
	}
	service.SetFileStore(service.NewDownloadPageStore(downloadUrl, serviceKey))
	fmt.Println("file uploads enabled (stored by the DownloadPage at " + downloadUrl + ")")
}

func actuator(c *gin.Context) {

	state := "OPERATIONAL"

	if !service.PingDatabase() {
		state = "DATABASE_DISCONNECTED"
	}
	c.String(http.StatusOK, state)
}
