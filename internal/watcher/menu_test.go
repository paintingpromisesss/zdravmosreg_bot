package watcher

import (
 "encoding/json"
 "path/filepath"
 "testing"
 "time"
)
func TestMenuStateAndHistory(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json"),Interval:10*time.Minute}
 s:=menuState{Earlier:true,Paused:true,IntervalMinutes:5}
 now:=time.Date(2030,1,1,9,0,0,0,msk)
 a:=snapshot{Scope:"x",DoctorID:"d",Counts:map[string]int{"2030-01-02 | 10:00 | 10:12":1}}
 s.observe(now,a)
 if len(s.Events)!=0{t.Fatal("baseline counted as appearance")}
 b:=snapshot{Scope:"x",DoctorID:"d",Counts:map[string]int{"2030-01-02 | 09:00 | 09:12":1}}
 s.observe(now.Add(time.Minute),b)
 if len(s.Events)!=2||s.Hours[9]!=1{t.Fatal("history transitions missing")}
 if e:=saveMenu(c,s);e!=nil{t.Fatal(e)}
 loaded,e:=loadMenu(c)
 if e!=nil||!loaded.Earlier||!loaded.Paused||loaded.interval(c)!=5*time.Minute||loaded.Samples!=2{t.Fatal("state not restored")}
}
func TestEarlierFilter(t *testing.T){
 now:=time.Date(2030,1,1,0,0,0,0,msk)
 var rs []record
 if e:=json.Unmarshal([]byte(`[{"status":"Активный","date_record":"2030-01-03T00:00:00+03:00","time_record":"10:00","doctor":{"department":"76"}},{"status":"Активный","date_record":"2030-01-02","time_record":"09:00","doctor":{"department":"217"}}]`),&rs);e!=nil{t.Fatal(e)}
 cutoff,e:=earlierCutoff(rs,"76",now)
 if e!=nil||cutoff.Format(layout)!="2030-01-03T10:00"{t.Fatal("bad cutoff")}
 a:=snapshot{Counts:map[string]int{"2030-01-03 | 09:48 | 10:00":1,"2030-01-03 | 10:00 | 10:12":1}}
 b:=filterEarlier(a,cutoff)
 if len(b.Counts)!=1||len(a.Counts)!=2{t.Fatal("wrong filtered slots")}
}
func TestMenuOwner(t *testing.T){
 now:=time.Unix(1000,0)
 var u tgUpdate
 if e:=json.Unmarshal([]byte(`{"update_id":1,"message":{"date":1000,"text":"/pause","from":{"id":123},"chat":{"id":123,"type":"private"}}}`),&u);e!=nil{t.Fatal(e)}
 if !allowedUpdate(u,123,now)||allowedUpdate(u,124,now)||allowedUpdate(u,123,now.Add(3*time.Minute)){t.Fatal("invalid owner or age handling")}
 u.Message.Chat.Type="group"
 if allowedUpdate(u,123,now){t.Fatal("group accepted")}
}
