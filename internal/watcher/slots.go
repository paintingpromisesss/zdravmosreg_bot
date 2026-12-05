package watcher

import (
 "fmt"
 "sort"
 "strings"
 "time"
)
func validSlotSnapshot(c config,s snapshot)bool{
 return c.ready()&&s.Scope==c.scope()+"|exact-v2"&&s.DoctorID==c.DoctorID&&s.LPU==c.LPU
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
func slotLines(keys []string)string{
 var lines []string
 for _,key:=range keys{
  t,e:=slotTime(key);if e!=nil{continue}
  parts:=strings.Split(key," | ")
  lines=append(lines,t.In(msk).Format("02.01 · 15:04")+"–"+parts[2])
 }
 return strings.Join(lines,"\n")
}
func slotPage(c config,s snapshot,page int)(string,int,int){
 if !validSlotSnapshot(c,s){return "Расписание ещё не загружено для выбранного типа.",0,1}
 keys:=availableKeys(s,time.Now())
 if len(keys)==0{return "Свободных талонов нет.\n"+c.Kind,0,1}
 pages:=(len(keys)+slotPageSize-1)/slotPageSize
 page=max(0,min(page,pages-1))
 start:=page*slotPageSize;end:=min(start+slotPageSize,len(keys))
 return fmt.Sprintf("Свободные талоны\n%s\n%s\n\n%s\n\n%d свободно · %d/%d · МСК",c.Doctor,c.Kind,slotLines(keys[start:end]),len(keys),page+1,pages),page,pages
}
