package service

import (
	"context"
	"errors"
	"fmt"
	"github.com/swimresults/meeting-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"strings"
	"time"
)

var meetingCollection *mongo.Collection

func meetingService(database *mongo.Database) {
	meetingCollection = database.Collection("meeting")
	ensureMeetIdIndex()
}

// ensureMeetIdIndex makes meet_id unique (best effort: existing duplicates only produce a log line).
func ensureMeetIdIndex() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := meetingCollection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{"meet_id", 1}},
		Options: options.Index().
			SetName("meet_id_unique").
			SetUnique(true).
			SetPartialFilterExpression(bson.D{{"meet_id", bson.D{{"$type", "string"}}}}),
	})
	if err != nil {
		fmt.Printf("could not create unique index on meeting.meet_id: %v\n", err)
	}
}

// mongoMeetingStore implements meetingStore on the meeting and meeting_series collections.
type mongoMeetingStore struct{}

func (mongoMeetingStore) document(id primitive.ObjectID) (model.Meeting, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var meeting model.Meeting
	err := meetingCollection.FindOne(ctx, bson.D{{"_id", id}}).Decode(&meeting)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.Meeting{}, false, nil
	}
	if err != nil {
		return model.Meeting{}, false, err
	}
	return meeting, true, nil
}

func (mongoMeetingStore) existsMeetId(meetId string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	n, err := meetingCollection.CountDocuments(ctx, bson.D{{"meet_id", meetId}}, options.Count().SetLimit(1))
	return n > 0, err
}

func (mongoMeetingStore) seriesExists(id primitive.ObjectID) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	n, err := collection.CountDocuments(ctx, bson.D{{"_id", id}}, options.Count().SetLimit(1))
	return n > 0, err
}

func (mongoMeetingStore) maxIteration(seriesId primitive.ObjectID) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var meeting model.Meeting
	err := meetingCollection.FindOne(ctx, bson.D{{"series_id", seriesId}},
		options.FindOne().SetSort(bson.D{{"iteration", -1}})).Decode(&meeting)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil
	}
	return meeting.Iteration, err
}

func (mongoMeetingStore) insert(meeting model.Meeting) (model.Meeting, error) {
	return AddMeeting(meeting)
}

func (mongoMeetingStore) replace(meeting model.Meeting) (model.Meeting, error) {
	return replaceMeeting(meeting)
}

func (mongoMeetingStore) remove(id primitive.ObjectID) error {
	return RemoveMeetingById(id)
}

func getMeetingsByBsonDocument(d primitive.D) ([]model.Meeting, error) {
	var meetings []model.Meeting

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	queryOptions := options.FindOptions{}
	queryOptions.SetSort(bson.D{{"date_start", -1}})

	cursor, err := meetingCollection.Find(ctx, d, &queryOptions)
	if err != nil {
		return []model.Meeting{}, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var meeting model.Meeting
		cursor.Decode(&meeting)

		meeting.Series, _ = GetMeetingSeriesById(meeting.SeriesId)

		if !meeting.LocationId.IsZero() {
			meeting.Location, _ = GetLocationById(meeting.LocationId)
		} else {
			meeting.Location, _ = GetLocationById(meeting.Series.LocationId)
		}

		if meeting.Organizer.IsZero() {
			meeting.Organizer = meeting.Series.Organizer
		}

		meetings = append(meetings, meeting)
	}

	if err := cursor.Err(); err != nil {
		return []model.Meeting{}, err
	}

	return meetings, nil
}

func GetMeetings() ([]model.Meeting, error) {
	return getMeetingsByBsonDocument(bson.D{})
}

func GetMeetingsBySearch(search string) ([]model.Meeting, error) {
	meetings, err := GetMeetings()
	if err != nil {
		return []model.Meeting{}, err
	}

	search = strings.ToLower(strings.TrimSpace(search))
	if search == "" {
		return meetings, nil
	}

	result := make([]model.Meeting, 0)
	for _, meeting := range meetings {
		nameFull := strings.ToLower(meeting.Series.NameFull)
		meetId := strings.ToLower(meeting.MeetId)

		if strings.Contains(nameFull, search) || strings.Contains(meetId, search) {
			result = append(result, meeting)
		}
	}

	return result, nil
}

func GetMeetingById(id primitive.ObjectID) (model.Meeting, error) {
	meetings, err := getMeetingsByBsonDocument(bson.D{{"_id", id}})
	if err != nil {
		return model.Meeting{}, err
	}

	if len(meetings) > 0 {
		return meetings[0], nil
	}

	return model.Meeting{}, errors.New("no entry with given id found")
}

func GetMeetingByMeetId(id string) (model.Meeting, error) {
	meetings, err := getMeetingsByBsonDocument(bson.D{{"meet_id", id}})
	if err != nil {
		return model.Meeting{}, err
	}

	if len(meetings) > 0 {
		return meetings[0], nil
	}

	return model.Meeting{}, errors.New("no entry with given meet_id found")
}

func GetMeetingsWithDateBetween(dateStart time.Time, dateEnd time.Time) ([]model.Meeting, error) {
	var result []model.Meeting
	meetings, err := getMeetingsByBsonDocument(bson.D{})
	if err != nil {
		return []model.Meeting{}, err
	}
	for _, meeting := range meetings {
		if meeting.DateStart.Second() >= dateStart.Second() && meeting.DateEnd.Second() <= dateEnd.Second() {
			result = append(result, meeting)
		}
	}
	return result, nil
}

func RemoveMeetingById(id primitive.ObjectID) error {

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := meetingCollection.DeleteOne(ctx, bson.D{{"_id", id}})
	if err != nil {
		return err
	}
	return nil
}

func AddMeeting(meeting model.Meeting) (model.Meeting, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	meeting.SeriesId = meeting.Series.Identifier

	if !meeting.Location.Identifier.IsZero() {
		meeting.LocationId = meeting.Location.Identifier
	}

	meeting.AddedAt = time.Now()
	meeting.UpdatedAt = time.Now()

	r, err := meetingCollection.InsertOne(ctx, meeting)
	if err != nil {
		return model.Meeting{}, err
	}

	return GetMeetingById(r.InsertedID.(primitive.ObjectID))
}

// replaceMeeting stores a full meeting document; use UpdateMeeting for client updates.
func replaceMeeting(meeting model.Meeting) (model.Meeting, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if !meeting.Series.Identifier.IsZero() {
		meeting.SeriesId = meeting.Series.Identifier
	}

	if !meeting.Location.Identifier.IsZero() {
		meeting.LocationId = meeting.Location.Identifier
	}

	meeting.UpdatedAt = time.Now()

	_, err := meetingCollection.ReplaceOne(ctx, bson.D{{"_id", meeting.Identifier}}, meeting)
	if err != nil {
		return model.Meeting{}, err
	}

	return GetMeetingById(meeting.Identifier)
}
