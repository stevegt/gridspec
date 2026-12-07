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

// A bounded, test-only DAG sequencer. The graph and selected prior
// frontier are trusted local inputs. Ingress proves each new statement
// under the node's selected crypto policy. No application event-kind
// switch, signing, network IO or head installation is in the reducer.
type causalGraphFixture struct {
	crypto cryptoFixture
}

type causalGraphNode struct {
	id, predicate, action, policy cid.Cid
	deps []int
}

type causalGraphSlot struct {
	intent, result cid.Cid
	value Value
}

func (g causalGraphFixture) graph(id cid.Cid) ([]causalGraphNode,error) {
	v,err:=g.crypto.h.get(id)
	if err!=nil || !horizontalList(v,"causal-graph/experiment-1",3) ||
		!cryptoFixtureLinks(v,1,2) || v.List[2].Kind!=ValueList ||
		len(v.List[2].List)==0 || len(v.List[2].List)>32 {
		return nil,fmt.Errorf("invalid graph")
	}
	nodes:=make([]causalGraphNode,0,len(v.List[2].List))
	index:=map[string]int{}
	for _,link:=range v.List[2].List {
		if link.Kind!=ValueCID || !link.CID.Defined(){return nil,fmt.Errorf("invalid node identity")}
		if _,ok:=index[link.CID.KeyString()];ok{return nil,fmt.Errorf("duplicate node")}
		n,err:=g.crypto.h.get(link.CID)
		if err!=nil || !horizontalList(n,"causal-node/experiment-1",6) ||
			n.List[1].Kind!=ValueText || !cryptoFixtureLinks(n,2,5) ||
			n.List[5].Kind!=ValueList || len(n.List[5].List)>32 {
			return nil,fmt.Errorf("invalid continuation definition")
		}
		node:=causalGraphNode{id:link.CID,predicate:n.List[2].CID,action:n.List[3].CID,policy:n.List[4].CID}
		seen:=map[int]bool{}
		for _,dep:=range n.List[5].List {
			j,ok:=index[dep.CID.KeyString()]
			if dep.Kind!=ValueCID || !ok || seen[j] {
				return nil,fmt.Errorf("dependency must name an earlier distinct node")
			}
			seen[j]=true
			node.deps=append(node.deps,j)
		}
		index[link.CID.KeyString()]=len(nodes)
		nodes=append(nodes,node)
	}
	return nodes,nil
}

func causalOptional(id cid.Cid) Value {
	if !id.Defined(){return Null()}
	return Link(id)
}

func causalOptionalValid(v Value) bool {
	return v.Kind==ValueNull || (v.Kind==ValueCID && v.CID.Defined())
}

func (g causalGraphFixture) result(statement,intent cid.Cid) (Value,error) {
	s,err:=g.crypto.h.get(statement)
	if err!=nil || !horizontalList(s,"promise-statement/experiment-1",7) || !cryptoFixtureLinks(s,6,7) {
		return Value{},fmt.Errorf("invalid completion statement")
	}
	payload,err:=g.crypto.h.get(s.List[6].CID)
	if err!=nil || !horizontalList(payload,"causal-result/experiment-1",3) ||
		!cryptoFixtureLinks(payload,1,2) || !payload.List[1].CID.Equals(intent) {
		return Value{},fmt.Errorf("completion does not match exact intent")
	}
	return payload.List[2],nil
}

// Each enabled continuation latches an intent with the exact dependency
// snapshot used to enable it. A later observation never changes that intent.
// Results reference the statement, not its potentially randomized proof.
func (g causalGraphFixture) sequence(graph,frontier,statement cid.Cid,proofs []cid.Cid) (cid.Cid,[]cid.Cid,error) {
	fail:=func(msg string)(cid.Cid,[]cid.Cid,error){return frontier,nil,fmt.Errorf("%s",msg)}
	nodes,err:=g.graph(graph)
	if err!=nil{return frontier,nil,err}
	slots:=make([]causalGraphSlot,len(nodes))
	for i:=range slots{slots[i].value=Null()}
	if frontier.Defined(){
		f,err:=g.crypto.h.get(frontier)
		if err!=nil || !horizontalList(f,"causal-frontier/experiment-1",3) ||
			!cryptoFixtureLinks(f,1,2) || !f.List[1].CID.Equals(graph) ||
			f.List[2].Kind!=ValueList || len(f.List[2].List)!=len(nodes) {
			return fail("frontier does not belong to graph")
		}
		for i,pair:=range f.List[2].List{
			if pair.Kind!=ValueList || len(pair.List)!=2 ||
				!causalOptionalValid(pair.List[0]) || !causalOptionalValid(pair.List[1]){
				return fail("invalid frontier slot")
			}
			slots[i].intent,slots[i].result=pair.List[0].CID,pair.List[1].CID
			if slots[i].result.Defined() && !slots[i].intent.Defined(){return fail("result without intent")}
			if slots[i].intent.Defined(){
				intent,err:=g.crypto.h.get(slots[i].intent)
				if err!=nil || !horizontalList(intent,"causal-intent/experiment-1",5) ||
					!cryptoFixtureLinks(intent,1,4) || !intent.List[1].CID.Equals(graph) ||
					!intent.List[2].CID.Equals(nodes[i].id) || !intent.List[3].CID.Equals(nodes[i].action) ||
					intent.List[4].Kind!=ValueList || len(intent.List[4].List)!=len(nodes[i].deps){
					return fail("invalid retained intent")
				}
				for j,dep:=range nodes[i].deps{
					snapshot:=intent.List[4].List[j]
					if !causalOptionalValid(snapshot) || (snapshot.CID.Defined() && !snapshot.CID.Equals(slots[dep].result)){
						return fail("invalid retained dependency snapshot")
					}
				}
			}
			if slots[i].result.Defined(){
				value,err:=g.result(slots[i].result,slots[i].intent)
				if err!=nil{return frontier,nil,err}
				slots[i].value=value
			}
		}
	}
	if statement.Defined(){
		s,err:=g.crypto.h.get(statement)
		if err!=nil || !horizontalList(s,"promise-statement/experiment-1",7) || !cryptoFixtureLinks(s,6,7){
			return fail("invalid input statement")
		}
		payload,err:=g.crypto.h.get(s.List[6].CID)
		if err!=nil || !horizontalList(payload,"causal-result/experiment-1",3) || !cryptoFixtureLinks(payload,1,2){
			return fail("invalid completion payload")
		}
		found:=-1
		for i,slot:=range slots{
			if slot.intent.Defined() && slot.intent.Equals(payload.List[1].CID){found=i;break}
		}
		if found<0{return fail("completion not for an issued intent")}
		if _,err:=g.crypto.authorize(nodes[found].policy,statement,proofs);err!=nil{return frontier,nil,err}
		if slots[found].result.Defined(){
			if slots[found].result.Equals(statement){return frontier,nil,nil}
			return fail("conflicting completion requires application reconciliation")
		}
		slots[found].result,slots[found].value=statement,payload.List[2]
	} else if len(proofs)!=0 {
		return fail("proof without statement")
	}
	var intents []cid.Cid
	for i,node:=range nodes{
		if slots[i].intent.Defined(){continue}
		bindings:=map[string]Value{}
		snapshot:=make([]Value,len(node.deps))
		for j,dep:=range node.deps{
			bindings[fmt.Sprintf("seen.%d",j)]=Bool(slots[dep].result.Defined())
			bindings[fmt.Sprintf("value.%d",j)]=slots[dep].value
			snapshot[j]=causalOptional(slots[dep].result)
		}
		// An explicit bounded pure executable selects eligibility.
		// No ALL/ANY/production-specific switch in this path.
		run,err:=Run(g.crypto.h.ctx,g.crypto.h.store,RunRequest{
			Descriptor:node.predicate,Initial:State{Data:bindings},Fuel:10000,MaxSteps:1000,
		})
		if err!=nil || run.Outcome.Kind!=OutcomeHalt || len(run.State.Stack)!=1 || run.State.Stack[0].Kind!=ValueBool{
			return fail("eligibility predicate did not return a boolean")
		}
		if !run.State.Stack[0].Bool{continue}
		intent,err:=g.crypto.h.put(List(Text("causal-intent/experiment-1"),Link(graph),Link(node.id),Link(node.action),List(snapshot...)))
		if err!=nil{return frontier,nil,err}
		slots[i].intent=intent
		intents=append(intents,intent)
	}
	values:=make([]Value,len(slots))
	for i,slot:=range slots{values[i]=List(causalOptional(slot.intent),causalOptional(slot.result))}
	next,err:=g.crypto.h.put(List(Text("causal-frontier/experiment-1"),Link(graph),List(values...)))
	if err!=nil{return frontier,nil,err}
	return next,intents,nil
}

func TestCausalDependencyGraph(t *testing.T){
	ctx:=context.Background()
	store:=cas.NewMemory()
	kernel,err:=BootstrapV1(ctx,store)
	if err!=nil{t.Fatal(err)}
	h:=horizontalFixture{ctx,store,kernel.Protocols}
	put:=func(v Value)cid.Cid{t.Helper();id,err:=h.put(v);if err!=nil{t.Fatal(err)};return id}
	raw:=func(s string)cid.Cid{return putRawBlock(t,ctx,store,[]byte(s))}
	edProtocol:=raw("crypto/experiment-1: RFC8032 pure Ed25519; raw 32-byte public key; raw 64-byte signature; canonical v1 promise-signature-transcript/experiment-1")
	ecProtocol:=raw("crypto/experiment-1: ECDSA P-256 SHA-256; SEC1 uncompressed 65-byte public key; strict ASN.1 DER signature as accepted by Go VerifyASN1; canonical v1 promise-signature-transcript/experiment-1")
	edImpl:=raw("trusted-fixture-adapter/experiment-1: Go standard library Ed25519")
	ecImpl:=raw("trusted-fixture-adapter/experiment-1: Go standard library ECDSA P-256 SHA-256")
	c:=cryptoFixture{h,map[string]cryptoFixtureVerifier{
		edImpl.KeyString():{edProtocol,func(pub,msg,sig []byte)bool{
			return len(pub)==ed25519.PublicKeySize && len(sig)==ed25519.SignatureSize && ed25519.Verify(ed25519.PublicKey(pub),msg,sig)
		}},
		ecImpl.KeyString():{ecProtocol,func(pub,msg,sig []byte)bool{
			if len(pub)!=65 || pub[0]!=4{return false}
			x,y:=elliptic.Unmarshal(elliptic.P256(),pub);if x==nil || y==nil{return false}
			d:=sha256.Sum256(msg);return ecdsa.VerifyASN1(&ecdsa.PublicKey{Curve:elliptic.P256(),X:x,Y:y},d[:],sig)
		}},
	}}
	g:=causalGraphFixture{c}
	app,purpose:=raw("causal graph manufacturing fixture"),raw("continuation completion")
	type actor struct{id,protocol,credential,policy cid.Cid;sign func([]byte)([]byte,error)}
	newActor:=func(name string,ec bool)actor{
		t.Helper()
		a:=actor{id:raw("graph principal/"+name)}
		impl:=edImpl
		a.protocol=edProtocol
		var pub []byte
		if ec{
			private,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
			pub=elliptic.Marshal(elliptic.P256(),private.X,private.Y);impl,a.protocol=ecImpl,ecProtocol
			a.sign=func(msg []byte)([]byte,error){d:=sha256.Sum256(msg);return ecdsa.SignASN1(rand.Reader,private,d[:])}
		}else{
			public,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
			pub=public;a.sign=func(msg []byte)([]byte,error){return ed25519.Sign(private,msg),nil}
		}
		a.credential=put(List(Text("crypto-credential/experiment-1"),Link(a.id),Link(a.protocol),Bytes(pub)))
		a.policy=put(List(Text("crypto-policy/experiment-1"),Link(app),Link(purpose),Link(a.id),Int(1),
			List(List(Link(a.protocol),Link(impl),Link(a.credential)))))
		return a
	}
	supplierA,supplierB,manufacturer,inspector:=newActor("connector supplier",true),newActor("cable supplier",false),newActor("manufacturer",false),newActor("inspector",true)
	op:=func(name string,args ...Value)Instruction{
		t.Helper();id,ok:=kernel.Module(name);if !ok{t.Fatalf("missing module %s",name)}
		return Instruction{Opcode:id,Operands:args}
	}
	predicate:=func(code ...Instruction)cid.Cid{
		t.Helper();image,err:=Assemble(ctx,store,Assembly{Profile:kernel.Protocols.Profile,
			Environment:kernel.Protocols.Environment,StaticData:kernel.StaticData,Instructions:code})
		if err!=nil{t.Fatal(err)};return image.Descriptor
	}
	yes:=predicate(op("constant",Bool(true)))
	seenOne:=predicate(op("global-get",Text("seen.0")))
	allSeen:=predicate(op("global-get",Text("seen.0")),op("global-get",Text("seen.1")),op("bool-and"))
	anySeen:=predicate(op("global-get",Text("seen.0")),op("global-get",Text("seen.1")),op("bool-or"))
	materials:=predicate(op("global-get",Text("value.0")),op("constant",Int(20)),op("equal"),
		op("global-get",Text("value.1")),op("constant",Int(10)),op("equal"),op("bool-and"))
	passed:=predicate(op("global-get",Text("value.0")),op("constant",Text("pass")),op("equal"))
	node:=func(name string,pred cid.Cid,a actor,deps ...cid.Cid)cid.Cid{
		links:=make([]Value,len(deps));for i,id:=range deps{links[i]=Link(id)}
		return put(List(Text("causal-node/experiment-1"),Text(name),Link(pred),Link(raw("action/"+name)),Link(a.policy),List(links...)))
	}
	connectors:=node("procure connectors",yes,supplierA)
	cable:=node("procure bulk cable",yes,supplierB)
	assembly:=node("assemble in house",materials,manufacturer,connectors,cable)
	inspection:=node("inspect assembly",seenOne,inspector,assembly)
	ship:=node("ship",passed,manufacturer,inspection)
	invoice:=node("invoice",passed,manufacturer,inspection)
	retire:=node("retire",allSeen,manufacturer,ship,invoice)
	graphFor:=func(nonce string,nodes ...cid.Cid)cid.Cid{
		links:=make([]Value,len(nodes));for i,id:=range nodes{links[i]=Link(id)}
		return put(List(Text("causal-graph/experiment-1"),Link(raw(nonce)),List(links...)))
	}
	graph:=graphFor("run-1",connectors,cable,assembly,inspection,ship,invoice,retire)
	complete:=func(a actor,intent cid.Cid,value Value)(cid.Cid,cid.Cid){
		t.Helper()
		data:=put(List(Text("causal-result/experiment-1"),Link(intent),value))
		s:=put(List(Text("promise-statement/experiment-1"),Link(app),Link(purpose),Link(a.id),Link(a.policy),Null(),Link(data)))
		msg,err:=c.transcript(a.protocol,a.credential,s);if err!=nil{t.Fatal(err)}
		sig,err:=a.sign(msg);if err!=nil{t.Fatal(err)}
		return s,put(List(Text("crypto-proof/experiment-1"),Link(a.protocol),Link(a.credential),Link(s),Bytes(sig)))
	}
	step:=func(graph,frontier,s cid.Cid,proofs []cid.Cid,want int,good bool)(cid.Cid,[]cid.Cid){
		t.Helper()
		next,intents,err:=g.sequence(graph,frontier,s,proofs)
		if (err==nil)!=good || len(intents)!=want{t.Fatalf("sequence success=%t intents=%d want=%t/%d: %v",err==nil,len(intents),good,want,err)}
		if !good && !next.Equals(frontier){t.Fatal("rejected candidate changed frontier")}
		return next,intents
	}
	start,roots:=step(graph,cid.Undef,cid.Undef,nil,2,true)
	sa,pa:=complete(supplierA,roots[0],Int(20))
	sb,pb:=complete(supplierB,roots[1],Int(10))
	wrong,wrongProof:=complete(supplierB,roots[0],Int(20))
	step(graph,start,wrong,[]cid.Cid{wrongProof},0,false)
	fa,_:=step(graph,start,sa,[]cid.Cid{pa},0,true)
	replay,_:=step(graph,fa,sa,[]cid.Cid{pa},0,true);if !replay.Equals(fa){t.Fatal("replay changed frontier")}
	conflict,conflictProof:=complete(supplierA,roots[0],Int(21))
	step(graph,fa,conflict,[]cid.Cid{conflictProof},0,false)
	fab,ab:=step(graph,fa,sb,[]cid.Cid{pb},1,true)
	fb,_:=step(graph,start,sb,[]cid.Cid{pb},0,true)
	fba,ba:=step(graph,fb,sa,[]cid.Cid{pa},1,true)
	if !fab.Equals(fba) || !ab[0].Equals(ba[0]){t.Fatal("ALL join depends on arrival order")}
	// A correctly signed but insufficient quantity does not enable assembly.
	short,shortProof:=complete(supplierA,roots[0],Int(19))
	fs,_:=step(graph,start,short,[]cid.Cid{shortProof},0,true)
	step(graph,fs,sb,[]cid.Cid{pb},0,true)
	sc,pc:=complete(manufacturer,ab[0],Text("lot-1"))
	step(graph,start,sc,[]cid.Cid{pc},0,false) // not issued in this frontier
	fc,inspect:=step(graph,fab,sc,[]cid.Cid{pc},1,true)
	bad,bd:=complete(inspector,inspect[0],Text("fail"))
	step(graph,fc,bad,[]cid.Cid{bd},0,true)
	si,pi:=complete(inspector,inspect[0],Text("pass"))
	fi,branches:=step(graph,fc,si,[]cid.Cid{pi},2,true)
	ss,ps:=complete(manufacturer,branches[0],Text("tracking"))
	sv,pv:=complete(manufacturer,branches[1],Text("invoice-id"))
	ff,_:=step(graph,fi,sv,[]cid.Cid{pv},0,true)
	fr,done:=step(graph,ff,ss,[]cid.Cid{ps},1,true)
	sr,pr:=complete(manufacturer,done[0],Bool(true))
	final,_:=step(graph,fr,sr,[]cid.Cid{pr},0,true)
	stable,_:=step(graph,final,cid.Undef,nil,0,true)
	if !final.Equals(stable){t.Fatal("settled graph did not stabilize")}
	// Another instance has different outgoing intent identities even
	// though it selects the same continuation definitions.
	second:=graphFor("run-2",connectors,cable,assembly,inspection,ship,invoice,retire)
	other,otherRoots:=step(second,cid.Undef,cid.Undef,nil,2,true)
	if roots[0].Equals(otherRoots[0]){t.Fatal("instance identity not bound")}
	step(second,other,sa,[]cid.Cid{pa},0,false)
	step(second,final,cid.Undef,nil,0,false)
	// ANY is a selected predicate; first accepted evidence latches
	// a snapshot. A late second result cannot reissue that intent.
	either:=node("early notification",anySeen,manufacturer,connectors,cable)
	anyGraph:=graphFor("any-run",connectors,cable,either)
	af,ar:=step(anyGraph,cid.Undef,cid.Undef,nil,2,true)
	xa,qa:=complete(supplierA,ar[0],Int(20));xb,qb:=complete(supplierB,ar[1],Int(10))
	af,early:=step(anyGraph,af,xa,[]cid.Cid{qa},1,true)
	af,_=step(anyGraph,af,xb,[]cid.Cid{qb},0,true)
	xe,qe:=complete(manufacturer,early[0],Bool(true))
	step(anyGraph,af,xe,[]cid.Cid{qe},0,true)
	// Invalid ordering, duplicate definitions, non-Boolean policy trap.
	step(graphFor("bad-order",assembly,connectors,cable),cid.Undef,cid.Undef,nil,0,false)
	step(graphFor("duplicate",connectors,connectors),cid.Undef,cid.Undef,nil,0,false)
	invalid:=node("invalid predicate",predicate(op("constant",Int(1))),manufacturer)
	step(graphFor("bad-predicate",invalid),cid.Undef,cid.Undef,nil,0,false)
	t.Logf("seven-node manufacturing DAG converged at %s; graph %s; mixed cryptography, typed joins, fork, ANY latch and instance isolation",final,graph)
}
