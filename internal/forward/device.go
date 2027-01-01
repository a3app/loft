package forward

// Device identifies a verified installation within a member. IP and Platform
// are display hints, and never take part in dispatch. A retained IP may have
// been reassigned while the device is offline.
type Device struct {
	Member   string `json:"member"`
	ID       string `json:"device"`
	Platform string `json:"platform,omitempty"`
	IP       string `json:"ip,omitempty"`
	Online   bool   `json:"online,omitempty"`
}
