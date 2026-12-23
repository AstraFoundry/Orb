package ink

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Projection identifies the ordered display geometry, including lifted
// subpaths and authored paint. Delivery IDs are checked independently.
// Local receipt evidence only. Never send this value to a model or logger.
func (s Stroke) Projection() string {
	s.ID = ""
	data, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
