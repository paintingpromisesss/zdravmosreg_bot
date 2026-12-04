package watcher

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net/http"
 "os"
 "path/filepath"
 "strings"
 "sync"
 "time"
)

const refreshURL = "https://zdrav.mosreg.ru/api/v1/account/refreshToken"

type sessionError struct {
 msg string
 rejected bool
}
func (e *sessionError) Error() string { return e.msg }

type sessionDisk struct {
 SeedHash string `json:"seed_sha256"`
 Refresh string `json:"refresh_token"`
}

// The environment seed is authoritative when changed. A rotated refresh token
// is persisted with the seed fingerprint; access tokens remain in memory.
type sessionManager struct {
 mu sync.Mutex
 path, static, seed string
 refresh, access string
 expires time.Time
 initialized, rejected bool
 nextAttempt time.Time
 failures int
}

func newSessionManager(state, static, seed string)*sessionManager{
 return &sessionManager{path:state+".session.json",static:static,seed:seed}
}
func seedHash(seed string)string{
 sum:=sha256.Sum256([]byte(seed))
 return hex.EncodeToString(sum[:])
}
func (s *sessionManager) initialize()error{
 if s.initialized{return nil}
 s.refresh=s.seed
 b,err:=os.ReadFile(s.path)
 if err==nil {
  var disk sessionDisk
  if json.Unmarshal(b,&disk)!=nil || disk.SeedHash=="" || disk.Refresh=="" {return errors.New("invalid session state; inspect or remove session file before restarting")}
  if disk.SeedHash==seedHash(s.seed){s.refresh=disk.Refresh}
 }else if !os.IsNotExist(err){return errors.New("cannot read session state")}
 s.initialized=true
 return nil
}
func (s *sessionManager) persist()error{
 dir:=filepath.Dir(s.path)
 if os.MkdirAll(dir,0700)!=nil{return errors.New("cannot create session directory")}
 f,err:=os.CreateTemp(dir,".session-*")
 if err!=nil{return errors.New("cannot create session file")}
 defer os.Remove(f.Name())
 defer f.Close()
 if json.NewEncoder(f).Encode(sessionDisk{SeedHash:seedHash(s.seed),Refresh:s.refresh})!=nil || f.Sync()!=nil || f.Close()!=nil || os.Rename(f.Name(),s.path)!=nil{
  return errors.New("cannot persist session securely")
 }
 return nil
}
func (s *sessionManager) transient(msg string, minimum time.Duration)error{
 s.failures++
 delay:=time.Minute*time.Duration(1<<min(s.failures-1,4))
 if minimum>delay{delay=minimum}
 s.nextAttempt=time.Now().Add(delay)
 return &retryError{wait:delay,msg:msg}
}

func (s *sessionManager) authorization(ctx context.Context,client *http.Client,force bool)(string,error){
 s.mu.Lock()
 defer s.mu.Unlock()
 if s.seed=="" {
  if s.static=="" {return "",&sessionError{msg:"PORTAL_REFRESH_TOKEN or PORTAL_AUTHORIZATION required; booking refused",rejected:true}}
  return s.static,nil
 }
 if err:=s.initialize();err!=nil{return "",err}
 if s.rejected{return "",&sessionError{msg:"refresh session rejected; replace token and restart",rejected:true}}
 if !force && s.access!="" && time.Until(s.expires)>30*time.Second{return s.access,nil}
 if delay:=time.Until(s.nextAttempt);delay>0{return "",&retryError{wait:delay,msg:"session refresh backing off"}}
 payload,_:=json.Marshal(map[string]string{"refreshToken":s.refresh})
 req,err:=http.NewRequestWithContext(ctx,http.MethodPost,refreshURL,bytes.NewReader(payload))
 if err!=nil{return "",errors.New("cannot construct refresh request")}
 req.Header.Set("Accept","application/json")
 req.Header.Set("Content-Type","application/json")
 req.Header.Set("senderCode","ZDRAV01001")
 req.Header.Set("Origin","https://zdrav.mosreg.ru")
 started:=time.Now()
 resp,err:=client.Do(req)
 if err!=nil{return "",s.transient("session refresh network error",0)}
 defer resp.Body.Close()
 switch resp.StatusCode {
 case 400,401,403:
  s.rejected=true
  s.access=""
  return "",&sessionError{msg:fmt.Sprintf("session refresh HTTP %d; replace token and restart",resp.StatusCode),rejected:true}
 case 200:
 default:
  var wait time.Duration
  if d,e:=time.ParseDuration(resp.Header.Get("Retry-After")+"s");e==nil{wait=d}else if t,e:=http.ParseTime(resp.Header.Get("Retry-After"));e==nil{wait=time.Until(t)}
  return "",s.transient(fmt.Sprintf("session refresh HTTP %d",resp.StatusCode),wait)
 }
 var result struct{
  Access string `json:"accessToken"`
  Refresh string `json:"refreshToken"`
  Expires int `json:"expiresIn"`
 }
 if json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&result)!=nil || strings.TrimSpace(result.Access)=="" || strings.TrimSpace(result.Refresh)=="" || result.Expires<1 || result.Expires>1440 {
  return "",s.transient("invalid session refresh response",0)
 }
 // The refresh endpoint reports minutes, unlike getToken (seconds).
 rotated:=s.refresh!=result.Refresh
 s.refresh=result.Refresh
 if err:=s.persist();err!=nil{
  // Keep the new refresh token in memory, but do not book until it is durable.
  s.access=""
  return "",s.transient(err.Error(),0)
 }
 s.access=result.Access
 s.expires=started.Add(time.Duration(result.Expires)*time.Minute)
 s.failures=0
 s.nextAttempt=time.Time{}
 log.Printf("session refreshed; access TTL=%dm; refresh rotated=%t",result.Expires,rotated)
 return s.access,nil
}
