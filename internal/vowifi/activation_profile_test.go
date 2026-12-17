package vowifi

import "testing"

func Test2degreesActivationProfileRequiresHomeNetworkAndIssuer(t *testing.T) {
	identity := SIMIdentity{HomeMCC: "530", HomeMNC: "24", IMSI: "530240000000001", ICCID: "8964240000000000001"}
	profile := ResolveCarrierProfile(identity)
	if profile.ID != "2degrees-nz-53024" || profile.IKEProposal != IKEProposalSHA512 || profile.EPDG != "epdg.ims.2degrees.net.nz" || !profile.IMSEarlyMedia || profile.IMSIPSecEncryption != "aes-cbc" || profile.IMSRegisterOptions.InstanceIDFormat != IMSInstanceIDFormatGSMAIMEI || profile.PANIEnabled == nil || *profile.PANIEnabled {
		t.Fatalf("profile: %+v", profile)
	}
	for _, other := range []SIMIdentity{
		{HomeMCC: "530", HomeMNC: "01", ICCID: identity.ICCID},
		{HomeMCC: "530", HomeMNC: "24", ICCID: "8900000000000000001"},
		{ICCID: identity.ICCID},
	} {
		if got := ResolveCarrierProfile(other); got.ID == profile.ID {
			t.Fatalf("activation profile matched unrelated SIM: %+v", other)
		}
	}
}
