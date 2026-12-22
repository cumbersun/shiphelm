package browserws

import (
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"net/http"
)

// Both operations use POST so read capabilities never occur in URLs or access logs.
func (h *Files) imageAttachment(w http.ResponseWriter, r *http.Request, route string) {
	if h.Images == nil {
		localError(w, 503, "image_attachments_unavailable")
		return
	}
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	if r.Header.Get("X-Gateway-ID") != h.Images.GatewayID() {
		localError(w, 403, "gateway_binding_mismatch")
		return
	}
	if route == "/attachments/images" {
		ref, err := h.Images.Put(http.MaxBytesReader(w, r.Body, protocol.MaxImageBytes+1))
		if err != nil {
			localError(w, 400, "image_invalid_or_storage_full")
			return
		}
		localReply(w, 201, ref)
		return
	}
	var ref protocol.ImageRef
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&ref) != nil {
		localError(w, 400, "invalid_image_reference")
		return
	}
	data, err := h.Images.Read(ref, h.Images.UserID())
	if err != nil {
		localError(w, 404, "image_unavailable")
		return
	}
	w.Header().Set("Content-Type", ref.MIMEType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
