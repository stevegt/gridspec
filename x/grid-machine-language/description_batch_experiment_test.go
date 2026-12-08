//go:build !wasip1

package gridmachine

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/ipfs/go-cid"
)

// Resolve construction-local references in a portable expansion result.
// Each item is [name, complete description]; dependencies may name an
// already selected activation by CID or an earlier item by local name.
// Names never identify executables and are not stored in the resolved
// activation descriptions. Forward references and cycles are rejected.
// On error immutable unselected blocks may remain, but no candidate set
// or accepted head is returned.
func (f descriptionFixture) resolveBatch(run,parent,observation cid.Cid,items []Value,
	known func(cid.Cid)(cid.Cid,error))([]cid.Cid,error){
	names:=map[string]cid.Cid{}
	out:=make([]cid.Cid,0,len(items))
	for ordinal,item:=range items{
		if item.Kind!=ValueList || len(item.List)!=2 || item.List[0].Kind!=ValueText ||
			item.List[0].Text=="" || len(item.List[0].Text)>64{
			return nil,fmt.Errorf("invalid batch item name")
		}
		name:=item.List[0].Text
		if _,exists:=names[name];exists{return nil,fmt.Errorf("duplicate batch item name")}
		v:=item.List[1]
		if !horizontalList(v,"continuation-description/experiment-1",4) ||
			!cryptoFixtureLinks(v,1,2) || v.List[3].Kind!=ValueList || len(v.List[3].List)>16{
			return nil,fmt.Errorf("invalid batch description")
		}
		deps:=make([]Value,len(v.List[3].List))
		for i,dep:=range v.List[3].List{
			switch dep.Kind{
			case ValueCID:
				if !dep.CID.Defined(){return nil,fmt.Errorf("undefined dependency")}
				if _,err:=known(dep.CID);err!=nil{return nil,err}
				deps[i]=dep
			case ValueText:
				id,ok:=names[dep.Text]
				if !ok{return nil,fmt.Errorf("dependency must name an earlier batch item")}
				deps[i]=Link(id)
			default:return nil,fmt.Errorf("invalid dependency reference")
			}
		}
		resolved:=List(v.List[0],v.List[1],v.List[2],List(deps...))
		id,err:=f.activation(run,resolved,parent,observation,ordinal)
		if err!=nil{return nil,err}
		names[name]=id
		out=append(out,id)
	}
	return out,nil
}

func TestDurableDynamicForkJoin(t *testing.T){
	path:=t.TempDir()
	open:=func()*DirectoryStore{t.Helper();s,err:=OpenDirectoryStore(path);if err!=nil{t.Fatal(err)};return s}
	store:=open()
	ownerKey,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
	pub,providerKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	ownerPub:=elliptic.Marshal(elliptic.P256(),ownerKey.X,ownerKey.Y)
	f:=restartSetup(t,store,ownerPub,pub)
	h:=f.j.g.crypto.h
	kernel,err:=BootstrapV1(h.ctx,store);if err!=nil{t.Fatal(err)}
	put:=func(v Value)cid.Cid{return restartPut(t,h,v)}
	raw:=func(s string)cid.Cid{return putRawBlock(t,h.ctx,store,[]byte(s))}
	op:=func(name string,args ...Value)Instruction{
		t.Helper();id,ok:=kernel.Module(name);if !ok{t.Fatalf("missing %s",name)}
		return Instruction{Opcode:id,Operands:args}
	}
	program:=func(labels []Label,code ...Instruction)cid.Cid{
		t.Helper();image,err:=Assemble(h.ctx,store,Assembly{Profile:kernel.Protocols.Profile,
			Environment:kernel.Protocols.Environment,StaticData:kernel.StaticData,Instructions:code,Labels:labels})
		if err!=nil{t.Fatal(err)};return image.Descriptor
	}
	desc:=func(exec cid.Cid,bindings,deps Value)Value{
		return List(Text("continuation-description/experiment-1"),Link(exec),bindings,deps)
	}
	item:=func(name string,v Value)Value{return List(Text(name),v)}
	run:=put(List(Text("description-batch-run/experiment-1"),Link(raw("dynamic fork/join/"+f.owner.credential.String()))))
	df:=descriptionFixture{h}
	selector:=program(nil,op("global-get",Text("observation")))
	terminal:=program(nil,op("constant",List()))
	root,err:=df.activation(run,desc(selector,List(),List()),cid.Undef,cid.Undef,0);if err!=nil{t.Fatal(err)}
	second,err:=df.activation(run,desc(selector,List(),List()),cid.Undef,cid.Undef,1);if err!=nil{t.Fatal(err)}
	journal:=func()descriptionJournal{
		s:=open();r:=restartSetup(t,s,ownerPub,pub)
		return descriptionJournal{descriptionFixture{r.j.g.crypto.h},r.j.g.crypto,s,run,
			r.owner.policy,r.provider.policy,[]cid.Cid{root,second},true}
	}
	signOwner:=func(msg []byte)([]byte,error){digest:=sha256.Sum256(msg);return ecdsa.SignASN1(rand.Reader,ownerKey,digest[:])}
	signProvider:=func(msg []byte)([]byte,error){return ed25519.Sign(providerKey,msg),nil}
	complete:=func(id,ticket cid.Cid,value Value)(cid.Cid,cid.Cid){
		observation:=put(List(Text("described-observation/experiment-1"),Link(id),value))
		payload:=put(List(Text("description-result/experiment-1"),Link(ticket),Link(observation)))
		return restartSign(t,f,f.provider,cid.Undef,payload,signProvider)
	}
	wrap:=func(prev,before,after,input cid.Cid,proofs,children []cid.Cid)cid.Cid{
		data:=put(List(Text("description-acceptance/experiment-1"),Link(run),causalOptional(prev),
			causalOptional(before),Link(after),causalOptional(input),causalJournalLinks(proofs),causalJournalLinks(children)))
		s,p:=restartSign(t,f,f.owner,prev,data,signOwner)
		return put(List(Text("description-acceptance-proof/experiment-1"),Link(s),List(Link(p))))
	}
	replay:=func(head cid.Cid)descriptionView{
		t.Helper();v,err:=journal().replay(head);if err!=nil{t.Fatal(err)};return v
	}
	propose:=func(prev,input cid.Cid,proofs []cid.Cid)(cid.Cid,descriptionView,[]cid.Cid){
		t.Helper();j:=journal();v:=replay(prev);next,children,err:=j.reduce(v,input,proofs);if err!=nil{t.Fatal(err)}
		return wrap(prev,v.frontier,next.frontier,input,proofs,children),next,children
	}
	commit:=func(prev,id cid.Cid){t.Helper();if err:=journal().commit(prev,id);err!=nil{t.Fatal(err)}}
	check:=func(head cid.Cid,ready ...cid.Cid)descriptionView{
		t.Helper();id,err:=journal().read();if err!=nil || !id.Equals(head){t.Fatalf("wrong selected head: %v",err)}
		v:=replay(id);if len(v.ready)!=len(ready){t.Fatalf("ready=%v expected=%v",v.ready,ready)}
		for _,want:=range ready{if !v.ready[want.KeyString()].Defined(){t.Fatal("missing ready operation")}}
		return v
	}
	initial,_,_:=propose(cid.Undef,cid.Undef,nil);commit(cid.Undef,initial)
	start:=check(initial,root,second)
	// Exact executables selected after initialization. The join executes
	// portable code against the ordered dependency results, not just a
	// count of returned messages. Only exact expected values release work.
	release:=program(nil,op("constant",List()))
	join:=program([]Label{{Name:"pass",Index:6},{Name:"done",Index:7}},
		op("global-get",Text("dependencies")),op("constant",List(Int(20),Int(10),Int(40))),
		op("equal"),op("branch-if",Text("pass")),op("constant",List()),op("jump",Text("done")),
		op("constant",List(item("release",desc(release,List(),List())))),
		op("constant",Bool(true)),op("drop"))
	worker:=func(lot string)Value{return desc(terminal,List(List(Text("lot"),Text(lot))),List())}
	batch:=List(item("a",worker("connector lot A")),item("b",worker("bulk cable lot B")),
		item("c",worker("connector lot C")),item("join",desc(join,List(),List(Text("a"),Text("b"),Text("c")))))
	input,proof:=complete(root,start.ready[root.KeyString()],batch)
	a,av,children:=propose(initial,input,[]cid.Cid{proof})
	if len(children)!=4{t.Fatal("expected runtime-created fork and join")}
	check(initial,root,second)
	falseAcceptance:=wrap(initial,start.frontier,av.frontier,input,[]cid.Cid{proof},children[:3])
	if err:=journal().commit(initial,falseAcceptance);err==nil{t.Fatal("accepted incomplete batch")}
	commit(initial,a)
	fork:=check(a,second,children[0],children[1],children[2])
	resolved,err:=journal().load(children[3]);if err!=nil{t.Fatal(err)}
	for i,dep:=range resolved.dependencies{if !dep.CID.Equals(children[i]){t.Fatal("join dependency not resolved to exact activation")}}
	if len(resolved.dependencies)!=3 || !resolved.executable.Equals(join){t.Fatal("wrong resolved join")}
	// Another batch independently uses the same local names. The names
	// have no meaning outside that one expansion.
	otherBatch:=List(item("a",worker("second connector lot")),item("join",desc(terminal,List(),List(Text("a")))))
	s2,p2:=complete(second,fork.ready[second.KeyString()],otherBatch)
	b,_,other:=propose(a,s2,[]cid.Cid{p2});commit(a,b)
	if len(other)!=2 || other[0].Equals(children[0]){t.Fatal("batch identity collision")}
	current:=check(b,children[0],children[1],children[2],other[0])
	foreign,fp:=complete(children[3],current.ready[other[0].KeyString()],Bool(true))
	if _,_,err:=journal().reduce(current,foreign,[]cid.Cid{fp});err==nil{t.Fatal("accepted wrong batch ticket")}
	// Completing all members of one batch never enables the other join.
	os,oprf:=complete(other[0],current.ready[other[0].KeyString()],Int(20))
	c,_,_:=propose(b,os,[]cid.Cid{oprf});commit(b,c)
	v:=check(c,children[0],children[1],children[2],other[1])
	os,oprf=complete(other[1],v.ready[other[1].KeyString()],Null())
	c2,_,_:=propose(c,os,[]cid.Cid{oprf});commit(c,c2)
	v=check(c2,children[0],children[1],children[2])
	stmts,proofs:=make([]cid.Cid,3),make([]cid.Cid,3)
	for i,qty:=range []int64{20,10,40}{stmts[i],proofs[i]=complete(children[i],v.ready[children[i].KeyString()],Int(qty))}
	head:=c2
	for i:=0;i<3;i++{
		next,_,_:=propose(head,stmts[i],[]cid.Cid{proofs[i]});commit(head,next);head=next
		if i<2{
			remaining:=append([]cid.Cid(nil),children[i+1:3]...);check(head,remaining...)
		}
	}
	joined:=check(head,children[3])
	reverse:=c2
	for i:=2;i>=0;i--{reverse,_,_=propose(reverse,stmts[i],[]cid.Cid{proofs[i]})}
	alt:=replay(reverse)
	if !alt.frontier.Equals(joined.frontier) || !alt.ready[children[3].KeyString()].Equals(joined.ready[children[3].KeyString()]){
		t.Fatal("arrival order changed final frontier or join ticket")
	}
	js,jp:=complete(children[3],joined.ready[children[3].KeyString()],Null())
	joinedHead,_,released:=propose(head,js,[]cid.Cid{jp})
	if len(released)!=1{t.Fatal("portable join failed to release work from exact values")}
	commit(head,joinedHead)
	rv:=check(joinedHead,released[0])
	rs,rp:=complete(released[0],rv.ready[released[0].KeyString()],Null())
	done,_,_:=propose(joinedHead,rs,[]cid.Cid{rp});commit(joinedHead,done)
	final:=check(done)
	if len(final.ids)!=9{t.Fatalf("expected nine activations, got %d",len(final.ids))}
	// A completed group with different quantities does not release work.
	bad, bp:=complete(children[0],v.ready[children[0].KeyString()],Int(19))
	mismatch,_,_:=propose(c2,bad,[]cid.Cid{bp})
	for i:=1;i<3;i++{mismatch,_,_=propose(mismatch,stmts[i],[]cid.Cid{proofs[i]})}
	mv:=replay(mismatch)
	ms,mp:=complete(children[3],mv.ready[children[3].KeyString()],Null())
	_,_,none:=propose(mismatch,ms,[]cid.Cid{mp})
	if len(none)!=0{t.Fatal("wrong quantities released work")}
	// Malformed same-batch references fail the whole transition.
	for _,badBatch:=range []Value{
		List(item("a",worker("lot")),item("a",worker("duplicate"))),
		List(item("a",desc(terminal,List(),List(Text("a"))))),
		List(item("a",desc(terminal,List(),List(Text("later")))),item("later",worker("lot"))),
		List(item("a",worker("lot")),item("join",desc(join,List(),List(Text("a"),Text("a"))))),
		List(item("a",desc(terminal,List(),List(Link(raw("unselected dependency")))))),
	}{
		s,p:=complete(root,start.ready[root.KeyString()],badBatch)
		next,out,err:=journal().reduce(start,s,[]cid.Cid{p})
		if err==nil || len(out)!=0 || !next.frontier.Equals(start.frontier){t.Fatal("invalid batch partially accepted")}
	}
	check(done)
	t.Logf("durable dynamic fork/join: independent 3- and 1-member batches, exact dependency values, order convergence, invalid reference rejection; frontier %s",final.frontier)
}
