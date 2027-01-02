package response

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// DecodeSingleJSON decodes one JSON value followed only by whitespace.
func DecodeSingleJSON(dec *json.Decoder, v any) bool {
	return dec.Decode(v) == nil && errors.Is(dec.Decode(new(json.RawMessage)), io.EOF)
}

// JSON writes a JSON response with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson // The status is already sent; a failed write only means the client left.
}
