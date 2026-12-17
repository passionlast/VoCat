package ims

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
	"vocat/internal/vowifi"
)

type activationTestConn struct{ writes chan string }

func (c *activationTestConn) Read([]byte) (int, error)    { return 0, io.EOF }
func (c *activationTestConn) Write(p []byte) (int, error) { c.writes <- string(p); return len(p), nil }
func (c *activationTestConn) Close() error                { return nil }
func (c *activationTestConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5060}
}
func (c *activationTestConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5061}
}
func (c *activationTestConn) SetDeadline(time.Time) error      { return nil }
func (c *activationTestConn) SetReadDeadline(time.Time) error  { return nil }
func (c *activationTestConn) SetWriteDeadline(time.Time) error { return nil }

func TestActivationDialIsRestrictedAndSendsEarlyMediaHeader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &activationTestConn{writes: make(chan string, 8)}
	session := &Session{
		provider: &Provider{config: Config{TransactionTimeout: time.Second}},
		request:  vowifi.IMSRequest{Identity: vowifi.SIMIdentity{HomeMCC: "530", HomeMNC: "24", IMSI: "530240000000001", ICCID: "8964240000000000001"}},
		conn:     conn, transport: "tcp", fromTag: "local-tag", identity: identitySet{user: "test", domain: "ims.example.test", public: "sip:test@ims.example.test"},
		refreshContext: ctx, calls: make(map[string]*imsCall), transactions: make(map[sipTransactionKey]chan *sipResponse), paniResolved: true,
	}
	if _, err := session.DialCallWithURIScheme(ctx, "200", "unknown"); err == nil {
		t.Fatal("accepted an unknown URI mode")
	}
	if _, err := session.DialCall(ctx, "201"); !errors.Is(err, vowifi.ErrOutboundVoiceDisabled) {
		t.Fatalf("unrelated dial: %v", err)
	}
	call, err := session.DialCall(ctx, "200")
	if err != nil {
		t.Fatal(err)
	}
	defer session.finishCall(call.ID, "ended", 0, "")
	wire := <-conn.writes
	for _, header := range []string{"INVITE tel:200;phone-context=ims.example.test SIP/2.0", "P-Early-Media: supported", "User-Agent: iOS/18.6.2 iPhone"} {
		if !strings.Contains(wire, header) {
			t.Fatalf("missing %q in INVITE: %s", header, wire)
		}
	}
	if _, err := session.DialCall(ctx, "200"); err == nil {
		t.Fatal("accepted a concurrent activation call")
	}
	session.callMu.Lock()
	pending := session.calls[call.ID]
	session.callMu.Unlock()
	pending.responses <- &sipResponse{StatusCode: 403, Reason: "Forbidden", Headers: map[string][]string{"to": {"<tel:200>;tag=peer"}}}
	select {
	case ack := <-conn.writes:
		if !strings.HasPrefix(ack, "ACK ") || !strings.Contains(ack, "branch=z9hG4bK"+pending.branch) {
			t.Fatalf("bad rejected INVITE ACK: %s", ack)
		}
	case <-time.After(time.Second):
		t.Fatal("no ACK for rejection")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		calls := session.Calls()
		if len(calls) == 1 && calls[0].State == "failed" && calls[0].SIPCode == 403 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("rejection state: %+v", session.Calls())
}

func TestActivationAcceptsEarlyMediaThenBodyless200AndSendsDTMF(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &activationTestConn{writes: make(chan string, 16)}
	session := &Session{provider: &Provider{config: Config{TransactionTimeout: time.Second}}, request: vowifi.IMSRequest{Identity: vowifi.SIMIdentity{HomeMCC: "530", HomeMNC: "24", IMSI: "530240000000001", ICCID: "8964240000000000001"}}, conn: conn, transport: "tcp", fromTag: "local-tag", identity: identitySet{user: "test", domain: "ims.example.test", public: "sip:test@ims.example.test"}, refreshContext: ctx, calls: make(map[string]*imsCall), transactions: make(map[sipTransactionKey]chan *sipResponse), paniResolved: true}
	call, err := session.DialCall(ctx, "200")
	if err != nil {
		t.Fatal(err)
	}
	defer session.finishCall(call.ID, "ended", 0, "")
	<-conn.writes
	session.callMu.Lock()
	pending := session.calls[call.ID]
	session.callMu.Unlock()
	pending.responses <- &sipResponse{StatusCode: 183, Headers: map[string][]string{"to": {"<tel:200>;tag=peer"}, "contact": {"<sip:ivr@ims.example.test>"}}, Body: []byte("v=0\r\nc=IN IP4 127.0.0.1\r\nm=audio 40000 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n")}
	waitActivationState(t, session, "early_media")
	if _, err := session.CallMedia(ctx, call.ID); err != nil {
		t.Fatalf("early media unavailable: %v", err)
	}
	pending.responses <- &sipResponse{StatusCode: 200, Headers: map[string][]string{"to": {"<tel:200>;tag=peer"}}}
	select {
	case wire := <-conn.writes:
		if !strings.HasPrefix(wire, "ACK ") {
			t.Fatalf("expected ACK: %s", wire)
		}
	case <-time.After(time.Second):
		t.Fatal("missing 200 ACK")
	}
	waitActivationState(t, session, "active")
	done := make(chan error, 1)
	go func() { done <- session.SendCallDTMF(ctx, call.ID, "1") }()
	var wire string
	select {
	case wire = <-conn.writes:
	case <-time.After(time.Second):
		t.Fatal("missing INFO")
	}
	if !strings.Contains(wire, "Content-Type: application/dtmf-relay") || !strings.Contains(wire, "Signal=1\r\nDuration=160") {
		t.Fatalf("bad INFO: %s", wire)
	}
	cseqLine := strings.Split(strings.Split(wire, "CSeq: ")[1], "\r\n")[0]
	number, _ := strconv.ParseUint(strings.Fields(cseqLine)[0], 10, 32)
	session.transactionsMu.Lock()
	responses := session.transactions[sipTransactionKey{callID: call.ID, cseq: uint32(number), method: "INFO"}]
	session.transactionsMu.Unlock()
	responses <- &sipResponse{StatusCode: 200}
	if err := <-done; err != nil {
		t.Fatalf("INFO: %v", err)
	}
	for _, tags := range []struct {
		to, from string
		want     int
	}{{"wrong", "peer", 481}, {"local-tag", "peer", 200}} {
		request := &sipRequest{Method: "BYE", Headers: map[string][]string{"call-id": {call.ID}, "to": {"<sip:test@ims.example.test>;tag=" + tags.to}, "from": {"<tel:200>;tag=" + tags.from}, "via": {"SIP/2.0/TCP peer;branch=z9hG4bK-end"}, "cseq": {"2 BYE"}}}
		var response []byte
		session.handleActivationDialogRequest(request, func(p []byte) error { response = append([]byte(nil), p...); return nil }, pending)
		if !strings.HasPrefix(string(response), "SIP/2.0 "+strconv.Itoa(tags.want)) {
			t.Fatalf("BYE response: %s", response)
		}
	}
	waitActivationState(t, session, "ended")
}

func waitActivationState(t *testing.T, session *Session, state string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		calls := session.Calls()
		if len(calls) == 1 && calls[0].State == state {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("wanted %s, got %+v", state, session.Calls())
}
