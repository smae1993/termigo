package workspace

import (
 "crypto/sha256"
 "crypto/rand"
 "unicode/utf8"
 "encoding/hex"
 "errors"
 "fmt"
 "io"
 "os"
 "path"
 "path/filepath"
 "sort"
 "strings"
 "time"

 "github.com/pkg/sftp"
)

const maxEditBytes=1024*1024
const maxTransferBytes int64=2*1024*1024*1024

type RemoteFile struct {
 Name string `json:"name"`
 Path string `json:"path"`
 Size int64 `json:"size"`
 Mode string `json:"mode"`
 Directory bool `json:"directory"`
 Link bool `json:"link"`
 Modified string `json:"modified"`
}
type RemoteListing struct { Path string `json:"path"`; Files []RemoteFile `json:"files"` }
type RemoteDocument struct { Text string `json:"text"`; Revision string `json:"revision"` }

func remotePath(p string)(string,error){
 if !strings.HasPrefix(p,"/")||strings.ContainsAny(p,"\x00\r\n"){return "",errors.New("absolute remote path required")}
 return path.Clean(p),nil
}
func (s *Service) withSFTP(id,secret string,timeout time.Duration,fn func(*sftp.Client)error)error{
 h,err:=s.host(id);if err!=nil{return err}
 c,err:=connect(h,secret);if err!=nil{return err};defer c.Close()
 timer:=time.AfterFunc(timeout,func(){c.Close()});defer timer.Stop()
 fs,err:=sftp.NewClient(c);if err!=nil{return err};defer fs.Close()
 return fn(fs)
}
func (s *Service) ListFiles(id,secret,dir string)(result RemoteListing,err error){
 err=s.withSFTP(id,secret,45*time.Second,func(fs *sftp.Client)error{
  if dir==""{var e error;dir,e=fs.Getwd();if e!=nil{return e}}
  p,e:=remotePath(dir);if e!=nil{return e}
  files,e:=fs.ReadDir(p);if e!=nil{return e}
  if len(files)>20000{return errors.New("directory exceeds 20000 entries")}
  result=RemoteListing{Path:p,Files:[]RemoteFile{}}
  for _,v:=range files{result.Files=append(result.Files,RemoteFile{Name:v.Name(),Path:path.Join(p,v.Name()),Size:v.Size(),Mode:v.Mode().String(),Directory:v.IsDir(),Link:v.Mode()&os.ModeSymlink!=0,Modified:v.ModTime().Format(time.RFC3339)})}
  sort.Slice(result.Files,func(i,j int)bool{a,b:=result.Files[i],result.Files[j];if a.Directory!=b.Directory{return a.Directory};return a.Name<b.Name})
  return nil
 })
 return
}
func (s *Service) ReadRemoteFile(id,secret,p string)(doc RemoteDocument,err error){
 p,err=remotePath(p);if err!=nil{return}
 err=s.withSFTP(id,secret,45*time.Second,func(fs *sftp.Client)error{
  b,_,e:=readSmall(fs,p);if e!=nil{return e}
  if !utf8.Valid(b)||strings.ContainsRune(string(b),0){return errors.New("binary file cannot be edited")}
  doc=RemoteDocument{Text:string(b),Revision:digest(b)};return nil
 })
 return
}
func digest(b []byte)string{v:=sha256.Sum256(b);return hex.EncodeToString(v[:])}
func readSmall(fs *sftp.Client,p string)([]byte,os.FileInfo,error){
 info,e:=fs.Lstat(p);if e!=nil{return nil,nil,e}
 if !info.Mode().IsRegular()||info.Size()>maxEditBytes{return nil,nil,errors.New("regular file up to 1 MiB required")}
 f,e:=fs.Open(p);if e!=nil{return nil,nil,e};defer f.Close()
 b,e:=io.ReadAll(io.LimitReader(f,maxEditBytes+1));if e!=nil{return nil,nil,e};if len(b)>maxEditBytes{return nil,nil,errors.New("file too large")}
 return b,info,nil
}
func (s *Service) SaveRemoteFile(id,secret,p,revision,text string)(string,error){
 p,err:=remotePath(p);if err!=nil{return "",err};if len(text)>maxEditBytes||!utf8.ValidString(text)||strings.ContainsRune(text,0){return "",errors.New("invalid text")}
 err=s.withSFTP(id,secret,45*time.Second,func(fs *sftp.Client)error{
  old,info,e:=readSmall(fs,p);if e!=nil{return e}
  if digest(old)!=revision{return errors.New("file changed remotely; reload before saving")}
  if _,ok:=fs.HasExtension("posix-rename@openssh.com");!ok{return errors.New("server lacks atomic replacement support")}
  var random [12]byte;if _,e=rand.Read(random[:]);e!=nil{return e}
  tmp:=path.Join(path.Dir(p),".termigo-"+hex.EncodeToString(random[:]))
  f,e:=fs.OpenFile(tmp,os.O_WRONLY|os.O_CREATE|os.O_EXCL);if e!=nil{return e}
  defer fs.Remove(tmp)
  // Replacing an inode may change ownership/ACLs; reject ownership mismatch.
  n,e:=io.WriteString(f,text);if e==nil&&n!=len(text){e=io.ErrShortWrite}
  closeErr:=f.Close();if e==nil{e=closeErr};if e!=nil{return e}
  if e=fs.Chmod(tmp,info.Mode().Perm());e!=nil{return e}
  replacement,e:=fs.Stat(tmp);if e!=nil{return e}
  oldStat,ok:=info.Sys().(*sftp.FileStat);newStat,ok2:=replacement.Sys().(*sftp.FileStat)
  if !ok||!ok2||oldStat.UID!=newStat.UID||oldStat.GID!=newStat.GID||info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky)!=0{return errors.New("replacement would alter ownership or special permissions")}
  current,_,e:=readSmall(fs,p);if e!=nil{return e};if digest(current)!=revision{return errors.New("file changed while saving")}
  return fs.PosixRename(tmp,p)
 })
 if err!=nil{return "",err};return digest([]byte(text)),nil
}
func (s *Service) MakeRemoteDirectory(id,secret,p string)error{
 p,e:=remotePath(p);if e!=nil{return e}
 return s.withSFTP(id,secret,45*time.Second,func(fs *sftp.Client)error{return fs.Mkdir(p)})
}
func copyLimited(dst io.Writer,src io.Reader)(int64,error){
 n,e:=io.Copy(dst,io.LimitReader(src,maxTransferBytes+1));if e!=nil{return n,e};if n>maxTransferBytes{return n,errors.New("transfer exceeds 2 GiB limit")};return n,nil
}
func (s *Service) UploadFile(id,secret,local,remote string)(int64,error){
 if !filepath.IsAbs(local){return 0,errors.New("absolute local file path required")}
 remote,e:=remotePath(remote);if e!=nil{return 0,e}
 f,e:=os.Open(local);if e!=nil{return 0,e};defer f.Close()
 info,e:=f.Stat();if e!=nil{return 0,e};if !info.Mode().IsRegular()||info.Size()>maxTransferBytes{return 0,errors.New("regular local file up to 2 GiB required")}
 var n int64
 e=s.withSFTP(id,secret,10*time.Minute,func(fs *sftp.Client)error{
  out,e:=fs.OpenFile(remote,os.O_WRONLY|os.O_CREATE|os.O_EXCL);if e!=nil{return e}
  n,e=copyLimited(out,f);closeErr:=out.Close();if e==nil{e=closeErr}
  if e!=nil{if cleanup:=fs.Remove(remote);cleanup!=nil{return fmt.Errorf("%w; partial remote file may remain: %v",e,cleanup)}}
  return e
 })
 return n,e
}
func (s *Service) DownloadFile(id,secret,remote,local string)(int64,error){
 if !filepath.IsAbs(local){return 0,errors.New("absolute local file path required")}
 remote,e:=remotePath(remote);if e!=nil{return 0,e}
 var n int64
 e=s.withSFTP(id,secret,10*time.Minute,func(fs *sftp.Client)error{
  info,e:=fs.Lstat(remote);if e!=nil{return e};if !info.Mode().IsRegular()||info.Size()>maxTransferBytes{return errors.New("regular remote file up to 2 GiB required")}
  in,e:=fs.Open(remote);if e!=nil{return e};defer in.Close()
  out,e:=os.OpenFile(local,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if e!=nil{return e}
  n,e=copyLimited(out,in);closeErr:=out.Close();if e==nil{e=closeErr};if e!=nil{os.Remove(local)}
  return e
 })
 return n,e
}
