package protocol

const (
	MaxStudioMacros = 24
	MaxMacroSteps   = 8
	MaxStepDelayMS  = 5000
	MaxMacroDelayMS = 10000
)

type MacroStep struct {
	Action  *string `json:"action,omitempty"`
	DelayMS *int    `json:"delayMs,omitempty"`
}

type StudioMacro struct {
	ID      string      `json:"id"`
	Label   string      `json:"label"`
	OnError string      `json:"onError"`
	Steps   []MacroStep `json:"steps"`
}

type MacroCatalog struct {
	Revision uint64        `json:"revision"`
	Macros   []StudioMacro `json:"macros"`
}

type MacroRun struct {
	ID       string `json:"id"`
	Revision uint64 `json:"revision"`
}

type MacroCancel struct {
	RequestID string `json:"requestId"`
}

type MacroProgress struct {
	Processed int `json:"processed"`
	Total     int `json:"total"`
	Failed    int `json:"failed"`
}
