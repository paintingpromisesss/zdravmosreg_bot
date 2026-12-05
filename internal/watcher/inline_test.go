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
func TestInlinePageExpiry(t *testing.T){
 a:=newInlineActions()
 b:=a.button("Next",inlineAction{kind:"page",page:1},time.Minute)
 if len(b.Data)>64||b.Data=="Next"{t.Fatal("invalid callback")}
 if x,ok:=a.take(b.Data,time.Now());!ok||x.page!=1{t.Fatal("missing page")}
 if _,ok:=a.take(b.Data,time.Now().Add(2*time.Minute));ok{t.Fatal("expired callback accepted")}
}
