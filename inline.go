package main

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "errors"
 "fmt"
 "net/http"
 "sort"
 "strings"
 "time"
)

type tgCallback struct{
 ID string `json:"id"`
 Data string `json:"data"`
 From struct{ID int64 `json:"id"`; Bot bool `json:"is_bot"`} `json:"from"`
 Message *struct{
  ID int64 `json:"message_id"`
  Chat struct{ID int64 `json:"id"`; Type string `json:"type"`} `json:"chat"`
 } `json:"message"`
}
func allowedCallback(q *tgCallback,owner int64)bool{
 return q!=nil&&owner>0&&q.ID!=""&&q.Data!=""&&len(q.Data)<=64&&q.Message!=nil&&q.Message.ID>0&&q.Message.Chat.ID==owner&&q.Message.Chat.Type=="private"&&q.From.ID==owner&&!q.From.Bot
}

type inlineButton struct{
 Text string `json:"text"`
 Data string `json:"callback_data"`
}
type inlineAction struct{
 kind string
 expiry time.Time
 snap snapshot
 keys []string
 page int
 when time.Time
 record record
}
type inlineActions struct{
 items map[string]inlineAction
}
func newInlineActions()*inlineActions{return &inlineActions{items:map[string]inlineAction{}}}
func (a *inlineActions) prune(now time.Time){
 for id,x:=range a.items{if !x.expiry.After(now){delete(a.items,id)}}
 // Bound memory even under repeated requests. Oldest expiring actions are evicted first.
 for len(a.items)>=512{
  var oldest string
  for id,x:=range a.items{if oldest==""||x.expiry.Before(a.items[oldest].expiry){oldest=id}}
  delete(a.items,oldest)
 }
}
func (a *inlineActions) button(label string,x inlineAction,ttl time.Duration)inlineButton{
 now:=time.Now();a.prune(now)
 var nonce [16]byte
 if _,e:=rand.Read(nonce[:]);e!=nil{return inlineButton{Text:label,Data:"unavailable"}}
 id:="a:"+hex.EncodeToString(nonce[:])
 x.expiry=now.Add(ttl);a.items[id]=x
 return inlineButton{Text:label,Data:id}
}
func (a *inlineActions) take(id string,now time.Time)(inlineAction,bool){
 x,ok:=a.items[id]
 if !ok||!x.expiry.After(now){delete(a.items,id);return inlineAction{},false}
 // A confirmation cannot be replayed, even while the portal request is in flight.
 if x.kind=="book-confirm"||x.kind=="cancel-confirm"||x.kind=="abort"{delete(a.items,id)}
 return x,true
}
func (a *inlineActions) clearConfirmation(){
 for id,x:=range a.items{if x.kind=="book-confirm"||x.kind=="cancel-confirm"||x.kind=="abort"{delete(a.items,id)}}
}
func sendInline(ctx context.Context,client *http.Client,c config,msg string,rows [][]inlineButton)error{
 if len(rows)==0{return notify(ctx,client,c,msg)}
 return tgCall(ctx,client,c,"sendMessage",map[string]any{"chat_id":c.Chat,"text":msg,"reply_markup":map[string]any{"inline_keyboard":rows}},nil)
}
func sendConfirmation(ctx context.Context,client *http.Client,c config,a *inlineActions,x inlineAction,msg,label string)error{
 a.clearConfirmation()
 rows:=[][]inlineButton{{a.button(label,x,2*time.Minute)},{a.button("Не выполнять",inlineAction{kind:"abort"},2*time.Minute)}}
 if e:=sendInline(ctx,client,c,msg,rows);e!=nil{a.clearConfirmation();return e}
 return nil
}
func validSlotSnapshot(c config,s snapshot)bool{
 return s.Scope==c.scope()+"|exact-v2"&&s.DoctorID!=""&&s.LPU!=""
}
func availableKeys(s snapshot,now time.Time)[]string{
 var keys []string
 for key,n:=range s.Counts{if t,e:=slotTime(key);e==nil&&n>0&&t.After(now){keys=append(keys,key)}}
 sort.Strings(keys);return keys
}
func changeKeys(changes []change)[]string{
 keys:=make([]string,0,len(changes))
 for _,x:=range changes{if x.After>0{keys=append(keys,x.Key)}}
 return keys
}
const slotPageSize=8
func sendSlotButtons(ctx context.Context,client *http.Client,c config,a *inlineActions,s snapshot,keys []string,page int,msg string)error{
 if !validSlotSnapshot(c,s){return notify(ctx,client,c,msg)}
 // Refilter keys at render time. Store only immutable identity and the selected keys.
 now:=time.Now()
 filtered:=make([]string,0,len(keys))
 for _,key:=range keys{if t,e:=slotTime(key);e==nil&&t.After(now)&&s.Counts[key]>0{filtered=append(filtered,key)}}
 keys=filtered
 if len(keys)==0{return sendInline(ctx,client,c,msg+"\nСвободных талонов нет.",[][]inlineButton{{a.button("Мои записи",inlineAction{kind:"records"},30*time.Minute)}})}
 pages:=(len(keys)+slotPageSize-1)/slotPageSize
 page=max(0,min(page,pages-1))
 start:=page*slotPageSize
 end:=min(start+slotPageSize,len(keys))
 identity:=snapshot{Scope:s.Scope,DoctorID:s.DoctorID,LPU:s.LPU}
 // Pages share the immutable original snapshot; each selection needs only identity.
 var rows [][]inlineButton
 for _,key:=range keys[start:end]{
  t,_:=slotTime(key)
  rows=append(rows,[]inlineButton{a.button("Записаться · "+t.In(msk).Format("02.01 15:04"),inlineAction{kind:"book-select",snap:identity,when:t},30*time.Minute)})
 }
 var nav []inlineButton
 if page>0{nav=append(nav,a.button("‹ Назад",inlineAction{kind:"page",snap:s,keys:keys,page:page-1},30*time.Minute))}
 if page+1<pages{nav=append(nav,a.button("Далее ›",inlineAction{kind:"page",snap:s,keys:keys,page:page+1},30*time.Minute))}
 if len(nav)>0{rows=append(rows,nav)}
 rows=append(rows,[]inlineButton{a.button("Все талоны",inlineAction{kind:"slots"},30*time.Minute),a.button("Мои записи",inlineAction{kind:"records"},30*time.Minute)})
 // Notification text can be long; leave room for pagination footer.
 if len([]rune(msg))>3500{msg=string([]rune(msg)[:3500])}
 msg+=fmt.Sprintf("\n%s\nТалоны: %d · страница %d/%d · МСК",c.Doctor,len(keys),page+1,pages)
 if env("BOOK_MODE","notify")!="notify"{return notify(ctx,client,c,msg)}
 return sendInline(ctx,client,c,msg,rows)
}
func sendRecordButtons(ctx context.Context,client *http.Client,c config,a *inlineActions,records []record)error{
 msg:=appointmentsText(records,c)
 if env("BOOK_MODE","notify")!="notify"{return notify(ctx,client,c,msg+"\nДля отмены сначала отключи автозапись.")}
 var rows [][]inlineButton
 now:=time.Now()
 sorted:=append([]record(nil),records...)
 sort.SliceStable(sorted,func(i,j int)bool{return sorted[i].Date+sorted[i].Time<sorted[j].Date+sorted[j].Time})
 for _,r:=range sorted{
  selected,e:=selectCancelable(records,r.ID,now);if e!=nil{continue}
  name:=strings.TrimSpace(selected.Doctor.Name)
  if len([]rune(name))>30{name=string([]rune(name)[:29])+"…"}
  rows=append(rows,[]inlineButton{a.button("Отменить · "+selected.Date[:10]+" "+selected.Time+" · "+name,inlineAction{kind:"cancel-select",record:selected},30*time.Minute)})
  if len(rows)==25{break}
 }
 return sendInline(ctx,client,c,msg,rows)
}
// Only a fresh, exact active record can resolve a successful manual attempt.
func verifyBooked(records []record,c config,s snapshot,when time.Time)error{
 matches:=0
 for _,r:=range records{
  if normalize(r.Status)!="активный"||recordDepartment(r)!=c.Department||r.Doctor.ID!=s.DoctorID||normalize(r.Doctor.Name)!=normalize(c.Doctor)||len(r.Date)<10{continue}
  t,e:=time.ParseInLocation(layout,r.Date[:10]+"T"+r.Time,msk)
  if e==nil&&t.Equal(when){matches++}
 }
 if matches!=1{return errors.New("confirmed POST but exact active record not found")}
 return nil
}
