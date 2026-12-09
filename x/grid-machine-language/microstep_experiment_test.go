//go:build !wasip1

package gridmachine

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"math"
	"testing"

	"github.com/ipfs/go-cid"
	"github.com/promisegrid/gridspec/gridwire"
)

//go:embed microstep-experiment-profile.md
var microstepProfileBytes []byte

const microstepBlockLimit = 65536

type microstepFixture struct{
	h horizontalFixture
	profile cid.Cid
}

func (m microstepFixture) read(id cid.Cid)(Value,error){
	b,err:=readExact(m.h.ctx,m.h.store,id);if err!=nil{return Value{},err}
	if len(b)>microstepBlockLimit{return Value{},fmt.Errorf("microstep block limit")}
	exact,err:=gridwire.DAGCBORCID(b)
	if err!=nil || !exact.Equals(id){return Value{},fmt.Errorf("invalid typed block identity")}
	v,err:=decodeValueForProfile(b,m.h.kernel);if err!=nil{return Value{},err}
	canonical,err:=encodeValueForProfile(v,m.h.kernel)
	if err!=nil || !bytes.Equal(b,canonical){return Value{},fmt.Errorf("noncanonical typed block")}
	return v,nil
}

func (m microstepFixture) encode(v Value)([]byte,error){
	b,err:=encodeValueForProfile(v,m.h.kernel)
	if err!=nil{return nil,err}
	if len(b)>microstepBlockLimit{return nil,fmt.Errorf("microstep block limit")}
	return b,nil
}

func (m microstepFixture) write(b []byte)(cid.Cid,error){
	id,err:=gridwire.DAGCBORCID(b);if err!=nil{return cid.Undef,err}
	if err:=m.h.store.Put(m.h.ctx,id,b);err!=nil{return cid.Undef,err}
	return id,nil
}

func (m microstepFixture) put(v Value)(cid.Cid,error){
	b,err:=m.encode(v);if err!=nil{return cid.Undef,err}
	return m.write(b)
}

func microstepIndex(v Value,n int)bool{
	return v.Kind==ValueInt && v.Int>=0 && v.Int<int64(n)
}

// Definition validation deliberately checks static operands and every
// control target even if that instruction would be unreachable.
func microstepInstruction(v Value,regs,pc,n int)bool{
	if v.Kind!=ValueList || len(v.List)==0 || v.List[0].Kind!=ValueText{return false}
	a:=v.List[1:]
	r:=func(i int)bool{return microstepIndex(a[i],regs)}
	switch v.List[0].Text{
	case "literal":return pc+1<n && len(a)==2 && r(0)
	case "input":return pc+1<n && len(a)==1 && r(0)
	case "copy":return pc+1<n && len(a)==2 && r(0) && r(1)
	case "equal","get","append","add":return pc+1<n && len(a)==3 && r(0) && r(1) && r(2)
	case "branch":return len(a)==3 && r(0) && microstepIndex(a[1],n) && microstepIndex(a[2],n)
	case "halt":return len(a)==1 && r(0)
	default:return false
	}
}

// One selected primitive, not Run, never takes a budget. The selected
// profile defines terminal operations. The only side effects are
// construction of unselected immutable candidate blocks.
func (m microstepFixture) step(program,state,input cid.Cid)(cid.Cid,error){
	fail:=func(s string)(cid.Cid,error){return cid.Undef,fmt.Errorf("%s",s)}
	profile,err:=readExact(m.h.ctx,m.h.store,m.profile)
	if err!=nil{return cid.Undef,err}
	if !bytes.Equal(profile,microstepProfileBytes) || !isV1Profile(m.h.kernel.Profile){return fail("unsupported microstep profile")}
	d,err:=m.read(program);if err!=nil{return cid.Undef,err}
	if !horizontalList(d,"microstep-program/experiment-1",5) ||
		!cryptoFixtureLinks(d,1,3) || !d.List[1].CID.Equals(m.profile) ||
		!d.List[2].CID.Equals(m.h.kernel.Profile) || d.List[3].Kind!=ValueInt ||
		d.List[3].Int<1 || d.List[3].Int>16 || d.List[4].Kind!=ValueList ||
		len(d.List[4].List)<1 || len(d.List[4].List)>128{return fail("invalid microstep definition")}
	n:=int(d.List[3].Int);code:=d.List[4].List
	for pc,v:=range code{if !microstepInstruction(v,n,pc,len(code)){return fail("invalid microstep instruction")}}
	s,err:=m.read(state);if err!=nil{return cid.Undef,err}
	if !horizontalList(s,"microstep-state/experiment-1",4) ||
		!cryptoFixtureLinks(s,1,2) || !s.List[1].CID.Equals(program) ||
		!microstepIndex(s.List[2],len(code)) || s.List[3].Kind!=ValueList ||
		len(s.List[3].List)!=n{return fail("invalid microstep state")}
	in,err:=m.read(input);if err!=nil{return cid.Undef,err}
	outcome:=func(kind string,next,output,diagnostic Value)Value{
		return List(Text("microstep-outcome/experiment-1"),Link(program),Link(state),Link(input),
			Text(kind),next,output,diagnostic)
	}
	trap:=func(code string)(cid.Cid,error){return m.put(outcome("trap",Null(),Null(),Text(code)))}
	pc:=s.List[2].Int;inst:=code[pc].List
	old:=s.List[3].List
	reg:=func(i int)Value{return old[inst[i].Int]}
	nextPC:=pc+1
	dst:=int64(-1)
	var result Value
	switch inst[0].Text{
	case "literal":dst=inst[1].Int;result=inst[2]
	case "input":dst=inst[1].Int;result=in
	case "copy":dst=inst[1].Int;result=reg(2)
	case "equal":
		a,err:=encodeValueForProfile(reg(2),m.h.kernel);if err!=nil{return cid.Undef,err}
		b,err:=encodeValueForProfile(reg(3),m.h.kernel);if err!=nil{return cid.Undef,err}
		dst=inst[1].Int;result=Bool(bytes.Equal(a,b))
	case "get":
		a,b:=reg(2),reg(3)
		if a.Kind!=ValueList || b.Kind!=ValueInt{return trap("type-error")}
		if !microstepIndex(b,len(a.List)){return trap("index-error")}
		dst=inst[1].Int;result=a.List[b.Int]
	case "append":
		a,b:=reg(2),reg(3)
		if a.Kind!=ValueList{return trap("type-error")}
		items:=append(append([]Value(nil),a.List...),b)
		dst=inst[1].Int;result=List(items...)
	case "add":
		a,b:=reg(2),reg(3)
		if a.Kind!=ValueInt || b.Kind!=ValueInt{return trap("type-error")}
		if (b.Int>0 && a.Int>math.MaxInt64-b.Int) || (b.Int<0 && a.Int<math.MinInt64-b.Int){return trap("integer-overflow")}
		dst=inst[1].Int;result=Int(a.Int+b.Int)
	case "branch":
		cond:=reg(1)
		if cond.Kind!=ValueBool{return trap("type-error")}
		nextPC=inst[3].Int;if cond.Bool{nextPC=inst[2].Int}
	case "halt":
		b,err:=m.encode(outcome("halt",Null(),reg(1),Null()))
		if err!=nil{return trap("value-limit")}
		return m.write(b)
	default:return fail("unreachable instruction")
	}
	nextRegs:=List(old...)
	if dst>=0{nextRegs.List[dst]=cloneValue(result)}
	b,err:=m.encode(List(Text("microstep-state/experiment-1"),Link(program),Int(nextPC),nextRegs))
	if err!=nil{return trap("value-limit")}
	next,err:=m.write(b);if err!=nil{return cid.Undef,err}
	return m.put(outcome("continue",Link(next),Null(),Null()))
}

func TestFiniteMicrostepBasis(t *testing.T){
	ctx:=context.Background()
	open:=func(path string)microstepFixture{
		t.Helper();s,err:=OpenDirectoryStore(path);if err!=nil{t.Fatal(err)}
		k,err:=BootstrapV1(ctx,s);if err!=nil{t.Fatal(err)}
		p:=putRawBlock(t,ctx,s,microstepProfileBytes)
		return microstepFixture{horizontalFixture{ctx,s,k.Protocols},p}
	}
	path,otherPath:=t.TempDir(),t.TempDir()
	m,other:=open(path),open(otherPath)
	put:=func(v Value)cid.Cid{t.Helper();id,err:=m.put(v);if err!=nil{t.Fatal(err)};return id}
	instr:=func(name string,ops ...Value)Value{return List(append([]Value{Text(name)},ops...)...)}
	def:=func(regs int64,code ...Value)cid.Cid{
		return put(List(Text("microstep-program/experiment-1"),Link(m.profile),Link(m.h.kernel.Profile),Int(regs),List(code...)))
	}
	state:=func(d cid.Cid,pc int64,regs ...Value)cid.Cid{
		return put(List(Text("microstep-state/experiment-1"),Link(d),Int(pc),List(regs...)))
	}
	transfer:=func(ids ...cid.Cid){
		t.Helper()
		for _,id:=range ids{b,err:=readExact(ctx,m.h.store,id);if err!=nil{t.Fatal(err)};if err:=other.h.store.Put(ctx,id,b);err!=nil{t.Fatal(err)}}
	}
	step:=func(d,s,i cid.Cid)(cid.Cid,Value){
		t.Helper();transfer(d,s,i)
		id,err:=m.step(d,s,i);if err!=nil{t.Fatal(err)}
		// Each step is independently replayed in a newly opened store,
		// not a retained process or a shared mutable machine state.
		other=open(otherPath)
		repeated,err:=other.step(d,s,i);if err!=nil || !repeated.Equals(id){t.Fatalf("different replay: %v",err)}
		a,err:=readExact(ctx,m.h.store,id);if err!=nil{t.Fatal(err)}
		b,err:=readExact(ctx,other.h.store,id);if err!=nil || !bytes.Equal(a,b){t.Fatal("different replay bytes")}
		v,err:=m.read(id);if err!=nil || !horizontalList(v,"microstep-outcome/experiment-1",8){t.Fatal("invalid outcome")}
		if v.List[4].Text=="continue"{
			x,err:=readExact(ctx,m.h.store,v.List[5].CID);if err!=nil{t.Fatal(err)}
			y,err:=readExact(ctx,other.h.store,v.List[5].CID);if err!=nil || !bytes.Equal(x,y){t.Fatal("different successor bytes")}
		}
		return id,v
	}
	r0,r1,r2,r3,r4,r5:=Int(0),Int(1),Int(2),Int(3),Int(4),Int(5)
	terminal:=def(1,instr("halt",r0))
	request:=put(List(Text("inspection invocation"),Int(1)))
	foreign:=put(List(Text("inspection invocation"),Int(2)))
	child:=func(task string)Value{return List(Text("continuation-description/experiment-1"),Link(terminal),
		List(List(Text("task"),Text(task))),List())}
	// A provider observation is data; it cannot choose the local handler.
	// The same primitive basis runs either application definition.
	handler:=func(pass,fail string)cid.Cid{
		return def(6,
			instr("input",r0),instr("literal",r1,Int(1)),instr("get",r2,r0,r1),
			instr("literal",r3,Link(request)),instr("equal",r4,r2,r3),instr("branch",r4,Int(8),Int(6)),
			instr("literal",r5,List()),instr("halt",r5),
			instr("literal",r1,Int(2)),instr("get",r2,r0,r1),instr("literal",r3,Int(42)),
			instr("equal",r4,r2,r3),instr("branch",r4,Int(13),Int(15)),
			instr("literal",r5,List(child(pass))),instr("halt",r5),
			instr("literal",r5,List(child(fail))),instr("halt",r5))
	}
	run:=func(d,i cid.Cid,want Value){
		t.Helper()
		s:=state(d,0,Null(),Null(),Null(),Null(),Null(),Null())
		start:=s
		// This bound belongs to the test harness; it is not machine
		// state, an input to step, or an economic counter.
		for count:=0;count<32;count++{
			_,out:=step(d,s,i)
			if out.List[4].Text=="halt"{
				if !put(out.List[6]).Equals(put(want)){t.Fatal("incorrect handler output")}
				if !start.Equals(state(d,0,Null(),Null(),Null(),Null(),Null(),Null())){t.Fatal("initial state changed")}
				return
			}
			if out.List[4].Text!="continue"{t.Fatalf("unexpected trap %v",out)}
			s=out.List[5].CID
		}
		t.Fatal("test handler did not finish")
	}
	good:=put(List(Text("inspection observation"),Link(request),Int(42)))
	bad:=put(List(Text("inspection observation"),Link(request),Int(41)))
	wrong:=put(List(Text("inspection observation"),Link(foreign),Int(42)))
	a,b:=handler("release assembly","rework assembly"),handler("retain design","investigate design")
	run(a,good,List(child("release assembly")))
	run(b,good,List(child("retain design")))
	run(a,bad,List(child("rework assembly")))
	run(b,bad,List(child("investigate design")))
	run(a,wrong,List())
	// Construct a list without list-new, and use explicit registers rather
	// than stack duplication, swapping or an unconditional jump opcode.
	lower:=def(4,instr("literal",r0,List()),instr("input",r1),
		instr("copy",r2,r1),instr("append",r0,r0,r2),instr("add",r3,r1,r2),
		instr("append",r0,r0,r3),instr("halt",r0))
	s:=state(lower,0,Null(),Null(),Null(),Null());i:=put(Int(21))
	for count:=0;count<7;count++{
		_,v:=step(lower,s,i)
		if count==6{
			if v.List[4].Text!="halt" || !put(v.List[6]).Equals(put(List(Int(21),Int(42)))){t.Fatal("incorrect lowered operations")}
		}else{if v.List[4].Text!="continue"{t.Fatal("unexpected lowering trap")};s=v.List[5].CID}
	}
	// Type, index and overflow errors are stable outcomes, not Go
	// exception strings or implicit changes to the previous state.
	checkTrap:=func(op Value,regs []Value,code string){
		t.Helper();d:=def(int64(len(regs)),op,instr("halt",r0))
		s:=state(d,0,regs...);_,v:=step(d,s,i)
		if v.List[4].Text!="trap" || v.List[5].Kind!=ValueNull || v.List[6].Kind!=ValueNull ||
			v.List[7].Text!=code || !v.List[2].CID.Equals(s){t.Fatalf("incorrect trap %v",v)}
	}
	checkTrap(instr("get",r0,r0,r1),[]Value{List(),Int(0)},"index-error")
	checkTrap(instr("get",r0,r0,r1),[]Value{Text("not list"),Int(0)},"type-error")
	checkTrap(instr("append",r0,r0,r1),[]Value{Null(),Int(1)},"type-error")
	checkTrap(instr("add",r0,r0,r1),[]Value{Int(math.MaxInt64),Int(1)},"integer-overflow")
	checkTrap(instr("add",r0,r0,r1),[]Value{Int(math.MinInt64),Int(-1)},"integer-overflow")
	checkTrap(instr("add",r0,r0,r1),[]Value{Bool(true),Int(1)},"type-error")
	checkTrap(instr("branch",r0,Int(0),Int(1)),[]Value{Int(1)},"type-error")
	checkTrap(instr("append",r0,r0,r0),[]Value{List(Bytes(make([]byte,34000)))},"value-limit")
	// Unconditional branch is the same instruction with equal targets.
	// This loop may be paused after any step and resumed indefinitely.
	loop:=def(1,instr("branch",r0,Int(0),Int(0)))
	ls:=state(loop,0,Bool(true));var first cid.Cid
	for j:=0;j<6;j++{
		id,v:=step(loop,ls,i)
		if v.List[4].Text!="continue" || !v.List[5].CID.Equals(ls){t.Fatal("loop changed state")}
		if j==0{first=id}else if !id.Equals(first){t.Fatal("loop introduced hidden counter")}
		m=open(path)
	}
	reject:=func(d,s,i cid.Cid){
		t.Helper();id,err:=m.step(d,s,i);if err==nil || id.Defined(){t.Fatal("invalid supplied object produced transition")}
	}
	invalid:=def(1,instr("branch",r0,Int(0),Int(1)))
	reject(invalid,state(invalid,0,Bool(true)),i)
	invalid=def(1,instr("copy",r0,r1),instr("halt",r0))
	reject(invalid,state(invalid,0,Null()),i)
	invalid=def(1,instr("literal",r0,Null()))
	reject(invalid,state(invalid,0,Null()),i)
	invalid=def(1,instr("halt",r0),instr("pay-universal-fuel"))
	reject(invalid,state(invalid,0,Null()),i)
	reject(loop,state(terminal,0,Bool(true)),i)
	reject(loop,state(loop,0,Null(),Null()),i)
	reject(loop,state(loop,1,Bool(true)),i)
	missing,err:=gridwire.DAGCBORCID([]byte("absent block"));if err!=nil{t.Fatal(err)}
	reject(loop,ls,missing)
	t.Logf("finite register microstep profile %s: replayed exact bytes, independent handlers, explicit traps, no mandatory fuel or hidden loop counter",m.profile)
}
