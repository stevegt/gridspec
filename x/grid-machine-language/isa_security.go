package gridmachine

import (
	"context"
	"crypto/ed25519"
	"fmt"

	"github.com/ipfs/go-cid"

	"github.com/promisegrid/gridspec/gridwire"
)

// DetachedSignature identifies an exact signed CAS object.
type DetachedSignature struct {
	CID    cid.Cid
	Signer cid.Cid
	Object cid.Cid
	Bytes  []byte
}

// CapabilityToken is a signed, run-time authorization promise. The token
// object and its detached signature are separate CAS blocks.
type CapabilityToken struct {
	CID       cid.Cid
	Issuer    cid.Cid
	Subject   cid.Cid
	Class     cid.Cid
	Run       cid.Cid
	Protocol  cid.Cid
	NotBefore int64
	Expires   int64
}

// SignedCapability identifies both halves of one capability token.
type SignedCapability struct {
	Token     CapabilityToken
	Signature cid.Cid
}

// PutAgentPublicKey stores a canonical raw Ed25519 public-key block.
func PutAgentPublicKey(ctx context.Context, store Store, public ed25519.PublicKey) (cid.Cid, error) {
	if store == nil || len(public) != ed25519.PublicKeySize {
		return cid.Undef, fmt.Errorf("store and Ed25519 public key are required")
	}
	data := append([]byte(nil), public...)
	blockCID, err := gridwire.RawCID(data)
	if err != nil {
		return cid.Undef, err
	}
	if err := store.Put(ctx, blockCID, data); err != nil {
		return cid.Undef, err
	}
	return blockCID, nil
}

func loadAgentPublicKey(ctx context.Context, store Store, keyCID cid.Cid) (ed25519.PublicKey, error) {
	if !keyCID.Defined() || keyCID.Prefix().Codec != gridwire.RawCodec {
		return nil, machineError(ErrorUnsupportedObject, keyCID, "agent public key must be a raw block")
	}
	data, err := readExact(ctx, store, keyCID)
	if err != nil {
		return nil, err
	}
	if len(data) != ed25519.PublicKeySize {
		return nil, machineError(ErrorUnsupportedObject, keyCID, "agent public key must contain %d bytes", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(data), nil
}

// SignCASObject signs the complete binary CID of an existing object and
// stores a detached signature block.
func SignCASObject(ctx context.Context, store Store, private ed25519.PrivateKey, object cid.Cid) (DetachedSignature, error) {
	if store == nil || len(private) != ed25519.PrivateKeySize || !object.Defined() {
		return DetachedSignature{}, fmt.Errorf("store, Ed25519 private key, and object are required")
	}
	if _, err := readExact(ctx, store, object); err != nil {
		return DetachedSignature{}, err
	}
	public := private.Public().(ed25519.PublicKey)
	signer, err := PutAgentPublicKey(ctx, store, public)
	if err != nil {
		return DetachedSignature{}, err
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return DetachedSignature{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return DetachedSignature{}, err
	}
	signatureBytes := ed25519.Sign(private, object.Bytes())
	signerBytes, _ := gridwire.EncodeCID(signer)
	objectBytes, _ := gridwire.EncodeCID(object)
	encodedSignature, _ := gridwire.Encode(signatureBytes)
	signatureCID, err := putGrid(ctx, store, protocols.Signature, signerBytes, objectBytes, encodedSignature)
	if err != nil {
		return DetachedSignature{}, err
	}
	return DetachedSignature{CID: signatureCID, Signer: signer, Object: object, Bytes: signatureBytes}, nil
}

// VerifyCASSignature verifies one detached signature and returns its fields.
func VerifyCASSignature(ctx context.Context, store Store, signatureCID cid.Cid) (DetachedSignature, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return DetachedSignature{}, err
	}
	data, err := readExact(ctx, store, signatureCID)
	if err != nil {
		return DetachedSignature{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Signature, 3)
	if err != nil {
		return DetachedSignature{}, machineError(ErrorUnsupportedObject, signatureCID, "%v", err)
	}
	value := DetachedSignature{CID: signatureCID}
	if value.Signer, err = gridwire.DecodeCID(envelope.Slots[0]); err != nil {
		return DetachedSignature{}, err
	}
	if value.Object, err = gridwire.DecodeCID(envelope.Slots[1]); err != nil {
		return DetachedSignature{}, err
	}
	if err := gridwire.Decode(envelope.Slots[2], &value.Bytes); err != nil || len(value.Bytes) != ed25519.SignatureSize {
		return DetachedSignature{}, machineError(ErrorUnsupportedObject, signatureCID, "invalid Ed25519 signature")
	}
	public, err := loadAgentPublicKey(ctx, store, value.Signer)
	if err != nil {
		return DetachedSignature{}, err
	}
	if !ed25519.Verify(public, value.Object.Bytes(), value.Bytes) {
		return DetachedSignature{}, machineError(ErrorUnsupportedObject, signatureCID, "signature verification failed")
	}
	if _, err := readExact(ctx, store, value.Object); err != nil {
		return DetachedSignature{}, err
	}
	return value, nil
}

// IssueCapabilityToken creates and signs one subject-bound capability token.
func IssueCapabilityToken(
	ctx context.Context,
	store Store,
	issuerPrivate ed25519.PrivateKey,
	subject, class, run, protocol cid.Cid,
	notBefore, expires int64,
) (SignedCapability, error) {
	if store == nil || len(issuerPrivate) != ed25519.PrivateKeySize || !subject.Defined() ||
		!class.Defined() || !run.Defined() || !protocol.Defined() || expires <= notBefore {
		return SignedCapability{}, fmt.Errorf("complete bounded capability token is required")
	}
	if _, err := loadAgentPublicKey(ctx, store, subject); err != nil {
		return SignedCapability{}, err
	}
	issuer, err := PutAgentPublicKey(ctx, store, issuerPrivate.Public().(ed25519.PublicKey))
	if err != nil {
		return SignedCapability{}, err
	}
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return SignedCapability{}, err
	}
	if err := materializeISAProtocols(ctx, store, protocols); err != nil {
		return SignedCapability{}, err
	}
	fields := []cid.Cid{issuer, subject, class, run, protocol}
	slots := make([][]byte, 0, 7)
	for _, field := range fields {
		encoded, _ := gridwire.EncodeCID(field)
		slots = append(slots, encoded)
	}
	notBeforeBytes, _ := gridwire.Encode(notBefore)
	expiresBytes, _ := gridwire.Encode(expires)
	slots = append(slots, notBeforeBytes, expiresBytes)
	tokenCID, err := putGrid(ctx, store, protocols.Capability, slots...)
	if err != nil {
		return SignedCapability{}, err
	}
	signature, err := SignCASObject(ctx, store, issuerPrivate, tokenCID)
	if err != nil {
		return SignedCapability{}, err
	}
	return SignedCapability{
		Token: CapabilityToken{
			CID: tokenCID, Issuer: issuer, Subject: subject, Class: class,
			Run: run, Protocol: protocol, NotBefore: notBefore, Expires: expires,
		},
		Signature: signature.CID,
	}, nil
}

func loadCapabilityToken(ctx context.Context, store Store, blockCID cid.Cid) (CapabilityToken, error) {
	protocols, err := ISAProtocolCIDs()
	if err != nil {
		return CapabilityToken{}, err
	}
	data, err := readExact(ctx, store, blockCID)
	if err != nil {
		return CapabilityToken{}, err
	}
	envelope, err := expectEnvelope(data, protocols.Capability, 7)
	if err != nil {
		return CapabilityToken{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
	}
	value := CapabilityToken{CID: blockCID}
	fields := []*cid.Cid{&value.Issuer, &value.Subject, &value.Class, &value.Run, &value.Protocol}
	for index, field := range fields {
		*field, err = gridwire.DecodeCID(envelope.Slots[index])
		if err != nil {
			return CapabilityToken{}, machineError(ErrorUnsupportedObject, blockCID, "%v", err)
		}
	}
	if err := gridwire.Decode(envelope.Slots[5], &value.NotBefore); err != nil {
		return CapabilityToken{}, err
	}
	if err := gridwire.Decode(envelope.Slots[6], &value.Expires); err != nil || value.Expires <= value.NotBefore {
		return CapabilityToken{}, machineError(ErrorUnsupportedObject, blockCID, "invalid capability interval")
	}
	return value, nil
}

// VerifyCapabilityToken checks signature, subject, class, run, protocol, and
// the caller-supplied deterministic clock value.
func VerifyCapabilityToken(
	ctx context.Context,
	store Store,
	signatureCID, subject, class, run, protocol cid.Cid,
	clock int64,
) (CapabilityToken, error) {
	signature, err := VerifyCASSignature(ctx, store, signatureCID)
	if err != nil {
		return CapabilityToken{}, err
	}
	token, err := loadCapabilityToken(ctx, store, signature.Object)
	if err != nil {
		return CapabilityToken{}, err
	}
	if !signature.Signer.Equals(token.Issuer) || !token.Subject.Equals(subject) ||
		!token.Class.Equals(class) || !token.Run.Equals(run) || !token.Protocol.Equals(protocol) {
		return CapabilityToken{}, machineError(ErrorInvalidObservation, signatureCID, "capability token scope mismatch")
	}
	if clock < token.NotBefore || clock >= token.Expires {
		return CapabilityToken{}, machineError(ErrorInvalidObservation, signatureCID, "capability token is not valid at this clock value")
	}
	return token, nil
}
