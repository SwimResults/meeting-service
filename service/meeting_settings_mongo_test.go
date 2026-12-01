package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// TestMeetingSettingsStore runs against a real MongoDB when SR_TEST_MONGO_URI is set
// (e.g. mongodb://localhost:27017); it uses and drops the database meeting_settings_test.
func TestMeetingSettingsStore(t *testing.T) {
	uri := os.Getenv("SR_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("SR_TEST_MONGO_URI not set")
	}
	ctx := context.Background()
	c, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := c.Database("meeting_settings_test")
	_ = db.Drop(ctx)
	t.Cleanup(func() { _ = db.Drop(ctx); _ = c.Disconnect(ctx) })
	meetingSettingsService(db)
	meetingSettingsService(db) // index creation is idempotent

	data := json.RawMessage(`{"format":"swimresults-display","profiles":[{"$id":"a.b"}]}`)

	if _, err := GetMeetingSettings(ctx, "NEW26", "display"); !errors.Is(err, ErrSettingsNotFound) {
		t.Fatalf("get before put: %v", err)
	}
	if _, err := PutMeetingSettings(ctx, "NEW26", "display", 1, data, "u1"); !errors.Is(err, ErrSettingsNotFound) {
		t.Fatalf("put v1 on nothing: %v, want not found", err)
	}

	s, err := PutMeetingSettings(ctx, "NEW26", "display", 0, data, "u1")
	if err != nil || s.Version != 1 || s.UpdatedBy != "u1" || string(s.Data) != string(data) || s.Identifier.IsZero() {
		t.Fatalf("create: %+v, %v", s, err)
	}

	var conflict *SettingsConflictError
	if _, err := PutMeetingSettings(ctx, "NEW26", "display", 0, data, "u2"); !errors.As(err, &conflict) || conflict.Current.Version != 1 {
		t.Fatalf("second create: %v, want conflict at v1", err)
	}
	if string(conflict.Current.Data) != string(data) {
		t.Errorf("conflict carries data %s", conflict.Current.Data)
	}

	changed := json.RawMessage(`{"format":"swimresults-display","profiles":[]}`)
	s, err = PutMeetingSettings(ctx, "NEW26", "display", 1, changed, "u2")
	if err != nil || s.Version != 2 || s.UpdatedBy != "u2" || string(s.Data) != string(changed) {
		t.Fatalf("update v1: %+v, %v", s, err)
	}
	if _, err := PutMeetingSettings(ctx, "NEW26", "display", 1, data, "u1"); !errors.As(err, &conflict) || conflict.Current.Version != 2 {
		t.Fatalf("stale update: %v, want conflict at v2", err)
	}

	// other meeting and kind are independent
	if _, err := PutMeetingSettings(ctx, "OLD25", "display", 0, data, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := PutMeetingSettings(ctx, "NEW26", "lineup-rules", 0, data, "u1"); err != nil {
		t.Fatal(err)
	}

	infos, err := ListMeetingSettings(ctx, "NEW26")
	if err != nil || len(infos) != 2 || infos[0].Kind != "display" || infos[0].Version != 2 || infos[0].UpdatedBy != "u2" || infos[1].Kind != "lineup-rules" {
		t.Fatalf("list: %+v, %v", infos, err)
	}
	if infos, _ := ListMeetingSettings(ctx, "NONE"); infos == nil || len(infos) != 0 {
		t.Errorf("list of unknown meeting = %v, want empty", infos)
	}

	got, err := GetMeetingSettings(ctx, "NEW26", "display")
	if err != nil || got.Version != 2 || string(got.Data) != string(changed) || got.Meeting != "NEW26" {
		t.Fatalf("get: %+v, %v", got, err)
	}

	if err := DeleteMeetingSettings(ctx, "NEW26", "display"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteMeetingSettings(ctx, "NEW26", "display"); !errors.Is(err, ErrSettingsNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if s, err := PutMeetingSettings(ctx, "NEW26", "display", 0, data, "u1"); err != nil || s.Version != 1 {
		t.Fatalf("create after delete: %+v, %v", s, err)
	}
}
