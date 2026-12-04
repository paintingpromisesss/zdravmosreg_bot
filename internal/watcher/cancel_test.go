package watcher

import (
 "context"
 "encoding/json"
 "net/http"
 "path/filepath"
 "strings"
 "testing"
 "time"
)
func cancelFixture(t *testing.T)record{
 var r record
 date:=time.Now().In(msk).AddDate(0,0,2).Format("2006-01-02")
 if e:=json.Unmarshal([]byte(`{"id":"record-1","status":"Активный","date_record":"`+date+`T00:00:00+03:00","time_record":"10:00","doctor":{"id":"doctor-1","displayName":"Test Doctor","department":"17"}}`),&r);e!=nil{t.Fatal(e)}
 return r
}
func TestCancelSelection(t *testing.T){
 r:=cancelFixture(t)
 if _,e:=selectCancelable([]record{r},r.ID,time.Now());e!=nil{t.Fatal(e)}
 for _,id:=range []string{"","../x","wrong"}{if _,e:=selectCancelable([]record{r},id,time.Now());e==nil{t.Fatal("invalid id accepted")}}
 if _,e:=selectCancelable([]record{r,r},r.ID,time.Now());e==nil{t.Fatal("duplicate id accepted")}
 if verifyCancelled([]record{r},r.ID){t.Fatal("active record accepted as cancelled")}
 r.Status="unknown";if verifyCancelled([]record{r},r.ID){t.Fatal("unknown status accepted")}
 r.Status="Отменена";if !verifyCancelled([]record{r},r.ID){t.Fatal("cancelled record rejected")}
}
func TestCancellationFlow(t *testing.T){
 t.Setenv("BOOK_MODE","notify")
 r:=cancelFixture(t)
 raw,_:=json.Marshal(map[string]any{"items":[]record{r}})
 for _,mode:=range []string{"success","changed","unknown","still-active"}{
  t.Run(mode,func(t *testing.T){
   reads,deletes:=0,0
   c:=config{Polis:"123",Birthday:"2000-01-01",Auth:newSessionManager(filepath.Join(t.TempDir(),"state"),"static",""),Interval:time.Minute}
   client:=&http.Client{Transport:roundTripFunc(func(req *http.Request)(*http.Response,error){
    if req.URL.Query().Get("number")!="123"||req.URL.Query().Get("birthday")!="2000-01-01"{t.Fatal("missing own policy")}
    switch req.Method{
    case "GET":
     reads++
     if req.Header.Get("Authorization")!="static"{t.Fatal("missing GET authorization")}
     if reads==1||mode=="still-active"{return response(200,string(raw)),nil}
     return response(200,`{"items":[]}`),nil
    case "DELETE":
     deletes++
     if !strings.HasSuffix(req.URL.Path,"/entry/record-1")||req.Header.Get("Authorization")!=""||req.Body!=nil{t.Fatal("wrong DELETE shape")}
     if mode=="unknown"{return response(503,""),nil}
     return response(200,`{"code":200,"message_code":"2000"}`),nil
    default:t.Fatal("unexpected method");return nil,nil
    }
   })}
   expected:=r;if mode=="changed"{expected.Time="11:00"}
   e:=cancelAppointment(context.Background(),client,c,expected)
   if (mode=="success")!=(e==nil){t.Fatalf("unexpected result: %v",e)}
   want:=1;if mode=="changed"{want=0}
   if deletes!=want{t.Fatalf("DELETE count=%d",deletes)}
  })
 }
}
