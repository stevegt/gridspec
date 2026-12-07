//go:build !wasip1

package gridmachine

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ipfs/go-cid"
	"github.com/promisegrid/gridspec/gridwire"
)

// The experimental payloads use the existing canonical peer frame solely
// as transport. They are not v2 NodeMessages and do not change its ABI.
type horizontalNetworkReceipt struct {
	Definition, Initial, Head, Frontier, Release string
	Ready, Observations []string
}

func TestHorizontalConcurrentNetwork(t *testing.T) {
	image := os.Getenv("GRID_HORIZONTAL_CONTAINER_IMAGE")
	if image == "" {
		t.Skip("set GRID_HORIZONTAL_CONTAINER_IMAGE for the horizontal network fixture")
	}
	ctx := context.Background()
	root := t.TempDir()
	nodes := []string{"a", "b", "owner"}
	ids := map[string]cid.Cid{}
	for _, name := range nodes {
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		ids[name], err = gridwire.RawCID(public)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name+".key"), private, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prefix := fmt.Sprintf("gridspec-horizontal-%d-%d", os.Getpid(), autonomousSerial.Add(1))
	network := prefix+"-net"
	runDockerTestCommand(t, "network", "create", network)
	t.Cleanup(func() { runDockerCleanupCommand(t, "No such network", "network", "rm", network) })
	t.Cleanup(func() {
		for _, name := range nodes {
			runDockerCleanupCommand(t, "No such container", "rm", "-f", prefix+"-"+name)
		}
	})
	for _, name := range nodes {
		args := []string{"run", "-d", "--name", prefix+"-"+name, "--network", network,
			"--network-alias", name, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"--mount", "type=bind,src="+filepath.Join(root,name)+",dst=/runtime",
			"--mount", "type=bind,src="+filepath.Join(root,name+".key")+",dst=/node.key,readonly",
			"--env", "GRID_HORIZONTAL_NODE="+name}
		for _, peer := range nodes {
			args = append(args, "--env", "GRID_HORIZONTAL_ID_"+strings.ToUpper(peer)+"="+ids[peer].String())
		}
		args = append(args, image, "-test.run=^TestHorizontalNetworkProcess$", "-test.v", "-test.timeout=90s")
		runDockerTestCommand(t, args...)
	}
	// The host does not write state, send messages, or release providers.
	for _, name := range nodes {
		exit := runDockerTestCommand(t, "wait", prefix+"-"+name)
		t.Logf("%s exit=%s\n%s", name, exit, runDockerTestCommand(t, "logs", prefix+"-"+name))
		if exit != "0" {
			t.Fatalf("%s failed", name)
		}
	}
	readReceipt := func(name string) horizontalNetworkReceipt {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root,name,"receipt.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r horizontalNetworkReceipt
		if err := json.Unmarshal(data,&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	store, err := OpenDirectoryStore(filepath.Join(root,"owner","store"))
	if err != nil {
		t.Fatal(err)
	}
	kernel, err := ProtocolCIDsV1()
	if err != nil {
		t.Fatal(err)
	}
	h := horizontalFixture{ctx,store,kernel}
	r := readReceipt("owner")
	parse := func(s string) cid.Cid { return mustAutonomousCID(t,s) }
	definition, initial := parse(r.Definition),parse(r.Initial)
	j := horizontalJournal{h,store,ids["owner"],definition,initial}
	head, err := j.read()
	if err != nil || !head.Equals(parse(r.Head)) {
		t.Fatalf("wrong durable head: %v",err)
	}
	final, err := j.replay(head)
	if err != nil || !final.Equals(parse(r.Frontier)) {
		t.Fatalf("wrong replayed frontier: %v",err)
	}
	f, err := h.get(final)
	if err != nil || !horizontalList(f,"horizontal-frontier/experiment-1",4) || !f.List[3].Bool {
		t.Fatalf("instruction did not retire: %v",err)
	}
	if len(r.Ready)!=2 || len(r.Observations)!=2 {
		t.Fatal("expected two ready receipts and observations")
	}
	release := horizontalNetworkVerify(t,h,parse(r.Release),ids["owner"],"horizontal-release/experiment-1",4)
	if !release.List[1].CID.Equals(definition) || !release.List[2].CID.Equals(parse(r.Ready[0])) ||
		!release.List[3].CID.Equals(parse(r.Ready[1])) {
		t.Fatal("release does not commit to both provider receipts")
	}
	for i,name := range nodes[:2] {
		other := readReceipt(name)
		if other.Definition!=r.Definition || other.Release!=r.Release ||
			len(other.Ready)!=1 || other.Ready[0]!=r.Ready[i] ||
			len(other.Observations)!=1 || other.Observations[0]!=r.Observations[i] {
			t.Fatal("provider and owner receipts disagree")
		}
		req, err := h.request(definition,i)
		if err != nil {
			t.Fatal(err)
		}
		ready := horizontalNetworkVerify(t,h,parse(r.Ready[i]),ids[name],"horizontal-ready/experiment-1",2)
		if !ready.List[1].CID.Equals(req) {
			t.Fatal("ready receipt does not name request")
		}
		obs := horizontalNetworkVerify(t,h,parse(r.Observations[i]),ids[name],"horizontal-observation/experiment-1",3)
		if !obs.List[1].CID.Equals(req) || !obs.List[2].Bool ||
			!f.List[2].List[i].CID.Equals(parse(r.Observations[i])) {
			t.Fatal("observation not retained in final frontier")
		}
	}
	// Owner accepts B before A although both requests were outstanding.
	previous,_,last,_,err := j.record(head)
	if err != nil || !last.Equals(parse(r.Observations[0])) {
		t.Fatalf("wrong last observation: %v",err)
	}
	earlier,_,first,_,err := j.record(previous)
	if err != nil || earlier.Defined() || !first.Equals(parse(r.Observations[1])) {
		t.Fatalf("wrong first observation: %v",err)
	}
	t.Log("verified both signed request receipts before release, B then A acceptance, and durable retirement")
}

func horizontalNetworkVerify(t *testing.T,h horizontalFixture,root,signer cid.Cid,tag string,size int) Value {
	t.Helper()
	sig,err := VerifyCASSignature(h.ctx,h.store,root)
	if err != nil || !sig.Signer.Equals(signer) {
		t.Fatalf("invalid %s signature: %v",tag,err)
	}
	v,err := h.get(sig.Object)
	if err != nil || !horizontalList(v,tag,size) {
		t.Fatalf("invalid %s object: %v",tag,err)
	}
	return v
}

func TestHorizontalNetworkProcess(t *testing.T) {
	name := os.Getenv("GRID_HORIZONTAL_NODE")
	if name == "" {
		t.Skip("container-only entry point")
	}
	ctx := context.Background()
	info,err := os.Stat("/node.key")
	if err != nil || info.Mode().Perm()!=0o600 {
		t.Fatal("invalid key file permissions")
	}
	key,err := os.ReadFile("/node.key")
	if err != nil || len(key)!=ed25519.PrivateKeySize {
		t.Fatal("invalid key file")
	}
	private := ed25519.PrivateKey(key)
	store,err := OpenDirectoryStore("/runtime/store")
	if err != nil {
		t.Fatal(err)
	}
	self,err := PutAgentPublicKey(ctx,store,private.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	peer := func(name string) cid.Cid {
		return mustAutonomousCID(t,os.Getenv("GRID_HORIZONTAL_ID_"+strings.ToUpper(name)))
	}
	if !self.Equals(peer(name)) {
		t.Fatal("wrong configured identity")
	}
	builtins,err := BootstrapISA(ctx,store)
	if err != nil {
		t.Fatal(err)
	}
	h := horizontalFixture{ctx,store,builtins.Kernel.Protocols}
	put := func(v Value) cid.Cid {
		t.Helper()
		id,err := h.put(v)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	sign := func(obj cid.Cid) DetachedSignature {
		t.Helper()
		sig,err := SignCASObject(ctx,store,private,obj)
		if err != nil {
			t.Fatal(err)
		}
		return sig
	}
	// Include explicitly selected blocks only. This test does not assert
	// general closure discovery or migration of these experimental values.
	send := func(conn net.Conn,dest cid.Cid,kind PeerMessageKind,sig DetachedSignature,extra ...cid.Cid) {
		t.Helper()
		extra = append(extra,sig.Object,sig.Signer)
		bundle,err := BuildTransferBundle(ctx,store,sig.CID,extra)
		if err != nil {
			t.Fatal(err)
		}
		if err := WritePeerFrame(conn,PeerFrame{Kind:kind,Sender:self,Destination:dest,Bundle:bundle}); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(conn net.Conn,sender cid.Cid,kind PeerMessageKind) cid.Cid {
		t.Helper()
		frame,err := ReadPeerFrame(conn,1<<20)
		if err != nil || frame.Kind!=kind || !frame.Sender.Equals(sender) || !frame.Destination.Equals(self) {
			t.Fatalf("unexpected peer frame: %v",err)
		}
		if err := ImportTransferBundle(ctx,frame.Bundle,store); err != nil {
			t.Fatal(err)
		}
		sig,err := VerifyCASSignature(ctx,store,frame.Bundle.Root)
		if err != nil || !sig.Signer.Equals(sender) {
			t.Fatalf("invalid peer signature: %v",err)
		}
		return frame.Bundle.Root
	}
	record := func(r horizontalNetworkReceipt) {
		t.Helper()
		data,err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("/runtime/receipt.json",data,0o600); err != nil {
			t.Fatal(err)
		}
	}
	request := func(def cid.Cid,i int) cid.Cid {
		t.Helper()
		req,err := h.request(def,i)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	verify := func(root,signer cid.Cid,tag string,size int) Value {
		return horizontalNetworkVerify(t,h,root,signer,tag,size)
	}
	if name!="owner" {
		index := 0
		if name=="b" { index=1 } else if name!="a" { t.Fatal("unknown provider") }
		listener,err := net.Listen("tcp",":7613")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(45*time.Second)); err != nil { t.Fatal(err) }
		conn,err := listener.Accept()
		if err != nil { t.Fatal(err) }
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(45*time.Second)); err != nil { t.Fatal(err) }
		owner := peer("owner")
		signedRequest := receive(conn,owner,PeerServiceRequest)
		v := verify(signedRequest,owner,"horizontal-request/experiment-1",3)
		if v.List[1].Kind!=ValueCID || v.List[2].Kind!=ValueInt || v.List[2].Int!=int64(index) {
			t.Fatal("request has wrong slot")
		}
		def := v.List[1].CID
		d,err := h.get(def)
		if err != nil || !horizontalList(d,"horizontal-definition/experiment-1",4) ||
			d.List[3].Kind!=ValueList || len(d.List[3].List)!=2 ||
			!d.List[3].List[0].CID.Equals(peer("a")) || !d.List[3].List[1].CID.Equals(peer("b")) {
			t.Fatal("definition has wrong providers")
		}
		req := request(def,index)
		ready := sign(put(List(Text("horizontal-ready/experiment-1"),Link(req))))
		send(conn,owner,PeerAck,ready)
		// No provider may emit completion evidence until both providers
		// have received their respective requests. Verify the joint proof.
		releaseRoot := receive(conn,owner,PeerDelivery)
		release := verify(releaseRoot,owner,"horizontal-release/experiment-1",4)
		if !release.List[1].CID.Equals(def) || !release.List[2+index].CID.Equals(ready.CID) {
			t.Fatal("release does not include this receipt")
		}
		for i,other := range []string{"a","b"} {
			receipt := verify(release.List[2+i].CID,peer(other),"horizontal-ready/experiment-1",2)
			if !receipt.List[1].CID.Equals(request(def,i)) {
				t.Fatal("joint release has unrelated receipt")
			}
		}
		// The effect is synthetic. The signed observation names the
		// requested slot; the owner independently evaluates retirement.
		obs := sign(put(List(Text("horizontal-observation/experiment-1"),Link(req),Bool(true))))
		send(conn,owner,PeerServiceReply,obs)
		record(horizontalNetworkReceipt{Definition:def.String(),Release:releaseRoot.String(),
			Ready:[]string{ready.CID.String()},Observations:[]string{obs.CID.String()}})
		return
	}
	op := func(name string,args ...Value) Instruction {
		t.Helper()
		id,ok := builtins.Kernel.Module(name)
		if !ok { t.Fatalf("missing module %s",name) }
		return Instruction{Opcode:id,Operands:args}
	}
	policy,err := Assemble(ctx,store,Assembly{
		Profile:builtins.Kernel.Protocols.Profile,Environment:builtins.Kernel.Protocols.Environment,
		StaticData:builtins.Kernel.StaticData,Instructions:[]Instruction{
			op("global-get",Text("ok.0")),op("global-get",Text("ok.1")),op("bool-and"),
		},
	})
	if err != nil { t.Fatal(err) }
	nonce := putRawBlock(t,ctx,store,[]byte("horizontal-network/"+self.String()))
	def := put(List(Text("horizontal-definition/experiment-1"),Link(policy.Descriptor),Link(nonce),List(Link(peer("a")),Link(peer("b")))))
	initial := put(List(Text("horizontal-frontier/experiment-1"),Link(def),List(Null(),Null()),Bool(false)))
	j := horizontalJournal{h,store,self,def,initial}
	peers := []string{"a","b"}
	conns := make([]net.Conn,2)
	for i,name := range peers {
		until := time.Now().Add(25*time.Second)
		for time.Now().Before(until) {
			conns[i],err=net.DialTimeout("tcp",name+":7613",time.Second)
			if err==nil { break }
			time.Sleep(100*time.Millisecond)
		}
		if conns[i]==nil { t.Fatalf("dial %s: %v",name,err) }
		defer conns[i].Close()
		if err := conns[i].SetDeadline(time.Now().Add(35*time.Second)); err != nil { t.Fatal(err) }
	}
	// Dispatch both before reading either receipt.
	for i,name := range peers {
		sig := sign(request(def,i))
		send(conns[i],peer(name),PeerServiceRequest,sig,def,nonce)
	}
	ready := make([]cid.Cid,2)
	for i,name := range peers {
		ready[i]=receive(conns[i],peer(name),PeerAck)
		v:=verify(ready[i],peer(name),"horizontal-ready/experiment-1",2)
		if !v.List[1].CID.Equals(request(def,i)) { t.Fatal("wrong ready receipt") }
	}
	release := sign(put(List(Text("horizontal-release/experiment-1"),Link(def),Link(ready[0]),Link(ready[1]))))
	extra := []cid.Cid{def,ready[0],ready[1],request(def,0),request(def,1)}
	for _,id := range ready {
		sig,err := VerifyCASSignature(ctx,store,id)
		if err != nil { t.Fatal(err) }
		extra=append(extra,sig.Object,sig.Signer)
	}
	for i,name := range peers {
		send(conns[i],peer(name),PeerDelivery,release,extra...)
	}
	// Choose B then A as acceptance order; this is not a claim about
	// socket arrival timestamps. Both providers are already released.
	obs := make([]cid.Cid,2)
	for _,i := range []int{1,0} {
		obs[i]=receive(conns[i],peer(peers[i]),PeerServiceReply)
		// Reopen local state and derive the next candidate from its head.
		reopened,err := OpenDirectoryStore(store.Root())
		if err != nil { t.Fatal(err) }
		j=horizontalJournal{horizontalFixture{ctx,reopened,builtins.Kernel.Protocols},reopened,self,def,initial}
		previous,err := j.read()
		if err != nil { t.Fatal(err) }
		before,err := j.replay(previous)
		if err != nil { t.Fatal(err) }
		after,retired,err := j.h.reduce(def,before,obs[i])
		if err != nil || retired!=(i==0) { t.Fatalf("unexpected retirement at slot %d: %v",i,err) }
		candidate,err := j.signed(private,previous,before,obs[i],after)
		if err != nil { t.Fatal(err) }
		if err := j.commit(previous,candidate); err != nil { t.Fatal(err) }
	}
	head,err := j.read()
	if err != nil { t.Fatal(err) }
	final,err := j.replay(head)
	if err != nil { t.Fatal(err) }
	record(horizontalNetworkReceipt{Definition:def.String(),Initial:initial.String(),Head:head.String(),Frontier:final.String(),
		Release:release.CID.String(),Ready:[]string{ready[0].String(),ready[1].String()},
		Observations:[]string{obs[0].String(),obs[1].String()}})
}
