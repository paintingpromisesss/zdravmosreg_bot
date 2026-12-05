package watcher

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "fmt"
 "strconv"
 "strings"
 "time"
 tele "gopkg.in/telebot.v3"
)
const catalogPageSize=8
func orUnset(s string)string{if s==""{return "Не выбрано"};return s}
func choiceID(prefix,key string)string{h:=sha256.Sum256([]byte(key));return prefix+hex.EncodeToString(h[:16])}
func pageBounds(n,page int)(int,int,int,int){
 pages:=max(1,(n+catalogPageSize-1)/catalogPageSize)
 page=max(0,min(page,pages-1))
 start:=page*catalogPageSize;end:=min(n,start+catalogPageSize)
 return start,end,page,pages
}
func pageRow(prefix string,page,pages int)[]tele.InlineButton{
 var nav []tele.InlineButton
 if page>0{nav=append(nav,btn("‹",prefix+strconv.Itoa(page-1)))}
 if page+1<pages{nav=append(nav,btn("›",prefix+strconv.Itoa(page+1)))}
 return nav
}
func (h *handler) showDepartments(page int,refresh bool,note string)error{
 if refresh||h.departmentsAt.IsZero()||time.Since(h.departmentsAt)>5*time.Minute{
  e:=h.monitor.catalog(func(c config)error{
   ctx,cancel:=context.WithTimeout(context.Background(),25*time.Second);defer cancel()
   items,e:=fetchDepartments(ctx,h.monitor.client,c)
   if e==nil{h.departments=items;h.departmentsAt=time.Now()};return e
  })
  if e!=nil{note=catalogError(e)}
 }
 v:=h.monitor.view()
 start,end,page,pages:=pageBounds(len(h.departments),page)
 text:=fmt.Sprintf("Специальность\n\nВыбери специальность · %d/%d",page+1,pages)
 if note!=""{text+="\n"+note}
 h.departmentChoices=map[string]department{}
 var rows [][]tele.InlineButton
 for _,d:=range h.departments[start:end]{
  id:=choiceID("dep:",d.ID);h.departmentChoices[id]=d
  rows=append(rows,row(btn(selected(d.Title,v.Config.Department==d.ID),id)))
 }
 if nav:=pageRow("dep-page:",page,pages);len(nav)>0{rows=append(rows,nav)}
 rows=append(rows,row(btn("Обновить",cbRefreshDepartments),btn("Назад",cbSettings)))
 return h.render("departments",text,keyboard(rows...))
}
func (h *handler) loadDoctors(dept string,refresh bool)error{
 if !refresh&&h.doctorsDepartment==dept&&!h.doctorsAt.IsZero()&&time.Since(h.doctorsAt)<5*time.Minute{return nil}
 if h.doctorsDepartment!=dept{h.doctors=nil;h.doctorsAt=time.Time{};h.doctorsDepartment=dept}
 return h.monitor.catalog(func(c config)error{
  ctx,cancel:=context.WithTimeout(context.Background(),25*time.Second);defer cancel()
  items,e:=fetchDoctors(ctx,h.monitor.client,c,dept)
  if e==nil{h.doctors=items;h.doctorsAt=time.Now()};return e
 })
}
func (h *handler) showDoctors(page int,refresh bool,note string)error{
 v:=h.monitor.view()
 if v.Config.Department==""{return h.showDepartments(0,false,"Сначала выбери специальность.")}
 if e:=h.loadDoctors(v.Config.Department,refresh);e!=nil{note=catalogError(e)}
 var filtered []catalogDoctor
 for _,d:=range h.doctors{if strings.Contains(normalize(d.Name),h.doctorQuery){filtered=append(filtered,d)}}
 start,end,page,pages:=pageBounds(len(filtered),page)
 text:=fmt.Sprintf("Врач · %s\n\nНайдено: %d · %d/%d",orUnset(v.Config.DepartmentName),len(filtered),page+1,pages)
 if h.doctorQuery!=""{q:=[]rune(h.doctorQuery);if len(q)>100{q=q[:100]};text+="\nПоиск: "+string(q)}
 if note!=""{text+="\n"+note}
 h.doctorChoices=map[string]catalogDoctor{}
 var rows [][]tele.InlineButton
 for _,d:=range filtered[start:end]{
  id:=choiceID("doc:",d.ID+"\x00"+d.LPU)
  h.doctorChoices[id]=d
  label:=d.Name
  if d.Facility!=""{label+=" · "+d.Facility}else{label+=" · "+d.LPU}
  if runes:=[]rune(label);len(runes)>95{label=string(runes[:94])+"…"}
  rows=append(rows,row(btn(selected(label,v.Config.DoctorID==d.ID&&v.Config.LPU==d.LPU),id)))
 }
 if nav:=pageRow("doc-page:",page,pages);len(nav)>0{rows=append(rows,nav)}
 rows=append(rows,row(btn("Поиск по фамилии",cbSearchDoctor)))
 if h.doctorQuery!=""{rows=append(rows,row(btn("Сбросить поиск",cbClearSearch)))}
 rows=append(rows,row(btn("Обновить",cbRefreshDoctors),btn("Назад",cbSettings)))
 return h.render("doctors",text,keyboard(rows...))
}
func (h *handler) refreshTypes()error{
 v:=h.monitor.view()
 if !v.Config.doctorReady(){return h.showSettings("Сначала выбери врача.")}
 if e:=h.loadDoctors(v.Config.Department,true);e!=nil{return h.showTypes(catalogError(e))}
 for _,d:=range h.doctors{
  if d.ID!=v.Config.DoctorID||d.LPU!=v.Config.LPU{continue}
  if e:=h.monitor.update(func(s *menuState)error{
   s.Target.Types=d.Types
   if sameDoctorScope(s.effective(h.monitor.base),s.Last){s.Last.Types=d.Types}
   return nil
  });e!=nil{return h.showTypes("Не удалось сохранить типы.")}
  return h.showTypes("")
 }
 return h.showTypes("Врач сейчас отсутствует в списке.")
}
func (h *handler) catalogCallback(data string)error{
 switch{
 case strings.HasPrefix(data,"dep-page:"):
  if h.current!="departments"{return nil};n,_:=strconv.Atoi(strings.TrimPrefix(data,"dep-page:"));return h.showDepartments(n,false,"")
 case strings.HasPrefix(data,"doc-page:"):
  if h.current!="doctors"{return nil};n,_:=strconv.Atoi(strings.TrimPrefix(data,"doc-page:"));return h.showDoctors(n,false,"")
 case strings.HasPrefix(data,"dep:"):
  if h.current!="departments"{return nil}
  d,ok:=h.departmentChoices[data];if !ok{return h.showDepartments(0,false,"Кнопка устарела.")}
  if e:=h.monitor.update(func(s *menuState)error{s.selectDepartment(d);return nil});e!=nil{return h.showDepartments(0,false,"Не удалось сохранить специальность.")}
  h.doctorQuery="";return h.showDoctors(0,false,"")
 case strings.HasPrefix(data,"doc:"):
  if h.current!="doctors"{return nil}
  d,ok:=h.doctorChoices[data];if !ok{return h.showDoctors(0,false,"Кнопка устарела.")}
  v:=h.monitor.view()
  if h.doctorsDepartment!=v.Config.Department{return h.showDoctors(0,true,"Список устарел.")}
  if e:=h.monitor.update(func(s *menuState)error{s.selectDoctor(d);return nil});e!=nil{return h.showDoctors(0,false,"Не удалось сохранить врача.")}
  return h.showTypes("Врач выбран. Выбери тип приёма.")
 }
 return nil
}
