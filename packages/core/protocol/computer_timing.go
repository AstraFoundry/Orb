package protocol

// ComputerTiming carries host-only, monotonic microseconds for one Step.
// ReviewUS is time spent in local review. Other fields are offsets from
// entry, including queueing. Zero means the event did not occur.
type ComputerTiming struct {
	ElapsedUS    int64 `json:"elapsed_us"`
	ReviewUS     int64 `json:"review_us,omitempty"`
	DispatchUS   int64 `json:"dispatch_us,omitempty"`
	FirstPaintUS int64 `json:"first_paint_us,omitempty"`
	LastPaintUS  int64 `json:"last_paint_us,omitempty"`
}
