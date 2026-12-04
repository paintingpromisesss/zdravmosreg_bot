package main

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net/http"
 "os"
 "path/filepath"
 "sort"
 "strconv"
 "strings"
 "time"
)

// All mutable watcher state is owned by the single event loop.
type menuState struct {
 PanelID int64 `json:"panel_id,omitempty"`
 Paused bool `json:"paused"`
 Earlier bool `json:"earlier_only"`
 IntervalMinutes int `json:"interval_minutes"`
 Last snapshot `json:"last_observed"`
 LastAt time.Time `json:"last_observed_at"`
 Samples int `json:"samples"`
 Hours [24]int `json:"appearance_hours_msk"`
 Events []slotEvent `json:"recent_events"`
}
type slotEvent struct {
 At time.Time `json:"at"`
 Slot string `json:"slot"`
 Available bool `json:"available"`
}
func loadMenu(c config)(menuState,error){
 s:=menuState{}
 b,e:=os.ReadFile(c.State+".menu.json")
 if os.IsNotExist(e){return s,nil}
 if e!=nil{return s,errors.New("cannot read menu state")}
 if json.Unmarshal(b,&s)!=nil || s.IntervalMinutes<0 || s.IntervalMinutes>1440{return s,errors.New("invalid menu state")}
 return s,nil
}
func saveMenu(c config,s menuState)error{
 path:=c.State+".menu.json"
 if os.MkdirAll(filepath.Dir(path),0700)!=nil{return errors.New("cannot create menu directory")}
 f,e:=os.CreateTemp(filepath.Dir(path),".menu-*")
 if e!=nil{return errors.New("cannot create menu state")}
 defer os.Remove(f.Name());defer f.Close()
 if json.NewEncoder(f).Encode(s)!=nil||f.Sync()!=nil||f.Close()!=nil||os.Rename(f.Name(),path)!=nil{return errors.New("cannot persist menu state")}
 return nil
}
func (s menuState) interval(c config)time.Duration{
 if s.IntervalMinutes>0{return time.Duration(s.IntervalMinutes)*time.Minute}
 return c.Interval
}
func (s *menuState) observe(now time.Time,current snapshot){
 if s.Last.Counts!=nil && s.Last.Scope==current.Scope && s.Last.DoctorID==current.DoctorID{
  for _,x:=range increases(s.Last,current){
   s.Hours[now.In(msk).Hour()]++
   s.Events=append(s.Events,slotEvent{now,x.Key,true})
  }
  for k,n:=range s.Last.Counts{
   if n>0 && current.Counts[k]==0{
    // Do not mistake the passage of the appointment time for a disappearance.
    if t,e:=slotTime(k);e==nil&&t.After(now){s.Events=append(s.Events,slotEvent{now,k,false})}
   }
  }
 }
 if len(s.Events)>500{s.Events=append([]slotEvent(nil),s.Events[len(s.Events)-500:]...)}
 s.Last=current;s.LastAt=now;s.Samples++
}
func earlierCutoff(records []record,department string,now time.Time)(time.Time,error){
 var cutoff time.Time
 for _,r:=range records{
  if normalize(r.Status)!="активный"{continue}
  dep:=strings.Trim(string(r.Doctor.Department),"\"")
  if dep==""||dep=="null"{return time.Time{},errors.New("active record has unknown specialty")}
  if dep!=department{continue}
  if len(r.Date)<10{return time.Time{},errors.New("active record date missing")}
  t,e:=time.ParseInLocation(layout,r.Date[:10]+"T"+r.Time,msk)
  if e!=nil{return time.Time{},errors.New("active record time invalid")}
  if t.After(now)&&(cutoff.IsZero()||t.Before(cutoff)){cutoff=t}
 }
 return cutoff,nil
}
func filterEarlier(s snapshot,cutoff time.Time)snapshot{
 s.Scope+="|earlier:"+cutoff.Format(layout)
 out:=make(map[string]int)
 for k,n:=range s.Counts{
  if t,e:=slotTime(k);e==nil&&(cutoff.IsZero()||t.Before(cutoff)){out[k]=n}
 }
 s.Counts=out
 return s
}
func formatSlots(s snapshot,now time.Time)string{
 keys:=make([]string,0,len(s.Counts))
 for k,n:=range s.Counts{if t,e:=slotTime(k);n>0&&e==nil&&t.After(now){keys=append(keys,k)}}
 sort.Strings(keys)
 if len(keys)==0{return "Свободных талонов в последнем снимке нет."}
 var b strings.Builder
 fmt.Fprintf(&b,"Свободные талоны: %d (МСК)\n",len(keys))
 for i,k:=range keys{if i==30{fmt.Fprintln(&b,"… остальные не показаны");break};fmt.Fprintln(&b,k)}
 return b.String()
}

type tgUpdate struct{
 ID int64 `json:"update_id"`
 Message *struct{
  Date int64 `json:"date"`
  Text string `json:"text"`
  Chat struct{ID int64 `json:"id"`; Type string `json:"type"`} `json:"chat"`
  From struct{ID int64 `json:"id"`; Bot bool `json:"is_bot"`} `json:"from"`
 } `json:"message"`
 Callback *tgCallback `json:"callback_query"`
}
func allowedUpdate(u tgUpdate,owner int64,now time.Time)bool{
 m:=u.Message
 return m!=nil && owner>0 && m.Chat.ID==owner && m.Chat.Type=="private" && m.From.ID==owner && !m.From.Bot && m.Date>=now.Unix()-120 && m.Date<=now.Unix()+60
}
func tgCall(ctx context.Context,client *http.Client,c config,method string,payload any,result any)error{
 body,e:=json.Marshal(payload);if e!=nil{return errors.New("cannot encode Telegram request")}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,"https://api.telegram.org/bot"+c.Token+"/"+method,bytes.NewReader(body))
 if e!=nil{return errors.New("invalid Telegram configuration")}
 req.Header.Set("Content-Type","application/json")
 resp,e:=client.Do(req);if e!=nil{return errors.New("Telegram network request failed")}
 defer resp.Body.Close()
 var envelope struct{OK bool `json:"ok"`; Result json.RawMessage `json:"result"`; Description string `json:"description"`}
 if json.NewDecoder(io.LimitReader(resp.Body,2<<20)).Decode(&envelope)!=nil{return fmt.Errorf("Telegram %s invalid response (HTTP %d)",method,resp.StatusCode)}
 if resp.StatusCode!=200||!envelope.OK{
  if method=="editMessageText"&&resp.StatusCode==400{
   desc:=strings.ToLower(envelope.Description)
   if strings.Contains(desc,"message is not modified"){return nil}
   if strings.Contains(desc,"message to edit not found")||strings.Contains(desc,"message can't be edited")||strings.Contains(desc,"message cannot be edited"){return errScreenMissing}
  }
  return fmt.Errorf("Telegram %s failed (HTTP %d)",method,resp.StatusCode)
 }
 if result!=nil && json.Unmarshal(envelope.Result,result)!=nil{return errors.New("invalid Telegram result")}
 return nil
}
func statusText(s menuState,c config,next time.Time,lastErr string)string{
 state:="Мониторинг включён";if s.Paused{state="Мониторинг на паузе"}
 mode:="Все новые";if s.Earlier{mode="Раньше текущей записи"}
 last:="Нет данных";if !s.LastAt.IsZero(){last=s.LastAt.In(msk).Format("02.01 15:04")}
 nextText:="—";if !s.Paused{nextText=next.In(msk).Format("02.01 15:04")}
 text:=fmt.Sprintf("%s\n\n%s · каждые %s\nУведомления: %s\nСвободно: %d\nПроверка: %s → %s (МСК)",c.Doctor,state,fmt.Sprintf("%d мин",int(s.interval(c)/time.Minute)),mode,len(availableKeys(s.Last,time.Now())),last,nextText)
 if env("BOOK_MODE","notify")=="auto"{text+="\nАвтозапись включена"}
 if _,e:=os.Stat(c.State+".booking-lock");e==nil{text+="\nЗапись заблокирована: проверь личный кабинет"}
 if lastErr!="нет"{text+="\nПоследняя ошибка: "+uiError(errors.New(lastErr))}
 return text
}
func statsText(s menuState)string{
 total:=0;best:=0
 for h,n:=range s.Hours{total+=n;if n>s.Hours[best]{best=h}}
 text:=fmt.Sprintf("Статистика\n\nПроверок: %d\nНовых талонов: %d\nСобытий в истории: %d",s.Samples,total,len(s.Events))
 if total>0{text+=fmt.Sprintf("\nПик: %02d:00–%02d:59 МСК (%d)",best,best,s.Hours[best])}
 return text+"\n\nВремя обнаружения, не публикации."
}
func appointmentsText(records []record,c config)string{
 var lines []string
 for _,r:=range records{
  if normalize(r.Status)!="активный"{continue}
  if len(r.Date)<10{continue}
  name:=r.Doctor.Name
  if name==""{name="Специальность "+strings.Trim(string(r.Doctor.Department),"\"")}
  // Limit output; do not send policy, ticket, identifiers or verification codes.
  if len([]rune(name))>100{name=string([]rune(name)[:100])}
  lines=append(lines,r.Date[:10]+" "+r.Time+" — "+name)
 }
 sort.Strings(lines)
 if len(lines)==0{return "Активных записей в проверенном диапазоне нет."}
 if len(lines)>25{lines=append(lines[:25],"…")}
 return "Активные записи (МСК):\n"+strings.Join(lines,"\n")+"\nhttps://zdrav.mosreg.ru/appointments"
}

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
      if e:=notify(ctx,client,c,"Не удалось проверить текущую запись. Сбор талонов продолжается, уведомления о более ранних талонах временно приостановлены. Проверь «Мои записи».");e==nil{authAlerted=true}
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
   rs,e:=records();if e!=nil{reply("Не удалось загрузить записи. Попробуй позже.",false);return}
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
