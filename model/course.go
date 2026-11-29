package model

// Course is the pool length of a meeting. It selects the base times for World Aquatics points.
type Course string

const (
	// CourseLCM: long course, 50 m pool.
	CourseLCM Course = "LCM"
	// CourseSCM: short course, 25 m pool.
	CourseSCM Course = "SCM"
)

// IsValid reports whether c is a known course. Empty (not set) is valid.
func (c Course) IsValid() bool {
	switch c {
	case "", CourseLCM, CourseSCM:
		return true
	}
	return false
}
