//go:build !wasip1

package gridmachine

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"sort"
	"testing"

	"github.com/ipfs/go-cid"
)

// A bounded experimental dynamic continuation tree. Template references are
// indices into an immutable run definition; activation edges point to
// previously created objects. A template can select itself without cyclic
// content hashes. This is not yet a dynamic multi-parent join graph.
type dynamicFixture struct {
	g causalGraphFixture
}

type dynamicTemplate struct {
	id, action, expansion, policy cid.Cid
}

type dynamicSlot struct {
	intent, result cid.Cid
}

func (d dynamicFixture) definition(id cid.Cid)([]dynamicTemplate,[]Value,int,error){
	h:=d.g.crypto.h
	v,err:=h.get(id)
	if err!=nil || !horizontalList(v,"dynamic-definition/experiment-1",5) ||
		!cryptoFixtureLinks(v,1,2) || v.List[2].Kind!=ValueList ||
		len(v.List[2].List)==0 || len(v.List[2].List)>16 ||
		v.List[3].Kind!=ValueList || len(v.List[3].List)==0 ||
		v.List[4].Kind!=ValueInt || v.List[4].Int<1 || v.List[4].Int>32 ||
		int64(len(v.List[3].List))>v.List[4].Int{
		return nil,nil,0,fmt.Errorf("invalid dynamic definition")
	}
	var templates []dynamicTemplate
	for _,link:=range v.List[2].List{
		if link.Kind!=ValueCID || !link.CID.Defined(){return nil,nil,0,fmt.Errorf("invalid template link")}
		t,err:=h.get(link.CID)
		if err!=nil || !horizontalList(t,"dynamic-template/experiment-1",4) || !cryptoFixtureLinks(t,1,4){
			return nil,nil,0,fmt.Errorf("invalid continuation template")
		}
		templates=append(templates,dynamicTemplate{link.CID,t.List[1].CID,t.List[2].CID,t.List[3].CID})
	}
	return templates,v.List[3].List,int(v.List[4].Int),nil
}

func dynamicIndex(v Value,n int)(int,error){
	if v.Kind!=ValueInt || v.Int<0 || v.Int>=int64(n){return 0,fmt.Errorf("invalid selected template index")}
	return int(v.Int),nil
}

func (d dynamicFixture) intent(definition cid.Cid,template int,t dynamicTemplate,parent,result cid.Cid,ordinal int)(cid.Cid,error){
	return d.g.crypto.h.put(List(Text("dynamic-intent/experiment-1"),Link(definition),
		Int(int64(template)),Link(t.id),Link(t.action),causalOptional(parent),
		causalOptional(result),Int(int64(ordinal))))
}

func (d dynamicFixture) loadIntent(definition,id cid.Cid,templates []dynamicTemplate)(Value,int,error){
	v,err:=d.g.crypto.h.get(id)
	if err!=nil || !horizontalList(v,"dynamic-intent/experiment-1",8) ||
		!cryptoFixtureLinks(v,1,2) || !v.List[1].CID.Equals(definition) ||
		!cryptoFixtureLinks(v,3,5) || !causalOptionalValid(v.List[5]) ||
		!causalOptionalValid(v.List[6]) || v.List[5].CID.Defined()!=v.List[6].CID.Defined() ||
		v.List[7].Kind!=ValueInt || v.List[7].Int<0 || v.List[7].Int>31{
		return Value{},0,fmt.Errorf("invalid activation identity")
	}
	i,err:=dynamicIndex(v.List[2],len(templates))
	if err!=nil || !v.List[3].CID.Equals(templates[i].id) || !v.List[4].CID.Equals(templates[i].action){
		return Value{},0,fmt.Errorf("activation does not match selected template")
	}
	return v,i,nil
}

// Each expansion runs bounded portable code. The returned ordered list
// is data, not a privileged host opcode. The host checks every index and
// allocation bound before producing any candidate intents.
func (d dynamicFixture) expand(t dynamicTemplate,value Value)([]Value,error){
	h:=d.g.crypto.h
	r,err:=Run(h.ctx,h.store,RunRequest{
		Descriptor:t.expansion,Initial:State{Data:map[string]Value{"value":value}},
		Fuel:10000,MaxSteps:1000,
	})
	if err!=nil || r.Outcome.Kind!=OutcomeHalt || len(r.State.Stack)!=1 ||
		r.State.Stack[0].Kind!=ValueList || len(r.State.Stack[0].List)>8{
		return nil,fmt.Errorf("expansion must halt with one bounded list: %v",err)
	}
	return r.State.Stack[0].List,nil
}

// A prior frontier is a locally selected trusted input. This reducer
// authenticates new evidence and validates the retained shape/ancestry;
// it does not independently reconstruct the proof-bearing acceptance
// history. Its outputs are candidates, not permission to dispatch.
func (d dynamicFixture) sequence(definition,frontier,statement cid.Cid,proofs []cid.Cid)(cid.Cid,[]cid.Cid,error){
	fail:=func(s string)(cid.Cid,[]cid.Cid,error){return frontier,nil,fmt.Errorf("%s",s)}
	h:=d.g.crypto.h
	templates,roots,limit,err:=d.definition(definition)
	if err!=nil{return frontier,nil,err}
	slots:=map[string]dynamicSlot{}
	var children []cid.Cid
	add:=func(indices []Value,parent,result cid.Cid)error{
		if len(slots)+len(indices)>limit{return fmt.Errorf("dynamic activation budget exhausted")}
		for _,v:=range indices{if _,err:=dynamicIndex(v,len(templates));err!=nil{return err}}
		for ordinal,v:=range indices{
			i,_:=dynamicIndex(v,len(templates))
			id,err:=d.intent(definition,i,templates[i],parent,result,ordinal)
			if err!=nil{return err}
			if _,ok:=slots[id.KeyString()];ok{return fmt.Errorf("duplicate activation")}
			slots[id.KeyString()]=dynamicSlot{intent:id}
			children=append(children,id)
		}
		return nil
	}
	if !frontier.Defined(){
		if statement.Defined() || len(proofs)!=0{return fail("cannot complete before initialization")}
		if err:=add(roots,cid.Undef,cid.Undef);err!=nil{return frontier,nil,err}
	}else{
		f,err:=h.get(frontier)
		if err!=nil || !horizontalList(f,"dynamic-frontier/experiment-1",3) ||
			!cryptoFixtureLinks(f,1,2) || !f.List[1].CID.Equals(definition) ||
			f.List[2].Kind!=ValueList || len(f.List[2].List)<len(roots) || len(f.List[2].List)>limit{
			return fail("invalid dynamic frontier")
		}
		var prior cid.Cid
		for _,pair:=range f.List[2].List{
			if pair.Kind!=ValueList || len(pair.List)!=2 || !cryptoFixtureLinks(pair,0,1) ||
				!causalOptionalValid(pair.List[1]){return fail("invalid activation slot")}
			id:=pair.List[0].CID
			if prior.Defined() && bytes.Compare(prior.Bytes(),id.Bytes())>=0{return fail("noncanonical activation order")}
			prior=id
			slots[id.KeyString()]=dynamicSlot{id,pair.List[1].CID}
		}
		for _,slot:=range slots{
			v,i,err:=d.loadIntent(definition,slot.intent,templates)
			if err!=nil{return frontier,nil,err}
			ordinal:=v.List[7].Int
			if parent:=v.List[5].CID;parent.Defined(){
				p,ok:=slots[parent.KeyString()]
				if !ok || !p.result.Defined() || !p.result.Equals(v.List[6].CID){return fail("missing parent completion")}
			}else if ordinal>=int64(len(roots)) || roots[ordinal].Kind!=ValueInt || roots[ordinal].Int!=int64(i){
				return fail("invalid root activation")
			}
			if slot.result.Defined(){
				if _,err:=d.g.result(slot.result,slot.intent);err!=nil{return frontier,nil,err}
			}
		}
		if statement.Defined(){
			s,err:=h.get(statement)
			if err!=nil || !horizontalList(s,"promise-statement/experiment-1",7) || !cryptoFixtureLinks(s,6,7){
				return fail("invalid completion statement")
			}
			p,err:=h.get(s.List[6].CID)
			if err!=nil || !horizontalList(p,"causal-result/experiment-1",3) || !cryptoFixtureLinks(p,1,2){
				return fail("invalid completion payload")
			}
			intent:=p.List[1].CID
			slot,ok:=slots[intent.KeyString()]
			if !ok{return fail("completion not for an issued activation")}
			_,i,err:=d.loadIntent(definition,intent,templates)
			if err!=nil{return frontier,nil,err}
			if _,err:=d.g.crypto.authorize(templates[i].policy,statement,proofs);err!=nil{return frontier,nil,err}
			if slot.result.Defined(){
				if slot.result.Equals(statement){return frontier,nil,nil}
				return fail("conflicting completion requires reconciliation")
			}
			indices,err:=d.expand(templates[i],p.List[2])
			if err!=nil{return frontier,nil,err}
			if err:=add(indices,intent,statement);err!=nil{return frontier,nil,err}
			slot.result=statement
			slots[intent.KeyString()]=slot
		}else if len(proofs)!=0{return fail("proof without statement")}
	}
	ordered:=make([]dynamicSlot,0,len(slots))
	for _,slot:=range slots{ordered=append(ordered,slot)}
	sort.Slice(ordered,func(i,j int)bool{return bytes.Compare(ordered[i].intent.Bytes(),ordered[j].intent.Bytes())<0})
	values:=make([]Value,len(ordered))
	for i,slot:=range ordered{values[i]=List(Link(slot.intent),causalOptional(slot.result))}
	next,err:=h.put(List(Text("dynamic-frontier/experiment-1"),Link(definition),List(values...)))
	if err!=nil{return frontier,nil,err}
	return next,children,nil
}

func TestDynamicContinuationExpansion(t *testing.T){
	// Reuse the restart fixture's qualified public policy setup, but
	// not its static graph or acceptance journal.
	store,err:=OpenDirectoryStore(t.TempDir());if err!=nil{t.Fatal(err)}
	ownerKey,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
	pub,providerKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	f:=restartSetup(t,store,elliptic.Marshal(elliptic.P256(),ownerKey.X,ownerKey.Y),pub)
	h:=f.j.g.crypto.h
	d:=dynamicFixture{f.j.g}
	kernel,err:=BootstrapV1(h.ctx,store);if err!=nil{t.Fatal(err)}
	put:=func(v Value)cid.Cid{return restartPut(t,h,v)}
	raw:=func(s string)cid.Cid{return putRawBlock(t,h.ctx,store,[]byte(s))}
	op:=func(name string,args ...Value)Instruction{
		t.Helper();id,ok:=kernel.Module(name);if !ok{t.Fatalf("missing module %s",name)}
		return Instruction{Opcode:id,Operands:args}
	}
	program:=func(labels []Label,code ...Instruction)cid.Cid{
		t.Helper();image,err:=Assemble(h.ctx,store,Assembly{Profile:kernel.Protocols.Profile,
			Environment:kernel.Protocols.Environment,StaticData:kernel.StaticData,Instructions:code,Labels:labels})
		if err!=nil{t.Fatal(err)};return image.Descriptor
	}
	// Index 0 inspection; 1 in-house rework; 2 shipping; 3 invoice;
	// 4 reconciliation. These labels are interpreted only by the app.
	inspect:=program([]Label{{Name:"pass",Index:10},{Name:"fail",Index:12},{Name:"done",Index:13}},
		op("global-get",Text("value")),op("constant",Text("pass")),op("equal"),op("branch-if",Text("pass")),
		op("global-get",Text("value")),op("constant",Text("fail")),op("equal"),op("branch-if",Text("fail")),
		op("constant",List(Int(4))),op("jump",Text("done")),
		op("constant",List(Int(2),Int(3))),op("jump",Text("done")),
		op("constant",List(Int(1))),op("constant",Bool(true)),op("drop"))
	rework:=program(nil,op("constant",List(Int(0))))
	terminal:=program(nil,op("constant",List()))
	reconcile:=program([]Label{{Name:"retry",Index:6},{Name:"done",Index:7}},
		op("global-get",Text("value")),op("constant",Text("no-effect")),op("equal"),op("branch-if",Text("retry")),
		op("constant",List()),op("jump",Text("done")),op("constant",List(Int(1))),op("constant",Bool(true)),op("drop"))
	template:=func(name string,expansion,policy cid.Cid)cid.Cid{
		return put(List(Text("dynamic-template/experiment-1"),Link(raw("action/"+name)),Link(expansion),Link(policy)))
	}
	templates:=[]cid.Cid{template("inspect",inspect,f.provider.policy),template("rework",rework,f.owner.policy),
		template("ship",terminal,f.provider.policy),template("invoice",terminal,f.owner.policy),
		template("reconcile",reconcile,f.provider.policy)}
	define:=func(nonce string,ts []cid.Cid,roots Value,limit int64)cid.Cid{
		return put(List(Text("dynamic-definition/experiment-1"),Link(raw(nonce)),causalJournalLinks(ts),roots,Int(limit)))
	}
	def:=define("inspection run",templates,List(Int(0)),16)
	complete:=func(intent cid.Cid,value Value,owner bool)(cid.Cid,cid.Cid){
		t.Helper()
		payload:=put(List(Text("causal-result/experiment-1"),Link(intent),value))
		if owner{return restartSign(t,f,f.owner,cid.Undef,payload,func(msg []byte)([]byte,error){
			digest:=sha256.Sum256(msg);return ecdsa.SignASN1(rand.Reader,ownerKey,digest[:])
		})}
		return restartSign(t,f,f.provider,cid.Undef,payload,func(msg []byte)([]byte,error){return ed25519.Sign(providerKey,msg),nil})
	}
	step:=func(def,frontier,s cid.Cid,proofs []cid.Cid,n int,good bool)(cid.Cid,[]cid.Cid){
		t.Helper();next,intents,err:=d.sequence(def,frontier,s,proofs)
		if (err==nil)!=good || len(intents)!=n{t.Fatalf("sequence success=%t children=%d expected=%t/%d: %v",err==nil,len(intents),good,n,err)}
		if !good && !next.Equals(frontier){t.Fatal("failed expansion advanced frontier")}
		return next,intents
	}
	observe:=func(def,frontier,intent cid.Cid,value Value,owner bool,n int)(cid.Cid,[]cid.Cid){
		t.Helper();s,p:=complete(intent,value,owner);return step(def,frontier,s,[]cid.Cid{p},n,true)
	}
	start,roots:=step(def,cid.Undef,cid.Undef,nil,1,true)
	first:=roots[0]
	s,p:=complete(first,Text("fail"),false)
	after,repair:=step(def,start,s,[]cid.Cid{p},1,true)
	replay,_:=step(def,after,s,[]cid.Cid{p},0,true);if !replay.Equals(after){t.Fatal("duplicate spawned again")}
	conflict,cp:=complete(first,Text("pass"),false);step(def,after,conflict,[]cid.Cid{cp},0,false)
	wrong,wp:=complete(repair[0],Bool(true),false);step(def,after,wrong,[]cid.Cid{wp},0,false)
	after,again:=observe(def,after,repair[0],Bool(true),true,1)
	if again[0].Equals(first){t.Fatal("repeated inspection reused activation identity")}
	after,repair2:=observe(def,after,again[0],Text("fail"),false,1)
	if repair2[0].Equals(repair[0]){t.Fatal("repeated rework reused activation identity")}
	after,again2:=observe(def,after,repair2[0],Bool(true),true,1)
	after,parallel:=observe(def,after,again2[0],Text("pass"),false,2)
	ship,sp:=complete(parallel[0],Text("tracking"),false)
	invoice,ip:=complete(parallel[1],Text("invoice"),true)
	a,_:=step(def,after,ship,[]cid.Cid{sp},0,true)
	ab,_:=step(def,a,invoice,[]cid.Cid{ip},0,true)
	b,_:=step(def,after,invoice,[]cid.Cid{ip},0,true)
	ba,_:=step(def,b,ship,[]cid.Cid{sp},0,true)
	if !ab.Equals(ba){t.Fatal("independent completion order changed final frontier")}
	unchanged,_:=step(def,ab,cid.Undef,nil,0,true);if !unchanged.Equals(ab){t.Fatal("terminal frontier did not stabilize")}
	// Unknown inspection result selects reconciliation, never rework
	// directly. Only the fixture's explicit no-effect claim enables it.
	unknown,rec:=observe(def,start,first,Text("unknown"),false,1)
	stop,_:=observe(def,unknown,rec[0],Text("still-unknown"),false,0)
	_ = stop
	observe(def,unknown,rec[0],Text("no-effect"),false,1)
	// Repeated roots and siblings using one template are distinct by
	// ordinal. They are not deduplicated by template or action CID.
	double:=define("double roots",templates,List(Int(0),Int(0)),8)
	other,dr:=step(double,cid.Undef,cid.Undef,nil,2,true)
	if dr[0].Equals(dr[1]) || dr[0].Equals(first){t.Fatal("root identity collision")}
	step(double,other,s,[]cid.Cid{p},0,false)
	step(double,ab,cid.Undef,nil,0,false)
	dupTemplate:=template("spawn twins",program(nil,op("constant",List(Int(1),Int(1)))),f.provider.policy)
	twins:=define("twins",[]cid.Cid{dupTemplate,templates[2]},List(Int(0)),4)
	tf,tr:=step(twins,cid.Undef,cid.Undef,nil,1,true)
	_,siblings:=observe(twins,tf,tr[0],Null(),false,2)
	if siblings[0].Equals(siblings[1]){t.Fatal("siblings reused activation identity")}
	// A self-selecting template creates new activations until the
	// accepted allocation budget is exhausted. It never needs a CID cycle.
	loop:=template("repeat",program(nil,op("constant",List(Int(0)))),f.provider.policy)
	bounded:=define("bounded loop",[]cid.Cid{loop},List(Int(0)),2)
	lf,lr:=step(bounded,cid.Undef,cid.Undef,nil,1,true)
	lf,lr=observe(bounded,lf,lr[0],Bool(true),false,1)
	ls,lp:=complete(lr[0],Bool(true),false)
	step(bounded,lf,ls,[]cid.Cid{lp},0,false)
	for _,value:=range []Value{Int(0),List(Int(7)),List(Int(0),Text("bad"))}{
		bad:=template("bad expansion",program(nil,op("constant",value)),f.provider.policy)
		bd:=define("bad run",[]cid.Cid{bad},List(Int(0)),4)
		bf,br:=step(bd,cid.Undef,cid.Undef,nil,1,true)
		bs,bp:=complete(br[0],Bool(true),false)
		step(bd,bf,bs,[]cid.Cid{bp},0,false)
	}
	step(define("bad root",templates,List(Int(99)),4),cid.Undef,cid.Undef,nil,0,false)
	t.Logf("dynamic rework/inspection loop, fork, duplicate suppression, mixed cryptography and bounded self-expansion; converged frontier %s",ab)
}
