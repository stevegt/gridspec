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

// A bounded procurement trace oracle, not a host opcode switch for a
// production micro-ISA. The rules below are one application's policy.
// Each observer owns its selected view; the trace is not a global ledger.
type lifecycleFixture struct {
	crypto cryptoFixture
	policies map[string]cid.Cid
	buyer, inspector, clock cid.Cid
}

type lifecycleEvent struct {
	id, actor, proof cid.Cid
	kind string
	refs []cid.Cid
	data Value
}

func (l lifecycleFixture) decode(id, proof cid.Cid) (lifecycleEvent,error) {
	s,err := l.crypto.h.get(id)
	if err!=nil || !horizontalList(s,"promise-statement/experiment-1",7) || !cryptoFixtureLinks(s,1,5) {
		return lifecycleEvent{},fmt.Errorf("invalid lifecycle statement")
	}
	actor := s.List[3].CID
	policy,ok := l.policies[actor.KeyString()]
	if !ok {
		return lifecycleEvent{},fmt.Errorf("unknown principal")
	}
	s,err=l.crypto.authorize(policy,id,[]cid.Cid{proof})
	if err!=nil { return lifecycleEvent{},err }
	v,err:=l.crypto.h.get(s.List[6].CID)
	if err!=nil || !horizontalList(v,"procurement-event/experiment-1",4) ||
		v.List[1].Kind!=ValueText || v.List[2].Kind!=ValueList || len(v.List[2].List)>4 {
		return lifecycleEvent{},fmt.Errorf("invalid lifecycle event")
	}
	e:=lifecycleEvent{id:id,actor:actor,proof:proof,kind:v.List[1].Text,data:v.List[3]}
	for _,r:=range v.List[2].List {
		if r.Kind!=ValueCID || !r.CID.Defined() { return lifecycleEvent{},fmt.Errorf("invalid causal reference") }
		e.refs=append(e.refs,r.CID)
	}
	return e,nil
}

func lifecycleLast(view []lifecycleEvent,actor cid.Cid) cid.Cid {
	for i:=len(view)-1;i>=0;i-- {
		if view[i].actor.Equals(actor) { return view[i].id }
	}
	return cid.Undef
}

// Propose a new local view. The input view has already been validated by
// this observer. Invalid or duplicate input cannot mutate it. This is not
// durable head installation, a wire format, or a general graph executor.
func (l lifecycleFixture) apply(view []lifecycleEvent,id,proof cid.Cid) ([]lifecycleEvent,error) {
	fail:=func(s string)([]lifecycleEvent,error){return view,fmt.Errorf("%s",s)}
	e,err:=l.decode(id,proof)
	if err!=nil {return view,err}
	known:=map[string]lifecycleEvent{}
	for _,v:=range view {
		if v.id.Equals(id) { return view,nil }
		known[v.id.KeyString()]=v
	}
	if len(view)>=64 {return fail("trace budget exhausted")}
	s,err:=l.crypto.h.get(id)
	if err!=nil || !s.List[5].CID.Equals(lifecycleLast(view,e.actor)) {
		return fail("wrong actor predecessor")
	}
	match:=func(kinds ...string) bool {
		if len(e.refs)!=len(kinds) {return false}
		for i,k:=range kinds {
			r,ok:=known[e.refs[i].KeyString()]
			if !ok || r.kind!=k {return false}
		}
		return true
	}
	ref:=func(i int) lifecycleEvent{return known[e.refs[i].KeyString()]}
	parent:=func(v lifecycleEvent,i int) lifecycleEvent{return known[v.refs[i].KeyString()]}
	isBuyer:=e.actor.Equals(l.buyer)
	isProvider:=!isBuyer && !e.actor.Equals(l.inspector) && !e.actor.Equals(l.clock)
	isText:=func(values ...string) bool {
		if e.data.Kind!=ValueText {return false}
		for _,v:=range values {if e.data.Text==v {return true}}
		return false
	}
	// All references below name prior locally validated statements. A
	// signature authenticates the claim; policy determines reliance.
	switch e.kind {
	case "solicit":
		if !isBuyer || !match() || e.data.Kind!=ValueCID {return fail("invalid solicitation")}
	case "promise":
		if !isProvider || !match("solicit") || e.data.Kind!=ValueList ||
			len(e.data.List)!=2 || e.data.List[0].Kind!=ValueCID ||
			!e.data.List[0].CID.Equals(ref(0).data.CID) ||
			e.data.List[1].Kind!=ValueInt || e.data.List[1].Int<=0 {
			return fail("invalid promise terms")
		}
	case "offer":
		if !match("promise") || !e.actor.Equals(ref(0).actor) || e.data.Kind!=ValueNull {
			return fail("offer does not belong to promisor")
		}
	case "select":
		if !isBuyer || !match("solicit","offer") ||
			!parent(ref(1),0).refs[0].Equals(ref(0).id) || e.data.Kind!=ValueNull {
			return fail("offer is unrelated to solicitation")
		}
	case "rely":
		if !isBuyer || !match("select") || e.data.Kind!=ValueNull {return fail("invalid local reliance")}
	case "grant":
		if !match("rely") || e.data.Kind!=ValueInt || e.data.Int<=0 {return fail("invalid capability")}
		selection:=parent(ref(0),0)
		offer:=parent(selection,1)
		promise:=parent(offer,0)
		if !e.actor.Equals(promise.actor) || e.data.Int>promise.data.List[1].Int {
			return fail("wrong grant authority or scope")
		}
	case "clock":
		if !e.actor.Equals(l.clock) || !match() || e.data.Kind!=ValueInt || e.data.Int<0 {
			return fail("invalid time evidence")
		}
		for _,v:=range view {if v.kind=="clock" && v.data.Int>e.data.Int {return fail("time evidence went backward")}}
	case "invoke":
		if !isBuyer || !match("rely","grant","clock") || !ref(1).refs[0].Equals(ref(0).id) ||
			e.data.Kind!=ValueCID || ref(2).data.Int>=ref(1).data.Int {
			return fail("missing, unrelated or expired invocation authorization")
		}
		for _,v:=range view {
			if v.kind=="clock" && v.data.Int>ref(2).data.Int {return fail("stale time evidence")}
			if v.kind=="invoke" && v.actor.Equals(e.actor) && v.data.CID.Equals(e.data.CID) {
				return fail("invocation identity already used")
			}
		}
	case "attempt":
		if !(match("invoke") || match("invoke","reconcile")) || e.data.Kind!=ValueCID ||
			!e.actor.Equals(parent(ref(0),1).actor) {
			return fail("attempt not authorized by selected provider")
		}
		var latest cid.Cid
		for _,v:=range view {
			if v.kind=="attempt" && v.refs[0].Equals(ref(0).id) {
				latest=v.id
				if v.data.CID.Equals(e.data.CID) {return fail("attempt identity already used")}
			}
		}
		if latest.Defined() {
			if len(e.refs)!=2 || !ref(1).refs[0].Equals(latest) ||
				!ref(1).actor.Equals(e.actor) {return fail("new attempt requires reconciliation of preceding attempt")}
		} else if len(e.refs)!=1 {return fail("first attempt cannot cite reconciliation")}
	case "observe":
		if !match("attempt") || (!e.actor.Equals(ref(0).actor) && !e.actor.Equals(l.inspector)) ||
			!isText("success","failure","unknown","no-effect") {return fail("invalid observation")}
	case "assess":
		if !match("invoke","observe") || !parent(ref(1),0).refs[0].Equals(ref(0).id) ||
			(!isBuyer && !e.actor.Equals(parent(ref(0),1).actor) && !e.actor.Equals(l.inspector)) ||
			!isText("kept","broken","unknown","disputed") {return fail("invalid local assessment")}
	case "reconcile":
		if !match("attempt","assess","observe") || !e.actor.Equals(ref(0).actor) ||
			!e.actor.Equals(ref(1).actor) || !ref(1).refs[0].Equals(ref(0).refs[0]) ||
			!parent(ref(1),1).refs[0].Equals(ref(0).id) || ref(1).data.Text!="unknown" ||
			!ref(2).refs[0].Equals(ref(0).id) || !e.actor.Equals(ref(2).actor) ||
			ref(2).data.Text!="no-effect" || e.data.Kind!=ValueNull {
			return fail("uncertain effect requires explicit no-effect reconciliation")
		}
	case "retire","settle":
		// These are independently chosen local outcomes. Neither implies
		// the other and neither modifies the provider's original promise.
		if !isBuyer || !match("assess") || !ref(0).actor.Equals(e.actor) ||
			ref(0).data.Text!="kept" || e.data.Kind!=ValueNull {
			return fail("local kept assessment required")
		}
		for _,v:=range view {
			if v.kind==e.kind && v.actor.Equals(e.actor) && v.refs[0].Equals(ref(0).id) {
				return fail("local decision already recorded")
			}
		}
	default:
		return fail("unsupported procurement event")
	}
	next:=append([]lifecycleEvent(nil),view...)
	return append(next,e),nil
}

func TestPromiseLifecycleTrace(t *testing.T) {
	ctx:=context.Background()
	store:=cas.NewMemory()
	kernel,err:=BootstrapV1(ctx,store)
	if err!=nil {t.Fatal(err)}
	h:=horizontalFixture{ctx,store,kernel.Protocols}
	put:=func(v Value) cid.Cid {
		t.Helper()
		id,err:=h.put(v)
		if err!=nil {t.Fatal(err)}
		return id
	}
	raw:=func(s string) cid.Cid {return putRawBlock(t,ctx,store,[]byte(s))}
	// Reuse the exact qualified experiment protocol descriptions. The
	// generic verifier does not know which algorithm any principal uses.
	edProtocol:=raw("crypto/experiment-1: RFC8032 pure Ed25519; raw 32-byte public key; raw 64-byte signature; canonical v1 promise-signature-transcript/experiment-1")
	ecProtocol:=raw("crypto/experiment-1: ECDSA P-256 SHA-256; SEC1 uncompressed 65-byte public key; strict ASN.1 DER signature as accepted by Go VerifyASN1; canonical v1 promise-signature-transcript/experiment-1")
	edImpl:=raw("trusted-fixture-adapter/experiment-1: Go standard library Ed25519")
	ecImpl:=raw("trusted-fixture-adapter/experiment-1: Go standard library ECDSA P-256 SHA-256")
	c:=cryptoFixture{h,map[string]cryptoFixtureVerifier{
		edImpl.KeyString(): {edProtocol,func(pub,msg,sig []byte)bool{
			return len(pub)==ed25519.PublicKeySize && len(sig)==ed25519.SignatureSize && ed25519.Verify(ed25519.PublicKey(pub),msg,sig)
		}},
		ecImpl.KeyString(): {ecProtocol,func(pub,msg,sig []byte)bool{
			if len(pub)!=65 || pub[0]!=4{return false}
			x,y:=elliptic.Unmarshal(elliptic.P256(),pub)
			if x==nil || y==nil{return false}
			digest:=sha256.Sum256(msg)
			return ecdsa.VerifyASN1(&ecdsa.PublicKey{Curve:elliptic.P256(),X:x,Y:y},digest[:],sig)
		}},
	}}
	app,purpose:=raw("procurement lifecycle fixture"),raw("procurement claim")
	type agent struct {
		id,policy,protocol,credential cid.Cid
		sign func([]byte)([]byte,error)
	}
	newAgent:=func(name string,ec bool)agent{
		t.Helper()
		a:=agent{id:raw("principal/"+name)}
		var pub []byte
		impl:=edImpl
		a.protocol=edProtocol
		if ec {
			private,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader)
			if err!=nil{t.Fatal(err)}
			pub=elliptic.Marshal(elliptic.P256(),private.X,private.Y)
			a.protocol,impl=ecProtocol,ecImpl
			a.sign=func(msg []byte)([]byte,error){d:=sha256.Sum256(msg);return ecdsa.SignASN1(rand.Reader,private,d[:])}
		} else {
			public,private,err:=ed25519.GenerateKey(rand.Reader)
			if err!=nil{t.Fatal(err)}
			pub=public
			a.sign=func(msg []byte)([]byte,error){return ed25519.Sign(private,msg),nil}
		}
		a.credential=put(List(Text("crypto-credential/experiment-1"),Link(a.id),Link(a.protocol),Bytes(pub)))
		a.policy=put(List(Text("crypto-policy/experiment-1"),Link(app),Link(purpose),Link(a.id),Int(1),
			List(List(Link(a.protocol),Link(impl),Link(a.credential)))))
		return a
	}
	buyer,a,b,inspector,clock:=newAgent("manufacturer",false),newAgent("connector supplier A",true),
		newAgent("connector supplier B",false),newAgent("receiving inspector",true),newAgent("clock",false)
	l:=lifecycleFixture{crypto:c,policies:map[string]cid.Cid{},buyer:buyer.id,inspector:inspector.id,clock:clock.id}
	for _,v:=range []agent{buyer,a,b,inspector,clock}{l.policies[v.id.KeyString()]=v.policy}
	var view []lifecycleEvent
	makeEvent:=func(actor agent,kind string,data Value,refs ...cid.Cid)(cid.Cid,cid.Cid){
		t.Helper()
		links:=make([]Value,len(refs))
		for i,r:=range refs{links[i]=Link(r)}
		payload:=put(List(Text("procurement-event/experiment-1"),Text(kind),List(links...),data))
		previous:=Null()
		if last:=lifecycleLast(view,actor.id);last.Defined(){previous=Link(last)}
		id:=put(List(Text("promise-statement/experiment-1"),Link(app),Link(purpose),Link(actor.id),Link(actor.policy),previous,Link(payload)))
		msg,err:=c.transcript(actor.protocol,actor.credential,id)
		if err!=nil{t.Fatal(err)}
		sig,err:=actor.sign(msg)
		if err!=nil{t.Fatal(err)}
		proof:=put(List(Text("crypto-proof/experiment-1"),Link(actor.protocol),Link(actor.credential),Link(id),Bytes(sig)))
		return id,proof
	}
	step:=func(actor agent,good bool,kind string,data Value,refs ...cid.Cid)cid.Cid{
		t.Helper()
		id,proof:=makeEvent(actor,kind,data,refs...)
		before:=len(view)
		next,err:=l.apply(view,id,proof)
		if (err==nil)!=good{t.Fatalf("%s success=%t expected=%t: %v",kind,err==nil,good,err)}
		if good && len(next)!=before+1{t.Fatalf("%s did not append one event",kind)}
		if !good && len(next)!=before{t.Fatal("invalid event changed selected view")}
		view=next
		return id
	}
	behavior:=raw("supply upstream BNC connectors; synthetic fixture")
	solicit:=step(buyer,true,"solicit",Link(behavior))
	pa:=step(a,true,"promise",List(Link(behavior),Int(100)),solicit)
	pb:=step(b,true,"promise",List(Link(behavior),Int(120)),solicit)
	oa:=step(a,true,"offer",Null(),pa)
	ob:=step(b,true,"offer",Null(),pb)
	step(b,false,"offer",Null(),pa)
	_ = ob // second offer remains unselected
	unrelated:=step(buyer,true,"solicit",Link(raw("bulk cable, unrelated solicitation")))
	step(buyer,false,"select",Null(),unrelated,oa)
	selectA:=step(buyer,true,"select",Null(),solicit,oa)
	rely:=step(buyer,true,"rely",Null(),selectA)
	step(b,false,"grant",Int(90),rely)
	step(a,false,"grant",Int(101),rely)
	grant:=step(a,true,"grant",Int(90),rely)
	time1:=step(clock,true,"clock",Int(10))
	step(buyer,false,"clock",Int(10))
	inv:=step(buyer,true,"invoke",Link(raw("purchase-order-1")),rely,grant,time1)
	step(buyer,false,"invoke",Link(raw("purchase-order-1")),rely,grant,time1)
	step(b,false,"attempt",Link(raw("wrong-provider-attempt")),inv)
	attempt:=step(a,true,"attempt",Link(raw("attempt-1")),inv)
	unknown:=step(a,true,"observe",Text("unknown"),attempt)
	assessment:=step(a,true,"assess",Text("unknown"),inv,unknown)
	step(a,false,"attempt",Link(raw("attempt-2")),inv)
	step(a,false,"reconcile",Null(),attempt,assessment,unknown)
	noEffect:=step(a,true,"observe",Text("no-effect"),attempt)
	reconciliation:=step(a,true,"reconcile",Null(),attempt,assessment,noEffect)
	attempt2:=step(a,true,"attempt",Link(raw("attempt-2")),inv,reconciliation)
	step(a,false,"attempt",Link(raw("attempt-3")),inv,reconciliation)
	step(b,false,"observe",Text("success"),attempt2)
	claim:=step(a,true,"observe",Text("success"),attempt2)
	// Provider and customer may disagree on the same signed claim.
	providerKept:=step(a,true,"assess",Text("kept"),inv,claim)
	buyerDisputed:=step(buyer,true,"assess",Text("disputed"),inv,claim)
	step(buyer,false,"retire",Null(),providerKept)
	step(buyer,false,"retire",Null(),buyerDisputed)
	received:=step(inspector,true,"observe",Text("success"),attempt2)
	kept:=step(buyer,true,"assess",Text("kept"),inv,received)
	retire:=step(buyer,true,"retire",Null(),kept)
	beforeSettlement:=len(view)
	// Exact replay of a previously accepted event is idempotent even
	// though its predecessor is no longer the selected actor head.
	last:=view[len(view)-1]
	if !last.id.Equals(retire){t.Fatal("wrong last event")}
	dup,err:=l.apply(view,last.id,last.proof)
	if err!=nil || len(dup)!=beforeSettlement{t.Fatal("exact replay was not idempotent")}
	step(buyer,true,"settle",Null(),kept)
	// The same standing promise can be invoked again, but not by
	// accidentally redelivering the original invocation identity.
	inv2:=step(buyer,true,"invoke",Link(raw("purchase-order-2")),rely,grant,time1)
	if inv2.Equals(inv){t.Fatal("independent invocation reused statement identity")}
	time2:=step(clock,true,"clock",Int(90))
	step(clock,false,"clock",Int(89))
	step(buyer,false,"invoke",Link(raw("purchase-order-3")),rely,grant,time2)
	step(buyer,false,"invoke",Link(raw("purchase-order-3")),rely,grant,time1)
	// The input is a selected observer view, not shared mutable state.
	// Verify that an invalid proof cannot advance the view.
	id,proof:=makeEvent(buyer,"solicit",Link(behavior))
	_,err=l.apply(view,id,last.proof)
	if err==nil{t.Fatal("accepted signature for a different statement")}
	next,err:=l.apply(view,id,proof)
	if err!=nil || len(next)!=len(view)+1{t.Fatalf("valid statement rejected: %v",err)}
	t.Logf("qualified local procurement trace: %d accepted claims, competing offers, explicit retry authorization, divergent assessments and expiry",len(view))
}
