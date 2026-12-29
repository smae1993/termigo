package workspace

import (
 "strings"
 "testing"
)
func TestDecodeRows(t *testing.T){
 for _,raw:=range []string{"[{\"Name\":\"app\"}]","{\"Name\":\"app\"}\n"}{
  rows,err:=decodeRows[Project](raw);if err!=nil||len(rows)!=1||rows[0].Name!="app"{t.Fatalf("%v %v",rows,err)}
 }
}
func TestComposeCommand(t *testing.T){
 cmd,err:=composeCommand(Project{Name:"app",ConfigFiles:"/srv/my app/compose.yml"},"restart")
 if err!=nil||!strings.Contains(cmd,"'/srv/my app/compose.yml'"){t.Fatalf("%s %v",cmd,err)}
 if _,err=composeCommand(Project{Name:"app;id",ConfigFiles:"/x"},"start");err==nil{t.Fatal("unsafe name accepted")}
 if _,err=composeCommand(Project{Name:"app",ConfigFiles:"/x"},"down");err==nil{t.Fatal("unsupported action accepted")}
}
