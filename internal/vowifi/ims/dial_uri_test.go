package ims

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
	"vocat/internal/vowifi"
)

type dialURITestConn struct{ writes chan string }

func (c *dialURITestConn) Read([]byte) (int, error) { return 0, io.EOF }
func (c *dialURITestConn) Write(data []byte) (int, error) {
	c.writes <- string(data)
	return len(data), nil
}
func (*dialURITestConn) Close() error { return nil }
func (*dialURITestConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5060}
}
func (*dialURITestConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5061}
}
func (*dialURITestConn) SetDeadline(time.Time) error      { return nil }
func (*dialURITestConn) SetReadDeadline(time.Time) error  { return nil }
func (*dialURITestConn) SetWriteDeadline(time.Time) error { return nil }

func Test2degreesAlternateSIPURIIsPhoneUserAndRemainsBoundTo200(t *testing.T) {
	identity := vowifi.SIMIdentity{HomeMCC: "530", HomeMNC: "24", IMSI: "530240000000001", ICCID: "8964240000000000001"}
	if pani := resolveSessionPAccessNetworkInfo(identity, nil); pani != "" {
		t.Fatalf("2degrees carrier bundle does not configure PANI, got %q", pani)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := &dialURITestConn{writes: make(chan string, 4)}
	session := &Session{provider: &Provider{config: Config{TransactionTimeout: time.Second}}, request: vowifi.IMSRequest{Identity: identity}, conn: conn, transport: "tcp", fromTag: "local-tag", identity: identitySet{user: "test", domain: "ims.example.test", public: "sip:test@ims.example.test"}, refreshContext: ctx, calls: make(map[string]*imsCall), transactions: make(map[sipTransactionKey]chan *sipResponse)}
	call, err := session.DialCallWithURIScheme(ctx, "200", "sip-user-phone")
	if err != nil {
		t.Fatal(err)
	}
	defer session.finishCall(call.ID, "ended", 0, "")
	wire := <-conn.writes
	if !strings.HasPrefix(wire, "INVITE sip:200@ims.example.test;user=phone SIP/2.0") {
		t.Fatalf("wrong alternate request URI: %s", strings.Split(wire, "\r\n")[0])
	}
	if !strings.Contains(wire, "P-Early-Media: supported") || !strings.Contains(wire, "User-Agent: iOS/18.6.2 iPhone") {
		t.Fatal("alternate mode lost the 2degrees INVITE headers")
	}
	if strings.Contains(wire, "P-Access-Network-Info:") {
		t.Fatalf("2degrees INVITE unexpectedly advertises PANI: %s", wire)
	}
	if _, err := session.DialCallWithURIScheme(ctx, "+64200000000", "sip-user-phone"); err == nil {
		t.Fatal("alternate mode allowed an arbitrary number")
	}
}
