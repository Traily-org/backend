package http

// locationRequest is a WGS 84 position. Pointers tell a missing coordinate
// from 0.
type locationRequest struct {
	Longitude *float64 `json:"longitude" binding:"required"`
	Latitude  *float64 `json:"latitude" binding:"required"`
}

// locationResponse is a WGS 84 position.
type locationResponse struct {
	Longitude float64 `json:"longitude"`
	Latitude  float64 `json:"latitude"`
}
