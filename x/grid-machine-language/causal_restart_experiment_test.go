//go:build !wasip1

package gridmachine

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ipfs/go-cid"
)

type restartIdentity struct {
	id, protocol, credential, policy, purpose cid.Cid
}

type restartFixture struct {
	j causalJournal
	owner, provider restartIdentity
	app cid.Cid
}

func restartPut(t *testing.T,h horizontalFixture,v Value)cid.Cid{
	t.Helper()
	id,err:=h.put(v)
	if err!=nil{t.Fatal(err)}
	return id
}

// Both nodes independently construct the same graph and trusted public
// configuration. No private key is needed for this construction or replay.
func restartSetup(t *testing.T,store *DirectoryStore,ownerPublic,providerPublic []byte)restartFixture{
	t.Helper()
	ctx:=context.Background()
	kernel,err:=BootstrapV1(ctx,store)
	if err!=nil{t.Fatal(err)}
	h:=horizontalFixture{ctx,store,kernel.Protocols}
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
	app:=raw("causal restart fixture")
	identity:=func(name string,purpose,protocol,impl cid.Cid,pub []byte)restartIdentity{
		id:=raw("restart principal/"+name)
		credential:=restartPut(t,h,List(Text("crypto-credential/experiment-1"),Link(id),Link(protocol),Bytes(pub)))
		policy:=restartPut(t,h,List(Text("crypto-policy/experiment-1"),Link(app),Link(purpose),Link(id),Int(1),
			List(List(Link(protocol),Link(impl),Link(credential)))))
		return restartIdentity{id,protocol,credential,policy,purpose}
	}
	owner:=identity("manufacturer",raw("acceptance"),ecProtocol,ecImpl,ownerPublic)
	provider:=identity("materials service",raw("result"),edProtocol,edImpl,providerPublic)
	constant,ok:=kernel.Module("constant");if !ok{t.Fatal("missing constant")}
	yes,err:=Assemble(ctx,store,Assembly{Profile:kernel.Protocols.Profile,Environment:kernel.Protocols.Environment,
		StaticData:kernel.StaticData,Instructions:[]Instruction{{Opcode:constant,Operands:[]Value{Bool(true)}}}})
	if err!=nil{t.Fatal(err)}
	node:=func(name string)cid.Cid{
		return restartPut(t,h,List(Text("causal-node/experiment-1"),Text(name),Link(yes.Descriptor),
			Link(raw("synthetic request/"+name)),Link(provider.policy),List()))
	}
	graph:=restartPut(t,h,List(Text("causal-graph/experiment-1"),Link(raw("restart run/"+owner.credential.String())),
		List(Link(node("connectors")),Link(node("bulk cable")))))
	return restartFixture{causalJournal{causalGraphFixture{cryptoFixture{h,adapters}},store,graph,owner.policy},owner,provider,app}
}

func restartSign(t *testing.T,f restartFixture,a restartIdentity,previous,payload cid.Cid,sign func([]byte)([]byte,error))(cid.Cid,cid.Cid){
	t.Helper()
	h:=f.j.g.crypto.h
	s:=restartPut(t,h,List(Text("promise-statement/experiment-1"),Link(f.app),Link(a.purpose),Link(a.id),
		Link(a.policy),causalOptional(previous),Link(payload)))
	msg,err:=f.j.g.crypto.transcript(a.protocol,a.credential,s);if err!=nil{t.Fatal(err)}
	sig,err:=sign(msg);if err!=nil{t.Fatal(err)}
	proof:=restartPut(t,h,List(Text("crypto-proof/experiment-1"),Link(a.protocol),Link(a.credential),Link(s),Bytes(sig)))
	return s,proof
}

// Durable marker or result pointer. O_EXCL prevents a second synthetic
// attempt from overwriting the first. Only one provider process runs at
// a time. The test kills only after the completed write and sync.
func restartWrite(t *testing.T,path string,id cid.Cid){
	t.Helper()
	file,err:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0o600)
	if err!=nil{t.Fatal(err)}
	if _,err:=file.WriteString(id.String()+"\n");err!=nil{t.Fatal(err)}
	if err:=file.Sync();err!=nil{t.Fatal(err)}
	if err:=file.Close();err!=nil{t.Fatal(err)}
	if err:=syncDirectory(filepath.Dir(path));err!=nil{t.Fatal(err)}
}

func restartRead(t *testing.T,path string)cid.Cid{
	t.Helper()
	data,err:=os.ReadFile(path)
	if errors.Is(err,os.ErrNotExist){return cid.Undef}
	if err!=nil{t.Fatal(err)}
	id,err:=cid.Parse(strings.TrimSpace(string(data)))
	if err!=nil || string(data)!=id.String()+"\n"{t.Fatal("invalid durable pointer")}
	return id
}

// Only this isolated synthetic fixture's public CAS blocks are transferred.
// The private key and all mutable indexes live outside the block directory.
// This is not a general closure-discovery, disclosure, or migration policy.
func restartSend(t *testing.T,f restartFixture,conn net.Conn,kind PeerMessageKind,from,to,root cid.Cid)error{
	t.Helper()
	entries,err:=os.ReadDir(f.j.store.blocks)
	if err!=nil{t.Fatal(err)}
	if len(entries)>2048{t.Fatal("fixture transfer budget exceeded")}
	ids:=make([]cid.Cid,0,len(entries))
	for _,entry:=range entries{
		if entry.IsDir() || strings.HasPrefix(entry.Name(),"."){t.Fatal("unexpected fixture block entry")}
		id,err:=cid.Parse(entry.Name());if err!=nil{t.Fatal(err)}
		ids=append(ids,id)
	}
	bundle,err:=BuildTransferBundle(context.Background(),f.j.store,root,ids)
	if err!=nil{t.Fatal(err)}
	return WritePeerFrame(conn,PeerFrame{Kind:kind,Sender:from,Destination:to,Bundle:bundle})
}

func restartReceive(t *testing.T,f restartFixture,conn net.Conn,kind PeerMessageKind,from,to cid.Cid)(cid.Cid,error){
	t.Helper()
	frame,err:=ReadPeerFrame(conn,8<<20)
	if err!=nil{return cid.Undef,err}
	if frame.Kind!=kind || !frame.Sender.Equals(from) || !frame.Destination.Equals(to){
		t.Fatal("incorrect peer frame")
	}
	if err:=ImportTransferBundle(context.Background(),frame.Bundle,f.j.store);err!=nil{t.Fatal(err)}
	return frame.Bundle.Root,nil
}

func TestCausalRestartNetwork(t *testing.T){
	image:=os.Getenv("GRID_CAUSAL_RESTART_IMAGE")
	if image==""{t.Skip("set GRID_CAUSAL_RESTART_IMAGE")}
	root:=t.TempDir()
	ownerKey,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{t.Fatal(err)}
	ownerPublic:=elliptic.Marshal(elliptic.P256(),ownerKey.X,ownerKey.Y)
	ownerDER,err:=x509.MarshalECPrivateKey(ownerKey);if err!=nil{t.Fatal(err)}
	providerPublic,providerKey,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	for _,name:=range []string{"owner","provider"}{
		if err:=os.Mkdir(filepath.Join(root,name),0o700);err!=nil{t.Fatal(err)}
		key:=[]byte(providerKey);if name=="owner"{key=ownerDER}
		if err:=os.WriteFile(filepath.Join(root,name+".key"),key,0o600);err!=nil{t.Fatal(err)}
	}
	prefix:=fmt.Sprintf("gridspec-causal-restart-%d-%d",os.Getpid(),autonomousSerial.Add(1))
	network:=prefix+"-net"
	runDockerTestCommand(t,"network","create",network)
	t.Cleanup(func(){runDockerCleanupCommand(t,"No such network","network","rm",network)})
	t.Cleanup(func(){for _,name:=range []string{"owner","provider"}{runDockerCleanupCommand(t,"No such container","rm","-f",prefix+"-"+name)}})
	for _,name:=range []string{"provider","owner"}{
		runDockerTestCommand(t,"run","-d","--name",prefix+"-"+name,"--network",network,"--network-alias",name,
			"--user",fmt.Sprintf("%d:%d",os.Getuid(),os.Getgid()),
			"--mount","type=bind,src="+filepath.Join(root,name)+",dst=/runtime",
			"--mount","type=bind,src="+filepath.Join(root,name+".key")+",dst=/node.key,readonly",
			"--env","GRID_CAUSAL_RESTART_NODE="+name,
			"--env","GRID_CAUSAL_RESTART_OWNER_PUBLIC="+base64.StdEncoding.EncodeToString(ownerPublic),
			"--env","GRID_CAUSAL_RESTART_PROVIDER_PUBLIC="+base64.StdEncoding.EncodeToString(providerPublic),
			image,"-test.run=^TestCausalRestartProcess$","-test.v","-test.timeout=120s")
	}
	// Host disruption is based solely on durable node-owned markers.
	// No host messages, provider results, CAS copies, or state changes.
	interrupt:=func(name,marker string)cid.Cid{
		t.Helper()
		path:=filepath.Join(root,name,marker)
		deadline:=time.Now().Add(45*time.Second)
		for time.Now().Before(deadline){
			if data,err:=os.ReadFile(path);err==nil{
				if id,err:=cid.Parse(strings.TrimSpace(string(data)));err==nil{
					runDockerTestCommand(t,"kill","--signal=KILL",prefix+"-"+name)
					exit:=runDockerTestCommand(t,"wait",prefix+"-"+name)
					if exit!="137"{t.Fatalf("expected SIGKILL exit 137, got %s",exit)}
					runDockerTestCommand(t,"start",prefix+"-"+name)
					t.Logf("killed and restarted %s after %s=%s",name,marker,id)
					return id
				}
			}else if !errors.Is(err,os.ErrNotExist){t.Fatal(err)}
			time.Sleep(50*time.Millisecond)
		}
		t.Fatalf("missing %s marker; logs: %s",name,runDockerTestCommand(t,"logs",prefix+"-"+name))
		return cid.Undef
	}
	initial:=interrupt("owner","before-dispatch")
	recorded:=interrupt("provider","before-reply")
	for _,name:=range []string{"owner","provider"}{
		exit:=runDockerTestCommand(t,"wait",prefix+"-"+name)
		t.Logf("%s exit=%s\n%s",name,exit,runDockerTestCommand(t,"logs",prefix+"-"+name))
		if exit!="0"{t.Fatalf("%s failed",name)}
	}
	ownerStore,err:=OpenDirectoryStore(filepath.Join(root,"owner","store"));if err!=nil{t.Fatal(err)}
	f:=restartSetup(t,ownerStore,ownerPublic,providerPublic)
	head,err:=f.j.read();if err!=nil || !head.Defined(){t.Fatalf("missing final accepted head: %v",err)}
	view,err:=f.j.replay(head);if err!=nil || len(view.pending)!=0{t.Fatalf("outbox not drained: %v",err)}
	last,err:=f.j.record(head);if err!=nil{t.Fatal(err)}
	first,err:=f.j.record(last.previous);if err!=nil || !first.previous.Equals(initial){t.Fatalf("wrong history: %v",err)}
	start,err:=f.j.record(initial);if err!=nil || start.previous.Defined() || len(start.intents)!=2{t.Fatalf("wrong initial acceptance: %v",err)}
	providerDir:=filepath.Join(root,"provider")
	if replayed:=restartRead(t,filepath.Join(providerDir,"replayed-result"));!replayed.Equals(recorded){t.Fatal("provider did not replay exact persisted result")}
	providerStore,err:=OpenDirectoryStore(filepath.Join(providerDir,"store"));if err!=nil{t.Fatal(err)}
	ph:=horizontalFixture{context.Background(),providerStore,f.j.g.crypto.h.kernel}
	for i,e:=range []causalJournalEntry{first,last}{
		result:=restartRead(t,filepath.Join(providerDir,"attempt-"+start.intents[i].String()))
		v,err:=ph.get(result)
		if err!=nil || !horizontalList(v,"restart-result/experiment-1",3) ||
			!v.List[1].CID.Equals(e.input) || len(e.proofs)!=1 || !v.List[2].CID.Equals(e.proofs[0]){
			t.Fatalf("accepted result differs from provider's durable record: %v",err)
		}
		if i==0 && !result.Equals(recorded){t.Fatal("first result changed after restart")}
	}
	files,err:=filepath.Glob(filepath.Join(providerDir,"attempt-*"))
	if err!=nil || len(files)!=2{t.Fatalf("expected exactly two synthetic attempt records: %v",err)}
	t.Log("verified two process kills, recovered signed outbox, exact persisted result replay and two distinct synthetic attempt records")
}

func TestCausalRestartProcess(t *testing.T){
	name:=os.Getenv("GRID_CAUSAL_RESTART_NODE")
	if name==""{t.Skip("container-only entry point")}
	ctx:=context.Background()
	decode:=func(name string)[]byte{
		t.Helper();b,err:=base64.StdEncoding.DecodeString(os.Getenv(name));if err!=nil{t.Fatal(err)};return b
	}
	ownerPublic:=decode("GRID_CAUSAL_RESTART_OWNER_PUBLIC")
	providerPublic:=decode("GRID_CAUSAL_RESTART_PROVIDER_PUBLIC")
	info,err:=os.Stat("/node.key");if err!=nil || info.Mode().Perm()!=0o600{t.Fatal("invalid private key permissions")}
	key,err:=os.ReadFile("/node.key");if err!=nil{t.Fatal(err)}
	store,err:=OpenDirectoryStore("/runtime/store");if err!=nil{t.Fatal(err)}
	f:=restartSetup(t,store,ownerPublic,providerPublic)
	h:=f.j.g.crypto.h
	pause:=func(){for{time.Sleep(time.Second)}} // host SIGKILL at durable marker
	if name=="provider"{
		if len(key)!=ed25519.PrivateKeySize || !ed25519.PublicKey(providerPublic).Equal(ed25519.PrivateKey(key).Public()){t.Fatal("wrong provider key")}
		signer:=func(msg []byte)([]byte,error){return ed25519.Sign(ed25519.PrivateKey(key),msg),nil}
		listener,err:=net.Listen("tcp",":7615");if err!=nil{t.Fatal(err)}
		defer listener.Close()
		if err:=listener.(*net.TCPListener).SetDeadline(time.Now().Add(90*time.Second));err!=nil{t.Fatal(err)}
		delivered:=map[string]bool{}
		for len(delivered)<2{
			conn,err:=listener.Accept();if err!=nil{t.Fatal(err)}
			if err:=conn.SetDeadline(time.Now().Add(20*time.Second));err!=nil{t.Fatal(err)}
			root,err:=restartReceive(t,f,conn,PeerServiceRequest,f.owner.id,f.provider.id)
			if err!=nil{conn.Close();continue}
			req,err:=h.get(root)
			if err!=nil || !horizontalList(req,"restart-dispatch/experiment-1",3) || !cryptoFixtureLinks(req,1,3){t.Fatal("invalid dispatch")}
			head,intent:=req.List[1].CID,req.List[2].CID
			view,err:=f.j.replay(head);if err!=nil{t.Fatal(err)}
			pending:=false
			for _,id:=range view.pending{pending=pending || id.Equals(intent)}
			if !pending{t.Fatal("request not in signed accepted outbox")}
			path:=filepath.Join("/runtime","attempt-"+intent.String())
			result:=restartRead(t,path)
			if !result.Defined(){
				// The synthetic effect is the durable signed result record
				// itself. No real-world operation occurs in this fixture.
				data:=restartPut(t,h,List(Text("causal-result/experiment-1"),Link(intent),Bool(true)))
				s,p:=restartSign(t,f,f.provider,cid.Undef,data,signer)
				result=restartPut(t,h,List(Text("restart-result/experiment-1"),Link(s),Link(p)))
				restartWrite(t,path,result)
				if !restartRead(t,"/runtime/before-reply").Defined(){
					restartWrite(t,"/runtime/before-reply",result)
					pause()
				}
			}else{
				if !restartRead(t,"/runtime/replayed-result").Defined(){restartWrite(t,"/runtime/replayed-result",result)}
			}
			v,err:=h.get(result)
			if err!=nil || !horizontalList(v,"restart-result/experiment-1",3) || !cryptoFixtureLinks(v,1,3){t.Fatal("invalid persisted result")}
			if _,err:=f.j.g.crypto.authorize(f.provider.policy,v.List[1].CID,[]cid.Cid{v.List[2].CID});err!=nil{t.Fatal(err)}
			if _,err:=f.j.g.result(v.List[1].CID,intent);err!=nil{t.Fatal(err)}
			err=restartSend(t,f,conn,PeerServiceReply,f.provider.id,f.owner.id,result)
			conn.Close()
			if err==nil{delivered[intent.KeyString()]=true}
		}
		return
	}
	if name!="owner"{t.Fatal("unknown node")}
	private,err:=x509.ParseECPrivateKey(key)
	if err!=nil || base64.StdEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(),private.X,private.Y))!=base64.StdEncoding.EncodeToString(ownerPublic){t.Fatal("wrong owner key")}
	signer:=func(msg []byte)([]byte,error){d:=sha256.Sum256(msg);return ecdsa.SignASN1(rand.Reader,private,d[:])}
	advance:=func(head,statement cid.Cid,proofs []cid.Cid)cid.Cid{
		t.Helper()
		view,err:=f.j.replay(head);if err!=nil{t.Fatal(err)}
		next,intents,err:=f.j.g.sequence(f.j.graph,view.frontier,statement,proofs);if err!=nil{t.Fatal(err)}
		payload:=restartPut(t,h,List(Text("causal-acceptance/experiment-1"),Link(f.j.graph),causalOptional(head),
			causalOptional(view.frontier),Link(next),causalOptional(statement),causalJournalLinks(proofs),causalJournalLinks(intents)))
		s,p:=restartSign(t,f,f.owner,head,payload,signer)
		wrapper:=restartPut(t,h,List(Text("causal-acceptance-proof/experiment-1"),Link(s),List(Link(p))))
		if err:=f.j.commit(head,wrapper);err!=nil{t.Fatal(err)}
		return wrapper
	}
	head,err:=f.j.read();if err!=nil{t.Fatal(err)}
	if !head.Defined(){
		head=advance(cid.Undef,cid.Undef,nil)
		restartWrite(t,"/runtime/before-dispatch",head)
		pause()
	}
	if !restartRead(t,"/runtime/before-dispatch").Defined(){t.Fatal("missing restart marker")}
	for{
		view,err:=f.j.replay(head);if err!=nil{t.Fatal(err)}
		if len(view.pending)==0{return}
		intent:=view.pending[0]
		request:=restartPut(t,h,List(Text("restart-dispatch/experiment-1"),Link(head),Link(intent)))
		deadline:=time.Now().Add(70*time.Second)
		var reply cid.Cid
		for time.Now().Before(deadline){
			conn,err:=net.DialTimeout("tcp","provider:7615",time.Second)
			if err==nil{
				if err:=conn.SetDeadline(time.Now().Add(5*time.Second));err!=nil{t.Fatal(err)}
				err=restartSend(t,f,conn,PeerServiceRequest,f.owner.id,f.provider.id,request)
				if err==nil{reply,err=restartReceive(t,f,conn,PeerServiceReply,f.provider.id,f.owner.id)}
				conn.Close()
				if err==nil{break}
			}
			time.Sleep(100*time.Millisecond)
		}
		if !reply.Defined(){t.Fatal("no provider reply after retry")}
		v,err:=h.get(reply)
		if err!=nil || !horizontalList(v,"restart-result/experiment-1",3) || !cryptoFixtureLinks(v,1,3){t.Fatal("invalid reply")}
		if _,err:=f.j.g.result(v.List[1].CID,intent);err!=nil{t.Fatal(err)}
		head=advance(head,v.List[1].CID,[]cid.Cid{v.List[2].CID})
	}
}
