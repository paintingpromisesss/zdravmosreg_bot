package watcher

import (
 "errors"
 "strconv"
 "strings"
 "sync"
 "time"
 tele "gopkg.in/telebot.v3"
)

// Same architecture as the nutritionist reference: handler methods,
// keyboard factories, explicit input state and one callback router.
type handler struct{
 mu sync.Mutex
 ui *screen
 monitor *monitor
 owner int64
 input inputState
 current string
 respawn bool
 typeChoices map[string]string
 departments []department
 departmentsAt time.Time
 doctors []catalogDoctor
 doctorsAt time.Time
 doctorsDepartment string
 doctorQuery string
 departmentChoices map[string]department
 doctorChoices map[string]catalogDoctor
}
func (h *handler) allowed(c tele.Context)bool{
 sender,chat:=c.Sender(),c.Chat()
 if sender==nil||chat==nil||sender.ID!=h.owner||chat.ID!=h.owner||chat.Type!=tele.ChatPrivate||sender.IsBot{return false}
 if q:=c.Callback();q!=nil{return q.Message!=nil&&q.Message.ID>0&&len(q.Data)<=64}
 m:=c.Message()
 return m!=nil&&m.Unixtime>=time.Now().Unix()-120&&m.Unixtime<=time.Now().Unix()+60
}
func (h *handler) register(b *tele.Bot){
 wrap:=func(fn func(tele.Context)error)tele.HandlerFunc{return func(c tele.Context)error{
  if !h.allowed(c){return nil}
  h.mu.Lock();defer h.mu.Unlock()
  return fn(c)
 }}
 command:=func(fn func(tele.Context)error)tele.HandlerFunc{return wrap(func(c tele.Context)error{
  h.input.clear()
  h.respawn=true
  defer func(){h.respawn=false}()
  if e:=fn(c);e!=nil{return e}
  // Only remove the owner's command after its replacement screen exists.
  if e:=c.Bot().Delete(c.Message());e!=nil{logUI(e)}
  return nil
 })}
 b.Handle("/start",command(h.handleMenu));b.Handle("/menu",command(h.handleMenu));b.Handle("/status",command(h.handleMenu))
 b.Handle("/slots",command(func(c tele.Context)error{return h.showSlots(0)}))
 b.Handle("/settings",command(func(c tele.Context)error{return h.showSettings("")}))
 b.Handle("/check",command(func(c tele.Context)error{return h.handleCheck()}))
 b.Handle("/stats",command(func(c tele.Context)error{return h.showStats()}))
 b.Handle(tele.OnCallback,wrap(h.handleCallback))
 b.Handle(tele.OnText,wrap(h.handleText))
}
func (h *handler) render(name,text string,k *tele.ReplyMarkup)error{
 var e error
 if h.respawn{e=h.ui.respawn(text,k)}else{e=h.ui.render(text,k)}
 if e!=nil{return e}
 h.current=name
 return nil
}
func (h *handler) handleMenu(c tele.Context)error{h.input.clear();return h.showHome("")}
func (h *handler) showHome(note string)error{
 v:=h.monitor.view()
 text:=statusText(v.State,v.Config,v.Next,v.LastErr)
 if v.Busy{text+="\nПроверка выполняется…"}
 if note!=""{text=note+"\n\n"+text}
 if !v.Config.ready(){return h.render("home",text,keyboard(row(btn("Настройки",cbSettings)),row(btn("Специальность",cbDepartments)),row(btn("Врач",cbDoctors)),row(btn("Тип приёма",cbTypes))))}
 return h.render("home",text,homeKeyboard(v.State.Paused))
}
func (h *handler) handleCheck()error{return h.showHome(h.monitor.requestCheck())}
func (h *handler) checkFinished(){
 h.mu.Lock();defer h.mu.Unlock()
 if h.current=="home"{logUI(h.showHome(""))}
}
func (h *handler) showSlots(page int)error{
 v:=h.monitor.view()
 if !v.Config.ready(){return h.showSettings("Сначала настрой мониторинг.")}
 text,page,pages:=slotPage(v.Config,v.State.Last,page)
 if validSlotSnapshot(v.Config,v.State.Last)&&!v.State.LastAt.IsZero(){text+="\nОбновлено: "+v.State.LastAt.In(msk).Format("02.01 15:04")}
 return h.render("slots",text,slotsKeyboard(v.Config,page,pages))
}
func (h *handler) showStats()error{return h.render("stats",statsText(h.monitor.view().State),backKeyboard(cbHome))}
func (h *handler) showSettings(note string)error{
 v:=h.monitor.view()
 text:="Настройки\n\nСпециальность: "+orUnset(v.Config.DepartmentName)+"\nВрач: "+orUnset(v.Config.Doctor)+"\nТип приёма: "+orUnset(v.Config.Kind)+"\nИнтервал: "+v.Config.Interval.String()+"\nФильтр: "+v.State.Filter.label()
 if note!=""{text+="\n\n"+note}
 return h.render("settings",text,settingsKeyboard())
}
func (h *handler) showIntervals()error{
 v:=h.monitor.view()
 return h.render("interval","Интервал проверок",intervalKeyboard(v.State.IntervalMinutes))
}
func (h *handler) showFilters(note string)error{
 v:=h.monitor.view()
 text:="Фильтр уведомлений\n\n"+v.State.Filter.label()
 if note!=""{text+="\n\n"+note}
 return h.render("filter",text,filterKeyboard(v.State.Filter))
}
func (h *handler) showTypes(note string)error{
 v:=h.monitor.view()
 if !v.Config.doctorReady(){return h.showSettings("Сначала выбери врача.")}
 types:=v.State.appointmentTypes(v.Config)
 text:="Тип приёма\n\nТекущий: "+orUnset(v.Config.Kind)
 if len(types)==0{text+="\n\nСписок пока недоступен. Обнови типы приёма."}
 if len(types)>0&&!hasType(types,v.Config.Kind){text+="\n\nТекущего типа нет в расписании."}
 if note!=""{text+="\n\n"+note}
 // A deterministic short hash is stable across renders, and no raw name is
 // sent as callback data. Every choice is validated against the latest snapshot.
 choices,rows:=typeButtons(types,v.Config.Kind)
 h.typeChoices=choices
 rows=append(rows,row(btn("Обновить типы",cbRefreshTypes),btn("Назад",cbSettings)))
 return h.render("types",text,keyboard(rows...))
}
func (h *handler) prompt(mode,note string)error{
 text:="Введи дату: ДД.ММ.ГГГГ.\nЭта дата не включается."
 if mode=="range"{text="Введи две даты через пробел: ДД.ММ.ГГГГ ДД.ММ.ГГГГ.\nОбе даты включаются."}
 if note!=""{text=note+"\n\n"+text}
 if e:=h.render("input",text,backKeyboard(cbFilter));e!=nil{return e}
 h.input.begin(mode)
 return nil
}
func (h *handler) handleText(c tele.Context)error{
 if h.input.mode==""{return h.showHome("")}
 if !h.input.active(time.Now()){mode:=h.input.mode;h.input.clear();if mode=="doctor-search"{return h.showDoctors(0,false,"Время ввода истекло.")};return h.showFilters("Время ввода истекло.")}
 mode:=h.input.mode
 if mode=="doctor-search"{
  h.doctorQuery=normalize(c.Text());h.input.clear()
  if e:=h.showDoctors(0,false,"");e!=nil{return e}
  _=c.Bot().Delete(c.Message());return nil
 }
 filter,e:=parseDateFilter(mode,c.Text())
 if e!=nil{return h.prompt(mode,e.Error())}
 if e=h.monitor.update(func(s *menuState)error{s.Filter=filter;return nil});e!=nil{return h.prompt(mode,"Не удалось сохранить фильтр.")}
 h.input.clear()
 if e=h.showFilters("Фильтр сохранён.");e!=nil{return e}
 // Only delete the owner's successful date input, never notifications.
 _ = c.Bot().Delete(c.Message())
 return nil
}
func (h *handler) handleCallback(c tele.Context)error{
 q:=c.Callback();data:=q.Data
 _ = c.Respond()
 h.input.clear()
 // Legacy notification buttons may open a fresh panel, never edit the alert.
 if int64(q.Message.ID)!=h.monitor.view().State.PanelID{
  if data!=cbSlots&&data!=cbHome{return nil}
  h.respawn=true
  defer func(){h.respawn=false}()
 }
 if strings.HasPrefix(data,"dep-page:")||strings.HasPrefix(data,"doc-page:")||strings.HasPrefix(data,"dep:")||strings.HasPrefix(data,"doc:"){return h.catalogCallback(data)}
 if strings.HasPrefix(data,"page:"){
  n,e:=strconv.Atoi(strings.TrimPrefix(data,"page:"));if e!=nil||n<0{return h.showSlots(0)}
  return h.showSlots(n)
 }
 if strings.HasPrefix(data,"type:"){
  if h.current!="types"{return nil}
  kind,ok:=h.typeChoices[data]
  if !ok{return h.showTypes("Кнопка устарела. Выбери тип снова.")}
  e:=h.monitor.update(func(s *menuState)error{
   if !hasType(s.appointmentTypes(s.effective(h.monitor.base)),kind){return errors.New("type unavailable")}
   s.AppointmentType=kind;return nil
  })
  if e!=nil{return h.showTypes("Не удалось выбрать тип.")}
  return h.showSettings("Тип приёма сохранён.")
 }
 switch data{
 case cbHome:return h.showHome("")
 case cbCheck:return h.handleCheck()
 case cbSlots:return h.showSlots(0)
 case cbStats:return h.showStats()
 case cbSettings:return h.showSettings("")
 case cbTypes:return h.showTypes("")
 case cbDepartments:return h.showDepartments(0,false,"")
 case cbRefreshDepartments:return h.showDepartments(0,true,"")
 case cbDoctors:h.doctorQuery="";return h.showDoctors(0,false,"")
 case cbRefreshDoctors:return h.showDoctors(0,true,"")
 case cbSearchDoctor:
  if e:=h.render("doctor-search","Введи фамилию или часть ФИО.",backKeyboard(cbDoctors));e!=nil{return e}
  h.input.begin("doctor-search");return nil
 case cbClearSearch:h.doctorQuery="";return h.showDoctors(0,false,"")
 case cbRefreshTypes:return h.refreshTypes()
 case cbInterval:return h.showIntervals()
 case cbFilter:return h.showFilters("")
 case cbBefore:return h.prompt("before","")
 case cbRange:return h.prompt("range","")
 case cbAll:
  if e:=h.monitor.update(func(s *menuState)error{s.Filter=dateFilter{};return nil});e!=nil{return h.showFilters("Не удалось сохранить фильтр.")}
  return h.showFilters("")
 case cbPause,cbResume:
  if e:=h.monitor.update(func(s *menuState)error{s.Paused=data==cbPause;return nil});e!=nil{return h.showHome("Не удалось сохранить настройки.")}
  return h.showHome("")
 case "nav:5","nav:10","nav:15","nav:30":
  n,_:=strconv.Atoi(strings.TrimPrefix(data,"nav:"))
  if e:=h.monitor.update(func(s *menuState)error{s.IntervalMinutes=n;return nil});e!=nil{return h.showSettings("Не удалось сохранить интервал.")}
  return h.showIntervals()
 default:return h.showHome("")
 }
}
