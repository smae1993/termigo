package workspace
import "testing"

func TestResourceTable(t *testing.T){
 spec,err:=specFor("images");if err!=nil{t.Fatal(err)}
 table,err:=makeResourceTable(spec,`{"Repository":"nginx","Tag":"latest","ID":"sha256:abc","Size":"20MB","CreatedSince":"2 days ago"}`)
 if err!=nil||len(table.Rows)!=1||table.Rows[0][0]!="nginx"||table.Rows[0][3]!="20MB"{t.Fatalf("%+v %v",table,err)}
 if _,err=specFor("prune");err==nil{t.Fatal("unexpected action allowed")}
}
