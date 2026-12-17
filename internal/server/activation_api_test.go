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

func (controller *activationController) DialCall(_ context.Context, device, number string) (vowifi.Call, error) {
	controller.dialed = append(controller.dialed, device+":"+number)
	return vowifi.Call{ID: "activation", Number: number, State: "dialing"}, nil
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
