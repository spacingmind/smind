package goal

// The Chief of Staff seat (#1589) weighs the Human's goals against each other
// and the shared quota. It reads every goal, its ledger and the daily digests,
// and proposes a priority order and a quota split as goal decisions. It cannot
// create, activate or edit a goal, change a budget or grant anything: only the
// Human's answer to its proposal does.

// ChiefOfStaffSeat is the name of the seat's profile in the role pack. A run
// of the profile with this name gets the seat's catalogue, and only such a
// run may propose.
const ChiefOfStaffSeat = "chief-of-staff"

// EnvSeat is set in a seat run's built-in smind entry; `smind mcp serve` then
// serves that seat's catalogue only.
const EnvSeat = "SMIND_SEAT"

// ProposalKinds are the decisions the Chief of Staff may raise.
var ProposalKinds = []DecisionKind{DecisionPriority, DecisionQuota}
