package watcher

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func runMenu(ctx context.Context,client *http.Client,c config)error{
 owner,e:=strconv.ParseInt(c.Chat,10,64)
 if e!=nil||owner<=0{return errors.New("TELEGRAM_CHAT_ID must be your private Telegram chat ID")}
 s,e:=loadMenu(c);if e!=nil{return e}
 notified,e:=readState(c.State);if e!=nil{return e}
 next:=time.Now()
 var offset int64
 var blockedUntil,lastFetch,lastRecords time.Time
 var cachedRecords []record
 var recordsErr error
 actions:=newInlineActions()
 actions.panelID=s.PanelID
 actions.onPanel=func(id int64){s.PanelID=id;if e:=saveMenu(c,s);e!=nil{log.Print("cannot save panel ID")}}
 lastErr:="нет"
 authAlerted:=false
 autoStopped:=false
 log.Printf("watcher started; interval=%s; paused=%t; earlier=%t",s.interval(c),s.Paused,s.Earlier)
 home:=func(note string){
  msg:=statusText(s,c,next,lastErr)
  if note!=""{msg=note+"\n\n"+msg}
  if e:=actions.show(ctx,client,c,msg,homeRows(s.Paused));e!=nil{log.Print("Telegram panel delivery failed")}
 }
 settingsView:=func(note string){
  msg:="Настройки\n\nРаньше записи — только талоны до ближайшей активной записи. Если записи нет, уведомления обо всех новых."
  if note!=""{msg=note+"\n\n"+msg}
  if e:=actions.show(ctx,client,c,msg,settingsRows(s,c));e!=nil{log.Print("Telegram settings delivery failed")}
 }
 reply:=func(msg string,settings bool){
  if settings{settingsView(msg);return}
  if e:=actions.show(ctx,client,c,msg,backRows());e!=nil{log.Print("Telegram panel delivery failed")}
 }
 records:=func()(rs []record,err error){
  if time.Since(lastRecords)<time.Minute{return cachedRecords,recordsErr}
  if time.Now().Before(blockedUntil){return nil,errors.New("portal backoff active")}
  cachedRecords,recordsErr=readRecords(ctx,client,c)
  lastRecords=time.Now()
  var retry *retryError
  if errors.As(recordsErr,&retry){blockedUntil=time.Now().Add(retry.wait)}
  if recordsErr==nil{authAlerted=false}
  return cachedRecords,recordsErr
 }
 check:=func(manual bool){
  if time.Now().Before(blockedUntil){next=blockedUntil;if manual{home("Портал ограничил запросы. Попробуй позже.")};return}
  if time.Since(lastFetch)<time.Minute{next=lastFetch.Add(s.interval(c));if manual{home("Повторная проверка доступна через минуту.")};return}
  if manual{reply("Проверяю расписание…",false)}
  lastFetch=time.Now()
  current,err:=fetch(ctx,client,c)
  if err==nil{
   candidate:=s
   candidate.Events=append([]slotEvent(nil),s.Events...)
   candidate.observe(time.Now(),current)
   if e:=saveMenu(c,candidate);e!=nil{err=e}else{s=candidate}
  }
  if err==nil{
   target:=current
   if s.Earlier{
    rs,e:=records()
    var cutoff time.Time
    if e==nil{cutoff,e=earlierCutoff(rs,c.Department,time.Now())}
    if e!=nil{
     err=e
     if !authAlerted{
      alert:="Не удалось проверить текущую запись. Сбор талонов продолжается; уведомления о более ранних талонах приостановлены."
      var session *sessionError
      if errors.As(err,&session)&&session.rejected{alert+="\nСессия отклонена. Проверь авторизацию; подробности в логах."}
      if e:=notify(ctx,client,c,alert);e==nil{authAlerted=true}
     }
    }else{target=filterEarlier(current,cutoff)}
   }
   if err==nil{
    changes:=increases(notified,target)
    if len(changes)>0{err=sendSlotButtons(ctx,client,c,actions,current,changeKeys(changes),0,"Новые талоны",false)}
    if err==nil{err=saveState(c.State,target);if err==nil{notified=target;log.Printf("check OK; increased blocks=%d",len(changes))}}
   }
   // Explicitly configured auto only; a manual refresh button never books.
   if !manual&&!s.Paused&&!s.Earlier&&!autoStopped&&env("BOOK_MODE","notify")=="auto"&&err==nil{
    handled,bookErr:=autoBook(ctx,client,c,current)
    if handled{
     autoStopped=true
     if bookErr!=nil{log.Printf("booking stopped: %v",bookErr);_ = notify(ctx,client,c,"Автозапись остановлена. Проверьте личный кабинет; повторной попытки не будет.")}
    }else if bookErr!=nil{
     log.Printf("booking skipped: %v",bookErr)
     var ae *sessionError
     if errors.As(bookErr,&ae)&&ae.rejected&&!authAlerted{if e:=notify(ctx,client,c,"Сессия отклонена. Автозапись приостановлена; мониторинг продолжается.");e==nil{authAlerted=true}}
     var retry *retryError
     if errors.As(bookErr,&retry){blockedUntil=time.Now().Add(retry.wait)}
    }
   }
  }
  if err!=nil{
   lastErr=err.Error()
   log.Printf("check failed: %v",err)
   var retry *retryError
   if errors.As(err,&retry){blockedUntil=time.Now().Add(retry.wait)}
  }else{lastErr="нет"}
  next=time.Now().Add(s.interval(c))
  if blockedUntil.After(next){next=blockedUntil}
  if manual{
   if err!=nil{home("Не удалось обновить расписание.")}else{home("Расписание обновлено.")}
  }
 }
 change:=func(candidate menuState,msg string,settings bool)bool{
  if e:=saveMenu(c,candidate);e!=nil{reply("Не удалось сохранить настройки.",settings);return false}
  s=candidate;return true
 }
 handle:=func(text string){
  text=strings.TrimSpace(text)
  actions.clearConfirmation()
  switch text{
  case "/start","/menu","Меню":home("")
  case "/status","Статус":home("")
  case "/check","Проверить сейчас":check(true)
  case "/slots","Свободные талоны":
   if s.LastAt.IsZero()||!validSlotSnapshot(c,s.Last){home("Расписание ещё не загружено.");return}
   if e:=sendSlotButtons(ctx,client,c,actions,s.Last,availableKeys(s.Last,time.Now()),0,"Талоны · "+s.LastAt.In(msk).Format("02.01 15:04"),true);e!=nil{log.Print("slot menu delivery failed")}
  case "/appointments","Мои записи":
   rs,e:=records();if e!=nil{
    var session *sessionError
    if errors.As(e,&session)&&session.rejected{reply("Сессия отклонена. Проверь авторизацию на портале и логи бота.",false)}else{reply("Не удалось загрузить записи. Попробуй позже.",false)}
    return
   }
   if e:=sendRecordButtons(ctx,client,c,actions,rs);e!=nil{log.Print("record menu delivery failed")}
  case "/pause","Пауза":
   candidate:=s;candidate.Paused=true;if change(candidate,"",false){home("")}
  case "/resume","Возобновить":
   candidate:=s;candidate.Paused=false
   if change(candidate,"",false){next=time.Now();if blockedUntil.After(next){next=blockedUntil};home("")}
  case "/stats","Статистика":reply(statsText(s),false)
  case "/settings","Настройки":settingsView("")
  case "Все новые талоны","Только раньше записи":
   candidate:=s;candidate.Earlier=text=="Только раньше записи"
   if candidate.Earlier&&env("BOOK_MODE","notify")=="auto"{reply("Для режима ранних талонов сначала установи BOOK_MODE=notify.",true);return}
   if change(candidate,"",true){next=time.Now();if blockedUntil.After(next){next=blockedUntil};settingsView("")}
  case "5 мин","10 мин","15 мин","30 мин":
   n,_:=strconv.Atoi(strings.Fields(text)[0])
   candidate:=s;candidate.IntervalMinutes=n
   if change(candidate,"",true){next=time.Now().Add(s.interval(c));if blockedUntil.After(next){next=blockedUntil};settingsView("")}
  case "Свернуть":
   if e:=actions.show(ctx,client,c,"Меню свёрнуто",[][]inlineButton{{navButton("Открыть меню","home")}});e!=nil{log.Print("collapse failed")}
  default:home("")
  }
 }
 handleCallback:=func(q *tgCallback){
  actions.targetID=q.Message.ID
  defer func(){actions.targetID=0}()
  if command,ok:=navCommand(q.Data);ok{
   _=tgCall(ctx,client,c,"answerCallbackQuery",map[string]any{"callback_query_id":q.ID},nil)
   handle(command);return
  }
  act,ok:=actions.take(q.Data,time.Now())
  if !ok{_ = tgCall(ctx,client,c,"answerCallbackQuery",map[string]any{"callback_query_id":q.ID,"text":"Кнопка устарела. Открой /menu."},nil);return}
  _=tgCall(ctx,client,c,"answerCallbackQuery",map[string]any{"callback_query_id":q.ID},nil)
  switch act.kind{
  case "page":
   actions.clearConfirmation()
   if e:=sendSlotButtons(ctx,client,c,actions,act.snap,act.keys,act.page,"Талоны",true);e!=nil{log.Print("slot page delivery failed")}
  case "records":
   handle("Мои записи")
  case "slots":
   handle("Свободные талоны")
  case "cancel-select","book-select":
   actions.clearConfirmation()
   if env("BOOK_MODE","notify")!="notify"{reply("Ручные действия доступны в BOOK_MODE=notify.",false);return}
   if time.Now().Before(blockedUntil){reply("Портал временно ограничил запросы. Повтори позже.",false);return}
   if act.kind=="book-select"{
    if !validSlotSnapshot(c,act.snap)||!act.when.After(time.Now()){reply("Талон устарел. Обнови расписание.",false);return}
    rs,e:=records()
    if e!=nil{reply("Не удалось проверить активные записи. Бронирование недоступно.",false);return}
    if e:=checkRecords(rs,c.Department);e!=nil{
     if e:=actions.show(ctx,client,c,"Запись недоступна\n\nУже есть запись по этой специальности или её статус неизвестен. Старая запись не отменена.",[][]inlineButton{{navButton("Мои записи","records")},{navButton("К талонам","slots"),navButton("Меню","home")}});e!=nil{log.Print("booking conflict menu delivery failed")}
     return
    }
    act.kind="book-confirm"
    if e:=sendConfirmation(ctx,client,c,actions,act,"Записаться к врачу?\n"+c.Doctor+"\n"+act.when.In(msk).Format("02.01.2006 15:04")+" МСК","Подтвердить запись");e!=nil{log.Print("booking confirmation delivery failed")}
   }else{
    act.kind="cancel-confirm"
    if e:=sendConfirmation(ctx,client,c,actions,act,"Отменить именно эту запись?\n"+recordLabel(act.record),"Подтвердить отмену");e!=nil{log.Print("cancel confirmation delivery failed")}
   }
  case "abort":
   actions.clearConfirmation()
   if act.record.ID!=""{handle("Мои записи")}else if !act.when.IsZero(){handle("Свободные талоны")}else{home("Действие отменено.")}
  case "cancel-confirm","book-confirm":
   actions.clearConfirmation()
   // Clear the visible confirmation before mutation; token is already consumed.
   if e:=actions.show(ctx,client,c,"Выполняю…",nil);e!=nil{log.Print("confirmation screen unavailable; mutation refused");return}
   if time.Now().Before(blockedUntil)||env("BOOK_MODE","notify")!="notify"{reply("Действие недоступно. Записи не изменены.",false);return}
   var e error
   if act.kind=="cancel-confirm"{
    e=cancelAppointment(ctx,client,c,act.record)
   }else{
    if !validSlotSnapshot(c,act.snap)||!act.when.After(time.Now()){reply("Талон устарел. Запись не выполнена.",false);return}
    e=manualAttemptBooking(ctx,client,c,act.snap,act.when)
   }
   lastRecords=time.Time{};cachedRecords=nil;recordsErr=nil
   if e!=nil{
    var re *retryError
    if errors.As(e,&re){blockedUntil=time.Now().Add(re.wait);if blockedUntil.After(next){next=blockedUntil}}
    log.Printf("manual appointment action: %v",e)
    reply(uiError(e)+"\nПроверь «Мои записи». Автоматического повтора не будет.",false)
   }else if act.kind=="cancel-confirm"{reply("Запись отменена\n\n"+recordLabel(act.record),false)
   }else{reply("Запись подтверждена\n\n"+c.Doctor+"\n"+act.when.In(msk).Format("02.01.2006 15:04")+" МСК",false)}
  }
 }
 // Keep the existing watcher operational even when Telegram is temporarily down.
 // Register compact commands without sending startup messages.
 _=tgCall(ctx,client,c,"setMyCommands",map[string]any{"commands":[]map[string]string{{"command":"menu","description":"Меню"},{"command":"slots","description":"Свободные талоны"},{"command":"appointments","description":"Мои записи"}}},nil)
 for ctx.Err()==nil{
  if !s.Paused&&!time.Now().Before(next){check(false)}
  timeout:=10
  if !s.Paused{if n:=int(time.Until(next).Seconds());n<timeout{timeout=max(0,n)}}
  var updates []tgUpdate
  e:=tgCall(ctx,client,c,"getUpdates",map[string]any{"offset":offset,"timeout":timeout,"allowed_updates":[]string{"message","callback_query"}},&updates)
  if e!=nil{
   if ctx.Err()!=nil{break}
   log.Print("Telegram polling failed")
   select{case <-ctx.Done():case <-time.After(5*time.Second):}
   continue
  }
  for _,u:=range updates{
   if u.ID<offset{continue}
   offset=u.ID+1
   if allowedUpdate(u,owner,time.Now()){actions.targetID=0;handle(u.Message.Text)}else if allowedCallback(u.Callback,owner){handleCallback(u.Callback)}
  }
  if len(updates)==0&&timeout==0{select{case <-ctx.Done():case <-time.After(time.Second):}}
 }
 return nil
}
