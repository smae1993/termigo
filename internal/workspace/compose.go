package workspace

import (
 "errors"
 "fmt"
 "io"
 "os"
 "path"
 "strings"
 "time"
 "unicode/utf8"

 "github.com/pkg/sftp"
)

type ComposeSpec struct {
 Name string `json:"name"`
 Directory string `json:"directory"`
 Files []string `json:"files"`
}
func composePrefix(spec ComposeSpec)(string,error){
 if !projectName.MatchString(spec.Name){return "",errors.New("invalid Compose project name")}
 dir,err:=remotePath(spec.Directory);if err!=nil{return "",err}
 if len(spec.Files)<1||len(spec.Files)>8{return "",errors.New("one to eight Compose files required")}
 cmd:="cd "+quote(dir)+" && docker compose --project-directory "+quote(dir)+" --project-name "+quote(spec.Name)
 seen:=map[string]bool{}
 for _,p:=range spec.Files{
  p,err=remotePath(p);if err!=nil{return "",err}
  if seen[p]{return "",errors.New("duplicate Compose file")};seen[p]=true
  cmd+=" --file "+quote(p)
 }
 return cmd,nil
}
func composeOperation(spec ComposeSpec,op string)(string,error){
 prefix,err:=composePrefix(spec);if err!=nil{return "",err}
 switch op{
 case "validate":return prefix+" config --quiet",nil
 case "services":return prefix+" config --services",nil
 case "pull":return prefix+" pull",nil
 case "build":return prefix+" build",nil
 case "deploy":return prefix+" up -d",nil
 case "recreate":return prefix+" up -d --force-recreate",nil
 case "logs":return prefix+" logs --no-color --tail 200",nil
 default:return "",errors.New("unsupported Compose operation")
 }
}
func (s *Service) ComposeOperation(id,secret string,spec ComposeSpec,op string)(string,error){
 cmd,err:=composeOperation(spec,op);if err!=nil{return "",err}
 timeout:=45*time.Second
 switch op{case "pull","build","deploy","recreate":
  validate,err:=composeOperation(spec,"validate");if err!=nil{return "",err}
  if _,err=s.run(id,secret,validate);err!=nil{return "",fmt.Errorf("validation: %w",err)}
  timeout=15*time.Minute
 }
 return s.runTimed(id,secret,cmd+" 2>&1",timeout)
}
func (s *Service) DiscoveredComposeSpec(id,secret,name string)(ComposeSpec,error){
 if !projectName.MatchString(name){return ComposeSpec{},errors.New("invalid project name")}
 projects,err:=s.Projects(id,secret);if err!=nil{return ComposeSpec{},err}
 var spec ComposeSpec
 for _,p:=range projects{if p.Name==name{spec.Name=p.Name;for _,file:=range strings.Split(p.ConfigFiles,","){spec.Files=append(spec.Files,strings.TrimSpace(file))};break}}
 if spec.Name==""{return spec,errors.New("project not found")}
 containers,err:=s.ProjectContainers(id,secret,name);if err!=nil{return spec,err}
 if len(containers)==0{return spec,errors.New("project has no containers to verify directory")}
 for _,c:=range containers{
  if !containerID.MatchString(c.ID){return spec,errors.New("invalid container ID")}
  raw,err:=s.run(id,secret,"docker inspect --format "+quote("{{ index .Config.Labels \"com.docker.compose.project.working_dir\" }}")+" "+c.ID)
  if err!=nil{return spec,err}
  dir:=strings.TrimSpace(raw)
  if _,err=remotePath(dir);err!=nil{return spec,err}
  if spec.Directory!=""&&dir!=spec.Directory{return spec,errors.New("inconsistent Compose directories")}
  spec.Directory=dir
 }
 _,err=composePrefix(spec);return spec,err
}
func (s *Service) CreateComposeFile(id,secret,p,text string)(string,error){
 p,err:=remotePath(p);if err!=nil{return "",err}
 if path.Ext(p)!=".yml"&&path.Ext(p)!=".yaml"{return "",errors.New("YAML file required")}
 if len(text)==0||len(text)>maxEditBytes||!utf8.ValidString(text)||strings.ContainsRune(text,0){return "",errors.New("invalid Compose document")}
 err=s.withSFTP(id,secret,45*time.Second,func(fs *sftp.Client)error{
  f,e:=fs.OpenFile(p,os.O_WRONLY|os.O_CREATE|os.O_EXCL);if e!=nil{return e}
  if e=fs.Chmod(p,0600);e==nil{var n int;n,e=io.WriteString(f,text);if e==nil&&n!=len(text){e=io.ErrShortWrite}}
  closeErr:=f.Close();if e==nil{e=closeErr}
  if e!=nil{if cleanup:=fs.Remove(p);cleanup!=nil{return fmt.Errorf("%w; partial file may remain: %v",e,cleanup)}}
  return e
 })
 if err!=nil{return "",err};return digest([]byte(text)),nil
}
