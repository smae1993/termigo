package workspace

import (
 "errors"
 "regexp"
 "time"
)

var dockerName=regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$")
var imageReference=regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_./:@-]{0,511}$")
var imageID=regexp.MustCompile("^sha256:[a-f0-9]{64}$")
func dockerResourceCommand(kind,action,target string)(string,error){
 switch kind {
 case "images":
  switch action{
  case "pull":if imageReference.MatchString(target){return "docker image pull "+quote(target),nil}
  case "remove":if imageID.MatchString(target)||imageReference.MatchString(target){return "docker image rm "+quote(target),nil}
  }
 case "networks":
  if dockerName.MatchString(target){
   switch action{case "create":return "docker network create --driver bridge "+quote(target),nil;case "remove":return "docker network rm "+quote(target),nil}
  }
 case "volumes":
  if dockerName.MatchString(target){
   switch action{case "create":return "docker volume create "+quote(target),nil;case "remove":return "docker volume rm "+quote(target),nil}
  }
 }
 return "",errors.New("unsupported Docker resource operation or invalid target")
}
func (s *Service) DockerResourceAction(id,secret,kind,action,target string)(string,error){
 cmd,err:=dockerResourceCommand(kind,action,target);if err!=nil{return "",err}
 timeout:=45*time.Second;if action=="pull"{timeout=15*time.Minute}
 return s.runTimed(id,secret,cmd+" 2>&1",timeout)
}
func (s *Service) ContainerDetails(id,secret,target string)(string,error){
 if !containerID.MatchString(target){return "",errors.New("invalid container ID")}
 // Deliberately omit environment variables and raw inspect output.
 format:="Name: {{.Name}}\nImage: {{.Config.Image}}\nState: {{.State.Status}}\nRestart policy: {{.HostConfig.RestartPolicy.Name}}\nPorts: {{json .NetworkSettings.Ports}}\nNetworks: {{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}\nMounts: {{range .Mounts}}{{.Type}}: {{.Source}} -> {{.Destination}}; {{end}}"
 return s.run(id,secret,"docker inspect --format "+quote(format)+" "+target)
}
