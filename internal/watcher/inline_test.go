package watcher

import (
 "encoding/json"
 "testing"
 "time"
)
func TestInlineOwner(t *testing.T){
 var q tgCallback
 if e:=json.Unmarshal([]byte(`{"id":"q","data":"a:opaque","from":{"id":123},"message":{"message_id":5,"chat":{"id":123,"type":"private"}}}`),&q);e!=nil{t.Fatal(e)}
 if !allowedCallback(&q,123)||allowedCallback(&q,456){t.Fatal("owner validation failed")}
 q.Message.Chat.Type="group"
 if allowedCallback(&q,123){t.Fatal("group accepted")}
 q.Message=nil
 if allowedCallback(&q,123){t.Fatal("missing message accepted")}
}
func TestInlineConfirmationSingleUse(t *testing.T){
 a:=newInlineActions()
 b:=a.button("Confirm",inlineAction{kind:"book-confirm"},2*time.Minute)
 if len(b.Data)>64||b.Data=="Confirm"{t.Fatal("invalid callback data")}
 if _,ok:=a.take(b.Data,time.Now());!ok{t.Fatal("missing action")}
 if _,ok:=a.take(b.Data,time.Now());ok{t.Fatal("replayed confirmation")}
 b=a.button("Confirm",inlineAction{kind:"cancel-confirm"},time.Minute)
 if _,ok:=a.take(b.Data,time.Now().Add(2*time.Minute));ok{t.Fatal("expired action accepted")}
 b=a.button("Confirm",inlineAction{kind:"book-confirm"},time.Minute)
 a.clearConfirmation()
 if _,ok:=a.take(b.Data,time.Now());ok{t.Fatal("abandoned action accepted")}
}
func TestInlineSlotIdentityAndVerification(t *testing.T){
 c:=config{Doctor:"Test Doctor",Department:"17",Kind:"test",Days:21}
 s:=snapshot{Scope:c.scope()+"|exact-v2",DoctorID:"doctor-1",LPU:"l"}
 if !validSlotSnapshot(c,s){t.Fatal("valid snapshot rejected")}
 when:=time.Now().In(msk).AddDate(0,0,2).Truncate(time.Minute)
 var r record
 raw:=`{"id":"record-1","status":"Активный","date_record":"`+when.Format("2006-01-02")+`","time_record":"`+when.Format("15:04")+`","doctor":{"id":"doctor-1","displayName":"Test Doctor","department":"17"}}`
 if e:=json.Unmarshal([]byte(raw),&r);e!=nil{t.Fatal(e)}
 if e:=verifyBooked([]record{r},c,s,when);e!=nil{t.Fatal(e)}
 if verifyBooked([]record{r},c,s,when.Add(time.Minute))==nil{t.Fatal("different slot accepted")}
 if verifyBooked([]record{r,r},c,s,when)==nil{t.Fatal("ambiguous record accepted")}
 c.Department="76"
 if validSlotSnapshot(c,s)||verifyBooked([]record{r},c,s,when)==nil{t.Fatal("different specialty accepted")}
}
