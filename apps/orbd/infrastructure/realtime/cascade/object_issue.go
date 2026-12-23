package cascade

// These facts are safe to retain across turns. Neither a rejected proposal
// nor the provider error text is part of the failure record. In the spirit
// of Reflexion (arXiv:2303.11366), feed back the failed attempt. Local
// validators supply bounded observations instead of a speculative diagnosis.
const (
	wrongDirection    = "wrong_direction"
	wrongDistance     = "wrong_distance"
	blockedPath       = "blocked_path"
	wrongMember       = "wrong_member"
	wrongEffect       = "wrong_effect"
	inconsistentStep  = "inconsistent_step"
	inferenceDeadline = "inference_deadline"
	unverifiedChange  = "unverified_change"
	noTarget          = "no_target"
	invalidProposal   = "invalid_proposal"
	invalidReference  = "invalid_reference"
	invalidPosition   = "invalid_position"
	targetOccupied    = "target_occupied"
	noChange          = "no_change"
	invalidStyle      = "invalid_style"
	invalidGeometry   = "invalid_geometry"
	invalidReversal   = "invalid_reversal"
	invalidRemoval    = "invalid_removal"
)

func editIssueDetail(code string) string {
	switch code {
	case wrongDirection:
		return "The preflight review questioned the proposed direction. It did not establish a rule violation."
	case wrongDistance:
		return "The preflight review questioned the proposed distance. It did not establish a rule violation."
	case blockedPath:
		return "The preflight review suspected an obstruction. It did not confirm a blocked route."
	case wrongMember:
		return "The preflight review questioned whether the proposed member was the intended one."
	case wrongEffect:
		return "The preflight review questioned whether the proposed result matched the request."
	case inconsistentStep:
		return "The preflight review questioned whether the proposed step fit the activity. It did not establish a specific rule violation."
	case inferenceDeadline:
		return "The request timed out before the proposed change could be verified. Nothing was applied. There was no verdict about the activity or the validity of the requested step."
	case unverifiedChange:
		return "The proposed change could not be verified before drawing."
	case noTarget:
		return "The planner did not select an object to edit."
	case invalidProposal:
		return "The planner did not supply a valid edit proposal."
	case invalidReference:
		return "The selected object or address could not be bound to the confirmed drawing."
	case invalidPosition:
		return "The proposed position or displacement was invalid for this drawing."
	case targetOccupied:
		return "The proposed destination was already occupied."
	case noChange:
		return "The proposed edit would leave the drawing unchanged."
	case invalidStyle:
		return "The proposed paint was unavailable."
	case invalidGeometry:
		return "The proposed shape or symbol could not be drawn in this layout."
	case invalidReversal:
		return "The proposed reversal did not match a change that could be restored."
	case invalidRemoval:
		return "The proposed deletion could not be applied to the selected members."
	}
	return ""
}
