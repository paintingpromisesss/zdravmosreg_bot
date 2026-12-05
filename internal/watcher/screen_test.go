package watcher

import (
 "encoding/json"
 "net/http"
 "path/filepath"
 "strings"
 "testing"
 tele "gopkg.in/telebot.v3"
)
func TestHomeAndSettingsKeyboards(t *testing.T){
 for _,paused:=range []bool{false,true}{
  rows:=homeKeyboard(paused).InlineKeyboard;n:=0
  for _,row:=range rows{for _,b:=range row{n++;if b.Data=="nav:collapse"{t.Fatal("obsolete collapse")}}}
  if n!=5{t.Fatal("unexpected menu buttons")}
 }
 if len(settingsKeyboard().InlineKeyboard)!=4{t.Fatal("settings must have three sections and back")}
 choices,rows:=typeButtons([]string{"Прием по очереди","Длинное название типа приёма"}, "Приём по очереди")
 if len(choices)!=2||len(rows)!=2||!strings.HasPrefix(rows[0][0].Text,"✓ ")||len(rows[0][0].Data)>64{t.Fatal("invalid type buttons")}
}
func TestPanelMorphAndNotificationIsolation(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json"),Token:"test",Chat:"123",Kind:"visit"}
 m,e:=newMonitor(c,newClient());if e!=nil{t.Fatal(e)}
 calls:=[]string{}
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  calls=append(calls,r.URL.Path)
  var body map[string]any
  if e:=json.NewDecoder(r.Body).Decode(&body);e!=nil{t.Fatal(e)}
  switch{
  case strings.HasSuffix(r.URL.Path,"/sendMessage"):
   return response(200,`{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"}}}`),nil
  case strings.HasSuffix(r.URL.Path,"/deleteMessage"):
   return response(200,`{"ok":true,"result":true}`),nil
  case strings.HasSuffix(r.URL.Path,"/editMessageText"):
   if body["message_id"]!="42"{t.Fatalf("wrong edit target: %v",body["message_id"])}
   return response(200,`{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"}}}`),nil
  default:t.Fatalf("unexpected method %s",r.URL.Path);return nil,nil
  }
 })}
 b,e:=tele.NewBot(tele.Settings{Token:"test",Offline:true,Client:client});if e!=nil{t.Fatal(e)}
 s:=&screen{bot:b,chat:&tele.Chat{ID:123,Type:tele.ChatPrivate},monitor:m}
 if e=s.render("home",homeKeyboard(false));e!=nil{t.Fatal(e)}
 if m.view().State.PanelID!=42{t.Fatal("panel not persisted")}
 if e=s.render("settings",settingsKeyboard());e!=nil{t.Fatal(e)}
 if len(calls)!=4||!strings.HasSuffix(calls[3],"/editMessageText"){t.Fatalf("expected migration + panel + edit, got %v",calls)}
}
