package workspace

import (
 "crypto/rand"
 "database/sql"
 "encoding/base64"
 "encoding/hex"
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "sync"
 _ "modernc.org/sqlite"
)

type Host struct {
 ID string `json:"id"`
 Name string `json:"name"`
 Address string `json:"address"`
 Port int `json:"port"`
 User string `json:"user"`
 Fingerprint string `json:"fingerprint"`
 Auth string `json:"auth"`
 KeyPath string `json:"keyPath"`
}

type Service struct { db *sql.DB; terminalsMu sync.Mutex; terminals map[string]*terminal; closing bool; tunnelsMu sync.Mutex; tunnels map[string]*tunnel; tunnelsClosing bool }

func Open() (*Service,error) {
 dir, err := os.UserConfigDir(); if err != nil { return nil,err }
 dir=filepath.Join(dir,"termigo")
 if err=os.MkdirAll(dir,0700); err!=nil { return nil,err }
 return openDB(filepath.Join(dir,"hosts.db"))
}

func openDB(path string) (*Service,error) {
 db,err:=sql.Open("sqlite",path); if err!=nil { return nil,err }
 db.SetMaxOpenConns(1)
 if _,err=db.Exec("CREATE TABLE IF NOT EXISTS hosts(id TEXT PRIMARY KEY, name TEXT NOT NULL, address TEXT NOT NULL, port INTEGER NOT NULL, username TEXT NOT NULL, fingerprint TEXT NOT NULL)");err!=nil { db.Close(); return nil,err }
 if err:=migrateHosts(db);err!=nil{db.Close();return nil,err}
 return &Service{db:db, terminals:make(map[string]*terminal), tunnels:make(map[string]*tunnel)},nil
}

func (s *Service) Close() error { s.closeTunnels(); s.terminalsMu.Lock(); s.closing=true; for id,t:=range s.terminals { t.close(); delete(s.terminals,id) }; s.terminalsMu.Unlock(); return s.db.Close() }

func migrateHosts(db *sql.DB)error{
 rows,err:=db.Query("PRAGMA table_info(hosts)");if err!=nil{return err}
 present:=map[string]bool{}
 for rows.Next(){var cid,notnull,pk int;var name,typ string;var defaultValue sql.NullString;if err=rows.Scan(&cid,&name,&typ,&notnull,&defaultValue,&pk);err!=nil{rows.Close();return err};present[name]=true}
 err=rows.Err();rows.Close();if err!=nil{return err}
 if !present["auth"]{if _,err=db.Exec("ALTER TABLE hosts ADD COLUMN auth TEXT NOT NULL DEFAULT 'password'");err!=nil{return err}}
 if !present["key_path"]{if _,err=db.Exec("ALTER TABLE hosts ADD COLUMN key_path TEXT NOT NULL DEFAULT ''");err!=nil{return err}}
 return nil
}

func validateHost(h Host) error {
 if h.Auth!="password"&&h.Auth!="key"{return errors.New("invalid SSH authentication method")}
 if h.Auth=="key"&&(!filepath.IsAbs(h.KeyPath)||strings.ContainsAny(h.KeyPath,"\x00\r\n")){return errors.New("absolute private key path required")}
 if strings.TrimSpace(h.Name)=="" || strings.TrimSpace(h.Address)=="" || strings.TrimSpace(h.User)=="" || h.Port<1 || h.Port>65535 { return errors.New("name, address, username and valid port required") }
 if strings.ContainsAny(h.Address,"\x00\r\n /") || strings.ContainsAny(h.User,"\x00\r\n") { return errors.New("invalid address or username") }
 raw,err:=base64.RawStdEncoding.DecodeString(strings.TrimPrefix(h.Fingerprint,"SHA256:"))
 if !strings.HasPrefix(h.Fingerprint,"SHA256:") || err!=nil || len(raw)!=32 { return errors.New("verified SHA256 SSH fingerprint required") }
 return nil
}

func (s *Service) SaveHost(h Host) (Host,error) {
 if h.Auth==""{h.Auth="password"};if h.Auth=="password"{h.KeyPath=""};h.Name=strings.TrimSpace(h.Name); h.Address=strings.TrimSpace(h.Address); h.User=strings.TrimSpace(h.User); h.Fingerprint=strings.TrimSpace(h.Fingerprint)
 if err:=validateHost(h);err!=nil{return Host{},err}
 if h.ID=="" { var b [16]byte; if _,err:=rand.Read(b[:]);err!=nil{return Host{},err};h.ID=hex.EncodeToString(b[:]) }
 if len(h.ID)!=32 {return Host{},errors.New("invalid host ID")}
 if _,err:=hex.DecodeString(h.ID);err!=nil{return Host{},errors.New("invalid host ID")}
 if old,e:=s.host(h.ID);e==nil&&credentialKey(old)!=credentialKey(h){if err:=forgetCredential(old);err!=nil{return Host{},fmt.Errorf("remove old credential: %w",err)}}
 _,err:=s.db.Exec("INSERT INTO hosts(id,name,address,port,username,fingerprint,auth,key_path) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,address=excluded.address,port=excluded.port,username=excluded.username,fingerprint=excluded.fingerprint,auth=excluded.auth,key_path=excluded.key_path",h.ID,h.Name,h.Address,h.Port,h.User,h.Fingerprint,h.Auth,h.KeyPath)
 return h,err
}

func (s *Service) Hosts() ([]Host,error) {
 rows,err:=s.db.Query("SELECT id,name,address,port,username,fingerprint,auth,key_path FROM hosts ORDER BY name,id")
 if err!=nil{return nil,err};defer rows.Close()
 result:=[]Host{}
 for rows.Next(){var h Host;if err:=rows.Scan(&h.ID,&h.Name,&h.Address,&h.Port,&h.User,&h.Fingerprint,&h.Auth,&h.KeyPath);err!=nil{return nil,err};result=append(result,h)}
 return result,rows.Err()
}
func (s *Service) DeleteHost(id string) error { h,err:=s.host(id);if err!=nil{return err};if err=forgetCredential(h);err!=nil{return err};s.stopHostTunnels(id);_,err=s.db.Exec("DELETE FROM hosts WHERE id=?",id);return err }
func (s *Service) host(id string) (Host,error) {
 var h Host
 err:=s.db.QueryRow("SELECT id,name,address,port,username,fingerprint,auth,key_path FROM hosts WHERE id=?",id).Scan(&h.ID,&h.Name,&h.Address,&h.Port,&h.User,&h.Fingerprint,&h.Auth,&h.KeyPath)
 if err!=nil{return Host{},fmt.Errorf("host lookup: %w",err)}
 return h,nil
}
