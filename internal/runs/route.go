package runs

import "math"

// SetRouteConfidenceFloor sets orchestration.routeConfidenceFloor (#1280): a
// run.start carrying a route whose confidence is below it is held, not
// started. 0 turns the floor off. It is set from the Human's config only; no
// tool or RPC lets an agent change it.
func (reg *Registry) SetRouteConfidenceFloor(f float64) {
	if !(f > 0 && f <= 1) {
		f = 0
	}
	reg.routeFloorBits.Store(math.Float64bits(f))
}

// RouteConfidenceFloor returns the current floor; 0 = off.
func (reg *Registry) RouteConfidenceFloor() float64 {
	return math.Float64frombits(reg.routeFloorBits.Load())
}
