package report

// Action is a moderation decision recorded in moderation_logs when a
// moderator handles a report.
type Action string

// Actions allowed when updating a report (subset of the mod_action enum).
const (
	ActionApprove Action = "approve"
	ActionReject  Action = "reject"
	ActionDelete  Action = "delete"
)

// Valid reports whether a is a known report moderation action.
func (a Action) Valid() bool {
	switch a {
	case ActionApprove, ActionReject, ActionDelete:
		return true
	}
	return false
}
