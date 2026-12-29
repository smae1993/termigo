package workspace

import (
	"testing"
)

func TestResourceTable(t *testing.T) {
	spec, err := specFor("images")
	if err != nil {
		t.Fatal(err)
	}
	table, err := makeResourceTable(spec, `{"Repository":"nginx","Tag":"latest","ID":"sha256:abc","Size":"20MB","CreatedSince":"2 days ago"}`)
	if err != nil || len(table.Rows) != 1 || table.Rows[0][0] != "nginx" || table.Rows[0][3] != "20MB" {
		t.Fatalf("%+v %v", table, err)
	}
	statsSpec, err := specFor("stats")
	if err != nil {
		t.Fatal(err)
	}
	statsTable, err := makeResourceTable(statsSpec, "{\"Name\":\"web\",\"CPUPerc\":\"1.25%\",\"MemUsage\":\"12MiB / 1GiB\",\"MemPerc\":\"1.20%\",\"NetIO\":\"1kB / 2kB\",\"BlockIO\":\"0B / 0B\",\"PIDs\":\"4\"}\n")
	if err != nil || len(statsTable.Rows) != 1 || statsTable.Rows[0][0] != "web" || statsTable.Rows[0][1] != "1.25%" {
		t.Fatalf("%+v %v", statsTable, err)
	}
	if _, err = specFor("prune"); err == nil {
		t.Fatal("unexpected action allowed")
	}
}
