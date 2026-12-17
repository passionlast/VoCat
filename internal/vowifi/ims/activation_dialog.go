package ims

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func (session *Session) hangupActivationCall(ctx context.Context, call *imsCall) error {
	session.callMu.Lock()
	if call.public.EndedAt != nil {
		session.callMu.Unlock()
		return nil
	}
	state := call.public.State
	call.terminated = true
	session.callMu.Unlock()
	method := "BYE"
	if state == "dialing" || state == "ringing" || state == "early_media" {
		method = "CANCEL"
	}
	operation, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := session.sendDialogRequest(operation, call, method)
	session.finishCall(call.callID, "ended", 0, "")
	return err
}

func (session *Session) handleActivationDialogRequest(request *sipRequest, respond func([]byte) error, call *imsCall) bool {
	session.callMu.Lock()
	matches := headerParameter(request.value("To"), "tag") == session.fromTag &&
		headerParameter(request.value("From"), "tag") == call.remoteTag && call.remoteTag != "" && call.public.EndedAt == nil
	session.callMu.Unlock()
	if !matches {
		replyToCallRequest(request, respond, session.fromTag, 481)
		return true
	}
	switch request.Method {
	case "BYE":
		replyToCallRequest(request, respond, session.fromTag, 200)
		session.finishCall(call.callID, "ended", 0, "")
	case "UPDATE", "INVITE":
		if request.Method == "INVITE" && len(request.Body) == 0 {
			replyToCallRequest(request, respond, session.fromTag, 488)
			return true
		}
		var body []byte
		if len(request.Body) > 0 {
			if err := call.media.configureRemote(request.Body); err != nil {
				replyToCallRequest(request, respond, session.fromTag, 488)
				return true
			}
			body = call.media.answerSDP(session.localMediaIP())
			session.setCallMediaReady(call.callID)
		}
		response, err := buildSIPResponseWithBody(request, 200, session.fromTag, body, session.dialogContactHeader())
		if err == nil {
			_ = respond(response)
		}
	case "ACK":
	default:
		return false
	}
	return true
}

// SendCallDTMF is confined to the manually initiated 2degrees activation dialog.
// SIP INFO is attempted first. Only an explicit unsupported response allows
// a G.711 in-band fallback; a timeout must not duplicate a possibly accepted key.
func (session *Session) SendCallDTMF(ctx context.Context, id, digit string) error {
	if len(digit) != 1 || !strings.Contains("0123456789*#", digit) {
		return errors.New("ims: invalid DTMF digit")
	}
	session.callMu.Lock()
	call := session.calls[id]
	valid := call != nil && call.incoming == nil && call.public.Direction == "outgoing" && call.public.Number == "200" && call.public.State == "active" && call.public.EndedAt == nil
	session.callMu.Unlock()
	if !valid {
		return ErrCallState
	}
	session.dtmfMu.Lock()
	defer session.dtmfMu.Unlock()
	session.mu.Lock()
	cseq := session.cseq
	session.cseq++
	session.mu.Unlock()
	body := "Signal=" + digit + "\r\nDuration=160\r\n"
	request := string(session.buildDialogRequest(call, "INFO", cseq))
	request = strings.Replace(request, "Content-Length: 0\r\n\r\n", "Content-Type: application/dtmf-relay\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\n\r\n"+body, 1)
	response, err := session.exchangeRuntime(ctx, []byte(request), sipTransactionKey{callID: id, cseq: cseq, method: "INFO"})
	if err != nil {
		return err
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return nil
	}
	switch response.StatusCode {
	case 405, 415, 469, 501:
		return sendInBandDTMF(ctx, call.media, digit[0])
	}
	return fmt.Errorf("ims: SIP INFO rejected with %d", response.StatusCode)
}

func sendInBandDTMF(ctx context.Context, media *rtpMedia, digit byte) error {
	const keys = "123456789*0#"
	index := strings.IndexByte(keys, digit)
	if index < 0 {
		return errors.New("ims: invalid DTMF digit")
	}
	low := []float64{697, 770, 852, 941}[index/3]
	high := []float64{1209, 1336, 1477}[index%3]
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for frame := 0; frame < 10; frame++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		samples := make([]int16, rtpPacketSamples)
		if frame < 8 {
			for n := range samples {
				t := float64(frame*rtpPacketSamples+n) / rtpClockRate
				samples[n] = int16(7000 * (math.Sin(2*math.Pi*low*t) + math.Sin(2*math.Pi*high*t)))
			}
		}
		if err := media.WritePCM(samples); err != nil {
			return err
		}
	}
	return nil
}
