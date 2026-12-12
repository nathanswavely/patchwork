package model

// NodeLocation is one more place a patch is, beside the address and map
// location on the patch itself
// (docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md). Label is
// what the place is called ("Studio"), Address is prose, and the marker is
// both numbers or neither.
type NodeLocation struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Address   string   `json:"address"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}
