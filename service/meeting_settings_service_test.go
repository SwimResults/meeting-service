package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/swimresults/meeting-service/model"
)

func TestValidSettingsKind(t *testing.T) {
	for _, kind := range []string{"display", "lineup-rules", "a", "x1-2", strings.Repeat("a", 40)} {
		if !ValidSettingsKind(kind) {
			t.Errorf("%q should be valid", kind)
		}
	}
	for _, kind := range []string{"", "Display", "lineup_rules", "a b", "ä", "../x", strings.Repeat("a", 41)} {
		if ValidSettingsKind(kind) {
			t.Errorf("%q should be invalid", kind)
		}
	}
}

func TestNormalizeSettingsData(t *testing.T) {
	got, err := NormalizeSettingsData(json.RawMessage(" {\n \"format\": \"x\", \"$weird.key\": [1, 2] }\n"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != `{"format":"x","$weird.key":[1,2]}` {
		t.Errorf("compacted = %s", got)
	}

	for _, data := range []string{"", "null", "[]", `"text"`, "42", "{", `{"a":}`} {
		if _, err := NormalizeSettingsData(json.RawMessage(data)); !errors.Is(err, ErrSettingsInvalid) {
			t.Errorf("%q: error = %v, want ErrSettingsInvalid", data, err)
		}
	}

	big := `{"image":"` + strings.Repeat("a", MaxSettingsDataSize) + `"}`
	if _, err := NormalizeSettingsData(json.RawMessage(big)); !errors.Is(err, ErrSettingsTooLarge) {
		t.Errorf("too large: error = %v", err)
	}
	// whitespace does not count against the limit
	fits := `{"image":"` + strings.Repeat("a", MaxSettingsDataSize-12) + `"}`
	padded := strings.Replace(fits, ":", " :   ", 1)
	if _, err := NormalizeSettingsData(json.RawMessage(padded)); err != nil {
		t.Errorf("at limit after compacting: %v", err)
	}
}

func TestSettingsWriteFailure(t *testing.T) {
	if err := settingsWriteFailure(nil); !errors.Is(err, ErrSettingsNotFound) {
		t.Errorf("nothing stored: %v, want ErrSettingsNotFound", err)
	}

	current := model.MeetingSettings{Meeting: "NEW26", Kind: "display", Version: 3}
	var conflict *SettingsConflictError
	if err := settingsWriteFailure(&current); !errors.As(err, &conflict) || conflict.Current.Version != 3 {
		t.Errorf("stored version 3: %v, want conflict carrying it", err)
	}
}

func TestMeetingSettingsJSON(t *testing.T) {
	s := withData(model.MeetingSettings{Meeting: "NEW26", Kind: "display", Version: 2, DataJson: `{"a":1}`})
	out, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]json.RawMessage
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if string(back["data"]) != `{"a":1}` {
		t.Errorf("data = %s, want the object itself, not a string", back["data"])
	}
	if _, ok := back["DataJson"]; ok {
		t.Errorf("DataJson leaked into JSON: %s", out)
	}
}
