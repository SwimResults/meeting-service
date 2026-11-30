package model

import "regexp"

// Approval is the review state of a meeting. New meetings start as PENDING and stay out of the public lists
// until an admin approves them.
type Approval string

const (
	ApprovalPending  Approval = "PENDING"
	ApprovalApproved Approval = "APPROVED"
	ApprovalRejected Approval = "REJECTED"
)

// IsDecision reports whether a is a value an admin can set (APPROVED or REJECTED).
func (a Approval) IsDecision() bool {
	return a == ApprovalApproved || a == ApprovalRejected
}

// IsApproved reports whether the meeting may be shown publicly. An empty approval counts as approved.
func (m Meeting) IsApproved() bool {
	return m.Approval == "" || m.Approval == ApprovalApproved
}

// IsUnderReview reports whether the meeting is still pending or was rejected (its managers may delete it then).
func (m Meeting) IsUnderReview() bool {
	return m.Approval == ApprovalPending || m.Approval == ApprovalRejected
}

var meetIdPattern = regexp.MustCompile(`^[A-Z0-9]{3,12}$`)

// IsValidMeetId reports whether id can be used as meet_id (and therefore as Keycloak group name).
func IsValidMeetId(id string) bool {
	return meetIdPattern.MatchString(id)
}
