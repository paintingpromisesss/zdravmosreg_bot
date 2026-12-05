package watcher

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "fmt"
 "net/http"
 "net/url"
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
 Data string `json:"callback_data,omitempty"`
 URL string `json:"url,omitempty"`
}
type inlineAction struct{
 kind string
 expiry time.Time
 snap snapshot
 keys []string
 page int
 appointmentType string
}
type inlineActions struct{
 items map[string]inlineAction
 panelID int64
 targetID int64
 onPanel func(int64)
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
 return x,true
}
func sendInline(ctx context.Context,client *http.Client,c config,msg string,rows [][]inlineButton)error{
 if len(rows)==0{return notify(ctx,client,c,msg)}
 return tgCall(ctx,client,c,"sendMessage",map[string]any{"chat_id":c.Chat,"text":msg,"reply_markup":map[string]any{"inline_keyboard":rows}},nil)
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
const slotPageSize=12
func sendSlotButtons(ctx context.Context,client *http.Client,c config,a *inlineActions,s snapshot,keys []string,page int,msg string,edit bool)error{
 deliver:=func(text string,rows [][]inlineButton)error{
  if edit{return a.show(ctx,client,c,text,rows)}
  return sendInline(ctx,client,c,text,rows)
 }
 if !validSlotSnapshot(c,s){return deliver("Нет актуального расписания.",backRows())}
 filtered:=make([]string,0,len(keys))
 now:=time.Now()
 for _,key:=range keys{if t,e:=slotTime(key);e==nil&&t.After(now)&&s.Counts[key]>0{filtered=append(filtered,key)}}
 keys=filtered
 if len(keys)==0{return deliver(msg+"\n\nСвободных талонов нет.",[][]inlineButton{{navButton("Проверить","check"),navButton("Меню","home")}})}
 pages:=(len(keys)+slotPageSize-1)/slotPageSize
 page=max(0,min(page,pages-1))
 start:=page*slotPageSize;end:=min(start+slotPageSize,len(keys))
 var lines []string
 for _,key:=range keys[start:end]{
  t,_:=slotTime(key)
  parts:=strings.Split(key," | ")
  lines=append(lines,t.In(msk).Format("02.01 · 15:04")+"–"+parts[2])
 }
 msg+=fmt.Sprintf("\n%s\n%s\n\n%s\n\n%d свободно · %d/%d · МСК",c.Doctor,c.Kind,strings.Join(lines,"\n"),len(keys),page+1,pages)
 var rows [][]inlineButton
 var nav []inlineButton
 if page>0{nav=append(nav,a.button("‹",inlineAction{kind:"page",snap:s,keys:keys,page:page-1},30*time.Minute))}
 if page+1<pages{nav=append(nav,a.button("›",inlineAction{kind:"page",snap:s,keys:keys,page:page+1},30*time.Minute))}
 if len(nav)>0{rows=append(rows,nav)}
 rows=append(rows,[]inlineButton{{Text:"Открыть портал",URL:portalURL+"?departmentId="+url.QueryEscape(c.Department)}},[]inlineButton{navButton("Все талоны","slots"),navButton("Меню","home")})
 return deliver(msg,rows)
}
