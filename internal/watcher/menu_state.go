package watcher

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Mutable state is accessed through monitor.mu; snapshots are immutable after publication.
type menuState struct {
 PanelID int64 `json:"panel_id,omitempty"`
 Paused bool `json:"paused"`
 Filter dateFilter `json:"date_filter"`
 IntervalMinutes int `json:"interval_minutes"`
 AppointmentType string `json:"appointment_type,omitempty"`
 Target watchTarget `json:"target"`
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
 s:=menuState{AppointmentType:c.Kind,IntervalMinutes:int(c.Interval/time.Minute),Target:watchTarget{Department:c.Department,DepartmentName:c.DepartmentName,Doctor:c.Doctor,DoctorID:c.DoctorID,LPU:c.LPU}}
 if s.IntervalMinutes==0{s.IntervalMinutes=int(defaultInterval/time.Minute)}
 b,e:=os.ReadFile(c.State+".menu.json")
 if os.IsNotExist(e){return s,nil}
 if e!=nil{return s,errors.New("cannot read menu state")}
 if json.Unmarshal(b,&s)!=nil || s.IntervalMinutes<0 || s.IntervalMinutes>1440{return s,errors.New("invalid menu state")}
 if !s.Filter.valid(){return s,errors.New("invalid saved date filter")}
 if s.IntervalMinutes==0{s.IntervalMinutes=int(c.Interval/time.Minute);if s.IntervalMinutes==0{s.IntervalMinutes=int(defaultInterval/time.Minute)}}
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

func (s menuState) effective(c config)config{
 c.Doctor=s.Target.Doctor;c.DoctorID=s.Target.DoctorID;c.Department=s.Target.Department;c.DepartmentName=s.Target.DepartmentName;c.LPU=s.Target.LPU
 c.Kind=s.AppointmentType
 c.Interval=s.interval(c)
 return c
}

type watchTarget struct {
 Department string `json:"department"`
 DepartmentName string `json:"department_name,omitempty"`
 Doctor string `json:"doctor,omitempty"`
 DoctorID string `json:"doctor_id,omitempty"`
 LPU string `json:"lpu,omitempty"`
 Facility string `json:"facility,omitempty"`
 Types []string `json:"types,omitempty"`
}
func (s *menuState) selectDepartment(d department){
 if s.Target.Department!=d.ID{
  s.Target=watchTarget{Department:d.ID,DepartmentName:d.Title}
  s.AppointmentType=""
  s.Last=snapshot{};s.LastAt=time.Time{}
 }else{s.Target.DepartmentName=d.Title}
}
func (s *menuState) selectDoctor(d catalogDoctor){
 if s.Target.DoctorID!=d.ID||s.Target.LPU!=d.LPU{
  s.AppointmentType=""
  s.Last=snapshot{};s.LastAt=time.Time{}
 }
 s.Target.Doctor=d.Name;s.Target.DoctorID=d.ID;s.Target.LPU=d.LPU;s.Target.Facility=d.Facility;s.Target.Types=d.Types
}
func (s menuState) appointmentTypes(c config)[]string{
 if s.Last.Counts!=nil&&sameDoctorScope(c,s.Last){return s.Last.Types}
 return s.Target.Types
}
