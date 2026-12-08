//go:build !wasip1

package gridmachine

import (
	"context"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"
)

// Independent experiment: a continuation describes its exact executable,
// input bindings, and dependency activation identities. No template table.
// This is the pure candidate-creation boundary, not an acceptance journal.
type descriptionFixture struct { h horizontalFixture }

type descriptionCandidate struct {
	executable cid.Cid
	bindings, dependencies []Value
}

func (f descriptionFixture) decode(v Value)(descriptionCandidate,error){
	bad:=func()(descriptionCandidate,error){return descriptionCandidate{},fmt.Errorf("invalid continuation description")}
	if !horizontalList(v,"continuation-description/experiment-1",4) ||
		!cryptoFixtureLinks(v,1,2) || v.List[2].Kind!=ValueList ||
		v.List[3].Kind!=ValueList || len(v.List[2].List)>16 || len(v.List[3].List)>16{
		return bad()
	}
	c:=descriptionCandidate{v.List[1].CID,v.List[2].List,v.List[3].List}
	last:=""
	for _,b:=range c.bindings{
		if b.Kind!=ValueList || len(b.List)!=2 || b.List[0].Kind!=ValueText ||
			b.List[0].Text<=last {return bad()}
		last=b.List[0].Text
	}
	seen:=map[string]bool{}
	for _,dep:=range c.dependencies{
		if dep.Kind!=ValueCID || !dep.CID.Defined() || seen[dep.CID.KeyString()]{return bad()}
		seen[dep.CID.KeyString()]=true
	}
	return c,nil
}

func (f descriptionFixture) activation(run cid.Cid,description Value,parent,observation cid.Cid,ordinal int)(cid.Cid,error){
	if !run.Defined() || ordinal<0 || ordinal>7 ||
		parent.Defined()!=observation.Defined(){return cid.Undef,fmt.Errorf("invalid activation context")}
	if _,err:=f.decode(description);err!=nil{return cid.Undef,err}
	desc,err:=f.h.put(description);if err!=nil{return cid.Undef,err}
	return f.h.put(List(Text("described-activation/experiment-1"),Link(run),
		Link(desc),causalOptional(parent),causalOptional(observation),Int(int64(ordinal))))
}

// The caller supplies its trusted selected activation/result map and
// already accepted observation. Presence in CAS alone conveys no authority.
// A candidate's dependencies must name existing activations in this run;
// an undefined result is a pending dependency, not a completed one.
// The caller must accept the entire returned candidate set atomically.
func (f descriptionFixture) expand(run,activation,observation cid.Cid,selected map[string]cid.Cid)([]cid.Cid,error){
	return f.expandMode(run,activation,observation,selected,false)
}

func (f descriptionFixture) expandMode(run,activation,observation cid.Cid,selected map[string]cid.Cid,batch bool)([]cid.Cid,error){
	bad:=func(s string)([]cid.Cid,error){return nil,fmt.Errorf("%s",s)}
	if len(selected)>32{return bad("selected activation budget exceeded")}
	if _,ok:=selected[activation.KeyString()];!ok{return bad("activation not selected")}
	a,err:=f.h.get(activation)
	if err!=nil || !horizontalList(a,"described-activation/experiment-1",6) ||
		!cryptoFixtureLinks(a,1,3) || !a.List[1].CID.Equals(run){
		return bad("wrong activation run")
	}
	v,err:=f.h.get(a.List[2].CID);if err!=nil{return nil,err}
	c,err:=f.decode(v);if err!=nil{return nil,err}
	// An observation is a typed immutable result selected by the caller.
	// Authentication and semantic acceptance are external to this test.
	o,err:=f.h.get(observation)
	if err!=nil || !horizontalList(o,"described-observation/experiment-1",3) ||
		!cryptoFixtureLinks(o,1,2) || !o.List[1].CID.Equals(activation){
		return bad("observation does not name activation")
	}
	if !selected[activation.KeyString()].Equals(observation){
		return bad("observation not selected")
	}
	known:=func(id cid.Cid)(cid.Cid,error){
		result,ok:=selected[id.KeyString()]
		if !ok{return cid.Undef,fmt.Errorf("dependency not in selected run")}
		x,err:=f.h.get(id)
		if err!=nil || !horizontalList(x,"described-activation/experiment-1",6) ||
			!cryptoFixtureLinks(x,1,3) || !x.List[1].CID.Equals(run){
			return cid.Undef,fmt.Errorf("dependency belongs to another run")
		}
		return result,nil
	}
	deps:=make([]Value,len(c.dependencies))
	for i,dep:=range c.dependencies{
		result,err:=known(dep.CID)
		if err!=nil{return nil,err}
		if !result.Defined(){return bad("dependency still pending")}
		r,err:=f.h.get(result)
		if err!=nil || !horizontalList(r,"described-observation/experiment-1",3) ||
			!cryptoFixtureLinks(r,1,2) || !r.List[1].CID.Equals(dep.CID){return bad("wrong dependency observation")}
		deps[i]=r.List[2]
	}
	// User bindings are a separate value, so an application cannot shadow
	// the runtime's self/activation/observation/dependency bindings.
	r,err:=Run(f.h.ctx,f.h.store,RunRequest{Descriptor:c.executable,
		Initial:State{Data:map[string]Value{
			"self":Link(c.executable),"activation":Link(activation),
			"inputs":List(c.bindings...),"observation":o.List[2],
			"dependencies":List(deps...),
		}},Fuel:10000,MaxSteps:1000})
	if err!=nil || r.Outcome.Kind!=OutcomeHalt || len(r.State.Stack)!=1 ||
		r.State.Stack[0].Kind!=ValueList || len(r.State.Stack[0].List)>8{
		return bad("expansion must return one bounded description list")
	}
	children:=r.State.Stack[0].List
	if len(selected)+len(children)>32{return bad("activation budget exhausted")}
	if batch{
		return f.resolveBatch(run,activation,observation,children,known)
	}
	// Validate the whole output before materializing any new activation.
	for _,child:=range children{
		c,err:=f.decode(child);if err!=nil{return nil,err}
		for _,dep:=range c.dependencies{if _,err:=known(dep.CID);err!=nil{return nil,err}}
	}
	out:=make([]cid.Cid,len(children))
	for i,child:=range children{
		id,err:=f.activation(run,child,activation,observation,i)
		if err!=nil{return nil,err}
		out[i]=id
	}
	return out,nil
}

func TestCompleteContinuationDescriptions(t *testing.T){
	ctx:=context.Background()
	store,err:=OpenDirectoryStore(t.TempDir());if err!=nil{t.Fatal(err)}
	kernel,err:=BootstrapV1(ctx,store);if err!=nil{t.Fatal(err)}
	h:=horizontalFixture{ctx,store,kernel.Protocols}
	f:=descriptionFixture{h}
	put:=func(v Value)cid.Cid{return restartPut(t,h,v)}
	raw:=func(s string)cid.Cid{return putRawBlock(t,ctx,store,[]byte(s))}
	op:=func(name string,args ...Value)Instruction{
		t.Helper();id,ok:=kernel.Module(name);if !ok{t.Fatalf("missing %s",name)}
		return Instruction{Opcode:id,Operands:args}
	}
	program:=func(code ...Instruction)cid.Cid{
		t.Helper();image,err:=Assemble(ctx,store,Assembly{Profile:kernel.Protocols.Profile,
			Environment:kernel.Protocols.Environment,StaticData:kernel.StaticData,Instructions:code})
		if err!=nil{t.Fatal(err)};return image.Descriptor
	}
	desc:=func(exec cid.Cid,bindings,deps Value)Value{
		return List(Text("continuation-description/experiment-1"),Link(exec),bindings,deps)
	}
	// Portable code builds a complete self-reference using the runtime
	// self binding, preserves the input bindings, and adds the current
	// activation as a causal dependency. No executable CID cycle.
	self:=program(op("list-new"),op("constant",Text("continuation-description/experiment-1")),op("list-append"),
		op("global-get",Text("self")),op("list-append"),op("global-get",Text("inputs")),op("list-append"),
		op("list-new"),op("global-get",Text("activation")),op("list-append"),op("list-append"),
		op("global-put",Text("child")),op("list-new"),op("global-get",Text("child")),op("list-append"))
	// This module forwards complete descriptions supplied in a selected
	// observation. It has no embedded child executable CID or table.
	selectRuntime:=program(op("global-get",Text("observation")))
	run:=raw("description experiment/run-1")
	bindings:=List(List(Text("lot"),Text("in-house assembly lot 1")))
	activate:=func(run cid.Cid,v Value,ordinal int)cid.Cid{
		t.Helper();id,err:=f.activation(run,v,cid.Undef,cid.Undef,ordinal);if err!=nil{t.Fatal(err)};return id
	}
	root:=activate(run,desc(selectRuntime,List(),List()),0)
	other:=activate(run,desc(self,bindings,List()),1)
	// The second executable is built AFTER the run's initial activations.
	// Its exact CID is neither in the run block nor in the selector module.
	late:=program(op("constant",List()))
	selected:=map[string]cid.Cid{root.KeyString():cid.Undef,other.KeyString():cid.Undef}
	observe:=func(activation cid.Cid,value Value)cid.Cid{
		t.Helper();id:=put(List(Text("described-observation/experiment-1"),Link(activation),value))
		selected[activation.KeyString()]=id;return id
	}
	lateDescription:=desc(late,bindings,List(Link(root),Link(other)))
	obs:=observe(root,List(lateDescription))
	children,err:=f.expand(run,root,obs,selected)
	if err!=nil || len(children)!=1{t.Fatalf("dynamic description rejected: %v",err)}
	replay,err:=f.expand(run,root,obs,selected)
	if err!=nil || !causalJournalSame(children,replay){t.Fatal("candidate replay changed identity")}
	child:=children[0]
	selected[child.KeyString()]=cid.Undef
	childObs:=observe(child,Null())
	// A dependency was known when the candidate was created, but it
	// is not yet satisfied. The child must not execute prematurely.
	if _,err:=f.expand(run,child,childObs,selected);err==nil{t.Fatal("executed with pending dependency")}
	o:=observe(other,Text("inspection complete"))
	next,err:=f.expand(run,other,o,selected)
	if err!=nil || len(next)!=1 || next[0].Equals(other){t.Fatalf("self activation failed: %v",err)}
	a,err:=h.get(next[0]);if err!=nil{t.Fatal(err)}
	v,err:=h.get(a.List[2].CID);if err!=nil{t.Fatal(err)}
	c,err:=f.decode(v)
	if err!=nil || !c.executable.Equals(self) || len(c.dependencies)!=1 ||
		!c.dependencies[0].CID.Equals(other) || len(c.bindings)!=1 ||
		c.bindings[0].List[1].Text!="in-house assembly lot 1"{t.Fatal("incomplete self description")}
	out,err:=f.expand(run,child,childObs,selected)
	if err!=nil || len(out)!=0{t.Fatalf("late selected executable failed: %v",err)}
	// Independent activations of an identical description remain distinct.
	if activate(run,desc(self,bindings,List()),2).Equals(other){t.Fatal("ordinal did not distinguish instances")}
	foreign:=activate(raw("description experiment/run-2"),desc(self,bindings,List()),0)
	selected[foreign.KeyString()]=cid.Undef
	for _,bad:=range []Value{
		desc(late,bindings,List(Link(foreign))),
		desc(late,bindings,List(Link(raw("not a selected activation")))),
		desc(late,bindings,List(Link(other),Link(other))),
		desc(late,List(List(Text("x"),Int(1)),List(Text("x"),Int(2))),List()),
		List(Int(0)),
	}{
		ob:=observe(root,List(lateDescription,bad))
		out,err:=f.expand(run,root,ob,selected)
		if err==nil || len(out)!=0{t.Fatal("invalid child was partly emitted")}
	}
	t.Logf("complete continuation descriptions: late executable %s, runtime self-reference, explicit multi-parent dependencies and deterministic candidate identity",late)
}
