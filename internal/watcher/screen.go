package watcher

import (
 "errors"
 "log"
 "strings"
 "time"
 tele "gopkg.in/telebot.v3"
)

// Only the persisted panel is edited. Notifications are never a render target.
type screen struct{
 bot *tele.Bot
 chat *tele.Chat
 monitor *monitor
}
func (s *screen) render(text string,markup *tele.ReplyMarkup)error{
 id:=s.monitor.view().State.PanelID
 if id>0{
  _,e:=s.bot.Edit(&tele.Message{ID:int(id),Chat:s.chat},text,markup,tele.NoPreview)
  if e==nil||strings.Contains(e.Error(),"message is not modified"){return nil}
  msg:=e.Error()
  if !strings.Contains(msg,"message to edit not found")&&!strings.Contains(msg,"message can't be edited")&&!strings.Contains(msg,"message cannot be edited"){return errors.New("Telegram panel edit failed")}
 }
 return s.respawn(text,markup)
}

// Send and persist the replacement first. If either fails, retain the old
// panel. Delete only the previously saved panel ID, never a notification.
func (s *screen) respawn(text string,markup *tele.ReplyMarkup)error{
 id:=s.monitor.view().State.PanelID
 if id==0{
  // Legacy reply-keyboard migration. Remove the transient service message.
  if m,e:=s.bot.Send(s.chat,"Меню",tele.RemoveKeyboard,tele.Silent);e==nil{_ = s.bot.Delete(m)}
 }
 m,e:=s.bot.Send(s.chat,text,markup,tele.NoPreview,tele.Silent)
 if e!=nil||m==nil||m.ID<=0{return errors.New("Telegram panel send failed")}
 if e=s.monitor.update(func(state *menuState)error{state.PanelID=int64(m.ID);return nil});e!=nil{
  _ = s.bot.Delete(m)
  return errors.New("cannot persist Telegram panel ID")
 }
 if id>0&&id!=int64(m.ID){
  old:=&tele.Message{ID:int(id),Chat:s.chat}
  if e:=s.bot.Delete(old);e!=nil{
   // Old messages may be outside Telegram's deletion window. At least
   // remove their keyboard, if possible, so stale controls are inactive.
   if !strings.Contains(e.Error(),"message to delete not found"){
    _,editErr:=s.bot.EditReplyMarkup(old,&tele.ReplyMarkup{InlineKeyboard:[][]tele.InlineButton{}})
    if editErr!=nil{log.Print("old Telegram panel could not be removed")}
   }
  }
 }
 return nil
}
func (s *screen) notify(c config,snap snapshot,changes []change)error{
 if !validSlotSnapshot(c,snap){return errors.New("invalid notification snapshot")}
 var keys []string
 available:=make(map[string]bool)
 for _,key:=range availableKeys(snap,time.Now()){available[key]=true}
 for _,key:=range changeKeys(changes){if available[key]{keys=append(keys,key)}}
 if len(keys)==0{return nil}
 limit:=min(len(keys),50)
 text:="Новые талоны\n"+c.Doctor+"\n"+c.Kind+"\n\n"+slotLines(keys[:limit])+"\n\nМСК"
 if limit<len(keys){text+=" · остальные в меню «Талоны»"}
 if _,e:=s.bot.Send(s.chat,text,keyboard(row(portalButton(c))),tele.NoPreview);e!=nil{return errors.New("Telegram notification delivery failed")}
 return nil
}
func uiError(e error)string{
 if e==nil{return ""}
 msg:=e.Error()
 switch{
 case strings.Contains(msg,"rate limit")||strings.Contains(msg,"backoff"):return "Портал временно ограничил запросы."
 case strings.Contains(msg,"HTTP 403")||strings.Contains(msg,"HTTP 401"):return "Портал отказал в доступе к расписанию. Проверь данные ОМС."
 default:return "Не удалось выполнить запрос. Подробности в логах."
 }
}
func logUI(e error){if e!=nil{log.Print("Telegram interface operation failed")}}
