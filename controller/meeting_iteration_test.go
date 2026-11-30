package controller

import "testing"

func TestGivenIteration(t *testing.T) {
	if givenIteration([]byte(`{"meet_id":"X26"}`)) != nil {
		t.Error("absent field must be nil (auto)")
	}
	if givenIteration([]byte(`{"iteration":null}`)) != nil {
		t.Error("null must be nil (auto)")
	}
	if v := givenIteration([]byte(`{"iteration":0}`)); v == nil || *v != 0 {
		t.Errorf("0 must be kept (no iteration): %v", v)
	}
	if v := givenIteration([]byte(`{"iteration":12}`)); v == nil || *v != 12 {
		t.Errorf("12: %v", v)
	}
}
