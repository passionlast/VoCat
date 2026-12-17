package server

import (
	"context"
	"net/http"
	"strings"
	"time"
	"vocat/internal/store"
	"vocat/internal/vowifi"
)

func (s *Server) activationReady(deviceID string) bool {
	if s.vowifi == nil {
		return false
	}
	state, err := s.vowifi.State(deviceID)
	return err == nil && state.IMSReady && state.CarrierProfile == "2degrees-nz-53024"
}

func (s *Server) handle2degreesDial(w http.ResponseWriter, r *http.Request, config store.Device) bool {
	if !s.activationReady(config.ID) {
		writeOutboundVoiceDisabled(w)
		return true
	}
	var request struct {
		Number    string `json:"number"`
		URIScheme string `json:"uri_scheme"`
	}
	if err := s.decodeJSON(w, r, &request); err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return true
	}
	if request.URIScheme == "" {
		request.URIScheme = "tel-context"
	}
	if request.Number != "200" || (request.URIScheme != "tel-context" && request.URIScheme != "sip-user-phone") || !s.activationReady(config.ID) {
		writeOutboundVoiceDisabled(w)
		return true
	}
	controller, ok := s.vowifi.(interface {
		DialCallWithURIScheme(context.Context, string, string, string) (vowifi.Call, error)
	})
	if !ok {
		writeError(w, 501, "vowifi_voice_unavailable", "IMS dial is unavailable")
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	call, err := controller.DialCallWithURIScheme(ctx, config.ID, "200", request.URIScheme)
	if err != nil {
		writeError(w, 502, "vowifi_call_failed", err.Error())
		return true
	}
	s.recordAudit(r.Context(), "admin", "call.dial", "device", config.ID, "success", "2degrees activation 200 via "+request.URIScheme)
	writeJSON(w, http.StatusAccepted, map[string]any{"data": map[string]any{"accepted": true, "transport": "vowifi", "call": call, "call_id": call.ID, "uri_scheme": request.URIScheme}})
	return true
}

func (s *Server) handle2degreesDTMF(w http.ResponseWriter, r *http.Request, config store.Device) bool {
	var request struct {
		CallID string `json:"call_id"`
		Digit  string `json:"digit"`
	}
	if err := s.decodeJSON(w, r, &request); err != nil {
		writeError(w, 400, "invalid_request", err.Error())
		return true
	}
	if request.CallID == "" || len(request.Digit) != 1 || !strings.Contains("0123456789*#", request.Digit) {
		writeError(w, 400, "invalid_request", "call_id and one DTMF digit are required")
		return true
	}
	if !s.activationReady(config.ID) {
		writeOutboundVoiceDisabled(w)
		return true
	}
	sender, ok := s.vowifi.(interface {
		SendCallDTMF(context.Context, string, string, string) error
	})
	if !ok {
		writeError(w, 501, "vowifi_voice_unavailable", "IMS DTMF is unavailable")
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := sender.SendCallDTMF(ctx, config.ID, request.CallID, request.Digit); err != nil {
		writeError(w, 502, "vowifi_dtmf_failed", err.Error())
		return true
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"data": map[string]any{"accepted": true}})
	return true
}
