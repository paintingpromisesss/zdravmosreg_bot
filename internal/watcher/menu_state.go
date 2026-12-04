package watcher

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
