package handler

import (
	"encoding/json"
	"log"
	"net/http"
)

// encodeJSON writes v as JSON to w, logging any encoding or write error.
// Callers set response headers and status codes before calling encodeJSON.
func encodeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("handler: encode json: %v", err)
	}
}
