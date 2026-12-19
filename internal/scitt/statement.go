package scitt

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/C1-run/selo/internal/receipt"
)

// Selo's SCITT profile constants (RFC 9943). There is no IETF "Agent Record"
// standard to align with as of this release; this profile is documented in
// docs/scitt-profile.md and makes no claim to one.
const (
	Issuer    = "https://selo.c1.run"
	Profile   = "https://selo.c1.run/attestation/v1/scitt"
	MediaType = "application/scitt-statement+cose"

	coseAlgEdDSA         = -8
	coseLabelAlg         = "i:1"
	coseLabelContentType = "i:3"
	coseLabelKID         = "i:4"
	coseLabelCWTClaims   = "i:15"
	coseLabelReceiptHash = "selo.receipt_hash"
	coseLabelProfile     = "selo.profile"

	cwtLabelIss = "i:1"
	cwtLabelSub = "i:2"
)

// VerifiedStatement is the result of verifying a SCITT Signed Statement.
type VerifiedStatement struct {
	ReceiptID   string `json:"receipt_id"`
	Verdict     string `json:"verdict"`
	ReceiptHash string `json:"receipt_hash"`
	Issuer      string `json:"iss"`
	Subject     string `json:"sub"`
	Profile     string `json:"profile"`
}

// BuildStatement wraps a signed Selo receipt in a COSE_Sign1 Signed Statement
// per RFC 9943. The payload is the complete receipt (including its own Ed25519
// signature and content hash); the COSE signature binds those bytes again so a
// SCITT verifier can check the issuer without trusting the receipt's claim.
func BuildStatement(r *receipt.ForgeReceipt, signer receipt.Signer) ([]byte, error) {
	if r == nil || r.ReceiptID == "" {
		return nil, fmt.Errorf("receipt has no id")
	}
	if r.ReceiptHash == "" {
		return nil, fmt.Errorf("receipt has no content hash")
	}
	payload, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encode receipt payload: %w", err)
	}
	pubRaw, err := base64.StdEncoding.DecodeString(signer.PublicKeyB64())
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("signer public key is not a valid Ed25519 key")
	}
	subject := "urn:selo:receipt:" + r.ReceiptID

	var protected bytes.Buffer
	writeMap(&protected, 6)
	writeText(&protected, coseLabelAlg)
	writeInt(&protected, coseAlgEdDSA)
	writeText(&protected, coseLabelContentType)
	writeText(&protected, "application/json")
	writeText(&protected, coseLabelKID)
	writeBytes(&protected, pubRaw)
	writeText(&protected, coseLabelCWTClaims)
	writeMap(&protected, 2)
	writeText(&protected, cwtLabelIss)
	writeText(&protected, Issuer)
	writeText(&protected, cwtLabelSub)
	writeText(&protected, subject)
	writeText(&protected, coseLabelReceiptHash)
	writeText(&protected, r.ReceiptHash)
	writeText(&protected, coseLabelProfile)
	writeText(&protected, Profile)

	var unprotected bytes.Buffer
	writeMap(&unprotected, 0) // MUST be empty before registration (RFC 9943)

	var sigStruct bytes.Buffer
	writeArray(&sigStruct, 4)
	writeText(&sigStruct, "Signature1")
	writeBytes(&sigStruct, protected.Bytes())
	writeBytes(&sigStruct, nil) // external_aad is empty
	writeBytes(&sigStruct, payload)
	sig, err := signer.Sign(sigStruct.Bytes())
	if err != nil {
		return nil, fmt.Errorf("sign SCITT statement: %w", err)
	}
	if len(sig) != ed25519.SignatureSize {
		return nil, fmt.Errorf("signer returned a %d-byte signature, want %d", len(sig), ed25519.SignatureSize)
	}

	var out bytes.Buffer
	writeArray(&out, 4)
	writeBytes(&out, protected.Bytes())
	out.Write(unprotected.Bytes())
	writeBytes(&out, payload)
	writeBytes(&out, sig)
	return out.Bytes(), nil
}

// VerifyStatement verifies the COSE signature, the embedded CWT claims, the
// Selo receipt signature and the receipt hash. It does not claim that a
// transparency service has registered the statement.
func VerifyStatement(data []byte) (*VerifiedStatement, error) {
	top, err := decodeItem(data)
	if err != nil {
		return nil, fmt.Errorf("decode COSE_Sign1: %w", err)
	}
	if top.major != 4 || len(top.items) != 4 {
		return nil, fmt.Errorf("SCITT statement must be a 4-element COSE_Sign1 array")
	}
	protectedItem, payloadItem, sigItem := top.items[0], top.items[2], top.items[3]
	if protectedItem.major != 2 || payloadItem.major != 2 || sigItem.major != 2 {
		return nil, fmt.Errorf("COSE_Sign1 protected/payload/signature must be byte strings")
	}
	unprotected := top.items[1]
	if unprotected.major != 5 || len(unprotected.pairs) != 0 {
		return nil, fmt.Errorf("unprotected header must be empty before registration (RFC 9943)")
	}

	ph, err := decodeItem(protectedItem.bytes)
	if err != nil {
		return nil, fmt.Errorf("decode protected header: %w", err)
	}
	if ph.major != 5 {
		return nil, fmt.Errorf("protected header must be a CBOR map")
	}
	if alg, ok := ph.pairs[coseLabelAlg]; !ok || alg.major != 1 || alg.uint != uint64(-1-coseAlgEdDSA) {
		return nil, fmt.Errorf("alg must be EdDSA (-8)")
	}
	if ct, ok := ph.pairs[coseLabelContentType]; !ok || ct.text != "application/json" {
		return nil, fmt.Errorf("content_type must be application/json")
	}
	kid, ok := ph.pairs[coseLabelKID]
	if !ok || kid.major != 2 || len(kid.bytes) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("kid must be a 32-byte Ed25519 public key")
	}
	claims, ok := ph.pairs[coseLabelCWTClaims]
	if !ok || claims.major != 5 {
		return nil, fmt.Errorf("CWT Claims header (15) is required")
	}
	iss, ok := claims.pairs[cwtLabelIss]
	if !ok || iss.text != Issuer {
		return nil, fmt.Errorf("iss must be %q", Issuer)
	}
	sub, ok := claims.pairs[cwtLabelSub]
	if !ok || sub.major != 3 {
		return nil, fmt.Errorf("sub CWT claim is required")
	}
	claimHash, ok := ph.pairs[coseLabelReceiptHash]
	if !ok || claimHash.major != 3 || claimHash.text == "" {
		return nil, fmt.Errorf("selo.receipt_hash protected claim is required")
	}
	prof, ok := ph.pairs[coseLabelProfile]
	if !ok || prof.text != Profile {
		return nil, fmt.Errorf("selo.profile must be %q", Profile)
	}

	var sigStruct bytes.Buffer
	writeArray(&sigStruct, 4)
	writeText(&sigStruct, "Signature1")
	writeBytes(&sigStruct, protectedItem.bytes)
	writeBytes(&sigStruct, nil)
	writeBytes(&sigStruct, payloadItem.bytes)
	if !ed25519.Verify(ed25519.PublicKey(kid.bytes), sigStruct.Bytes(), sigItem.bytes) {
		return nil, fmt.Errorf("COSE_Sign1 signature invalid")
	}

	var r receipt.ForgeReceipt
	if err := json.Unmarshal(payloadItem.bytes, &r); err != nil {
		return nil, fmt.Errorf("decode receipt payload: %w", err)
	}
	if r.ReceiptHash != claimHash.text {
		return nil, fmt.Errorf("protected receipt hash does not match the payload")
	}
	if sub.text != "urn:selo:receipt:"+r.ReceiptID {
		return nil, fmt.Errorf("sub does not match the receipt id")
	}
	if ok, err := receipt.VerifyReceipt(&r); err != nil || !ok {
		return nil, fmt.Errorf("inner Selo receipt signature invalid: %v", err)
	}

	return &VerifiedStatement{
		ReceiptID:   r.ReceiptID,
		Verdict:     r.Verdict,
		ReceiptHash: r.ReceiptHash,
		Issuer:      iss.text,
		Subject:     sub.text,
		Profile:     Profile,
	}, nil
}
