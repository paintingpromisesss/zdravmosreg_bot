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
 // Persist migrated defaults before old environment settings are removed.
 if e:=saveMenu(c,s);e!=nil{return e}
 c=s.effective(c)
 notified,e:=readState(c.State);if e!=nil{return e}
 next:=time.Now()
 var offset int64
 var blockedUntil,lastFetch time.Time
 actions:=newInlineActions()
 actions.panelID=s.PanelID
 actions.onPanel=func(id int64){s.PanelID=id;if e:=saveMenu(c,s);e!=nil{log.Print("cannot save panel ID")}}
 lastErr:="нет"
 var pending string
 var pendingUntil time.Time
 log.Printf("watcher started; interval=%s; paused=%t",s.interval(c),s.Paused)
 show:=func(msg string,rows [][]inlineButton){if e:=actions.show(ctx,client,c,msg,rows);e!=nil{log.Print("Telegram panel delivery failed")}}
 home:=func(note string){
  msg:=statusText(s,c,next,lastErr)
  if note!=""{msg=note+"\n\n"+msg}
  show(msg,homeRows(s.Paused))
 }
 settings:=func(note string){
  msg:="Настройки\n\nТип приёма: "+c.Kind+"\nУведомления: "+s.Filter.label()+"\nИнтервал: "+s.interval(c).String()
  if note!=""{msg=note+"\n\n"+msg}
  show(msg,settingsRows(s,c))
 }
 persist:=func(candidate menuState)bool{
  if e:=saveMenu(c,candidate);e!=nil{settings("Не удалось сохранить настройки.");return false}
  s=candidate;c=s.effective(c);return true
 }
 check:=func(manual bool){
  if time.Now().Before(blockedUntil){next=blockedUntil;if manual{home("Портал ограничил запросы. Попробуй позже.")};return}
  if !lastFetch.IsZero()&&time.Since(lastFetch)<time.Minute{next=lastFetch.Add(s.interval(c));if manual{home("Повторная проверка доступна через минуту.")};return}
  if manual{show("Проверяю расписание…",nil)}
  lastFetch=time.Now()
  cc:=c;cc.Interval=s.interval(c)
  current,err:=fetch(ctx,client,cc)
  if err==nil{
   candidate:=s
   candidate.Events=append([]slotEvent(nil),s.Events...)
   candidate.observe(time.Now(),current)
   if e:=saveMenu(c,candidate);e!=nil{err=e}else{s=candidate}
  }
  if err==nil{
   // Track the entire schedule, even when notifications are filtered.
   // Changing a filter must not re-notify unchanged slots.
   changes:=s.Filter.changes(increases(notified,current))
   if len(changes)>0{err=sendSlotButtons(ctx,client,c,actions,current,changeKeys(changes),0,"Новые талоны",false)}
   if err==nil{err=saveState(c.State,current);if err==nil{notified=current;log.Printf("check OK; new matching slots=%d",len(changes))}}
  }
  if err!=nil{
   lastErr=err.Error()
   log.Printf("check failed: %v",err)
   var retry *retryError
   if errors.As(err,&retry){blockedUntil=time.Now().Add(retry.wait)}
  }else{lastErr="нет"}
  next=time.Now().Add(s.interval(c))
  if blockedUntil.After(next){next=blockedUntil}
  if manual{if err!=nil{home("Не удалось обновить расписание.")}else{home("Расписание обновлено.")}}
 }
 typesView:=func(note string){
  types:=typesForDoctor(c,s.Last)
  msg:="Тип приёма\n\nТекущий: "+c.Kind
  if note!=""{msg+="\n\n"+note}
  if len(types)==0{msg+="\n\nСписок пока недоступен. Обнови расписание."}
  if len(types)>0&&!hasType(types,c.Kind){msg+="\n\nТекущего типа нет в последнем расписании."}
  var rows [][]inlineButton
  for _,kind:=range types{
   rows=append(rows,[]inlineButton{actions.button(selected(kind,normalize(kind)==normalize(c.Kind)),inlineAction{kind:"appointment-type",appointmentType:kind},30*time.Minute)})
  }
  rows=append(rows,[]inlineButton{navButton("Проверить","check"),navButton("Назад","settings")})
  show(msg,rows)
 }
 prompt:=func(mode,note string){
  pending=mode;pendingUntil=time.Now().Add(5*time.Minute)
  msg:="Введи дату в формате ДД.ММ.ГГГГ.\nТалоны в эту дату не включаются."
  if mode=="range"{msg="Введи две даты через пробел: ДД.ММ.ГГГГ ДД.ММ.ГГГГ.\nОбе даты включаются."}
  if note!=""{msg=note+"\n\n"+msg}
  show(msg,[][]inlineButton{{navButton("Назад","settings")}})
 }
 handle:=func(text string,fromCallback bool){
  text=strings.TrimSpace(text)
  if pending!=""&&!fromCallback&&!strings.HasPrefix(text,"/"){
   if time.Now().After(pendingUntil){pending="";settings("Время ввода истекло.");return}
   mode:=pending
   filter,e:=parseDateFilter(mode,text)
   if e!=nil{prompt(mode,e.Error());return}
   pending=""
   candidate:=s;candidate.Filter=filter
   if persist(candidate){settings("Фильтр сохранён.")}
   return
  }
  pending=""
  switch text{
  case "/start","/menu","Меню","/status","Статус":home("")
  case "/check","Проверить сейчас":check(true)
  case "/slots","Свободные талоны":
   if s.LastAt.IsZero()||!validSlotSnapshot(c,s.Last){home("Расписание ещё не загружено.");return}
   if e:=sendSlotButtons(ctx,client,c,actions,s.Last,availableKeys(s.Last,time.Now()),0,"Талоны · "+s.LastAt.In(msk).Format("02.01 15:04"),true);e!=nil{log.Print("slot menu delivery failed")}
  case "/pause","Пауза":
   candidate:=s;candidate.Paused=true;if persist(candidate){home("")}
  case "/resume","Возобновить":
   candidate:=s;candidate.Paused=false
   if persist(candidate){next=time.Now();if blockedUntil.After(next){next=blockedUntil};home("")}
  case "/stats","Статистика":show(statsText(s),backRows())
  case "/settings","Настройки":settings("")
  case "Тип приёма":typesView("")
  case "Все даты":
   candidate:=s;candidate.Filter=dateFilter{}
   if persist(candidate){settings("")}
  case "До даты":prompt("before","")
  case "Период":prompt("range","")
  case "5 мин","10 мин","15 мин","30 мин":
   n,_:=strconv.Atoi(strings.Fields(text)[0])
   candidate:=s;candidate.IntervalMinutes=n
   if persist(candidate){next=time.Now().Add(s.interval(c));if blockedUntil.After(next){next=blockedUntil};settings("")}
  case "Свернуть":show("Меню свёрнуто",[][]inlineButton{{navButton("Открыть меню","home")}})
  default:home("")
  }
 }
 handleCallback:=func(q *tgCallback){
  actions.targetID=q.Message.ID
  defer func(){actions.targetID=0}()
  if command,ok:=navCommand(q.Data);ok{
   _=tgCall(ctx,client,c,"answerCallbackQuery",map[string]any{"callback_query_id":q.ID},nil)
   // Date prompts must use the persisted panel, so the subsequent text
   // message edits the same screen rather than an unrelated notification.
   if command=="До даты"||command=="Период"{actions.targetID=0}
   handle(command,true);return
  }
  act,ok:=actions.take(q.Data,time.Now())
  if !ok||(act.kind!="page"&&act.kind!="appointment-type"){_ = tgCall(ctx,client,c,"answerCallbackQuery",map[string]any{"callback_query_id":q.ID,"text":"Кнопка устарела. Открой /menu."},nil);return}
  pending=""
  _=tgCall(ctx,client,c,"answerCallbackQuery",map[string]any{"callback_query_id":q.ID},nil)
  if act.kind=="appointment-type"{
   if !hasType(typesForDoctor(c,s.Last),act.appointmentType){typesView("Тип больше не доступен в списке.");return}
   if normalize(c.Kind)==normalize(act.appointmentType){typesView("");return}
   candidate:=s;candidate.AppointmentType=act.appointmentType
   if persist(candidate){
    next=time.Now()
    if earliest:=lastFetch.Add(time.Minute);earliest.After(next){next=earliest}
    if blockedUntil.After(next){next=blockedUntil}
    settings("Тип приёма сохранён.")
   }
   return
  }
  if e:=sendSlotButtons(ctx,client,c,actions,act.snap,act.keys,act.page,"Талоны",true);e!=nil{log.Print("slot page delivery failed")}
 }
 _=tgCall(ctx,client,c,"setMyCommands",map[string]any{"commands":[]map[string]string{{"command":"menu","description":"Меню"},{"command":"slots","description":"Свободные талоны"},{"command":"settings","description":"Настройки"}}},nil)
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
   if allowedUpdate(u,owner,time.Now()){actions.targetID=0;handle(u.Message.Text,false)}else if allowedCallback(u.Callback,owner){handleCallback(u.Callback)}
  }
  if len(updates)==0&&timeout==0{select{case <-ctx.Done():case <-time.After(time.Second):}}
 }
 return nil
}
