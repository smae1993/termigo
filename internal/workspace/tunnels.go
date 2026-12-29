package workspace

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "errors"
 "io"
 "net"
 "strconv"
 "strings"
 "sync"
 "time"

 "golang.org/x/crypto/ssh"
)

type TunnelInfo struct{
 ID string `json:"id"`
 HostID string `json:"hostId"`
 Local string `json:"local"`
 Remote string `json:"remote"`
}
type tunnel struct{
 info TunnelInfo
 listener net.Listener
 client *ssh.Client
 once sync.Once
 mu sync.Mutex
 closed bool
 connections map[net.Conn]struct{}
 slots chan struct{}
}
func(t *tunnel)close(){t.once.Do(func(){
 t.mu.Lock();t.closed=true;for c:=range t.connections{c.Close()};t.mu.Unlock()
 t.listener.Close();t.client.Close()
})}
func(t *tunnel)track(c net.Conn)bool{t.mu.Lock();defer t.mu.Unlock();if t.closed{c.Close();return false};t.connections[c]=struct{}{};return true}
func(t *tunnel)untrack(c net.Conn){t.mu.Lock();delete(t.connections,c);t.mu.Unlock();c.Close()}
func(t *tunnel)proxy(local net.Conn){
 defer func(){<-t.slots;t.untrack(local)}()
 ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
 remote,err:=t.client.DialContext(ctx,"tcp",t.info.Remote);if err!=nil{return}
 if !t.track(remote){return};defer t.untrack(remote)
 done:=make(chan struct{},2)
 copyHalf:=func(dst,src net.Conn){io.Copy(dst,src);if c,ok:=dst.(interface{CloseWrite()error});ok{c.CloseWrite()}else{dst.Close()};done<-struct{}{}}
 go copyHalf(remote,local);go copyHalf(local,remote);<-done;<-done
}
func (s *Service) StartTunnel(id,secret string,localPort int,remoteHost string,remotePort int)(TunnelInfo,error){
 if localPort<0||localPort>65535||remotePort<1||remotePort>65535||remoteHost==""||strings.ContainsAny(remoteHost,"\x00\r\n /"){return TunnelInfo{},errors.New("invalid tunnel address or port")}
 h,err:=s.host(id);if err!=nil{return TunnelInfo{},err}
 c,err:=connect(h,secret);if err!=nil{return TunnelInfo{},err}
 l,err:=net.Listen("tcp",net.JoinHostPort("127.0.0.1",strconv.Itoa(localPort)));if err!=nil{c.Close();return TunnelInfo{},err}
 var random [16]byte;if _,err=rand.Read(random[:]);err!=nil{l.Close();c.Close();return TunnelInfo{},err}
 info:=TunnelInfo{ID:hex.EncodeToString(random[:]),HostID:id,Local:l.Addr().String(),Remote:net.JoinHostPort(remoteHost,strconv.Itoa(remotePort))}
 t:=&tunnel{info:info,listener:l,client:c,connections:map[net.Conn]struct{}{},slots:make(chan struct{},32)}
 s.tunnelsMu.Lock()
 if s.tunnelsClosing||len(s.tunnels)>=16{s.tunnelsMu.Unlock();t.close();return TunnelInfo{},errors.New("tunnel limit reached or app closing")}
 s.tunnels[info.ID]=t;s.tunnelsMu.Unlock()
 go func(){defer s.StopTunnel(info.ID);for{local,err:=l.Accept();if err!=nil{return};select{case t.slots<-struct{}{}:if t.track(local){go t.proxy(local)}else{<-t.slots};default:local.Close()}}}()
 go func(){c.Wait();s.StopTunnel(info.ID)}()
 return info,nil
}
func(s *Service) Tunnels()[]TunnelInfo{
 s.tunnelsMu.Lock();defer s.tunnelsMu.Unlock()
 result:=[]TunnelInfo{};for _,t:=range s.tunnels{result=append(result,t.info)};return result
}
func(s *Service) StopTunnel(id string){
 s.tunnelsMu.Lock();t:=s.tunnels[id];delete(s.tunnels,id);s.tunnelsMu.Unlock();if t!=nil{t.close()}
}
func(s *Service) stopHostTunnels(hostID string){
 s.tunnelsMu.Lock();ids:=[]string{};for id,t:=range s.tunnels{if t.info.HostID==hostID{ids=append(ids,id)}};s.tunnelsMu.Unlock();for _,id:=range ids{s.StopTunnel(id)}
}
func(s *Service) closeTunnels(){
 s.tunnelsMu.Lock();s.tunnelsClosing=true;list:=s.tunnels;s.tunnels=map[string]*tunnel{};s.tunnelsMu.Unlock();for _,t:=range list{t.close()}
}
