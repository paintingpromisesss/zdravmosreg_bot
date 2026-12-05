package watcher

import (
 "context"
 "fmt"
 "io"
 "net/http"
 "strings"
 "testing"
 "time"
)

type roundTripFunc func(*http.Request)(*http.Response,error)
func (f roundTripFunc) RoundTrip(r *http.Request)(*http.Response,error){return f(r)}
func response(status int,body string)*http.Response{
 return &http.Response{StatusCode:status,Header:make(http.Header),Body:io.NopCloser(strings.NewReader(body))}
}
func TestPolicySpaces(t *testing.T){
 t.Setenv("POLIS_NUMBER","1234 5678\u00a09012 3456")
 t.Setenv("BIRTHDAY","2000-01-01")
 c,e:=loadConfig(true)
 if e!=nil||c.Polis!="1234567890123456"{t.Fatal("policy normalization failed")}
}
func TestScheduleReadOnly(t *testing.T){
 c:=config{Doctor:"test",DoctorID:"d",LPU:"l",Department:"76",Kind:"visit",Polis:"123",Birthday:"2000-01-01",Interval:time.Minute}
 day:=time.Now().In(msk).AddDate(0,0,1).Format("2006-01-02")
 calls:=0
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  calls++
  if r.Method!="GET"||r.Header.Get("Authorization")!=""||r.URL.Query().Get("number")!="123"{t.Fatal("not a read-only schedule request")}
  switch r.URL.Path{
  case "/api/v2/emias/iemk/doctors":
   if r.URL.Query().Get("days")!="21"{t.Fatal("horizon must be 21 days")}
   return response(200,fmt.Sprintf(`{"items":[{"lpu_code":"l","doctors":[{"id":"d","displayName":"test","schedule":[{"date":"%s","time_from":"08:00","time_to":"09:00","docBusyType":{"name":"visit"},"count_tickets":1}]}]}]}`,day)),nil
  case "/api/v2/emias/iemk/doctors/d":
   return response(200,fmt.Sprintf(`{"id":"d","lpu_code":"l","schedule":[{"date":"%s","time":"08:00","end_time":"08:12","docBusyName":"visit","busy":false,"access":true}]}`,day)),nil
  default:t.Fatalf("unexpected portal endpoint: %s",r.URL.Path);return nil,nil
  }
 })}
 s,e:=fetch(context.Background(),client,c)
 if e!=nil||calls!=2||len(s.Counts)!=1{t.Fatalf("schedule check failed: %v",e)}
}

func TestRequiredPolicyCredentials(t *testing.T){
 for _,tc:=range []struct{ name,polis,birthday,want string }{
  {"both missing","","","POLIS_NUMBER is required"},
  {"policy missing"," ","2000-01-01","POLIS_NUMBER is required"},
  {"birthday missing","1234567890123456","","BIRTHDAY is required"},
  {"invalid policy","123a","2000-01-01","POLIS_NUMBER must contain digits (spaces are ignored)"},
  {"invalid birthday","1234567890123456","01.01.2000","BIRTHDAY must be YYYY-MM-DD"},
  {"valid","1234567890123456","2000-01-01",""},
 }{
  t.Run(tc.name,func(t *testing.T){
   t.Setenv("POLIS_NUMBER",tc.polis)
   t.Setenv("BIRTHDAY",tc.birthday)
   t.Setenv("TELEGRAM_BOT_TOKEN","test")
   t.Setenv("TELEGRAM_CHAT_ID","123")
   for _,check:=range []bool{false,true}{
    _,e:=loadConfig(check)
    if tc.want==""{if e!=nil{t.Fatal(e)}}else if e==nil||e.Error()!=tc.want{t.Fatalf("expected %q, got %v",tc.want,e)}
   }
  })
 }
}
