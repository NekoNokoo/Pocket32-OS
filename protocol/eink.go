package protocol

// EinkSettings belongs to a physical reader, independently of profile revisions.
type EinkSettings struct {
	Mode       uint32 `json:"mode"`
	FullAfter  uint32 `json:"fullAfter"`
	IntervalMs uint32 `json:"intervalMs"`
}

func (s EinkSettings) Valid() bool {
	if s.IntervalMs != 0 && (s.IntervalMs < 1000 || s.IntervalMs > 60000) {
		return false
	}
	presets := [...]uint32{12, 60, 300}
	if s.Mode == 3 {
		return s.FullAfter >= 12 && s.FullAfter <= 300
	}
	return s.Mode < 3 && s.FullAfter == presets[s.Mode]
}
