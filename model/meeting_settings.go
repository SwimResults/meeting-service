package model

import (
	"encoding/json"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

// MeetingSettings is a versioned settings document of a meeting (e.g. start list rules, display profiles), one per
// meeting and kind. The service never interprets Data; it is stored as a JSON string so that any JSON object fits.
type MeetingSettings struct {
	Identifier primitive.ObjectID `json:"_id" bson:"_id,omitempty"`
	Meeting    string             `json:"meeting" bson:"meeting"`
	Kind       string             `json:"kind" bson:"kind"`
	Version    int                `json:"version" bson:"version"`
	Data       json.RawMessage    `json:"data" bson:"-"`
	DataJson   string             `json:"-" bson:"data"`
	UpdatedAt  time.Time          `json:"updated_at" bson:"updated_at"`
	UpdatedBy  string             `json:"updated_by" bson:"updated_by"`
}

// MeetingSettingsInfo is a settings document without its data, for cheap polling.
type MeetingSettingsInfo struct {
	Kind      string    `json:"kind" bson:"kind"`
	Version   int       `json:"version" bson:"version"`
	UpdatedAt time.Time `json:"updated_at" bson:"updated_at"`
	UpdatedBy string    `json:"updated_by" bson:"updated_by"`
}
