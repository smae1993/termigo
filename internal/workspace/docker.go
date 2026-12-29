package workspace

import (
 "bufio"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
)

type Container struct { ID string; Names string; Image string; State string; Status string; Ports string }
type Project struct { Name string; Status string; ConfigFiles string }

var containerID=regexp.MustCompile("^[a-f0-9]{12,64}$")
var projectName=regexp.MustCompile("^[a-z0-9][a-z0-9_-]*$")

func decodeRows[T any](raw string)([]T,error){
 rows:=[]T{}
 if strings.TrimSpace(raw)==""{return rows,nil}
 if strings.HasPrefix(strings.TrimSpace(raw),"["){if err:=json.Unmarshal([]byte(raw),&rows);err!=nil{return nil,err};return rows,nil}
 scanner:=bufio.NewScanner(strings.NewReader(raw));scanner.Buffer(make([]byte,4096),4*1024*1024)
 for scanner.Scan(){if strings.TrimSpace(scanner.Text())==""{continue};var row T;if err:=json.Unmarshal(scanner.Bytes(),&row);err!=nil{return nil,err};rows=append(rows,row)}
 return rows,scanner.Err()
}
func (s *Service) Containers(id,password string)([]Container,error){
 raw,err:=s.run(id,password,"docker ps -a --no-trunc --format json");if err!=nil{return nil,err}
 return decodeRows[Container](raw)
}
func (s *Service) ContainerAction(id,password,target,action string)error{
 if !containerID.MatchString(target){return errors.New("invalid container ID")}
 switch action{case "start","stop","restart","pause","unpause","rm":default:return errors.New("unsupported container action")}
 _,err:=s.run(id,password,"docker container "+action+" "+target);return err
}
func (s *Service) ContainerLogs(id,password,target string)(string,error){
 if !containerID.MatchString(target){return "",errors.New("invalid container ID")}
 return s.run(id,password,"docker logs --tail 200 "+target+" 2>&1")
}
func (s *Service) Projects(id,password string)([]Project,error){
 raw,err:=s.run(id,password,"docker compose ls --all --format json");if err!=nil{return nil,err}
 return decodeRows[Project](raw)
}
func quote(v string)string{return "'"+strings.ReplaceAll(v,"'","'\\''")+"'"}
func composeCommand(p Project,action string)(string,error){
 if !projectName.MatchString(p.Name){return "",errors.New("invalid project name")}
 switch action{case "start","stop","restart":default:return "",errors.New("unsupported compose action")}
 if strings.TrimSpace(p.ConfigFiles)==""{return "",errors.New("compose files unavailable")}
 cmd:="docker compose --project-name "+quote(p.Name)
 for _,f:=range strings.Split(p.ConfigFiles,","){
  f=strings.TrimSpace(f);if !strings.HasPrefix(f,"/")||strings.ContainsAny(f,"\x00\r\n"){return "",errors.New("absolute compose file path required")}
  cmd+=" --file "+quote(f)
 }
 return cmd+" "+action,nil
}
func (s *Service) ProjectAction(id,password,name,action string)error{
 projects,err:=s.Projects(id,password);if err!=nil{return err}
 for _,p:=range projects{if p.Name==name{
  cmd,err:=composeCommand(p,action);if err!=nil{return err}
  containers,err:=s.ProjectContainers(id,password,name);if err!=nil{return err}
  if len(containers)==0{return errors.New("project has no containers to verify working directory")}
  dir:=""
  for _,c:=range containers{
   if !containerID.MatchString(c.ID){return errors.New("invalid discovered container ID")}
   raw,err:=s.run(id,password,"docker inspect --format "+quote("{{ index .Config.Labels \"com.docker.compose.project.working_dir\" }}")+" "+c.ID)
   if err!=nil{return err}
   current:=strings.TrimSpace(raw)
   if !strings.HasPrefix(current,"/")||strings.ContainsAny(current,"\x00\r\n"){return errors.New("compose working directory unavailable")}
   if dir!=""&&current!=dir{return errors.New("inconsistent compose project directories")}
   dir=current
  }
  _,err=s.run(id,password,"cd "+quote(dir)+" && "+cmd);return err
 }}
 return fmt.Errorf("compose project not found: %s",name)
}
