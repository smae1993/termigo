package workspace

import (
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "github.com/zalando/go-keyring"
)
const vaultService="Termigo SSH"
func credentialKey(h Host)string{
 // Bind a saved secret to the exact host identity and authentication configuration.
 raw,_:=json.Marshal([]any{h.ID,h.Address,h.Port,h.User,h.Fingerprint,h.Auth,h.KeyPath})
 digest:=sha256.Sum256(raw);return hex.EncodeToString(digest[:])
}
func (s *Service) StoreCredential(id,secret string)error{
 h,err:=s.host(id);if err!=nil{return err}
 if secret==""||len(secret)>16384{return errors.New("invalid or empty credential")}
 return keyring.Set(vaultService,credentialKey(h),secret)
}
func (s *Service) LoadCredential(id string)(string,error){
 h,err:=s.host(id);if err!=nil{return "",err}
 return keyring.Get(vaultService,credentialKey(h))
}
func forgetCredential(h Host)error{
 err:=keyring.Delete(vaultService,credentialKey(h));if errors.Is(err,keyring.ErrNotFound){return nil};return err
}
func (s *Service) ForgetCredential(id string)error{
 h,err:=s.host(id);if err!=nil{return err};return forgetCredential(h)
}
