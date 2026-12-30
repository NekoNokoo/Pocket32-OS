package protocol

// PowerSettings is a reader preference. Zero disables automatic sleep.
type PowerSettings struct {
	Minutes         uint32 `json:"minutes"`
	KeepOnline      bool   `json:"keepOnline"`
	KeepCharging    bool   `json:"keepCharging"`
	AfterDisconnect bool   `json:"afterDisconnect"`
}

func (s PowerSettings) Valid() bool { return s.Minutes <= 1440 }
