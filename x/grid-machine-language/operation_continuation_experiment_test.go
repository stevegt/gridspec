//go:build !wasip1

package gridmachine

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"
)

// This is a host-driven composition experiment using the frozen v1
// executor. Neither v1 fuel nor the fixture's bounds are a proposed
// economic unit or part of a new general step interface.
func TestIndependentOperationAndContinuation(t *testing.T){
	open:=func()*DirectoryStore{
		t.Helper();s,err:=OpenDirectoryStore(t.TempDir());if err!=nil{t.Fatal(err)};return s
	}
	client,provider:=open(),open()
	ownerKey,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
	pub,private,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	ownerPub:=elliptic.Marshal(elliptic.P256(),ownerKey.X,ownerKey.Y)
	cf,pf:=restartSetup(t,client,ownerPub,pub),restartSetup(t,provider,ownerPub,pub)
	h,ph:=cf.j.g.crypto.h,pf.j.g.crypto.h
	put:=func(v Value)cid.Cid{return restartPut(t,h,v)}
	raw:=func(s string)cid.Cid{return putRawBlock(t,h.ctx,client,[]byte(s))}
	type instruction struct{name string;args []Value}
	op:=func(name string,args ...Value)instruction{return instruction{name,args}}
	program:=func(h horizontalFixture,labels []Label,code ...instruction)cid.Cid{
		t.Helper()
		k,err:=BootstrapV1(h.ctx,h.store);if err!=nil{t.Fatal(err)}
		ops:=make([]Instruction,len(code))
		for i,c:=range code{
			module,ok:=k.Module(c.name);if !ok{t.Fatalf("missing module %s",c.name)}
			ops[i]=Instruction{Opcode:module,Operands:c.args}
		}
		image,err:=Assemble(h.ctx,h.store,Assembly{Profile:k.Protocols.Profile,Environment:k.Protocols.Environment,
			StaticData:k.StaticData,Instructions:ops,Labels:labels})
		if err!=nil{t.Fatal(err)};return image.Descriptor
	}
	run:=func(h horizontalFixture,exec cid.Cid,bindings map[string]Value)(Value,error){
		r,err:=Run(h.ctx,h.store,RunRequest{Descriptor:exec,Initial:State{Data:bindings},Fuel:10000,MaxSteps:1000})
		if err!=nil{return Value{},err}
		if r.Outcome.Kind!=OutcomeHalt || len(r.State.Stack)!=1{return Value{},fmt.Errorf("unexpected executable outcome %v",r.Outcome.Kind)}
		return r.State.Stack[0],nil
	}
	copyBlocks:=func(src,dst horizontalFixture,ids ...cid.Cid){
		t.Helper()
		for _,id:=range ids{
			b,err:=readExact(src.ctx,src.store,id);if err!=nil{t.Fatal(err)}
			if err:=dst.store.Put(dst.ctx,id,b);err!=nil{t.Fatal(err)}
		}
	}
	protocol:=raw("inspection request/experiment-1")
	nonce:=raw("inspection invocation 1")
	otherNonce:=raw("inspection invocation 2")
	request:=put(List(Text("independent-operation/experiment-1"),Link(protocol),Link(nonce),
		Text("in-house assembly lot 1")))
	otherRequest:=put(List(Text("independent-operation/experiment-1"),Link(protocol),
		Link(otherNonce),Text("in-house assembly lot 1")))
	terminal:=program(h,nil,op("constant",List()))
	desc:=func(action string)Value{
		return List(Text("continuation-description/experiment-1"),Link(terminal),
			List(List(Text("task"),Text(action))),List())
	}
	// Exact correlation and result selection are ordinary portable code.
	// The returned child describes a synthetic local computation, not an
	// authorized real-world effect. Indices are zero-based.
	handler:=func(pass,fail string)cid.Cid{
		return program(h,[]Label{{Name:"matched",Index:8},{Name:"pass",Index:16},{Name:"done",Index:17}},
			op("global-get",Text("observation")),op("constant",Int(1)),op("list-get"),
			op("global-get",Text("request")),op("equal"),op("branch-if",Text("matched")),
			op("constant",List(Text("not-matched"),List())),op("jump",Text("done")),
			op("global-get",Text("observation")),op("constant",Int(2)),op("list-get"),
			op("constant",Int(42)),op("equal"),op("branch-if",Text("pass")),
			op("constant",List(Text("matched"),List(desc(fail)))),op("jump",Text("done")),
			op("constant",List(Text("matched"),List(desc(pass)))),
			op("constant",Bool(true)),op("drop"))
	}
	manufacturing:=handler("release assembly","rework assembly")
	engineering:=handler("retain design","investigate design")
	// The local dependency names the operation request, not the
	// activation of a provider executable or the handler itself.
	local:=func(exec cid.Cid)cid.Cid{
		return put(List(Text("independent-handler/experiment-1"),Link(exec),
			List(List(Text("request"),Link(request))),List(Link(request))))
	}
	a,b:=local(manufacturing),local(engineering)
	if a.Equals(b){t.Fatal("distinct local handlers collapsed")}
	copyBlocks(h,ph,protocol,nonce,request)
	for _,id:=range []cid.Cid{a,b,manufacturing,engineering,terminal}{
		if _,err:=provider.Get(ph.ctx,id);err==nil{t.Fatal("provider unexpectedly has private continuation")}
	}
	// Provider code knows only the operation and its own result.
	inspect:=program(ph,nil,op("list-new"),op("constant",Text("independent-observation/experiment-1")),op("list-append"),
		op("global-get",Text("request")),op("list-append"),op("global-get",Text("measurement")),op("list-append"))
	observe:=func(request cid.Cid,measurement int64)(cid.Cid,cid.Cid){
		t.Helper()
		req,err:=ph.get(request)
		if err!=nil || !horizontalList(req,"independent-operation/experiment-1",4) ||
			!cryptoFixtureLinks(req,1,3) || !req.List[1].CID.Equals(protocol){
			t.Fatal("provider request missing or invalid")
		}
		v,err:=run(ph,inspect,map[string]Value{"request":Link(request),"measurement":Int(measurement)})
		if err!=nil{t.Fatal(err)}
		o:=restartPut(t,ph,v)
		s,p:=restartSign(t,pf,pf.provider,cid.Undef,o,func(msg []byte)([]byte,error){return ed25519.Sign(private,msg),nil})
		copyBlocks(ph,h,o,s,p)
		return s,p
	}
	evaluate:=func(local,statement,proof cid.Cid)(Value,error){
		s,err:=cf.j.g.crypto.authorize(cf.provider.policy,statement,[]cid.Cid{proof});if err!=nil{return Value{},err}
		observation,err:=h.get(s.List[6].CID);if err!=nil{return Value{},err}
		if !horizontalList(observation,"independent-observation/experiment-1",3) ||
			!cryptoFixtureLinks(observation,1,2) || observation.List[2].Kind!=ValueInt{
			return Value{},fmt.Errorf("invalid observation shape")
		}
		v,err:=h.get(local);if err!=nil{return Value{},err}
		if !horizontalList(v,"independent-handler/experiment-1",4) ||
			!cryptoFixtureLinks(v,1,2) || v.List[2].Kind!=ValueList || len(v.List[2].List)!=1 ||
			v.List[3].Kind!=ValueList || len(v.List[3].List)!=1{
			return Value{},fmt.Errorf("invalid local handler shape")
		}
		binding:=v.List[2].List[0]
		if binding.Kind!=ValueList || len(binding.List)!=2 ||
			binding.List[0].Kind!=ValueText || binding.List[0].Text!="request" ||
			!cryptoFixtureLinks(binding,1,2) || !cryptoFixtureLinks(v.List[3],0,1) ||
			!binding.List[1].CID.Equals(v.List[3].List[0].CID){
			return Value{},fmt.Errorf("inconsistent request binding")
		}
		return run(h,v.List[1].CID,map[string]Value{"request":binding.List[1],"observation":observation})
	}
	check:=func(local,s,p cid.Cid,want Value){
		t.Helper();v,err:=evaluate(local,s,p);if err!=nil{t.Fatal(err)}
		got,err:=h.put(v);if err!=nil{t.Fatal(err)}
		if !got.Equals(put(want)){t.Fatalf("wrong handler output: %v",v)}
	}
	s,p:=observe(request,42)
	check(a,s,p,List(Text("matched"),List(desc("release assembly"))))
	check(b,s,p,List(Text("matched"),List(desc("retain design"))))
	check(a,s,p,List(Text("matched"),List(desc("release assembly"))))
	negative,np:=observe(request,41)
	check(a,negative,np,List(Text("matched"),List(desc("rework assembly"))))
	check(b,negative,np,List(Text("matched"),List(desc("investigate design"))))
	copyBlocks(h,ph,otherNonce,otherRequest)
	wrong,wp:=observe(otherRequest,42)
	check(a,wrong,wp,List(Text("not-matched"),List()))
	if _,err:=evaluate(a,s,wp);err==nil{t.Fatal("accepted unrelated proof")}
	t.Logf("same signed observation %s for request %s: independent handlers %s and %s; provider lacks their blocks",s,request,a,b)
}
