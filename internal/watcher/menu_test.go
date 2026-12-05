package watcher

import (
 "encoding/json"
 "path/filepath"
 "testing"
 "time"
)
func TestMenuStateAndHistory(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json"),Interval:10*time.Minute}
 s:=menuState{Filter:dateFilter{Mode:"before",To:"2030-01-03"},Paused:true,IntervalMinutes:5}
 now:=time.Date(2030,1,1,9,0,0,0,msk)
 a:=snapshot{Scope:"x",DoctorID:"d",Counts:map[string]int{"2030-01-02 | 10:00 | 10:12":1}}
 s.observe(now,a)
 if len(s.Events)!=0{t.Fatal("baseline counted as appearance")}
 b:=snapshot{Scope:"x",DoctorID:"d",Counts:map[string]int{"2030-01-02 | 09:00 | 09:12":1}}
 s.observe(now.Add(time.Minute),b)
 if len(s.Events)!=2||s.Hours[9]!=1{t.Fatal("history transitions missing")}
 if e:=saveMenu(c,s);e!=nil{t.Fatal(e)}
 loaded,e:=loadMenu(c)
 if e!=nil||loaded.Filter.Mode!="before"||loaded.Filter.To!="2030-01-03"||!loaded.Paused||loaded.interval(c)!=5*time.Minute||loaded.Samples!=2{t.Fatal("state not restored")}
}
func TestMenuOwner(t *testing.T){
 now:=time.Unix(1000,0)
 var u tgUpdate
 if e:=json.Unmarshal([]byte(`{"update_id":1,"message":{"date":1000,"text":"/pause","from":{"id":123},"chat":{"id":123,"type":"private"}}}`),&u);e!=nil{t.Fatal(e)}
 if !allowedUpdate(u,123,now)||allowedUpdate(u,124,now)||allowedUpdate(u,123,now.Add(3*time.Minute)){t.Fatal("invalid owner or age handling")}
 u.Message.Chat.Type="group"
 if allowedUpdate(u,123,now){t.Fatal("group accepted")}
}

func TestPersistedSettingsOverrideLegacyEnv(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json"),Kind:"legacy",Interval:15*time.Minute}
 s,e:=loadMenu(c)
 if e!=nil||s.AppointmentType!="legacy"||s.IntervalMinutes!=15{t.Fatal("legacy settings not migrated")}
 s.AppointmentType="new";s.IntervalMinutes=5
 if e:=saveMenu(c,s);e!=nil{t.Fatal(e)}
 c.Kind="other";c.Interval=10*time.Minute
 s,e=loadMenu(c)
 if e!=nil{t.Fatal(e)}
 effective:=s.effective(c)
 if effective.Kind!="new"||effective.Interval!=5*time.Minute{t.Fatal("saved settings did not win")}
}
