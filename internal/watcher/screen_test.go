package watcher

import (
 "encoding/json"
 "fmt"
 "time"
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
 if len(settingsKeyboard().InlineKeyboard)!=6{t.Fatal("settings must have five sections and back")}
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

func TestSlashRespawnsPanelAndLeavesNotification(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json"),Token:"test",Chat:"123",Doctor:"test",DoctorID:"d",LPU:"l",Department:"76",Kind:"visit"}
 m,e:=newMonitor(c,newClient());if e!=nil{t.Fatal(e)}
 if e=m.update(func(s *menuState)error{s.PanelID=42;return nil});e!=nil{t.Fatal(e)}
 var deleted []string
 var edited []string
 sent:=50
 failSend:=false
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  var body map[string]any
  if e:=json.NewDecoder(r.Body).Decode(&body);e!=nil{t.Fatal(e)}
  switch{
  case strings.HasSuffix(r.URL.Path,"/sendMessage"):
   if failSend{return response(503,`{"ok":false,"error_code":503,"description":"Service unavailable"}`),nil}
   sent++
   if strings.HasPrefix(fmt.Sprint(body["text"]),"Новые талоны"){
    var k tele.ReplyMarkup
    if e:=json.Unmarshal([]byte(fmt.Sprint(body["reply_markup"])),&k);e!=nil{t.Fatal(e)}
    if len(k.InlineKeyboard)!=1||len(k.InlineKeyboard[0])!=1||k.InlineKeyboard[0][0].URL==""||k.InlineKeyboard[0][0].Data!=""{t.Fatal("notification must have only a portal link")}
   }
   return response(200,fmt.Sprintf(`{"ok":true,"result":{"message_id":%d,"chat":{"id":123,"type":"private"}}}`,sent)),nil
  case strings.HasSuffix(r.URL.Path,"/deleteMessage"):
   deleted=append(deleted,fmt.Sprint(body["message_id"]))
   return response(200,`{"ok":true,"result":true}`),nil
  case strings.HasSuffix(r.URL.Path,"/editMessageText"):
   edited=append(edited,fmt.Sprint(body["message_id"]))
   return response(200,`{"ok":true,"result":{"message_id":52,"chat":{"id":123,"type":"private"}}}`),nil
  default:t.Fatalf("unexpected method %s",r.URL.Path);return nil,nil
  }
 })}
 b,e:=tele.NewBot(tele.Settings{Token:"test",Offline:true,Synchronous:true,Client:client,OnError:func(error,tele.Context){}});if e!=nil{t.Fatal(e)}
 chat:=&tele.Chat{ID:123,Type:tele.ChatPrivate}
 ui:=&screen{bot:b,chat:chat,monitor:m}
 h:=&handler{ui:ui,monitor:m,owner:123}
 h.register(b)
 c=m.view().Config
 key:=time.Now().In(msk).AddDate(0,0,1).Format("2006-01-02")+" | 10:00 | 10:12"
 snap:=snapshot{Scope:c.scope()+"|exact-v2",DoctorID:"d",LPU:"l",Counts:map[string]int{key:1}}
 if e=ui.notify(c,snap,[]change{{Key:key,After:1}});e!=nil{t.Fatal(e)} // alert #51
 cmd:=func(id int){b.ProcessUpdate(tele.Update{Message:&tele.Message{ID:id,Chat:chat,Sender:&tele.User{ID:123},Unixtime:time.Now().Unix(),Text:"/menu"}})}
 cmd(100)
 if m.view().State.PanelID!=52||strings.Join(deleted,",")!="42,100"{t.Fatalf("incorrect panel replacement or deletion: %v",deleted)}
 if len(edited)!=0{t.Fatal("slash edited old panel")}
 if e=h.showSettings("");e!=nil{t.Fatal(e)}
 if strings.Join(edited,",")!="52"{t.Fatal("button transition must edit new panel")}
 failSend=true
 cmd(101)
 if m.view().State.PanelID!=52||strings.Join(deleted,",")!="42,100"{t.Fatal("failed respawn destroyed previous panel or command")}
}
