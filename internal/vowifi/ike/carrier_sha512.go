package ike

func carrierIKEOffer(group uint16, legacy, sha512 bool) proposal {
	if !sha512 {
		return ikeOffer(group, legacy)
	}
	return proposal{Number: 1, Protocol: protocolIKE, Transforms: []transform{
		{Type: transformEncryption, ID: encryptionAESCBC, KeyLength: 256},
		{Type: transformPRF, ID: prfHMACSHA512},
		{Type: transformIntegrity, ID: integrityHMACSHA512_256},
		{Type: transformDH, ID: group},
	}}
}
func carrierESPOffer(spi []byte, legacy, sha512 bool) proposal {
	if !sha512 {
		return espOffer(spi, legacy)
	}
	return proposal{Number: 1, Protocol: protocolESP, SPI: append([]byte(nil), spi...), Transforms: []transform{
		{Type: transformEncryption, ID: encryptionAESCBC, KeyLength: 256},
		{Type: transformIntegrity, ID: integrityHMACSHA512_256},
		{Type: transformESN, ID: 0},
	}}
}

// applePCSCFConfigurationRequest preserves all default attributes and adds the
// two legacy P-CSCF assignments in the Apple 2degrees carrier bundle.
func applePCSCFConfigurationRequest() payload {
	request := configurationRequest()
	request.Body = append(request.Body, 0x40, 0x00, 0, 0, 0x40, 0x02, 0, 0)
	return request
}
