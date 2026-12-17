package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"vocat/internal/store"
	"vocat/internal/vowifi"
)

type activationController struct {
	fakeVoWiFiController
	dialed []string
}

func (controller *activationController) DialCallWithURIScheme(_ context.Context, device, number, uriScheme string) (vowifi.Call, error) {
	controller.dialed = append(controller.dialed, device+":"+number+":"+uriScheme)
	return vowifi.Call{ID: "activation", Number: number, State: "dialing"}, nil
}
func TestActivationAPIAcceptsWhitelistedSIPURIFormat(t *testing.T) {
	controller := &activationController{fakeVoWiFiController: fakeVoWiFiController{state: vowifi.State{IMSReady: true, CarrierProfile: "2degrees-nz-53024"}}}
	server := &Server{vowifi: controller, maxRequestBodyBytes: 1024}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/devices/reader/calls/dial", strings.NewReader(`{"number":"200","uri_scheme":"sip-user-phone"}`))
	server.handleCallAction(recorder, request, store.Device{ID: "reader"}, "", "dial")
	if recorder.Code != http.StatusAccepted || len(controller.dialed) != 1 || controller.dialed[0] != "reader:200:sip-user-phone" {
		t.Fatalf("SIP format dial HTTP %d body %s calls %v", recorder.Code, recorder.Body, controller.dialed)
	}
}

func TestActivationAPIRequiresReady2degreesAndExact200(t *testing.T) {
	for _, test := range []struct {
		name, profile, number string
		ready                 bool
		want                  int
	}{
		{"ready", "2degrees-nz-53024", "200", true, 202},
		{"not registered", "2degrees-nz-53024", "200", false, 403},
		{"other operator", "standard-3gpp", "200", true, 403},
		{"other number", "2degrees-nz-53024", "201", true, 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			controller := &activationController{fakeVoWiFiController: fakeVoWiFiController{state: vowifi.State{IMSReady: test.ready, CarrierProfile: test.profile}}}
			server := &Server{vowifi: controller, maxRequestBodyBytes: 1024}
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/devices/reader/calls/dial", strings.NewReader(`{"number":"`+test.number+`"}`))
			server.handleCallAction(recorder, request, store.Device{ID: "reader"}, "", "dial")
			if recorder.Code != test.want {
				t.Fatalf("HTTP %d: %s", recorder.Code, recorder.Body)
			}
			if (len(controller.dialed) > 0) != (test.want == 202) {
				t.Fatalf("unexpected dial invocations: %v", controller.dialed)
			}
		})
	}
}
