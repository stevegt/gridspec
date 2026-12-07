//go:build !wasip1

package gridmachine

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ipfs/go-cid"
)

// Test-only local acceptance journal. The graph and owner policy are
// pinned trusted configuration, not taken from the proposed acceptance.
// The pointer selects an immutable signed history containing the outbox.
type causalJournal struct {
	g causalGraphFixture
	store *DirectoryStore
	graph, ownerPolicy cid.Cid
}

type causalJournalEntry struct {
	previous, before, after, input cid.Cid
	proofs, intents []cid.Cid
}

type causalJournalView struct {
	frontier cid.Cid
	pending []cid.Cid
}

var errCausalJournalStale = errors.New("causal journal head changed")

func causalJournalLinks(ids []cid.Cid) Value {
	values:=make([]Value,len(ids))
	for i,id:=range ids{values[i]=Link(id)}
	return List(values...)
}

func causalJournalReadLinks(v Value,limit int)([]cid.Cid,error){
	if v.Kind!=ValueList || len(v.List)>limit{return nil,fmt.Errorf("invalid bounded link list")}
	ids:=make([]cid.Cid,len(v.List))
	for i,item:=range v.List{
		if item.Kind!=ValueCID || !item.CID.Defined(){return nil,fmt.Errorf("invalid link")}
		ids[i]=item.CID
	}
	return ids,nil
}

func causalJournalSame(a,b []cid.Cid)bool{
	if len(a)!=len(b){return false}
	for i:=range a{if !a[i].Equals(b[i]){return false}}
	return true
}

func (j causalJournal) record(id cid.Cid)(causalJournalEntry,error){
	fail:=func(s string)(causalJournalEntry,error){return causalJournalEntry{},fmt.Errorf("%s",s)}
	h:=j.g.crypto.h
	// Wrapper references the owner's statement and all its proofs. The
	// owner signature covers the acceptance payload, not the wrapper.
	v,err:=h.get(id)
	if err!=nil || !horizontalList(v,"causal-acceptance-proof/experiment-1",3) ||
		!cryptoFixtureLinks(v,1,2){return fail("invalid acceptance wrapper")}
	proofs,err:=causalJournalReadLinks(v.List[2],4)
	if err!=nil{return causalJournalEntry{},err}
	s,err:=j.g.crypto.authorize(j.ownerPolicy,v.List[1].CID,proofs)
	if err!=nil{return causalJournalEntry{},err}
	data,err:=h.get(s.List[6].CID)
	if err!=nil || !horizontalList(data,"causal-acceptance/experiment-1",8) ||
		!cryptoFixtureLinks(data,1,2) || !data.List[1].CID.Equals(j.graph) ||
		!causalOptionalValid(data.List[2]) || !causalOptionalValid(data.List[3]) ||
		!cryptoFixtureLinks(data,4,5) || !causalOptionalValid(data.List[5]){
		return fail("invalid acceptance payload")
	}
	if !s.List[5].CID.Equals(data.List[2].CID){return fail("inconsistent predecessor binding")}
	inputProofs,err:=causalJournalReadLinks(data.List[6],4)
	if err!=nil{return causalJournalEntry{},err}
	intents,err:=causalJournalReadLinks(data.List[7],32)
	if err!=nil{return causalJournalEntry{},err}
	return causalJournalEntry{data.List[2].CID,data.List[3].CID,data.List[4].CID,data.List[5].CID,inputProofs,intents},nil
}

// Recover pending intents by replaying the selected signed chain. A
// validated matching result removes an intent from pending. Transport
// acknowledgements are deliberately not treated as completion evidence.
func (j causalJournal) replay(head cid.Cid)(causalJournalView,error){
	var chain []causalJournalEntry
	for id:=head;id.Defined();{
		if len(chain)>=33{return causalJournalView{},fmt.Errorf("acceptance replay budget exceeded")}
		e,err:=j.record(id)
		if err!=nil{return causalJournalView{},err}
		chain=append(chain,e)
		id=e.previous
	}
	var view causalJournalView
	pending:=map[string]bool{}
	for i:=len(chain)-1;i>=0;i--{
		e:=chain[i]
		if !e.before.Equals(view.frontier) || (view.frontier.Defined()!=e.input.Defined()){
			return causalJournalView{},fmt.Errorf("invalid replay predecessor or input")
		}
		next,intents,err:=j.g.sequence(j.graph,view.frontier,e.input,e.proofs)
		if err!=nil || next.Equals(view.frontier) || !next.Equals(e.after) || !causalJournalSame(intents,e.intents){
			return causalJournalView{},fmt.Errorf("claimed transition or outbox does not match replay: %v",err)
		}
		if e.input.Defined(){
			h:=j.g.crypto.h
			s,err:=h.get(e.input)
			if err!=nil{return causalJournalView{},err}
			payload,err:=h.get(s.List[6].CID)
			if err!=nil{return causalJournalView{},err}
			completed:=payload.List[1].CID
			if !pending[completed.KeyString()]{return causalJournalView{},fmt.Errorf("completion was not pending")}
			delete(pending,completed.KeyString())
		}
		for _,id:=range intents{
			if pending[id.KeyString()]{return causalJournalView{},fmt.Errorf("duplicate outgoing intent")}
			pending[id.KeyString()]=true
			view.pending=append(view.pending,id)
		}
		view.frontier=next
	}
	// Preserve the original accepted intent order, not map iteration order.
	active:=view.pending[:0]
	for _,id:=range view.pending{
		if pending[id.KeyString()]{active=append(active,id)}
	}
	view.pending=active
	return view,nil
}

func (j causalJournal) read()(cid.Cid,error){
	data,err:=os.ReadFile(filepath.Join(j.store.root,"causal-head"))
	if errors.Is(err,os.ErrNotExist){return cid.Undef,nil}
	if err!=nil{return cid.Undef,err}
	head,err:=cid.Parse(strings.TrimSpace(string(data)))
	if err!=nil || string(data)!=head.String()+"\n"{return cid.Undef,fmt.Errorf("invalid causal head")}
	return head,nil
}

// The only mutable index is the local selected head. All payload,
// signature, input-proof, frontier and intent blocks are persisted before
// the synchronized rename. There is no separate mutable outbox update.
func (j causalJournal) commit(expected,candidate cid.Cid)error{
	unlock,err:=j.store.lockAcceptedHead()
	if err!=nil{return err}
	defer func(){_ = unlock()}()
	current,err:=j.read()
	if err!=nil{return err}
	if !current.Equals(expected){return errCausalJournalStale}
	e,err:=j.record(candidate)
	if err!=nil || !e.previous.Equals(expected){return fmt.Errorf("candidate does not extend selected head: %v",err)}
	if _,err:=j.replay(candidate);err!=nil{return err}
	temp,err:=os.CreateTemp(j.store.root,".causal-head-")
	if err!=nil{return err}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err:=temp.Chmod(0o600);err!=nil{return err}
	if _,err:=temp.WriteString(candidate.String()+"\n");err!=nil{return err}
	if err:=temp.Sync();err!=nil{return err}
	if err:=temp.Close();err!=nil{return err}
	if err:=os.Rename(temp.Name(),filepath.Join(j.store.root,"causal-head"));err!=nil{return err}
	return syncDirectory(j.store.root)
}

func TestCausalAcceptedOutbox(t *testing.T){
	ctx:=context.Background()
	root:=t.TempDir()
	open:=func()*DirectoryStore{
		t.Helper();s,err:=OpenDirectoryStore(root);if err!=nil{t.Fatal(err)};return s
	}
	store:=open()
	kernel,err:=BootstrapV1(ctx,store)
	if err!=nil{t.Fatal(err)}
	h:=horizontalFixture{ctx,store,kernel.Protocols}
	put:=func(v Value)cid.Cid{t.Helper();id,err:=h.put(v);if err!=nil{t.Fatal(err)};return id}
	raw:=func(s string)cid.Cid{return putRawBlock(t,ctx,store,[]byte(s))}
	edProtocol:=raw("crypto/experiment-1: RFC8032 pure Ed25519; raw 32-byte public key; raw 64-byte signature; canonical v1 promise-signature-transcript/experiment-1")
	ecProtocol:=raw("crypto/experiment-1: ECDSA P-256 SHA-256; SEC1 uncompressed 65-byte public key; strict ASN.1 DER signature as accepted by Go VerifyASN1; canonical v1 promise-signature-transcript/experiment-1")
	edImpl:=raw("trusted-fixture-adapter/experiment-1: Go standard library Ed25519")
	ecImpl:=raw("trusted-fixture-adapter/experiment-1: Go standard library ECDSA P-256 SHA-256")
	adapters:=map[string]cryptoFixtureVerifier{
		edImpl.KeyString():{edProtocol,func(pub,msg,sig []byte)bool{
			return len(pub)==ed25519.PublicKeySize && len(sig)==ed25519.SignatureSize && ed25519.Verify(ed25519.PublicKey(pub),msg,sig)
		}},
		ecImpl.KeyString():{ecProtocol,func(pub,msg,sig []byte)bool{
			if len(pub)!=65 || pub[0]!=4{return false}
			x,y:=elliptic.Unmarshal(elliptic.P256(),pub);if x==nil || y==nil{return false}
			d:=sha256.Sum256(msg);return ecdsa.VerifyASN1(&ecdsa.PublicKey{Curve:elliptic.P256(),X:x,Y:y},d[:],sig)
		}},
	}
	c:=cryptoFixture{h,adapters}
	app:=raw("accepted outbox experiment")
	acceptPurpose,resultPurpose:=raw("local acceptance"),raw("continuation result")
	type actor struct{id,protocol,credential,policy,purpose cid.Cid;sign func([]byte)([]byte,error)}
	newActor:=func(name string,purpose cid.Cid,ec bool)actor{
		t.Helper()
		a:=actor{id:raw("outbox principal/"+name),purpose:purpose}
		impl:=edImpl;a.protocol=edProtocol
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
	// Owner acceptance deliberately uses ECDSA rather than the frozen
	// v2 Ed25519 journal helper. Suppliers use distinct algorithms.
	owner,a,b:=newActor("manufacturer",acceptPurpose,true),newActor("connector supplier",resultPurpose,false),newActor("bulk cable supplier",resultPurpose,true)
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
	both:=predicate(op("global-get",Text("seen.0")),op("global-get",Text("seen.1")),op("bool-and"))
	node:=func(name string,pred,policy cid.Cid,deps ...cid.Cid)cid.Cid{
		return put(List(Text("causal-node/experiment-1"),Text(name),Link(pred),Link(raw("action/"+name)),Link(policy),causalJournalLinks(deps)))
	}
	na,nb:=node("procure connectors",yes,a.policy),node("procure bulk cable",yes,b.policy)
	join:=node("join material receipts",both,a.policy,na,nb)
	graph:=put(List(Text("causal-graph/experiment-1"),Link(raw("outbox run")),causalJournalLinks([]cid.Cid{na,nb,join})))
	journal:=func()causalJournal{
		s:=open()
		return causalJournal{causalGraphFixture{cryptoFixture{horizontalFixture{ctx,s,kernel.Protocols},adapters}},s,graph,owner.policy}
	}
	sign:=func(actor actor,previous,payload cid.Cid)(cid.Cid,cid.Cid){
		t.Helper()
		statement:=put(List(Text("promise-statement/experiment-1"),Link(app),Link(actor.purpose),Link(actor.id),Link(actor.policy),causalOptional(previous),Link(payload)))
		msg,err:=c.transcript(actor.protocol,actor.credential,statement);if err!=nil{t.Fatal(err)}
		sig,err:=actor.sign(msg);if err!=nil{t.Fatal(err)}
		return statement,put(List(Text("crypto-proof/experiment-1"),Link(actor.protocol),Link(actor.credential),Link(statement),Bytes(sig)))
	}
	complete:=func(actor actor,intent cid.Cid)(cid.Cid,cid.Cid){
		return sign(actor,cid.Undef,put(List(Text("causal-result/experiment-1"),Link(intent),Bool(true))))
	}
	wrap:=func(actor actor,previous,before,after,input cid.Cid,proofs,intents []cid.Cid)cid.Cid{
		t.Helper()
		data:=put(List(Text("causal-acceptance/experiment-1"),Link(graph),causalOptional(previous),
			causalOptional(before),Link(after),causalOptional(input),causalJournalLinks(proofs),causalJournalLinks(intents)))
		s,p:=sign(actor,previous,data)
		return put(List(Text("causal-acceptance-proof/experiment-1"),Link(s),List(Link(p))))
	}
	propose:=func(previous,input cid.Cid,proofs []cid.Cid)(cid.Cid,cid.Cid,[]cid.Cid){
		t.Helper();j:=journal();v,err:=j.replay(previous);if err!=nil{t.Fatal(err)}
		next,intents,err:=j.g.sequence(graph,v.frontier,input,proofs);if err!=nil{t.Fatal(err)}
		return wrap(owner,previous,v.frontier,next,input,proofs,intents),next,intents
	}
	check:=func(head cid.Cid,want []cid.Cid)causalJournalView{
		t.Helper();j:=journal();actual,err:=j.read()
		if err!=nil || !actual.Equals(head){t.Fatalf("wrong selected head: %s %v",actual,err)}
		v,err:=j.replay(actual)
		if err!=nil || !causalJournalSame(v.pending,want){t.Fatalf("wrong recovered pending intents: %v %v",v.pending,err)}
		return v
	}
	commit:=func(previous,candidate cid.Cid){
		t.Helper();if err:=journal().commit(previous,candidate);err!=nil{t.Fatal(err)}
	}
	reject:=func(previous,candidate cid.Cid){
		t.Helper();if err:=journal().commit(previous,candidate);err==nil{t.Fatal("invalid candidate was accepted")}
	}
	initial,frontier,roots:=propose(cid.Undef,cid.Undef,nil)
	if len(roots)!=2{t.Fatal("expected two root intents")}
	// Blocks exist, but nothing can be dispatched from the selected head.
	check(cid.Undef,nil)
	reject(cid.Undef,wrap(owner,cid.Undef,cid.Undef,frontier,cid.Undef,nil,roots[:1]))
	reject(cid.Undef,wrap(a,cid.Undef,cid.Undef,frontier,cid.Undef,nil,roots))
	check(cid.Undef,nil)
	commit(cid.Undef,initial)
	check(initial,roots) // reopen without consuming transient return value
	sa,pa:=complete(a,roots[0]);sb,pb:=complete(b,roots[1])
	ca,_,_:=propose(initial,sa,[]cid.Cid{pa})
	cb,_,_:=propose(initial,sb,[]cid.Cid{pb})
	// Proposals alone have not removed either pending intent.
	check(initial,roots)
	commit(initial,cb)
	check(cb,roots[:1])
	if err:=journal().commit(initial,ca);!errors.Is(err,errCausalJournalStale){t.Fatalf("expected stale candidate: %v",err)}
	check(cb,roots[:1])
	cab,joined,joins:=propose(cb,sa,[]cid.Cid{pa})
	if len(joins)!=1{t.Fatal("expected newly enabled join")}
	// A signed acceptance that omits its newly enabled intent is invalid.
	before:=check(cb,roots[:1])
	reject(cb,wrap(owner,cb,before.frontier,joined,sa,[]cid.Cid{pa},nil))
	reject(cb,wrap(owner,cb,before.frontier,joined,sa,[]cid.Cid{pb},joins))
	check(cb,roots[:1])
	commit(cb,cab)
	check(cab,joins)
	// Exact replay does not append an acceptance or issue the intent again.
	replay,_,_:=propose(cab,sa,[]cid.Cid{pa})
	reject(cab,replay)
	check(cab,joins)
	sj,pj:=complete(a,joins[0])
	done,_,none:=propose(cab,sj,[]cid.Cid{pj})
	if len(none)!=0{t.Fatal("unexpected further intent")}
	commit(cab,done)
	check(done,nil)
	// A valid but unselected sibling history remains in CAS, not in the
	// dispatcher's selected outbox. Both old head mechanisms stay untouched.
	if head,err:=store.ReadAcceptedHead(ctx);err!=nil || head.Defined(){t.Fatal("changed v2 head")}
	if _,err:=os.Stat(filepath.Join(root,"horizontal-head"));!errors.Is(err,os.ErrNotExist){t.Fatal("changed horizontal head")}
	t.Logf("recovered accepted outbox from %s; two roots, stale rejection, one join, zero pending",done)
}
