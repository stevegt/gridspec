//go:build !wasip1

package gridmachine

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/ipfs/go-cid"
)

// The selected head commits to complete descriptions and signed evidence.
// The run, initial roots and authority policies are trusted local inputs.
// No executable table or secret key is part of this reducer.
type descriptionJournal struct {
	f descriptionFixture
	crypto cryptoFixture
	store *DirectoryStore
	run, ownerPolicy, providerPolicy cid.Cid
	roots []cid.Cid
	batch bool // locally selected experimental grammar; bound by the run block
}

type descriptionView struct {
	selected map[string]cid.Cid
	ids []cid.Cid
	ready map[string]cid.Cid
	frontier cid.Cid
}

type descriptionEntry struct {
	previous, before, after, statement cid.Cid
	proofs, children []cid.Cid
}

func (j descriptionJournal) load(id cid.Cid)(descriptionCandidate,error){
	a,err:=j.f.h.get(id)
	if err!=nil || !horizontalList(a,"described-activation/experiment-1",6) ||
		!cryptoFixtureLinks(a,1,3) || !a.List[1].CID.Equals(j.run){
		return descriptionCandidate{},fmt.Errorf("activation not in selected run")
	}
	d,err:=j.f.h.get(a.List[2].CID)
	if err!=nil{return descriptionCandidate{},err}
	return j.f.decode(d)
}

// A ready ticket identifies the activation and exact accepted dependency
// observations. A signature on a bare result does not establish that the
// provider used the dependency snapshot. Tickets are derived, not a
// separately updated mutable queue.
func (j descriptionJournal) materialize(v descriptionView)(descriptionView,error){
	if len(v.ids)>32{return descriptionView{},fmt.Errorf("activation budget exceeded")}
	sort.Slice(v.ids,func(a,b int)bool{return bytes.Compare(v.ids[a].Bytes(),v.ids[b].Bytes())<0})
	values:=make([]Value,0,len(v.ids))
	tickets:=make([]Value,0,len(v.ids))
	v.ready=map[string]cid.Cid{}
	for _,id:=range v.ids{
		result,ok:=v.selected[id.KeyString()]
		if !ok{return descriptionView{},fmt.Errorf("missing selected slot")}
		c,err:=j.load(id);if err!=nil{return descriptionView{},err}
		ready:=!result.Defined()
		deps:=make([]Value,len(c.dependencies))
		for i,dep:=range c.dependencies{
			value,ok:=v.selected[dep.CID.KeyString()]
			if !ok{return descriptionView{},fmt.Errorf("missing selected dependency")}
			ready=ready && value.Defined()
			deps[i]=causalOptional(value)
		}
		if ready{
			ticket,err:=j.f.h.put(List(Text("description-ready/experiment-1"),Link(j.run),
				Link(id),Link(j.providerPolicy),List(deps...)))
			if err!=nil{return descriptionView{},err}
			v.ready[id.KeyString()]=ticket
			tickets=append(tickets,Link(ticket))
		}
		values=append(values,List(Link(id),causalOptional(result)))
	}
	id,err:=j.f.h.put(List(Text("description-journal-frontier/experiment-1"),Link(j.run),
		Link(j.providerPolicy),List(values...),List(tickets...)))
	if err!=nil{return descriptionView{},err}
	v.frontier=id
	return v,nil
}

// Reduce an already verified local view. An observation becomes selected
// together with its expansion, not before. The owner must separately
// approve the complete resulting candidate set.
func (j descriptionJournal) reduce(before descriptionView,statement cid.Cid,proofs []cid.Cid)(descriptionView,[]cid.Cid,error){
	fail:=func(s string)(descriptionView,[]cid.Cid,error){return before,nil,fmt.Errorf("%s",s)}
	v:=descriptionView{selected:map[string]cid.Cid{},ids:append([]cid.Cid(nil),before.ids...)}
	for k,value:=range before.selected{v.selected[k]=value}
	var children []cid.Cid
	if j.batch {
		run,err:=j.f.h.get(j.run)
		if err!=nil || !horizontalList(run,"description-batch-run/experiment-1",2) ||
			!cryptoFixtureLinks(run,1,2){return fail("batch grammar requires an explicit run descriptor")}
	}
	if !before.frontier.Defined(){
		if statement.Defined() || len(proofs)!=0 || len(j.roots)==0 || len(j.roots)>8{return fail("invalid initialization")}
		children=append([]cid.Cid(nil),j.roots...)
		for _,id:=range children{
			a,err:=j.f.h.get(id)
			if err!=nil || !horizontalList(a,"described-activation/experiment-1",6) ||
				a.List[3].Kind!=ValueNull || a.List[4].Kind!=ValueNull{return fail("invalid selected root")}
		}
	}else{
		if !statement.Defined(){return fail("missing completion")}
		s,err:=j.crypto.authorize(j.providerPolicy,statement,proofs)
		if err!=nil{return before,nil,err}
		result,err:=j.f.h.get(s.List[6].CID)
		if err!=nil || !horizontalList(result,"description-result/experiment-1",3) ||
			!cryptoFixtureLinks(result,1,3){return fail("invalid signed result")}
		ticket,observation:=result.List[1].CID,result.List[2].CID
		o,err:=j.f.h.get(observation)
		if err!=nil || !horizontalList(o,"described-observation/experiment-1",3) ||
			!cryptoFixtureLinks(o,1,2){return fail("invalid observation")}
		activation:=o.List[1].CID
		prior,ok:=v.selected[activation.KeyString()]
		if !ok{return fail("completion not for selected activation")}
		if prior.Defined(){return fail("completion already selected or conflicting")}
		expected,ready:=before.ready[activation.KeyString()]
		if !ready || !expected.Equals(ticket){return fail("not ready or wrong dependency snapshot")}
		v.selected[activation.KeyString()]=observation
		children,err=j.f.expandMode(j.run,activation,observation,v.selected,j.batch)
		if err!=nil{return before,nil,err}
	}
	for _,id:=range children{
		if _,exists:=v.selected[id.KeyString()];exists{return fail("duplicate new activation")}
		c,err:=j.load(id);if err!=nil{return before,nil,err}
		// Load checks the exact executable's structure. This is not
		// authorization by CID: the owner still must sign selection.
		m,err:=Load(j.f.h.ctx,j.store,c.executable)
		if err!=nil{return before,nil,err}
		if !m.protocols.Profile.Equals(j.f.h.kernel.Profile){return fail("unsupported executable profile")}
		v.selected[id.KeyString()]=cid.Undef
		v.ids=append(v.ids,id)
	}
	next,err:=j.materialize(v)
	if err!=nil{return before,nil,err}
	return next,children,nil
}

func (j descriptionJournal) record(id cid.Cid)(descriptionEntry,error){
	bad:=func(s string)(descriptionEntry,error){return descriptionEntry{},fmt.Errorf("%s",s)}
	h:=j.f.h
	w,err:=h.get(id)
	if err!=nil || !horizontalList(w,"description-acceptance-proof/experiment-1",3) ||
		!cryptoFixtureLinks(w,1,2){return bad("invalid acceptance wrapper")}
	proofs,err:=causalJournalReadLinks(w.List[2],4);if err!=nil{return descriptionEntry{},err}
	s,err:=j.crypto.authorize(j.ownerPolicy,w.List[1].CID,proofs);if err!=nil{return descriptionEntry{},err}
	v,err:=h.get(s.List[6].CID)
	if err!=nil || !horizontalList(v,"description-acceptance/experiment-1",8) ||
		!cryptoFixtureLinks(v,1,2) || !v.List[1].CID.Equals(j.run) ||
		!causalOptionalValid(v.List[2]) || !s.List[5].CID.Equals(v.List[2].CID) ||
		!causalOptionalValid(v.List[3]) || !cryptoFixtureLinks(v,4,5) ||
		!causalOptionalValid(v.List[5]){return bad("invalid acceptance payload")}
	inputProofs,err:=causalJournalReadLinks(v.List[6],4);if err!=nil{return descriptionEntry{},err}
	children,err:=causalJournalReadLinks(v.List[7],8);if err!=nil{return descriptionEntry{},err}
	return descriptionEntry{v.List[2].CID,v.List[3].CID,v.List[4].CID,v.List[5].CID,inputProofs,children},nil
}

func (j descriptionJournal) replay(head cid.Cid)(descriptionView,error){
	var chain []descriptionEntry
	for id:=head;id.Defined();{
		if len(chain)>=33{return descriptionView{},fmt.Errorf("replay budget exhausted")}
		e,err:=j.record(id);if err!=nil{return descriptionView{},err}
		chain=append(chain,e);id=e.previous
	}
	var v descriptionView
	for i:=len(chain)-1;i>=0;i--{
		e:=chain[i]
		if !e.before.Equals(v.frontier){return descriptionView{},fmt.Errorf("wrong previous frontier")}
		next,children,err:=j.reduce(v,e.statement,e.proofs)
		if err!=nil || next.frontier.Equals(v.frontier) || !next.frontier.Equals(e.after) ||
			!causalJournalSame(children,e.children){
			return descriptionView{},fmt.Errorf("acceptance does not match replay: %v",err)
		}
		v=next
	}
	return v,nil
}

func (j descriptionJournal) read()(cid.Cid,error){
	data,err:=os.ReadFile(filepath.Join(j.store.root,"description-head"))
	if errors.Is(err,os.ErrNotExist){return cid.Undef,nil}
	if err!=nil{return cid.Undef,err}
	if len(data)<2 || data[len(data)-1]!='\n'{return cid.Undef,fmt.Errorf("invalid head")}
	id,err:=cid.Parse(string(data[:len(data)-1]))
	if err!=nil || string(data)!=id.String()+"\n"{return cid.Undef,fmt.Errorf("invalid head")}
	return id,nil
}

func (j descriptionJournal) commit(expected,candidate cid.Cid)error{
	unlock,err:=j.store.lockAcceptedHead();if err!=nil{return err}
	defer func(){_ = unlock()}()
	head,err:=j.read();if err!=nil{return err}
	if !head.Equals(expected){return errCausalJournalStale}
	e,err:=j.record(candidate)
	if err!=nil || !e.previous.Equals(expected){return fmt.Errorf("wrong candidate predecessor: %v",err)}
	if _,err:=j.replay(candidate);err!=nil{return err}
	temp,err:=os.CreateTemp(j.store.root,".description-head-");if err!=nil{return err}
	defer os.Remove(temp.Name());defer temp.Close()
	if err:=temp.Chmod(0o600);err!=nil{return err}
	if _,err:=temp.WriteString(candidate.String()+"\n");err!=nil{return err}
	if err:=temp.Sync();err!=nil{return err}
	if err:=temp.Close();err!=nil{return err}
	if err:=os.Rename(temp.Name(),filepath.Join(j.store.root,"description-head"));err!=nil{return err}
	return syncDirectory(j.store.root)
}

func TestDurableContinuationDescriptions(t *testing.T){
	path:=t.TempDir()
	open:=func()*DirectoryStore{t.Helper();s,err:=OpenDirectoryStore(path);if err!=nil{t.Fatal(err)};return s}
	store:=open()
	// Ephemeral test-only signing authorities. The journal and pure
	// expansion never receive private keys.
	ownerKey,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
	pub,providerKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	ownerPub:=elliptic.Marshal(elliptic.P256(),ownerKey.X,ownerKey.Y)
	f:=restartSetup(t,store,ownerPub,pub)
	h:=f.j.g.crypto.h
	kernel,err:=BootstrapV1(h.ctx,store);if err!=nil{t.Fatal(err)}
	put:=func(v Value)cid.Cid{return restartPut(t,h,v)}
	raw:=func(s string)cid.Cid{return putRawBlock(t,h.ctx,store,[]byte(s))}
	program:=func(name string,args ...Value)cid.Cid{
		t.Helper();op,ok:=kernel.Module(name);if !ok{t.Fatalf("missing module %s",name)}
		image,err:=Assemble(h.ctx,store,Assembly{Profile:kernel.Protocols.Profile,
			Environment:kernel.Protocols.Environment,StaticData:kernel.StaticData,
			Instructions:[]Instruction{{Opcode:op,Operands:args}}})
		if err!=nil{t.Fatal(err)};return image.Descriptor
	}
	desc:=func(exec cid.Cid,bindings,deps Value)Value{
		return List(Text("continuation-description/experiment-1"),Link(exec),bindings,deps)
	}
	run:=raw("durable complete description run/"+f.owner.credential.String())
	df:=descriptionFixture{h}
	selector:=program("global-get",Text("observation"))
	terminal:=program("constant",List())
	root,err:=df.activation(run,desc(selector,List(),List()),cid.Undef,cid.Undef,0);if err!=nil{t.Fatal(err)}
	other,err:=df.activation(run,desc(terminal,List(),List()),cid.Undef,cid.Undef,1);if err!=nil{t.Fatal(err)}
	journal:=func()descriptionJournal{
		s:=open()
		// Reopen and reconstruct public configuration only; selected
		// state and ready tickets must be recovered from the head.
		r:=restartSetup(t,s,ownerPub,pub)
		return descriptionJournal{descriptionFixture{r.j.g.crypto.h},r.j.g.crypto,s,run,
			r.owner.policy,r.provider.policy,[]cid.Cid{root,other},false}
	}
	signOwner:=func(msg []byte)([]byte,error){d:=sha256.Sum256(msg);return ecdsa.SignASN1(rand.Reader,ownerKey,d[:])}
	signProvider:=func(msg []byte)([]byte,error){return ed25519.Sign(providerKey,msg),nil}
	complete:=func(id,ticket cid.Cid,value Value)(cid.Cid,cid.Cid){
		observation:=put(List(Text("described-observation/experiment-1"),Link(id),value))
		payload:=put(List(Text("description-result/experiment-1"),Link(ticket),Link(observation)))
		return restartSign(t,f,f.provider,cid.Undef,payload,signProvider)
	}
	wrap:=func(prev,before,after,input cid.Cid,proofs,children []cid.Cid,owner bool)cid.Cid{
		data:=put(List(Text("description-acceptance/experiment-1"),Link(run),causalOptional(prev),
			causalOptional(before),Link(after),causalOptional(input),causalJournalLinks(proofs),causalJournalLinks(children)))
		a,sign:=f.owner,signOwner
		if !owner{a,sign=f.provider,signProvider}
		s,p:=restartSign(t,f,a,prev,data,sign)
		return put(List(Text("description-acceptance-proof/experiment-1"),Link(s),List(Link(p))))
	}
	propose:=func(prev,input cid.Cid,proofs []cid.Cid)(cid.Cid,descriptionView,[]cid.Cid){
		t.Helper();j:=journal();v,err:=j.replay(prev);if err!=nil{t.Fatal(err)}
		next,children,err:=j.reduce(v,input,proofs);if err!=nil{t.Fatal(err)}
		return wrap(prev,v.frontier,next.frontier,input,proofs,children,true),next,children
	}
	check:=func(head cid.Cid,ready ...cid.Cid)descriptionView{
		t.Helper();j:=journal();id,err:=j.read();if err!=nil || !id.Equals(head){t.Fatalf("wrong durable head: %v",err)}
		v,err:=j.replay(id);if err!=nil{t.Fatal(err)}
		if len(v.ready)!=len(ready){t.Fatalf("ready=%v expected=%v",v.ready,ready)}
		for _,want:=range ready{if !v.ready[want.KeyString()].Defined(){t.Fatal("missing ready activation")}}
		return v
	}
	commit:=func(prev,id cid.Cid){t.Helper();if err:=journal().commit(prev,id);err!=nil{t.Fatal(err)}}
	reject:=func(prev,id cid.Cid){t.Helper();if err:=journal().commit(prev,id);err==nil{t.Fatal("accepted invalid candidate")}}
	initial,v,roots:=propose(cid.Undef,cid.Undef,nil)
	check(cid.Undef)
	reject(cid.Undef,wrap(cid.Undef,cid.Undef,v.frontier,cid.Undef,nil,roots,false))
	commit(cid.Undef,initial)
	start:=check(initial,root,other)
	// A different exact executable is assembled after initial selection.
	late:=program("constant",List(desc(terminal,List(),List())))
	input,proof:=complete(root,start.ready[root.KeyString()],List(desc(late,List(List(Text("lot"),Text("assembly lot"))),List(Link(root),Link(other)))))
	a,av,children:=propose(initial,input,[]cid.Cid{proof})
	if len(children)!=1{t.Fatal("expected one dynamic child")}
	child:=children[0]
	check(initial,root,other)
	reject(initial,wrap(initial,start.frontier,av.frontier,input,[]cid.Cid{proof},nil,true))
	commit(initial,a)
	waiting:=check(a,other)
	wrongTicket:=raw("not an accepted ready ticket")
	premature,pp:=complete(child,wrongTicket,Null())
	if _,_,err:=journal().reduce(waiting,premature,[]cid.Cid{pp});err==nil{t.Fatal("accepted premature child completion")}
	o,op:=complete(other,waiting.ready[other.KeyString()],Text("inspection complete"))
	b,_,_:=propose(a,o,[]cid.Cid{op})
	commit(a,b)
	ready:=check(b,child)
	if err:=journal().commit(a,b);!errors.Is(err,errCausalJournalStale){t.Fatalf("expected stale head: %v",err)}
	ticket:=ready.ready[child.KeyString()]
	tv,err:=h.get(ticket)
	if err!=nil || !horizontalList(tv,"description-ready/experiment-1",5) ||
		tv.List[4].Kind!=ValueList || len(tv.List[4].List)!=2 ||
		!tv.List[4].List[0].CID.Equals(ready.selected[root.KeyString()]) ||
		!tv.List[4].List[1].CID.Equals(ready.selected[other.KeyString()]){
		t.Fatal("ticket did not bind exact dependency results")
	}
	if _,_,err:=journal().reduce(ready,premature,[]cid.Cid{pp});err==nil{t.Fatal("accepted wrong ticket after dependencies completed")}
	correct,cp:=complete(child,ticket,Null())
	c,_,grandchildren:=propose(b,correct,[]cid.Cid{cp})
	if len(grandchildren)!=1{t.Fatal("expected grandchild")}
	commit(b,c)
	grandchild:=grandchildren[0]
	gv:=check(c,grandchild)
	if _,_,err:=journal().reduce(gv,correct,[]cid.Cid{cp});err==nil{t.Fatal("accepted duplicate completion")}
	finish,fp:=complete(grandchild,gv.ready[grandchild.KeyString()],Null())
	end,ev,none:=propose(c,finish,[]cid.Cid{fp})
	if len(none)!=0{t.Fatal("unexpected terminal work")}
	reject(c,wrap(c,gv.frontier,ev.frontier,finish,[]cid.Cid{op},nil,true))
	commit(c,end)
	final:=check(end)
	if len(final.ids)!=4{t.Fatalf("expected four selected activations, got %d",len(final.ids))}
	if old,err:=store.ReadAcceptedHead(h.ctx);err!=nil || old.Defined(){t.Fatal("changed existing accepted head")}
	t.Logf("reopened signed description history %s; dynamic executable, two exact dependency results, grandchild, no ready activations",end)
}
