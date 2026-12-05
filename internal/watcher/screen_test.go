package watcher

import (
 "context"
 "encoding/json"
 "net/http"
 "testing"
)
func TestScreenEditsAndMigration(t *testing.T){
 a:=newInlineActions()
 saved:=int64(0);a.onPanel=func(id int64){saved=id}
 c:=config{Chat:"123",Token:"test"}
 var calls []string
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  var body map[string]any
  if e:=json.NewDecoder(r.Body).Decode(&body);e!=nil{t.Fatal(e)}
  if body["chat_id"]!="123"{t.Fatal("wrong chat")}
  method:=r.URL.Path
  calls=append(calls,method)
  if method=="/bottest/sendMessage"{
   markup:=body["reply_markup"].(map[string]any)
   if len(calls)==1{
    if markup["remove_keyboard"]!=true{t.Fatal("old keyboard not removed")}
    return response(200,`{"ok":true,"result":{"message_id":41}}`),nil
   }
   if markup["inline_keyboard"]==nil{t.Fatal("inline panel missing")}
   return response(200,`{"ok":true,"result":{"message_id":42}}`),nil
  }
  if body["message_id"]!=float64(42)&&body["message_id"]!=float64(99){t.Fatal("wrong target")}
  return response(200,`{"ok":true,"result":true}`),nil
 })}
 ctx:=context.Background()
 if e:=a.show(ctx,client,c,"one",homeRows(false));e!=nil{t.Fatal(e)}
 if a.panelID!=42||saved!=42||len(calls)!=2{t.Fatal("migration failed")}
 if e:=a.show(ctx,client,c,"two",backRows());e!=nil{t.Fatal(e)}
 a.targetID=99
 if e:=a.show(ctx,client,c,"three",nil);e!=nil{t.Fatal(e)}
 if len(calls)!=4||calls[3]!="/bottest/editMessageText"||a.panelID!=42{t.Fatal("unexpected message send or panel replacement")}
}
func TestScreenMissingAndNoop(t *testing.T){
 a:=newInlineActions();a.panelID=42
 c:=config{Chat:"123",Token:"test"}
 mode:="missing";calls:=0
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  calls++
  switch mode{
  case "missing":return response(400,`{"ok":false,"description":"Bad Request: message to edit not found"}`),nil
  case "same":return response(400,`{"ok":false,"description":"Bad Request: message is not modified"}`),nil
  default:return response(503,`{"ok":false}`),nil
  }
 })}
 a.targetID=99
 if e:=a.show(context.Background(),client,c,"x",nil);e==nil||calls!=1{t.Fatal("callback fallback created message")}
 mode="same"
 if e:=a.show(context.Background(),client,c,"x",nil);e!=nil||calls!=2{t.Fatal("noop edit failed")}
 mode="down";a.targetID=0
 if e:=a.show(context.Background(),client,c,"x",nil);e==nil||calls!=3{t.Fatal("network error created replacement")}
}
func TestNavAllowlist(t *testing.T){
 if cmd,ok:=navCommand("nav:home");!ok||cmd!="Меню"{t.Fatal("home unavailable")}
 for _,id:=range []string{"nav:book-confirm","nav:cancel-confirm","nav:unknown"}{if _,ok:=navCommand(id);ok{t.Fatal("mutation or unknown action in nav")}}
}

func TestHomeHasNoCollapse(t *testing.T){
 for _,paused:=range []bool{false,true}{
  for _,row:=range homeRows(paused){for _,button:=range row{if button.Data=="nav:collapse"{t.Fatal("obsolete collapse button")}}}
 }
 if _,ok:=navCommand("nav:collapse");ok{t.Fatal("obsolete collapse callback")}
}
