package watcher

import (
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

type roundTripFunc func(*http.Request)(*http.Response,error)
func (f roundTripFunc) RoundTrip(r *http.Request)(*http.Response,error){return f(r)}
func response(status int,body string)*http.Response{
 return &http.Response{StatusCode:status,Header:make(http.Header),Body:io.NopCloser(strings.NewReader(body))}
}
func TestSessionRefreshCacheRotation(t *testing.T){
 path:=filepath.Join(t.TempDir(),"state.json")
 s:=newSessionManager(path,"legacy","seed")
 calls:=0
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  calls++
  if r.URL.String()!=refreshURL || r.Method!="POST" || r.Header.Get("senderCode")!="ZDRAV01001" || r.Header.Get("Authorization")!=""{t.Fatal("unexpected refresh request")}
  var body map[string]string
  if json.NewDecoder(r.Body).Decode(&body)!=nil{t.Fatal("bad body")}
  want:="seed";if calls>1{want="rotated"}
  if body["refreshToken"]!=want{t.Fatal("wrong refresh token")}
  return response(200,fmt.Sprintf(`{"accessToken":"access%d","refreshToken":"rotated","expiresIn":15}`,calls)),nil
 })}
 ctx:=context.Background()
 if a,e:=s.authorization(ctx,client,false);e!=nil||a!="access1"{t.Fatalf("first refresh: %v",e)}
 if a,e:=s.authorization(ctx,client,false);e!=nil||a!="access1"||calls!=1{t.Fatal("cache failed")}
 if left:=time.Until(s.expires);left<14*time.Minute||left>15*time.Minute{t.Fatal("wrong TTL unit")}
 info,e:=os.Stat(s.path);if e!=nil||info.Mode().Perm()!=0600{t.Fatal("session file permissions")}
 s.expires=time.Now().Add(20*time.Second)
 if a,e:=s.authorization(ctx,client,false);e!=nil||a!="access2"{t.Fatal("expiry refresh failed")}
 restarted:=newSessionManager(path,"","seed")
 if a,e:=restarted.authorization(ctx,client,false);e!=nil||a!="access3"{t.Fatal("rotation not restored")}
 changed:=newSessionManager(path,"","new-seed")
 if e:=changed.initialize();e!=nil||changed.refresh!="new-seed"{t.Fatal("new seed not honored")}
}

func TestSessionRejectionAndBackoff(t *testing.T){
 for _,status:=range []int{403,503}{
  s:=newSessionManager(filepath.Join(t.TempDir(),"state"),"","seed")
  calls:=0
  client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
   calls++
   return response(status,"secret response"),nil
  })}
  for i:=0;i<2;i++{
   if _,e:=s.authorization(context.Background(),client,false);e==nil||strings.Contains(e.Error(),"secret"){t.Fatal("unexpected error")}
  }
  if calls!=1{t.Fatal("repeated rejected or backed-off refresh")}
 }
}
func TestRecordsRetryReadOnly(t *testing.T){
 s:=newSessionManager(filepath.Join(t.TempDir(),"state"),"","seed")
 refresh,reads:=0,0
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  if r.URL.String()==refreshURL{
   refresh++
   return response(200,fmt.Sprintf(`{"accessToken":"a%d","refreshToken":"seed","expiresIn":15}`,refresh)),nil
  }
  reads++
  if r.Method!="GET"||r.URL.Path!="/api/v2/emias/iemk/doctors/entry"||r.Header.Get("Authorization")!=fmt.Sprintf("a%d",reads){t.Fatal("unexpected records retry")}
  if reads==1{return response(403,""),nil}
  return response(200,`{"items":[]}`),nil
 })}
 if _,e:=readRecords(context.Background(),client,config{Auth:s});e!=nil||reads!=2||refresh!=2{t.Fatalf("records retry failed: %v",e)}
}
func TestPolicySpaces(t *testing.T){
 t.Setenv("DOCTOR_NAME","test")
 t.Setenv("POLIS_NUMBER","1234 5678\u00a09012 3456")
 t.Setenv("BIRTHDAY","2000-01-01")
 c,e:=loadConfig(true)
 if e!=nil||c.Polis!="1234567890123456"{t.Fatal("policy normalization failed")}
}

func TestRefreshDiagnostic(t *testing.T){
 for _,tc:=range []struct{body,contentType,want string}{
  {`{"code":403,"message_code":"42","message":"refresh token expired SECRET"}`,"application/json","response=json; code=403; message_code=42; hint=expired"},
  {`{"error":"invalid_grant","error_description":"SECRET"}`,"application/json","response=json; hint=invalid_grant"},
  {`{"message":"SECRET","token":"SECRET"}`,"application/json","response=json"},
  {"<html>SECRET</html>","text/html","response=html"},
  {"SECRET","text/plain","response=non-json"},
  {"","text/plain","response=empty"},
 }{
  r:=response(403,tc.body);r.Header.Set("Content-Type",tc.contentType)
  if got:=refreshDiagnostic(r);got!=tc.want{t.Fatalf("diagnostic: got %q want %q",got,tc.want)}
 }
}
func TestRefreshRejectionRetainsDiagnostic(t *testing.T){
 s:=newSessionManager(filepath.Join(t.TempDir(),"state"),"","SECRET")
 calls:=0
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  calls++;return response(403,`{"message_code":42,"message":"invalid token SECRET"}`),nil
 })}
 for i:=0;i<2;i++{
  _,e:=s.authorization(context.Background(),client,false)
  if e==nil||!strings.Contains(e.Error(),"message_code=42")||!strings.Contains(e.Error(),"source=env")||strings.Contains(e.Error(),"SECRET"){t.Fatal("missing or unsafe diagnostic")}
 }
 if calls!=1{t.Fatal("repeated rejected request")}
}
