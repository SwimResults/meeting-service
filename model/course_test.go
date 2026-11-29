package model

import "testing"

func TestCourseIsValid(t *testing.T) {
	for _, c := range []Course{"", CourseLCM, CourseSCM} {
		if !c.IsValid() {
			t.Errorf("%q should be valid", c)
		}
	}
	for _, c := range []Course{"lcm", "SCY", "50"} {
		if c.IsValid() {
			t.Errorf("%q should be invalid", c)
		}
	}
}
