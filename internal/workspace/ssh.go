package workspace

import (
 "bytes"
 "errors"
 "fmt"
 "net"
 "strconv"
 "sync"
 "time"
 "golang.org/x/crypto/ssh"
)

func connect(h Host,password string) (*ssh.Client,error) {
 addr:=net.JoinHostPort(h.Address,strconv.Itoa(h.Port))
 conn,err:=net.DialTimeout("tcp",addr,10*time.Second)
 if err!=nil{return nil,err}
 if err=conn.SetDeadline(time.Now().Add(15*time.Second));err!=nil{conn.Close();return nil,err}
 cfg:=&ssh.ClientConfig{User:h.User,Auth:[]ssh.AuthMethod{ssh.Password(password)},HostKeyCallback:func(_ string,_ net.Addr,key ssh.PublicKey) error {
  actual:=ssh.FingerprintSHA256(key)
  if actual!=h.Fingerprint{return fmt.Errorf("SSH host key mismatch: received %s; verify independently",actual)}
  return nil
 }}
 c,ch,req,err:=ssh.NewClientConn(conn,addr,cfg)
 if err!=nil{conn.Close();return nil,err}
 if err=conn.SetDeadline(time.Time{});err!=nil{c.Close();return nil,err}
 return ssh.NewClient(c,ch,req),nil
}

type limitedBuffer struct { mu sync.Mutex; b bytes.Buffer; overflow bool }
func (b *limitedBuffer) Write(p []byte)(int,error){
 b.mu.Lock();defer b.mu.Unlock()
 left:=4*1024*1024-b.b.Len()
 if len(p)>left { b.overflow=true; if left>0{b.b.Write(p[:left])} }else{b.b.Write(p)}
 return len(p),nil
}
func (s *Service) run(id,password,command string)(string,error){
 h,err:=s.host(id);if err!=nil{return "",err}
 c,err:=connect(h,password);if err!=nil{return "",err};defer c.Close()
 timer:=time.AfterFunc(45*time.Second,func(){c.Close()});defer timer.Stop()
 session,err:=c.NewSession();if err!=nil{return "",err};defer session.Close()
 var stdout,stderr limitedBuffer
 session.Stdout=&stdout;session.Stderr=&stderr
 err=session.Run(command)
 if stdout.overflow||stderr.overflow{return "",errors.New("remote output exceeds 4 MiB limit")}
 if err!=nil{return "",fmt.Errorf("remote command failed: %w: %.2048s",err,stderr.b.String())}
 return stdout.b.String(),nil
}
