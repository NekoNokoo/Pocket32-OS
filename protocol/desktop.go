package protocol

import "errors"

type DesktopPanel struct {
	Panel string `json:"panel"`
}

func ParseDesktopPanel(data []byte) (DesktopPanel, error) {
	request, err := Decode[DesktopPanel](data)
	if err != nil || (request.Panel != "setup" && request.Panel != "updates") {
		return DesktopPanel{}, errors.New("invalid desktop panel")
	}
	return request, nil
}
