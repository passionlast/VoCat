package ike

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"net"
	"reflect"
	"testing"
)

func TestSHA512UsesRFC4231HMACVector(t *testing.T) {
	suite := negotiatedSuite{PRFID: prfHMACSHA512, IntegrityID: integrityHMACSHA512_256}
	key := bytes.Repeat([]byte{0x0b}, 20)
	want, _ := hex.DecodeString("87aa7cdea5ef619d4ff0b4241a1d6cb02379f4e2ce4ec2787ad0b30545e17cde" + "daa833b7d6b8a702038b274eaea3f4e4be9d914eeb61f1702e696c203a126854")
	got, err := prf(suite, key, []byte("Hi There"))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("RFC4231 PRF = %x, %v", got, err)
	}
	got, err = integrityMAC(suite, key, []byte("Hi There"))
	if err != nil || !bytes.Equal(got, want[:32]) {
		t.Fatalf("RFC4868 integrity = %x, %v", got, err)
	}
}

func Test2degreesSHA512OfferAndEncryptedIKE(t *testing.T) {
	offer := carrierIKEOffer(dhMODP1024, true, true)
	suite, err := parseIKESuite(offer)
	if err != nil {
		t.Fatal(err)
	}
	if suite.PRFID != 7 || suite.IntegrityID != 14 || suite.EncryptionBits != 256 || suite.DHID != 2 {
		t.Fatalf("suite = %+v", suite)
	}
	keys, err := deriveIKEKeys(suite, bytes.Repeat([]byte{1}, 128), bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{3}, 32), [8]byte{1}, [8]byte{2})
	if err != nil || len(keys.SKd) != 64 || len(keys.SKai) != 64 || len(keys.SKei) != 32 {
		t.Fatalf("keys: %+v, %v", keys, err)
	}
	inner := []payload{{Type: payloadEAP, Body: []byte{1, 2, 3, 4}}}
	packet, err := encryptPayloads(ikeHeader{Exchange: exchangeIKEAuth}, inner, suite, keys.SKei, keys.SKai, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, decoded, err := decryptPayloads(packet, suite, keys.SKei, keys.SKai)
	if err != nil || !reflect.DeepEqual(inner, decoded) {
		t.Fatalf("decoded %+v: %v", decoded, err)
	}
	packet[len(packet)-1] ^= 1
	if _, _, err := decryptPayloads(packet, suite, keys.SKei, keys.SKai); !errors.Is(err, errIntegrityMismatch) {
		t.Fatalf("tampered IKE: %v", err)
	}
	esp, err := parseESPSuite(carrierESPOffer([]byte{1, 2, 3, 4}, true, true))
	if err != nil || esp.IntegrityID != 14 || esp.EncryptionBits != 256 {
		t.Fatalf("ESP %+v, %v", esp, err)
	}
	if !reflect.DeepEqual(carrierIKEOffer(14, false, false), ikeOffer(14, false)) {
		t.Fatal("changed other carrier offer")
	}
}

func TestSHA512ESPAndTamperDetection(t *testing.T) {
	key := bytes.Repeat([]byte{0x33}, 32)
	auth := bytes.Repeat([]byte{0x44}, 64)
	tunnel := mustTestESPTunnel(t, "aes-cbc-256", "hmac-sha2-512-256", key, auth)
	packet := testIPv4UDPPacket(net.IPv4(10, 0, 0, 2), net.IPv4(10, 0, 0, 9), 40123, 50600, []byte("REGISTER"))
	wire, err := tunnel.seal(packet)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha512.New, auth)
	_, _ = mac.Write(wire[:len(wire)-32])
	if !bytes.Equal(mac.Sum(nil)[:32], wire[len(wire)-32:]) {
		t.Fatal("wrong ESP ICV")
	}
	peer := mustTestESPTunnel(t, "aes-cbc-256", "hmac-sha2-512-256", key, auth)
	peer.initiatorSelectors, peer.responderSelectors = peer.responderSelectors, peer.initiatorSelectors
	corrupt := append([]byte(nil), wire...)
	corrupt[len(corrupt)-1] ^= 1
	if _, err := peer.open(corrupt); err == nil {
		t.Fatal("accepted corrupt ESP")
	}
	clear, err := peer.open(wire)
	if err != nil || !bytes.Equal(clear, packet) {
		t.Fatalf("ESP roundtrip: %v", err)
	}
}

func TestApplePCSCFConfigurationAliases(t *testing.T) {
	request := applePCSCFConfigurationRequest()
	if !bytes.HasSuffix(request.Body, []byte{0x40, 0, 0, 0, 0x40, 2, 0, 0}) {
		t.Fatalf("missing Apple attributes: %x", request.Body)
	}
	reply := payload{Type: payloadCP, Body: []byte{configReply, 0, 0, 0, 0x40, 0, 0, 4, 192, 0, 2, 1, 0x40, 2, 0, 16}}
	reply.Body = append(reply.Body, net.ParseIP("2001:db8::1").To16()...)
	configuration, err := parseConfiguration(reply)
	if err != nil || len(configuration.PCSCF) != 2 || !configuration.PCSCF[0].Equal(net.IPv4(192, 0, 2, 1)) || !configuration.PCSCF[1].Equal(net.ParseIP("2001:db8::1")) {
		t.Fatalf("legacy P-CSCF: %+v, %v", configuration, err)
	}
}
