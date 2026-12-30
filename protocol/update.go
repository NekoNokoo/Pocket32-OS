package protocol

const UpdateChunkBytes = 16 * 1024

type UpdateOfferRequest struct {
	Current uint32 `json:"current"`
}

type UpdateOffer struct {
	ID     string `json:"id"`
	Header []byte `json:"header"`
}

type UpdateChunkRequest struct {
	ID     string `json:"id"`
	Offset uint32 `json:"offset"`
}

type UpdateChunk struct {
	ID     string `json:"id"`
	Offset uint32 `json:"offset"`
	Data   []byte `json:"data"`
}
