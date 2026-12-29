package workspace

import (
 "crypto/rand"
 "encoding/base64"
 "encoding/hex"
 "errors"
 "io"
 "sync"
 "time"

 "golang.org/x/crypto/ssh"
)

const maxTerminalBuffer = 1024*1024
const maxTerminals = 8

type terminal struct {
 client *ssh.Client
 session *ssh.Session
 input io.WriteCloser
 mu sync.Mutex
 writeMu sync.Mutex
 data []byte
 done bool
 problem string
 once sync.Once
}
type TerminalRead struct {
 Data string `json:"data"`
 Closed bool `json:"closed"`
 Error string `json:"error"`
}
func (t *terminal) close(){t.once.Do(func(){t.client.Close()})}
func (t *terminal) Write(p []byte)(int,error){
 t.mu.Lock()
 defer t.mu.Unlock()
 if len(p)>maxTerminalBuffer-len(t.data) {
  t.problem="terminal output exceeded buffer; reconnect to continue"
  return 0,errors.New(t.problem)
 }
 t.data=append(t.data,p...)
 return len(p),nil
}
func validSize(cols,rows int)bool{return cols>=2&&cols<=500&&rows>=2&&rows<=300}

func (s *Service) OpenTerminal(hostID,password string,cols,rows int)(string,error){
 return s.openTerminal(hostID,password,cols,rows,"")
}
func (s *Service) OpenContainerTerminal(hostID,password,target,shell string,cols,rows int)(string,error){
 if !containerID.MatchString(target)||(shell!="sh"&&shell!="bash"){return "",errors.New("invalid container or shell")}
 return s.openTerminal(hostID,password,cols,rows,"docker exec -it "+target+" /bin/"+shell)
}
func (s *Service) openTerminal(hostID,password string,cols,rows int,command string)(string,error){
 if !validSize(cols,rows){return "",errors.New("invalid terminal dimensions")}
 h,err:=s.host(hostID);if err!=nil{return "",err}
 c,err:=connect(h,password);if err!=nil{return "",err}
 timer:=time.AfterFunc(15*time.Second,func(){c.Close()});defer timer.Stop()
 session,err:=c.NewSession();if err!=nil{c.Close();return "",err}
 input,err:=session.StdinPipe();if err!=nil{c.Close();return "",err}
 t:=&terminal{client:c,session:session,input:input}
 session.Stdout=t;session.Stderr=t
 if err=session.RequestPty("xterm-256color",rows,cols,ssh.TerminalModes{ssh.ECHO:1,ssh.TTY_OP_ISPEED:14400,ssh.TTY_OP_OSPEED:14400});err!=nil{t.close();return "",err}
 if command==""{err=session.Shell()}else{err=session.Start(command)};if err!=nil{t.close();return "",err}
 var b [16]byte
 if _,err=rand.Read(b[:]);err!=nil{t.close();return "",err}
 id:=hex.EncodeToString(b[:])
 s.terminalsMu.Lock()
 if s.closing||len(s.terminals)>=maxTerminals {s.terminalsMu.Unlock();t.close();return "",errors.New("terminal session limit reached or app closing")}
 s.terminals[id]=t;s.terminalsMu.Unlock()
 go func(){
  err:=session.Wait()
  t.mu.Lock()
  t.done=true
  if err!=nil&&t.problem==""{t.problem=err.Error()}
  t.mu.Unlock()
  t.close()
 }()
 return id,nil
}
func (s *Service) getTerminal(id string)(*terminal,error){
 s.terminalsMu.Lock();defer s.terminalsMu.Unlock()
 t:=s.terminals[id];if t==nil{return nil,errors.New("terminal not found")};return t,nil
}
func (s *Service) ReadTerminal(id string)(TerminalRead,error){
 t,err:=s.getTerminal(id);if err!=nil{return TerminalRead{},err}
 t.mu.Lock()
 result:=TerminalRead{Data:base64.StdEncoding.EncodeToString(t.data),Closed:t.done,Error:t.problem}
 t.data=nil
 t.mu.Unlock()
 if result.Closed {s.CloseTerminal(id)}
 return result,nil
}
func (s *Service) WriteTerminal(id,data string)error{
 if len(data)>65536{return errors.New("terminal input exceeds limit")}
 t,err:=s.getTerminal(id);if err!=nil{return err}
 t.writeMu.Lock();defer t.writeMu.Unlock()
 timer:=time.AfterFunc(5*time.Second,t.close);defer timer.Stop()
 _,err=io.WriteString(t.input,data);return err
}
func (s *Service) ResizeTerminal(id string,cols,rows int)error{
 if !validSize(cols,rows){return errors.New("invalid terminal dimensions")}
 t,err:=s.getTerminal(id);if err!=nil{return err}
 timer:=time.AfterFunc(5*time.Second,t.close);defer timer.Stop()
 return t.session.WindowChange(rows,cols)
}
func (s *Service) CloseTerminal(id string){
 s.terminalsMu.Lock();t:=s.terminals[id];delete(s.terminals,id);s.terminalsMu.Unlock()
 if t!=nil{t.close()}
}
