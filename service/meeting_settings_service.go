package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/swimresults/meeting-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// MaxSettingsDataSize is the largest accepted settings data (JSON bytes). Display profiles may embed images;
// MongoDB's document limit is 16 MB.
const MaxSettingsDataSize = 8 << 20

var (
	ErrSettingsNotFound = errors.New("no settings of this kind for the meeting")
	ErrSettingsInvalid  = errors.New("invalid settings")
	ErrSettingsTooLarge = fmt.Errorf("settings data larger than %d bytes", MaxSettingsDataSize)

	settingsKindPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
)

// SettingsConflictError: the client's version is not the stored one. Current is the stored document.
type SettingsConflictError struct {
	Current model.MeetingSettings
}

func (e *SettingsConflictError) Error() string {
	return fmt.Sprintf("settings were changed in the meantime (server version %d)", e.Current.Version)
}

var meetingSettingsCollection *mongo.Collection

func meetingSettingsService(database *mongo.Database) {
	meetingSettingsCollection = database.Collection("meeting_settings")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := meetingSettingsCollection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{"meeting", 1}, {"kind", 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		fmt.Printf("meeting_settings: unable to create index (meeting, kind): %v\n", err)
	}
}

// ValidSettingsKind reports whether kind may be used as a settings kind.
func ValidSettingsKind(kind string) bool {
	return settingsKindPattern.MatchString(kind)
}

// NormalizeSettingsData checks that data is a JSON object of at most MaxSettingsDataSize bytes and returns it
// compacted.
func NormalizeSettingsData(data json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("%w: data must be a JSON object", ErrSettingsInvalid)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, trimmed); err != nil {
		return nil, fmt.Errorf("%w: data is not valid JSON: %v", ErrSettingsInvalid, err)
	}
	if compact.Len() > MaxSettingsDataSize {
		return nil, ErrSettingsTooLarge
	}
	return compact.Bytes(), nil
}

// settingsWriteFailure explains a write that matched no document: version 0 means "new", so an existing document is a
// conflict; any other version conflicts with the stored document, or the document is gone.
func settingsWriteFailure(current *model.MeetingSettings) error {
	if current == nil {
		return ErrSettingsNotFound
	}
	return &SettingsConflictError{Current: *current}
}

func settingsFilter(meeting string, kind string) bson.D {
	return bson.D{{"meeting", meeting}, {"kind", kind}}
}

func withData(s model.MeetingSettings) model.MeetingSettings {
	s.Data = json.RawMessage(s.DataJson)
	return s
}

func ListMeetingSettings(ctx context.Context, meeting string) ([]model.MeetingSettingsInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	opts := options.Find().
		SetProjection(bson.D{{"kind", 1}, {"version", 1}, {"updated_at", 1}, {"updated_by", 1}}).
		SetSort(bson.D{{"kind", 1}})
	cursor, err := meetingSettingsCollection.Find(ctx, bson.D{{"meeting", meeting}}, opts)
	if err != nil {
		return nil, err
	}
	infos := make([]model.MeetingSettingsInfo, 0)
	if err := cursor.All(ctx, &infos); err != nil {
		return nil, err
	}
	return infos, nil
}

// findMeetingSettings returns the stored document, or nil if there is none.
func findMeetingSettings(ctx context.Context, meeting string, kind string) (*model.MeetingSettings, error) {
	var s model.MeetingSettings
	err := meetingSettingsCollection.FindOne(ctx, settingsFilter(meeting, kind)).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s = withData(s)
	return &s, nil
}

func GetMeetingSettings(ctx context.Context, meeting string, kind string) (model.MeetingSettings, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	s, err := findMeetingSettings(ctx, meeting, kind)
	if err != nil {
		return model.MeetingSettings{}, err
	}
	if s == nil {
		return model.MeetingSettings{}, ErrSettingsNotFound
	}
	return *s, nil
}

// PutMeetingSettings stores data if version is the stored version (0: no document yet) and returns the new document
// with version + 1. Otherwise it returns a *SettingsConflictError, or ErrSettingsNotFound if version > 0 and nothing
// is stored. data must have passed NormalizeSettingsData.
func PutMeetingSettings(ctx context.Context, meeting string, kind string, version int, data json.RawMessage, user string) (model.MeetingSettings, error) {
	if version < 0 {
		return model.MeetingSettings{}, fmt.Errorf("%w: version must not be negative", ErrSettingsInvalid)
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	now := time.Now().UTC().Truncate(time.Millisecond) // BSON dates have millisecond precision

	if version == 0 {
		s := model.MeetingSettings{
			Meeting:   meeting,
			Kind:      kind,
			Version:   1,
			DataJson:  string(data),
			UpdatedAt: now,
			UpdatedBy: user,
		}
		r, err := meetingSettingsCollection.InsertOne(ctx, s)
		if err == nil {
			s.Identifier, _ = r.InsertedID.(primitive.ObjectID)
			return withData(s), nil
		}
		if !mongo.IsDuplicateKeyError(err) {
			return model.MeetingSettings{}, err
		}
	} else {
		filter := append(settingsFilter(meeting, kind), bson.E{Key: "version", Value: version})
		update := bson.D{
			{"$set", bson.D{{"data", string(data)}, {"updated_at", now}, {"updated_by", user}}},
			{"$inc", bson.D{{"version", 1}}},
		}
		var s model.MeetingSettings
		err := meetingSettingsCollection.FindOneAndUpdate(ctx, filter, update,
			options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&s)
		if err == nil {
			return withData(s), nil
		}
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return model.MeetingSettings{}, err
		}
	}

	current, err := findMeetingSettings(ctx, meeting, kind)
	if err != nil {
		return model.MeetingSettings{}, err
	}
	return model.MeetingSettings{}, settingsWriteFailure(current)
}

func DeleteMeetingSettings(ctx context.Context, meeting string, kind string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	r, err := meetingSettingsCollection.DeleteOne(ctx, settingsFilter(meeting, kind))
	if err != nil {
		return err
	}
	if r.DeletedCount == 0 {
		return ErrSettingsNotFound
	}
	return nil
}
