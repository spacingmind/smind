package config

// DefaultGoalStallPasses is how many hourly goal runner passes in a row
// without progress pause a goal when orchestration.goalStallPasses is not
// set (#1580). It matches goal.DefaultStallPasses.
const DefaultGoalStallPasses = 3

// MaxGoalStallPasses caps orchestration.goalStallPasses.
const MaxGoalStallPasses = 100
