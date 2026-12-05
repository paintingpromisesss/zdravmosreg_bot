package watcher

import (
 "context"
 "fmt"
 "net/http"
 "path/filepath"
 "testing"
 "time"
)
func TestMonitorDoesNotBlockSettingsDuringFetch(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json"),Doctor:"test",DoctorID:"d",LPU:"l",Department:"76",Kind:"visit",Interval:time.Minute}
 started,release:=make(chan struct{}),make(chan struct{})
 day:=time.Now().In(msk).AddDate(0,0,1).Format("2006-01-02")
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  close(started);<-release
  return response(200,fmt.Sprintf(`{"items":[{"lpu_code":"l","doctors":[{"id":"d","displayName":"test","schedule":[{"date":"%s","docBusyType":{"name":"visit"},"count_tickets":0}]}]}]}`,day)),nil
 })}
 m,e:=newMonitor(c,client);if e!=nil{t.Fatal(e)}
 done:=make(chan struct{});go func(){defer close(done);m.check(context.Background())}()
 <-started
 updated:=make(chan error,1)
 go func(){updated<-m.update(func(s *menuState)error{s.AppointmentType="another";return nil})}()
 select{case e:=<-updated:if e!=nil{t.Error(e)}
 case <-time.After(time.Second):t.Error("settings blocked by network request")}
 close(release);<-done
 v:=m.view()
 if v.Config.Kind!="another"||v.State.Samples!=0{t.Fatal("obsolete result published")}
}
