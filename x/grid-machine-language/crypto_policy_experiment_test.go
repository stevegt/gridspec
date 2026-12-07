package gridmachine

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"
	"github.com/promisegrid/gridspec/cas"
)

// Experimental adapter identity describes a selected fixture adapter, not
// a compiled artifact CID or a claim of implementation provenance.
type cryptoFixtureVerifier struct {
	protocol cid.Cid
	verify func(public, transcript, signature []byte) bool
}

type cryptoFixture struct {
	h horizontalFixture
	// Trusted local configuration. No verifier is loaded or selected by
	// an incoming signature or by an untrusted policy.
	adapters map[string]cryptoFixtureVerifier
}

func cryptoFixtureLinks(v Value, start, end int) bool {
	for _, item := range v.List[start:end] {
		if item.Kind != ValueCID || !item.CID.Defined() {
			return false
		}
	}
	return true
}

// The signature covers the complete canonical transcript, including protocol,
// credential and statement identity. The statement itself commits to the
// application, purpose, principal, policy, predecessor and payload.
func (c cryptoFixture) transcript(protocol, credential, statement cid.Cid) ([]byte, error) {
	return encodeValueForProfile(List(Text("promise-signature-transcript/experiment-1"),
		Link(protocol), Link(credential), Link(statement)), c.h.kernel)
}

// authorize evaluates one statement against explicit locally selected policy.
// It never uses the frozen v2 Ed25519 signature helper and never handles a
// private key. Every supplied proof must match a distinct permitted rule.
// A bounded threshold is a fixture policy, not a universal lifecycle rule.
func (c cryptoFixture) authorize(policy, statement cid.Cid, proofs []cid.Cid) (Value, error) {
	fail := func(message string) (Value, error) { return Value{}, fmt.Errorf("%s", message) }
	p, err := c.h.get(policy)
	if err != nil || !horizontalList(p,"crypto-policy/experiment-1",6) ||
		!cryptoFixtureLinks(p,1,4) || p.List[4].Kind != ValueInt ||
		p.List[5].Kind != ValueList || len(p.List[5].List)>4 {
		return fail("invalid selected policy")
	}
	rules := p.List[5].List
	threshold := p.List[4].Int
	if threshold<1 || threshold>int64(len(rules)) || len(proofs)>len(rules) || int64(len(proofs))<threshold {
		return fail("signature threshold not satisfied")
	}
	// Each rule names the protocol, trusted adapter and exact credential.
	allowed := map[string]Value{}
	for _, rule := range rules {
		if rule.Kind!=ValueList || len(rule.List)!=3 || !cryptoFixtureLinks(rule,0,3) {
			return fail("invalid policy rule")
		}
		id := rule.List[2].CID.KeyString()
		if _, exists := allowed[id]; exists {
			return fail("duplicate policy credential")
		}
		allowed[id]=rule
	}
	s,err := c.h.get(statement)
	if err!=nil || !horizontalList(s,"promise-statement/experiment-1",7) ||
		!cryptoFixtureLinks(s,1,5) || !cryptoFixtureLinks(s,6,7) ||
		(s.List[5].Kind!=ValueNull && s.List[5].Kind!=ValueCID) {
		return fail("invalid statement")
	}
	for i:=1;i<=3;i++ {
		if !s.List[i].CID.Equals(p.List[i].CID) {
			return fail("wrong application, purpose or principal")
		}
	}
	if !s.List[4].CID.Equals(policy) {
		return fail("statement does not select pinned policy")
	}
	if _,err := readExact(c.h.ctx,c.h.store,s.List[6].CID); err!=nil {
		return fail("missing statement payload")
	}
	seen := map[string]bool{}
	for _, proof := range proofs {
		v,err := c.h.get(proof)
		if err!=nil || !horizontalList(v,"crypto-proof/experiment-1",5) ||
			!cryptoFixtureLinks(v,1,4) || v.List[4].Kind!=ValueBytes ||
			len(v.List[4].Bytes)>256 || !v.List[3].CID.Equals(statement) {
			return fail("invalid signature descriptor")
		}
		protocol,credential := v.List[1].CID,v.List[2].CID
		id := credential.KeyString()
		rule,ok := allowed[id]
		if !ok || seen[id] || !protocol.Equals(rule.List[0].CID) {
			return fail("unapproved or duplicate protocol/credential")
		}
		adapter,ok := c.adapters[rule.List[1].CID.KeyString()]
		if !ok || adapter.verify==nil || !adapter.protocol.Equals(protocol) {
			return fail("trusted verification implementation unavailable")
		}
		cred,err := c.h.get(credential)
		if err!=nil || !horizontalList(cred,"crypto-credential/experiment-1",4) ||
			!cryptoFixtureLinks(cred,1,3) || cred.List[3].Kind!=ValueBytes ||
			len(cred.List[3].Bytes)>256 || !cred.List[1].CID.Equals(p.List[3].CID) ||
			!cred.List[2].CID.Equals(protocol) {
			return fail("credential scope or principal mismatch")
		}
		transcript,err := c.transcript(protocol,credential,statement)
		if err!=nil || !adapter.verify(cred.List[3].Bytes,transcript,v.List[4].Bytes) {
			return fail("signature verification failed")
		}
		seen[id]=true
	}
	return s,nil
}

// A local test-only head models the acceptance boundary. The policy is
// supplied by trusted configuration, not taken from the candidate. The
// accepted statement identity, not random signature bytes, is the replay key.
// This is not a disk journal or a concurrent compare-and-swap implementation.
func (c cryptoFixture) accept(policy, head, statement cid.Cid, proofs []cid.Cid) (cid.Cid,error) {
	s,err := c.authorize(policy,statement,proofs)
	if err!=nil { return head,err }
	if head.Equals(statement) { return head,nil }
	if !s.List[5].CID.Equals(head) { return head,fmt.Errorf("stale predecessor") }
	return statement,nil
}

func TestApplicationSelectedCryptoPolicy(t *testing.T) {
	ctx := context.Background()
	store := cas.NewMemory()
	builtins,err := BootstrapV1(ctx,store)
	if err!=nil { t.Fatal(err) }
	h := horizontalFixture{ctx,store,builtins.Protocols}
	raw := func(s string) cid.Cid { return putRawBlock(t,ctx,store,[]byte(s)) }
	put := func(v Value) cid.Cid {
		t.Helper()
		id,err := h.put(v)
		if err!=nil { t.Fatal(err) }
		return id
	}
	// Protocol descriptors identify distinct exact transcript and key/signature
	// formats. These are experiment labels, not standardized wire protocols.
	edProtocol := raw("crypto/experiment-1: RFC8032 pure Ed25519; raw 32-byte public key; raw 64-byte signature; canonical v1 promise-signature-transcript/experiment-1")
	ecProtocol := raw("crypto/experiment-1: ECDSA P-256 SHA-256; SEC1 uncompressed 65-byte public key; strict ASN.1 DER signature as accepted by Go VerifyASN1; canonical v1 promise-signature-transcript/experiment-1")
	edImpl := raw("trusted-fixture-adapter/experiment-1: Go standard library Ed25519")
	ecImpl := raw("trusted-fixture-adapter/experiment-1: Go standard library ECDSA P-256 SHA-256")
	c := cryptoFixture{h,map[string]cryptoFixtureVerifier{
		edImpl.KeyString(): {edProtocol,func(pub,msg,sig []byte) bool {
			return len(pub)==ed25519.PublicKeySize && len(sig)==ed25519.SignatureSize &&
				ed25519.Verify(ed25519.PublicKey(pub),msg,sig)
		}},
		ecImpl.KeyString(): {ecProtocol,func(pub,msg,sig []byte) bool {
			if len(pub)!=65 || pub[0]!=4 { return false }
			x,y := elliptic.Unmarshal(elliptic.P256(),pub)
			if x==nil || y==nil { return false }
			digest := sha256.Sum256(msg)
			return ecdsa.VerifyASN1(&ecdsa.PublicKey{Curve:elliptic.P256(),X:x,Y:y},digest[:],sig)
		}},
	}}
	principal := raw("fixture-principal: stable organization")
	otherPrincipal := raw("fixture-principal: unrelated organization")
	appA,appB := raw("fixture-application/A"),raw("fixture-application/B")
	purpose,otherPurpose := raw("fixture-purpose/accept"),raw("fixture-purpose/sign-invoice")
	payload,otherPayload := raw("fixture-payload/first"),raw("fixture-payload/second")
	type signer struct {
		protocol,credential cid.Cid
		sign func([]byte)([]byte,error)
	}
	newEd := func(owner cid.Cid) signer {
		t.Helper()
		pub,priv,err := ed25519.GenerateKey(rand.Reader)
		if err!=nil { t.Fatal(err) }
		id := put(List(Text("crypto-credential/experiment-1"),Link(owner),Link(edProtocol),Bytes(pub)))
		return signer{edProtocol,id,func(msg []byte)([]byte,error){ return ed25519.Sign(priv,msg),nil }}
	}
	newEC := func(owner cid.Cid) signer {
		t.Helper()
		priv,err := ecdsa.GenerateKey(elliptic.P256(),rand.Reader)
		if err!=nil { t.Fatal(err) }
		pub := elliptic.Marshal(elliptic.P256(),priv.X,priv.Y)
		id := put(List(Text("crypto-credential/experiment-1"),Link(owner),Link(ecProtocol),Bytes(pub)))
		return signer{ecProtocol,id,func(msg []byte)([]byte,error){
			digest:=sha256.Sum256(msg)
			return ecdsa.SignASN1(rand.Reader,priv,digest[:])
		}}
	}
	ed,ec,rotated,outsider := newEd(principal),newEC(principal),newEC(principal),newEd(otherPrincipal)
	rule := func(s signer, impl cid.Cid) Value { return List(Link(s.protocol),Link(impl),Link(s.credential)) }
	policy := func(app, use cid.Cid, threshold int64, rules ...Value) cid.Cid {
		return put(List(Text("crypto-policy/experiment-1"),Link(app),Link(use),Link(principal),Int(threshold),List(rules...)))
	}
	pa := policy(appA,purpose,1,rule(ed,edImpl))
	pb := policy(appB,purpose,1,rule(ec,ecImpl))
	both := policy(appA,purpose,2,rule(ed,edImpl),rule(ec,ecImpl))
	either := policy(appA,purpose,1,rule(ed,edImpl),rule(ec,ecImpl))
	nextPolicy := policy(appA,purpose,1,rule(rotated,ecImpl))
	statement := func(app,use,selected,previous,data cid.Cid) cid.Cid {
		prev := Null()
		if previous.Defined() { prev=Link(previous) }
		return put(List(Text("promise-statement/experiment-1"),Link(app),Link(use),Link(principal),Link(selected),prev,Link(data)))
	}
	proof := func(s signer, obj cid.Cid) cid.Cid {
		t.Helper()
		transcript,err := c.transcript(s.protocol,s.credential,obj)
		if err!=nil { t.Fatal(err) }
		sig,err := s.sign(transcript)
		if err!=nil { t.Fatal(err) }
		return put(List(Text("crypto-proof/experiment-1"),Link(s.protocol),Link(s.credential),Link(obj),Bytes(sig)))
	}
	accept := func(p,head,obj cid.Cid, good bool, proofs ...cid.Cid) cid.Cid {
		t.Helper()
		next,err := c.accept(p,head,obj,proofs)
		if (err==nil)!=good { t.Fatalf("acceptance success=%t want=%t: %v",err==nil,good,err) }
		if good && !next.Equals(obj) { t.Fatal("wrong accepted statement") }
		if !good && !next.Equals(head) { t.Fatal("rejected evidence advanced head") }
		return next
	}
	a,b := statement(appA,purpose,pa,cid.Undef,payload),statement(appB,purpose,pb,cid.Undef,payload)
	sa,sb := proof(ed,a),proof(ec,b)
	ha,hb := accept(pa,cid.Undef,a,true,sa),accept(pb,cid.Undef,b,true,sb)
	accept(pa,ha,a,true,sa)
	accept(pb,hb,b,true,proof(ec,b)) // new randomized signature, same statement
	accept(pa,ha,a,false,proof(ec,a))
	accept(pb,hb,b,false,proof(ed,b))
	accept(pa,ha,b,false,sb)
	accept(pa,ha,a,false,proof(outsider,a))
	accept(pa,ha,a,false,proof(rotated,a))
	wrongPurpose := statement(appA,otherPurpose,pa,ha,otherPayload)
	accept(pa,ha,wrongPurpose,false,proof(ed,wrongPurpose))
	wrongApp := statement(appB,purpose,pa,ha,otherPayload)
	accept(pa,ha,wrongApp,false,proof(ed,wrongApp))
	newStatement := statement(appA,purpose,pa,ha,otherPayload)
	accept(pa,ha,newStatement,false,sa)
	v,err := h.get(sa)
	if err!=nil { t.Fatal(err) }
	sig := append([]byte(nil),v.List[4].Bytes...)
	sig[0]^=1
	tampered := put(List(Text("crypto-proof/experiment-1"),Link(edProtocol),Link(ed.credential),Link(a),Bytes(sig)))
	accept(pa,ha,a,false,tampered)
	unknown := raw("unsupported signature protocol")
	substitution := put(List(Text("crypto-proof/experiment-1"),Link(unknown),Link(ed.credential),Link(a),v.List[4]))
	accept(pa,ha,a,false,substitution)
	// Even a locally pinned but inconsistent adapter selection fails closed.
	wrongImpl := policy(appA,purpose,1,rule(ed,ecImpl))
	w := statement(appA,purpose,wrongImpl,ha,otherPayload)
	accept(wrongImpl,ha,w,false,proof(ed,w))
	missingImpl := policy(appA,purpose,1,rule(ed,raw("unknown verifier adapter")))
	m := statement(appA,purpose,missingImpl,ha,otherPayload)
	accept(missingImpl,ha,m,false,proof(ed,m))
	wrongOwner := policy(appA,purpose,1,rule(outsider,edImpl))
	o := statement(appA,purpose,wrongOwner,ha,otherPayload)
	accept(wrongOwner,ha,o,false,proof(outsider,o))

	joint := statement(appA,purpose,both,ha,otherPayload)
	je,jc := proof(ed,joint),proof(ec,joint)
	accept(both,ha,joint,false,je)
	accept(both,ha,joint,false,je,je)
	accept(both,ha,joint,true,je,jc)
	accept(both,ha,joint,true,jc,je)
	weak := statement(appA,purpose,either,ha,otherPayload)
	we,wc := proof(ed,weak),proof(ec,weak)
	accept(either,ha,weak,true,we)
	accept(either,ha,weak,true,wc)
	accept(both,ha,weak,false,we,wc) // downgrade through substituted policy
	accept(both,ha,joint,false,we,wc) // signatures for another statement

	// Rotation is a statement accepted under the OLD policy, explicitly
	// naming the next policy. The trusted test operator elects to install
	// that exact root; this does not implement automatic credential enrollment.
	rotation := statement(appA,purpose,pa,ha,nextPolicy)
	accept(pa,ha,rotation,false,proof(rotated,rotation))
	rotationHead := accept(pa,ha,rotation,true,proof(ed,rotation))
	after := statement(appA,purpose,nextPolicy,rotationHead,otherPayload)
	accept(nextPolicy,rotationHead,after,false,proof(ed,after))
	accept(nextPolicy,rotationHead,after,false,proof(ec,after))
	final := accept(nextPolicy,rotationHead,after,true,proof(rotated,after))
	accept(nextPolicy,final,after,true,proof(rotated,after))
	stale := statement(appA,purpose,nextPolicy,rotationHead,payload)
	accept(nextPolicy,final,stale,false,proof(rotated,stale))
	// Historical policy remains independently replayable, not reinterpreted
	// through the current credential selection.
	accept(pa,cid.Undef,a,true,sa)
	accept(nextPolicy,cid.Undef,a,false,sa)
	t.Logf("distinct signature protocols: %s and %s",edProtocol,ecProtocol)
	t.Logf("application policies: %s, %s; rotated policy: %s",pa,pb,nextPolicy)
}
